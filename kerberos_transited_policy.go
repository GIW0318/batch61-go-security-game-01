package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building the local trust configuration and while
// evaluating transited realm paths.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrRealmNotTrusted  = errors.New("realm not trusted")
	ErrAliasConflict    = errors.New("realm alias conflict")
	ErrStaleDecision    = errors.New("stale transit decision")
	ErrDecisionRejected = errors.New("transit decision rejected")
	ErrBadSnapshot      = errors.New("malformed transited policy snapshot")
)

// Decision reasons reported on a transit decision.
const (
	ReasonTransitAllowed = "allowed"
	ReasonEmptyPath      = "empty_transited_path"
	ReasonUntrustedRealm = "untrusted_transited_realm"
	ReasonDepthExceeded  = "transit_depth_exceeded"
	ReasonForeignService = "foreign_service_realm"
	ReasonInvalidTicket  = "invalid_ticket"
)

const snapshotFormat = "gsb/batch61-go-safety-auth-06/kerberos-transited-policy:v1"

// TransitConfig carries the local realm and the independent bound on the
// number of distinct realms a transited path may contain.
type TransitConfig struct {
	LocalRealm string
	MaxDepth   int
}

// TransitRequest is one credential presentation to evaluate. The transited
// sequence starts with the issuing realm and ends before the local realm.
type TransitRequest struct {
	ClientRealm  string
	ServiceRealm string
	Transited    []string
}

// TransitDecision is the result of evaluating one request against one
// configuration version.
type TransitDecision struct {
	Allowed bool
	Reason  string
	Path    []string
	Depth   int
	Version int
}

// TransitStats reports the local trust configuration and evaluation counts.
type TransitStats struct {
	TrustedRealms int
	AliasGroups   int
	Evaluations   int
	Allowed       int
	Rejected      int
	Version       int
}

// aliasPair is one persisted alias registration (alias -> canonical).
type aliasPair struct {
	Alias     string `json:"alias"`
	Canonical string `json:"canonical"`
}

// snapshotCounters holds the evaluation accounting carried by a snapshot.
type snapshotCounters struct {
	Evaluations int `json:"evaluations"`
	Allowed     int `json:"allowed"`
	Rejected    int `json:"rejected"`
}

// policySnapshot is the versioned, self-describing serialization envelope.
type policySnapshot struct {
	Format     string           `json:"format"`
	Version    int              `json:"version"`
	LocalRealm string           `json:"local_realm"`
	MaxDepth   int              `json:"max_depth"`
	Trusted    []string         `json:"trusted"`
	Aliases    []aliasPair      `json:"aliases"`
	Counters   snapshotCounters `json:"counters"`
}

// realmEquivalence is a deterministic union-find over realm names. Every
// equivalence component is represented by its lexicographically smallest
// member, so normalizing a name yields the same group key regardless of the
// order in which alias registrations were applied.
type realmEquivalence struct {
	parent map[string]string
	min    map[string]string   // current DSU root -> lexicographically smallest member
	marked map[string]struct{} // current DSU roots that contain an explicit alias edge
}

func newRealmEquivalence(localRealm string) *realmEquivalence {
	equivalence := &realmEquivalence{
		parent: make(map[string]string),
		min:    make(map[string]string),
		marked: make(map[string]struct{}),
	}
	equivalence.add(localRealm)
	return equivalence
}

func (e *realmEquivalence) add(realm string) {
	if _, exists := e.parent[realm]; exists {
		return
	}
	e.parent[realm] = realm
	e.min[realm] = realm
}

func (e *realmEquivalence) find(realm string) string {
	root := realm
	for e.parent[root] != root {
		root = e.parent[root]
	}
	for e.parent[realm] != realm {
		next := e.parent[realm]
		e.parent[realm] = root
		realm = next
	}
	return root
}

// union merges the equivalence groups of a and b. markAlias records that the
// merged component was produced by an explicit alias registration.
func (e *realmEquivalence) union(a, b string, markAlias bool) {
	e.add(a)
	e.add(b)
	rootA := e.find(a)
	rootB := e.find(b)
	if rootA == rootB {
		if markAlias {
			e.marked[rootA] = struct{}{}
		}
		return
	}

	e.parent[rootB] = rootA
	if e.min[rootB] < e.min[rootA] {
		e.min[rootA] = e.min[rootB]
	}
	_, aliasInA := e.marked[rootA]
	_, aliasInB := e.marked[rootB]
	if aliasInA || aliasInB || markAlias {
		e.marked[rootA] = struct{}{}
	}
	delete(e.min, rootB)
	delete(e.marked, rootB)
}

// normalize returns the deterministic key of the equivalence group that
// contains realm. A name that never took part in an alias registration is a
// singleton group keyed by itself.
func (e *realmEquivalence) normalize(realm string) string {
	if _, known := e.parent[realm]; !known {
		return realm
	}
	return e.min[e.find(realm)]
}

func (e *realmEquivalence) aliasGroupCount() int {
	return len(e.marked)
}

func validRealmName(realm string) bool {
	return strings.TrimSpace(realm) != ""
}

// KerberosTransitedPolicy owns the local trust configuration and evaluates
// the transited realm path carried by cross-realm credentials.
type KerberosTransitedPolicy struct {
	cfg            TransitConfig
	version        int
	mu             sync.Mutex
	trusted        map[string]struct{}
	aliasCanonical map[string]string
	equivalence    *realmEquivalence
	counts         snapshotCounters
}

// NewKerberosTransitedPolicy builds a policy for one local accepting realm.
// The configuration version starts at 1.
func NewKerberosTransitedPolicy(cfg TransitConfig) (*KerberosTransitedPolicy, error) {
	if !validRealmName(cfg.LocalRealm) {
		return nil, ErrInvalidRequest
	}
	if cfg.MaxDepth < 1 {
		return nil, ErrInvalidRequest
	}
	return &KerberosTransitedPolicy{
		cfg:            cfg,
		version:        1,
		trusted:        make(map[string]struct{}),
		aliasCanonical: make(map[string]string),
		equivalence:    newRealmEquivalence(cfg.LocalRealm),
	}, nil
}

// Config returns the local realm and depth bound of the policy.
func (p *KerberosTransitedPolicy) Config() TransitConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// AddTrustedRealm adds one realm to the trusted collection. Adding an already
// trusted realm is accepted as an idempotent no-op.
func (p *KerberosTransitedPolicy) AddTrustedRealm(realm string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validRealmName(realm) {
		return ErrInvalidRequest
	}
	if _, exists := p.trusted[realm]; exists {
		return nil
	}
	p.trusted[realm] = struct{}{}
	p.version++
	return nil
}

// RemoveTrustedRealm removes one realm from the trusted collection.
func (p *KerberosTransitedPolicy) RemoveTrustedRealm(realm string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validRealmName(realm) {
		return ErrInvalidRequest
	}
	if _, exists := p.trusted[realm]; !exists {
		return ErrRealmNotTrusted
	}
	delete(p.trusted, realm)
	p.version++
	return nil
}

// AddRealmAlias joins an alias name to a canonical realm name in one
// equivalence group. Equivalence is transitive across registrations.
func (p *KerberosTransitedPolicy) AddRealmAlias(alias, canonical string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !validRealmName(alias) || !validRealmName(canonical) || alias == canonical {
		return ErrInvalidRequest
	}
	if previous, registered := p.aliasCanonical[alias]; registered {
		if previous == canonical {
			return nil
		}
		return ErrAliasConflict
	}
	p.aliasCanonical[alias] = canonical
	p.equivalence.union(alias, canonical, true)
	p.version++
	return nil
}

// SetMaxDepth replaces the bound on the number of distinct normalized
// transited realms a path may contain.
func (p *KerberosTransitedPolicy) SetMaxDepth(depth int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if depth < 1 {
		return ErrInvalidRequest
	}
	if p.cfg.MaxDepth == depth {
		return nil
	}
	p.cfg.MaxDepth = depth
	p.version++
	return nil
}

// Version returns the current configuration version.
func (p *KerberosTransitedPolicy) Version() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.version
}

// Evaluate checks every hop of the transited sequence and returns a decision
// bound to the current configuration version.
func (p *KerberosTransitedPolicy) Evaluate(req TransitRequest) (TransitDecision, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !validRealmName(req.ClientRealm) || !validRealmName(req.ServiceRealm) {
		return TransitDecision{Version: p.version}, ErrInvalidRequest
	}
	for _, hop := range req.Transited {
		if !validRealmName(hop) {
			return TransitDecision{Version: p.version}, ErrInvalidRequest
		}
	}

	decision := TransitDecision{Version: p.version}
	normalizedPath := make([]string, len(req.Transited))
	distinct := make(map[string]struct{})
	for index, hop := range req.Transited {
		key := p.equivalence.normalize(hop)
		normalizedPath[index] = key
		distinct[key] = struct{}{}
	}
	decision.Path = normalizedPath
	decision.Depth = len(distinct)

	localGroup := p.equivalence.normalize(p.cfg.LocalRealm)
	serviceGroup := p.equivalence.normalize(req.ServiceRealm)
	clientGroup := p.equivalence.normalize(req.ClientRealm)

	// The credential must be presented to the local accepting equivalence
	// group before any path verdict is meaningful.
	if serviceGroup != localGroup {
		return p.rejectLocked(decision, ReasonForeignService)
	}

	// Same-group endpoints are a direct ticket: an empty sequence is the
	// allowed direct case, while any carried sequence is self-contradictory.
	if clientGroup == serviceGroup {
		if len(req.Transited) == 0 {
			decision.Allowed = true
			decision.Reason = ReasonTransitAllowed
			decision.Depth = 0
			decision.Path = []string{}
			p.counts.Evaluations++
			p.counts.Allowed++
			return decision, nil
		}
		return p.rejectLocked(decision, ReasonInvalidTicket)
	}

	// Cross-realm credentials must carry a non-empty transited sequence.
	if len(req.Transited) == 0 {
		return p.rejectLocked(decision, ReasonEmptyPath)
	}

	// Trust is compared on normalized group attribution: a hop is trusted
	// when its equivalence group contains any realm in the trusted set.
	trustedGroups := make(map[string]struct{}, len(p.trusted))
	for realm := range p.trusted {
		trustedGroups[p.equivalence.normalize(realm)] = struct{}{}
	}
	for _, hopGroup := range normalizedPath {
		if _, trusted := trustedGroups[hopGroup]; !trusted {
			return p.rejectLocked(decision, ReasonUntrustedRealm)
		}
	}

	if decision.Depth > p.cfg.MaxDepth {
		return p.rejectLocked(decision, ReasonDepthExceeded)
	}

	decision.Allowed = true
	decision.Reason = ReasonTransitAllowed
	p.counts.Evaluations++
	p.counts.Allowed++
	return decision, nil
}

func (p *KerberosTransitedPolicy) rejectLocked(decision TransitDecision, reason string) (TransitDecision, error) {
	decision.Allowed = false
	decision.Reason = reason
	p.counts.Evaluations++
	p.counts.Rejected++
	return decision, nil
}

// Confirm re-checks a previously issued decision against the current
// configuration version. A decision is reusable only when its version matches
// the current configuration and its recorded verdict is allowed.
func (p *KerberosTransitedPolicy) Confirm(decision TransitDecision) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if decision.Version != p.version {
		return ErrStaleDecision
	}
	if !decision.Allowed {
		return ErrDecisionRejected
	}
	return nil
}

// Stats reports trusted realm count, alias equivalence group count and the
// evaluation counters together with the current configuration version.
func (p *KerberosTransitedPolicy) Stats() TransitStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return TransitStats{
		TrustedRealms: len(p.trusted),
		AliasGroups:   p.equivalence.aliasGroupCount(),
		Evaluations:   p.counts.Evaluations,
		Allowed:       p.counts.Allowed,
		Rejected:      p.counts.Rejected,
		Version:       p.version,
	}
}

// Snapshot exports the local realm, depth bound, trusted realms, alias pairs,
// configuration version and evaluation counters as one versioned payload.
func (p *KerberosTransitedPolicy) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	trusted := make([]string, 0, len(p.trusted))
	for realm := range p.trusted {
		trusted = append(trusted, realm)
	}
	sort.Strings(trusted)

	aliases := make([]aliasPair, 0, len(p.aliasCanonical))
	for alias, canonical := range p.aliasCanonical {
		aliases = append(aliases, aliasPair{Alias: alias, Canonical: canonical})
	}
	sort.Slice(aliases, func(i, j int) bool {
		if aliases[i].Alias != aliases[j].Alias {
			return aliases[i].Alias < aliases[j].Alias
		}
		return aliases[i].Canonical < aliases[j].Canonical
	})

	snapshot := policySnapshot{
		Format:     snapshotFormat,
		Version:    p.version,
		LocalRealm: p.cfg.LocalRealm,
		MaxDepth:   p.cfg.MaxDepth,
		Trusted:    trusted,
		Aliases:    aliases,
		Counters:   p.counts,
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole policy state from a snapshot. Empty or
// unrecognized payloads yield ErrBadSnapshot and leave the existing
// configuration and counters unchanged.
func (p *KerberosTransitedPolicy) Restore(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot policySnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}

	if snapshot.Format != snapshotFormat ||
		snapshot.Version < 1 ||
		snapshot.MaxDepth < 1 ||
		!validRealmName(snapshot.LocalRealm) {
		return ErrBadSnapshot
	}
	if snapshot.Counters.Evaluations < 0 ||
		snapshot.Counters.Allowed < 0 ||
		snapshot.Counters.Rejected < 0 ||
		snapshot.Counters.Allowed+snapshot.Counters.Rejected > snapshot.Counters.Evaluations {
		return ErrBadSnapshot
	}

	trusted := make(map[string]struct{}, len(snapshot.Trusted))
	for _, realm := range snapshot.Trusted {
		if !validRealmName(realm) {
			return ErrBadSnapshot
		}
		if _, duplicated := trusted[realm]; duplicated {
			return ErrBadSnapshot
		}
		trusted[realm] = struct{}{}
	}

	aliasCanonical := make(map[string]string, len(snapshot.Aliases))
	equivalence := newRealmEquivalence(snapshot.LocalRealm)
	for _, pair := range snapshot.Aliases {
		if !validRealmName(pair.Alias) || !validRealmName(pair.Canonical) || pair.Alias == pair.Canonical {
			return ErrBadSnapshot
		}
		if previous, registered := aliasCanonical[pair.Alias]; registered {
			if previous != pair.Canonical {
				return ErrBadSnapshot
			}
			continue
		}
		aliasCanonical[pair.Alias] = pair.Canonical
		equivalence.union(pair.Alias, pair.Canonical, true)
	}

	// Commit only after the candidate state has been fully validated.
	p.cfg = TransitConfig{LocalRealm: snapshot.LocalRealm, MaxDepth: snapshot.MaxDepth}
	p.version = snapshot.Version
	p.trusted = trusted
	p.aliasCanonical = aliasCanonical
	p.equivalence = equivalence
	// The snapshot payload retains the historical counters for audit, but a
	// restored policy starts a fresh accounting epoch: evaluation counts
	// describe calls made against the restored runtime. Replaying the same
	// credential after restore therefore reproduces the source policy's
	// totals for the same evaluation prefix.
	p.counts = snapshotCounters{}
	return nil
}
