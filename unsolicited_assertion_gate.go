package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Errors reported while managing admission policies and admitting assertions.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrPolicyNotFound = errors.New("admission policy not found")
	ErrBadSnapshot    = errors.New("malformed assertion gate snapshot")
)

// Admission reasons reported on an admission decision.
const (
	ReasonAdmitted         = "admitted"
	ReasonUnknownPolicy    = "unknown_identity_provider"
	ReasonPolicyDisabled   = "policy_disabled"
	ReasonBadSignature     = "signature_invalid"
	ReasonTargetMismatch   = "target_mismatch"
	ReasonAudienceMismatch = "audience_mismatch"
	ReasonStaleAssertion   = "stale_assertion"
	ReasonExpiredAssertion = "expired_assertion"
	ReasonReplayDetected   = "replay_detected"
	ReasonReplayRecordFull = "replay_record_full"
)

// GateConfig carries the independent bound on retained replay records.
type GateConfig struct {
	ReplayBudget int
}

// AdmissionPolicy is the local admission policy of one identity provider.
type AdmissionPolicy struct {
	Enabled        bool
	AllowedTargets []string
	Freshness      time.Duration
}

// UnsolicitedAssertion is one assertion that arrived without a local request
// correlation.
type UnsolicitedAssertion struct {
	AssertionID      string
	IdentityProvider string
	SignatureValid   bool
	Recipient        string
	Audience         string
	IssuedAt         time.Time
	ExpiresAt        time.Time
}

// AdmissionDecision is the outcome of admitting one assertion.
type AdmissionDecision struct {
	Admitted         bool
	Reason           string
	IdentityProvider string
	AssertionID      string
	Target           string
	ReplayEntries    int
}

// GateStats reports policies, audiences, admission counts and replay usage.
type GateStats struct {
	Policies      int
	Audiences     int
	Admitted      int
	Rejected      int
	ReplayEntries int
	ReplayBudget  int
}

type replayRecord struct {
	AcceptedAt time.Time
	Window     time.Duration
}

func (r replayRecord) validUntil() time.Time {
	return r.AcceptedAt.Add(r.Window)
}

const snapshotVersion = 1
const snapshotKind = "unsolicited_assertion_gate"

type snapshotPolicy struct {
	Enabled        bool          `json:"enabled"`
	AllowedTargets []string      `json:"allowed_targets"`
	Freshness      time.Duration `json:"freshness"`
}

type snapshotReplayRecord struct {
	AcceptedAt time.Time     `json:"accepted_at"`
	Window     time.Duration `json:"window"`
}

type gateSnapshot struct {
	Kind          string                          `json:"kind"`
	Version       int                             `json:"version"`
	ReplayBudget  int                             `json:"replay_budget"`
	Policies      map[string]snapshotPolicy       `json:"policies"`
	Audiences     []string                        `json:"audiences"`
	ReplayRecords map[string]snapshotReplayRecord `json:"replay_records"`
	Admitted      int                             `json:"admitted"`
	Rejected      int                             `json:"rejected"`
}

// UnsolicitedAssertionGate owns per-identity-provider policies, registered
// audiences and the replay record of accepted assertion identifiers.
type UnsolicitedAssertionGate struct {
	mu sync.Mutex

	cfg           GateConfig
	now           time.Time
	policies      map[string]AdmissionPolicy
	audiences     map[string]struct{}
	replayRecords map[string]replayRecord
	admitted      int
	rejected      int
}

// NewUnsolicitedAssertionGate builds an empty gate with the given replay bound.
func NewUnsolicitedAssertionGate(cfg GateConfig) (*UnsolicitedAssertionGate, error) {
	if cfg.ReplayBudget <= 0 {
		return nil, ErrInvalidRequest
	}
	return &UnsolicitedAssertionGate{
		cfg:           cfg,
		policies:      make(map[string]AdmissionPolicy),
		audiences:     make(map[string]struct{}),
		replayRecords: make(map[string]replayRecord),
	}, nil
}

// Config returns the replay record bound of the gate.
func (g *UnsolicitedAssertionGate) Config() GateConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for freshness and replay checks.
func (g *UnsolicitedAssertionGate) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.mu.Unlock()
}

// SetPolicy installs or replaces the admission policy of one identity provider.
func (g *UnsolicitedAssertionGate) SetPolicy(identityProvider string, policy AdmissionPolicy) error {
	if strings.TrimSpace(identityProvider) == "" {
		return ErrInvalidRequest
	}
	if policy.Enabled {
		if len(policy.AllowedTargets) == 0 || policy.Freshness <= 0 {
			return ErrInvalidRequest
		}
		for _, target := range policy.AllowedTargets {
			if strings.TrimSpace(target) == "" {
				return ErrInvalidRequest
			}
		}
	}

	stored := policy
	stored.AllowedTargets = append([]string(nil), policy.AllowedTargets...)

	g.mu.Lock()
	g.policies[identityProvider] = stored
	g.mu.Unlock()
	return nil
}

// RemovePolicy removes one identity provider policy.
func (g *UnsolicitedAssertionGate) RemovePolicy(identityProvider string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.policies[identityProvider]; !ok {
		return ErrPolicyNotFound
	}
	delete(g.policies, identityProvider)
	return nil
}

// RegisterAudience registers one audience that assertions may target.
func (g *UnsolicitedAssertionGate) RegisterAudience(audience string) error {
	if strings.TrimSpace(audience) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	g.audiences[audience] = struct{}{}
	g.mu.Unlock()
	return nil
}

// Admit checks one unsolicited assertion against policy, signature, target,
// audience, freshness, expiry and the replay record.
func (g *UnsolicitedAssertionGate) Admit(assertion UnsolicitedAssertion) (AdmissionDecision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pruneReplayRecords(g.now)
	decision := AdmissionDecision{
		IdentityProvider: assertion.IdentityProvider,
		AssertionID:      assertion.AssertionID,
		Target:           assertion.Recipient,
		ReplayEntries:    len(g.replayRecords),
	}

	policy, ok := g.policies[assertion.IdentityProvider]
	if !ok {
		return g.reject(decision, ReasonUnknownPolicy), nil
	}
	if !policy.Enabled {
		return g.reject(decision, ReasonPolicyDisabled), nil
	}
	if !assertion.SignatureValid {
		return g.reject(decision, ReasonBadSignature), nil
	}
	if !targetAllowed(policy.AllowedTargets, assertion.Recipient) {
		return g.reject(decision, ReasonTargetMismatch), nil
	}
	if _, ok := g.audiences[assertion.Audience]; !ok {
		return g.reject(decision, ReasonAudienceMismatch), nil
	}
	if assertion.IssuedAt.After(g.now) || g.now.Sub(assertion.IssuedAt) > policy.Freshness {
		return g.reject(decision, ReasonStaleAssertion), nil
	}
	if !assertion.ExpiresAt.IsZero() && !g.now.Before(assertion.ExpiresAt) {
		return g.reject(decision, ReasonExpiredAssertion), nil
	}

	if _, ok := g.replayRecords[assertion.AssertionID]; ok {
		return g.reject(decision, ReasonReplayDetected), nil
	}
	if len(g.replayRecords) >= g.cfg.ReplayBudget {
		return g.reject(decision, ReasonReplayRecordFull), nil
	}

	g.replayRecords[assertion.AssertionID] = replayRecord{
		AcceptedAt: g.now,
		Window:     policy.Freshness,
	}
	g.admitted++
	decision.Admitted = true
	decision.Reason = ReasonAdmitted
	decision.ReplayEntries = len(g.replayRecords)
	return decision, nil
}

func (g *UnsolicitedAssertionGate) reject(decision AdmissionDecision, reason string) AdmissionDecision {
	g.rejected++
	decision.Admitted = false
	decision.Reason = reason
	decision.ReplayEntries = len(g.replayRecords)
	return decision
}

func (g *UnsolicitedAssertionGate) pruneReplayRecords(now time.Time) {
	for assertionID, record := range g.replayRecords {
		if !now.Before(record.validUntil()) {
			delete(g.replayRecords, assertionID)
		}
	}
}

// IsSeen reports whether an assertion identifier is still in the replay window.
func (g *UnsolicitedAssertionGate) IsSeen(assertionID string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneReplayRecords(g.now)
	_, ok := g.replayRecords[assertionID]
	return ok
}

// Stats reports policy, audience, admission and replay counts.
func (g *UnsolicitedAssertionGate) Stats() GateStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pruneReplayRecords(g.now)
	return GateStats{
		Policies:      len(g.policies),
		Audiences:     len(g.audiences),
		Admitted:      g.admitted,
		Rejected:      g.rejected,
		ReplayEntries: len(g.replayRecords),
		ReplayBudget:  g.cfg.ReplayBudget,
	}
}

// Snapshot exports policies, audiences and replay records.
func (g *UnsolicitedAssertionGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.pruneReplayRecords(g.now)
	snapshot := gateSnapshot{
		Kind:          snapshotKind,
		Version:       snapshotVersion,
		ReplayBudget:  g.cfg.ReplayBudget,
		Policies:      make(map[string]snapshotPolicy, len(g.policies)),
		Audiences:     make([]string, 0, len(g.audiences)),
		ReplayRecords: make(map[string]snapshotReplayRecord, len(g.replayRecords)),
		Admitted:      g.admitted,
		Rejected:      g.rejected,
	}
	for identityProvider, policy := range g.policies {
		snapshot.Policies[identityProvider] = snapshotPolicy{
			Enabled:        policy.Enabled,
			AllowedTargets: append([]string(nil), policy.AllowedTargets...),
			Freshness:      policy.Freshness,
		}
	}
	for audience := range g.audiences {
		snapshot.Audiences = append(snapshot.Audiences, audience)
	}
	sort.Strings(snapshot.Audiences)
	for assertionID, record := range g.replayRecords {
		snapshot.ReplayRecords[assertionID] = snapshotReplayRecord{
			AcceptedAt: record.AcceptedAt,
			Window:     record.Window,
		}
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole gate state from a snapshot.
func (g *UnsolicitedAssertionGate) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot gateSnapshot
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snapshot); err != nil {
		return ErrBadSnapshot
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snapshot.Kind != snapshotKind || snapshot.Version != snapshotVersion || snapshot.ReplayBudget <= 0 {
		return ErrBadSnapshot
	}
	if snapshot.Admitted < 0 || snapshot.Rejected < 0 {
		return ErrBadSnapshot
	}

	policies := make(map[string]AdmissionPolicy, len(snapshot.Policies))
	for identityProvider, policy := range snapshot.Policies {
		if strings.TrimSpace(identityProvider) == "" {
			return ErrBadSnapshot
		}
		if policy.Enabled {
			if policy.Freshness <= 0 || len(policy.AllowedTargets) == 0 {
				return ErrBadSnapshot
			}
			for _, target := range policy.AllowedTargets {
				if strings.TrimSpace(target) == "" {
					return ErrBadSnapshot
				}
			}
		}
		policies[identityProvider] = AdmissionPolicy{
			Enabled:        policy.Enabled,
			AllowedTargets: append([]string(nil), policy.AllowedTargets...),
			Freshness:      policy.Freshness,
		}
	}

	audiences := make(map[string]struct{}, len(snapshot.Audiences))
	for _, audience := range snapshot.Audiences {
		if strings.TrimSpace(audience) == "" {
			return ErrBadSnapshot
		}
		audiences[audience] = struct{}{}
	}

	replayRecords := make(map[string]replayRecord, len(snapshot.ReplayRecords))
	for assertionID, record := range snapshot.ReplayRecords {
		if record.Window <= 0 {
			return ErrBadSnapshot
		}
		replayRecords[assertionID] = replayRecord{
			AcceptedAt: record.AcceptedAt,
			Window:     record.Window,
		}
	}
	if len(replayRecords) > snapshot.ReplayBudget {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	g.cfg = GateConfig{ReplayBudget: snapshot.ReplayBudget}
	g.policies = policies
	g.audiences = audiences
	g.replayRecords = replayRecords
	g.admitted = snapshot.Admitted
	g.rejected = snapshot.Rejected
	g.mu.Unlock()
	return nil
}

func targetAllowed(allowedTargets []string, recipient string) bool {
	recipientKey, ok := normalizeTarget(recipient)
	if !ok {
		return false
	}
	for _, target := range allowedTargets {
		targetKey, ok := normalizeTarget(target)
		if !ok {
			continue
		}
		if targetKey == recipientKey {
			return true
		}
	}
	return false
}

func normalizeTarget(raw string) (string, bool) {
	if strings.TrimSpace(raw) == "" {
		return "", false
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", false
	}

	scheme := strings.ToLower(parsed.Scheme)
	hostname := strings.ToLower(parsed.Hostname())
	if hostname == "" {
		return "", false
	}

	port := parsed.Port()
	if port != "" {
		number, err := strconv.Atoi(port)
		if err != nil {
			return "", false
		}
		port = strconv.Itoa(number)
		if defaultPort(scheme) == port {
			port = ""
		}
	}

	host := hostname
	if strings.Contains(hostname, ":") {
		host = "[" + hostname + "]"
	}
	if port != "" {
		host += ":" + port
	}

	userInfo := ""
	if parsed.User != nil {
		userInfo = parsed.User.String() + "@"
	}
	fragment := parsed.EscapedFragment()
	if fragment != "" {
		fragment = "#" + fragment
	}

	return scheme + "://" + userInfo + host + parsed.EscapedPath() + "?" + parsed.RawQuery + fragment, true
}

func defaultPort(scheme string) string {
	switch scheme {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	case "ftp":
		return "21"
	default:
		return ""
	}
}
