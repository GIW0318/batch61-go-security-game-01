package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering sessions and while arbitrating request
// flags.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrSessionExists   = errors.New("session already exists")
	ErrSessionNotFound = errors.New("session not found")
	ErrDecisionBudget  = errors.New("decision budget exhausted")
	ErrRequestNotFound = errors.New("authentication request not found")
	ErrBadSnapshot     = errors.New("malformed flag arbitration snapshot")
)

// RequestFlags is the set of interaction flags carried by one authentication
// request.
type RequestFlags uint8

const (
	// FlagForceReauth demands a fresh interactive authentication.
	FlagForceReauth RequestFlags = 1 << 0
	// FlagPassive forbids any interactive authentication.
	FlagPassive RequestFlags = 1 << 1
)

// ArbiterOutcome is the single verdict produced for one request.
type ArbiterOutcome string

const (
	// OutcomeSuccess means the current session satisfies the request.
	OutcomeSuccess ArbiterOutcome = "success"
	// OutcomeReauthRequired means an interactive authentication is needed.
	OutcomeReauthRequired ArbiterOutcome = "reauth-required"
	// OutcomeNoPassive means a passive request cannot be satisfied.
	OutcomeNoPassive ArbiterOutcome = "no-passive"
	// OutcomeRequestError means the request itself is unusable.
	OutcomeRequestError ArbiterOutcome = "request-error"
)

// ArbiterConfig carries the session freshness limit and the decision record
// bound.
type ArbiterConfig struct {
	SessionMaxAge time.Duration
	MaxDecisions  int
}

// AuthnRequest is one authentication request to arbitrate.
type AuthnRequest struct {
	RequestID      string
	Flags          RequestFlags
	SessionID      string
	RequestedIndex int
	IndexCount     int
}

// ArbiterResult is the verdict recorded for one request identifier.
type ArbiterResult struct {
	RequestID string
	Outcome   ArbiterOutcome
	Reason    string
	Replayed  bool
	DecidedAt time.Time
}

// ArbiterStats reports registered sessions and recorded verdicts.
type ArbiterStats struct {
	Sessions       int
	Decisions      int
	Successes      int
	ReauthRequired int
	NoPassive      int
	RequestErrors  int
	Replays        int
}

// AuthnRequestFlagArbiter owns the login sessions and the recorded request
// verdicts.
type AuthnRequestFlagArbiter struct {
	cfg ArbiterConfig
	mu  sync.Mutex
	now time.Time
}

// NewAuthnRequestFlagArbiter builds an empty arbiter with the given limits.
func NewAuthnRequestFlagArbiter(cfg ArbiterConfig) *AuthnRequestFlagArbiter {
	return &AuthnRequestFlagArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *AuthnRequestFlagArbiter) Config() ArbiterConfig {
	return a.cfg
}

// SetNow moves the injected clock used for session age.
func (a *AuthnRequestFlagArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// Now returns the injected clock.
func (a *AuthnRequestFlagArbiter) Now() time.Time {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.now
}

// RegisterSession records one login session and its authentication time.
func (a *AuthnRequestFlagArbiter) RegisterSession(sessionID string, authenticatedAt time.Time) error {
	return errNotImplemented
}

// EndSession removes one login session.
func (a *AuthnRequestFlagArbiter) EndSession(sessionID string) error {
	return errNotImplemented
}

// Submit arbitrates one authentication request and records its verdict.
func (a *AuthnRequestFlagArbiter) Submit(req AuthnRequest) (ArbiterResult, error) {
	return ArbiterResult{}, errNotImplemented
}

// Result returns the recorded verdict for one request identifier.
func (a *AuthnRequestFlagArbiter) Result(requestID string) (ArbiterResult, bool) {
	return ArbiterResult{}, false
}

// ForgetRequest removes one recorded verdict.
func (a *AuthnRequestFlagArbiter) ForgetRequest(requestID string) error {
	return errNotImplemented
}

// Stats reports sessions and verdict counters.
func (a *AuthnRequestFlagArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports the configuration, clock, sessions and verdicts.
func (a *AuthnRequestFlagArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *AuthnRequestFlagArbiter) Restore(data []byte) error {
	return errNotImplemented
}
