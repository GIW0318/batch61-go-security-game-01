package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// KerberosTransitedPolicy owns the local trust configuration and evaluates
// the transited realm path carried by cross-realm credentials.
type KerberosTransitedPolicy struct {
	cfg TransitConfig
	mu  sync.Mutex
}

// NewKerberosTransitedPolicy builds an empty policy for one local realm.
func NewKerberosTransitedPolicy(cfg TransitConfig) (*KerberosTransitedPolicy, error) {
	return &KerberosTransitedPolicy{cfg: cfg}, nil
}

// Config returns the local realm and depth bound of the policy.
func (p *KerberosTransitedPolicy) Config() TransitConfig {
	return p.cfg
}

// AddTrustedRealm adds one realm to the trusted collection. Adding an already
// trusted realm is accepted.
func (p *KerberosTransitedPolicy) AddTrustedRealm(realm string) error {
	return errNotImplemented
}

// RemoveTrustedRealm removes one realm from the trusted collection.
func (p *KerberosTransitedPolicy) RemoveTrustedRealm(realm string) error {
	return errNotImplemented
}

// AddRealmAlias joins an alias name to a canonical realm name in one
// equivalence group.
func (p *KerberosTransitedPolicy) AddRealmAlias(alias, canonical string) error {
	return errNotImplemented
}

// SetMaxDepth replaces the independent bound on distinct transited realms.
func (p *KerberosTransitedPolicy) SetMaxDepth(depth int) error {
	return errNotImplemented
}

// Version returns the current configuration version.
func (p *KerberosTransitedPolicy) Version() int {
	return 0
}

// Evaluate checks every hop of the transited sequence and returns a decision
// bound to the current configuration version.
func (p *KerberosTransitedPolicy) Evaluate(req TransitRequest) (TransitDecision, error) {
	return TransitDecision{}, errNotImplemented
}

// Confirm re-checks a previously issued decision against the current
// configuration version.
func (p *KerberosTransitedPolicy) Confirm(decision TransitDecision) error {
	return errNotImplemented
}

// Stats reports trusted realm count, alias group count and evaluation counts.
func (p *KerberosTransitedPolicy) Stats() TransitStats {
	return TransitStats{}
}

// Snapshot exports the whole policy including configuration version.
func (p *KerberosTransitedPolicy) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole policy state from a snapshot.
func (p *KerberosTransitedPolicy) Restore(data []byte) error {
	return errNotImplemented
}
