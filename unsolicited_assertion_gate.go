package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// UnsolicitedAssertionGate owns per-identity-provider policies, registered
// audiences and the replay record of accepted assertion identifiers.
type UnsolicitedAssertionGate struct {
	cfg GateConfig
	now time.Time
	mu  sync.Mutex
}

// NewUnsolicitedAssertionGate builds an empty gate with the given replay bound.
func NewUnsolicitedAssertionGate(cfg GateConfig) (*UnsolicitedAssertionGate, error) {
	return &UnsolicitedAssertionGate{cfg: cfg}, nil
}

// Config returns the replay record bound of the gate.
func (g *UnsolicitedAssertionGate) Config() GateConfig {
	return g.cfg
}

// SetNow moves the module clock used for freshness and replay checks.
func (g *UnsolicitedAssertionGate) SetNow(now time.Time) {
	g.now = now
}

// SetPolicy installs or replaces the admission policy of one identity provider.
func (g *UnsolicitedAssertionGate) SetPolicy(identityProvider string, policy AdmissionPolicy) error {
	return errNotImplemented
}

// RemovePolicy removes one identity provider policy.
func (g *UnsolicitedAssertionGate) RemovePolicy(identityProvider string) error {
	return errNotImplemented
}

// RegisterAudience registers one audience that assertions may target.
func (g *UnsolicitedAssertionGate) RegisterAudience(audience string) error {
	return errNotImplemented
}

// Admit checks one unsolicited assertion against policy, signature, target,
// audience, freshness, expiry and the replay record.
func (g *UnsolicitedAssertionGate) Admit(assertion UnsolicitedAssertion) (AdmissionDecision, error) {
	return AdmissionDecision{}, errNotImplemented
}

// IsSeen reports whether an assertion identifier is still in the replay window.
func (g *UnsolicitedAssertionGate) IsSeen(assertionID string) bool {
	return false
}

// Stats reports policy, audience, admission and replay counts.
func (g *UnsolicitedAssertionGate) Stats() GateStats {
	return GateStats{}
}

// Snapshot exports policies, audiences and replay records.
func (g *UnsolicitedAssertionGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *UnsolicitedAssertionGate) Restore(data []byte) error {
	return errNotImplemented
}
