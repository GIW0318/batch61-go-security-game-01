package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotMagic   = "gsb/batch61-go-safety-auth-02:authn-request-flag-arbiter"
	snapshotVersion = 1
)

// snapshotEnvelope is the serializable state of an arbiter.
type snapshotEnvelope struct {
	Magic     string               `json:"magic"`
	Version   int                  `json:"version"`
	Config    ArbiterConfig        `json:"config"`
	Now       time.Time            `json:"now"`
	Sessions  map[string]time.Time `json:"sessions"`
	Decisions []ArbiterResult      `json:"decisions"`
	Replays   int                  `json:"replays"`
}

// AuthnRequestFlagArbiter owns the login sessions and the recorded request
// verdicts.
type AuthnRequestFlagArbiter struct {
	cfg         ArbiterConfig
	mu          sync.Mutex
	now         time.Time
	sessions    map[string]time.Time
	decisions   map[string]ArbiterResult
	replayCount int
}

// NewAuthnRequestFlagArbiter builds an empty arbiter with the given limits.
func NewAuthnRequestFlagArbiter(cfg ArbiterConfig) *AuthnRequestFlagArbiter {
	return &AuthnRequestFlagArbiter{
		cfg:       cfg,
		sessions:  make(map[string]time.Time),
		decisions: make(map[string]ArbiterResult),
	}
}

// Config returns the limits the arbiter was built with.
func (a *AuthnRequestFlagArbiter) Config() ArbiterConfig {
	return a.cfg
}

// SetNow moves the injected clock used for session age. The arbiter never reads
// the system clock; every verdict is computed against this moment.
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

func isBlankIdentifier(identifier string) bool {
	return strings.TrimSpace(identifier) == ""
}

// RegisterSession records one login session and its authentication time.
func (a *AuthnRequestFlagArbiter) RegisterSession(sessionID string, authenticatedAt time.Time) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if isBlankIdentifier(sessionID) || authenticatedAt.IsZero() {
		return ErrInvalidRequest
	}
	if a.sessions == nil {
		a.sessions = make(map[string]time.Time)
	}
	if _, exists := a.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	a.sessions[sessionID] = authenticatedAt
	return nil
}

// EndSession removes one login session.
func (a *AuthnRequestFlagArbiter) EndSession(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if isBlankIdentifier(sessionID) {
		return ErrInvalidRequest
	}
	if a.sessions == nil {
		return ErrSessionNotFound
	}
	if _, exists := a.sessions[sessionID]; !exists {
		return ErrSessionNotFound
	}
	delete(a.sessions, sessionID)
	return nil
}

// Submit arbitrates one authentication request and records its verdict.
func (a *AuthnRequestFlagArbiter) Submit(req AuthnRequest) (ArbiterResult, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	// Requests that are themselves unusable are caller errors: no verdict is
	// produced and nothing is recorded.
	if isBlankIdentifier(req.RequestID) || req.RequestedIndex < 0 || req.IndexCount < 0 {
		return ArbiterResult{}, ErrInvalidRequest
	}

	// One request identifier is adjudicated exactly once. Every later submit
	// replays the first verdict; clock movement and session changes after the
	// first decision cannot alter it.
	if stored, ok := a.decisions[req.RequestID]; ok {
		a.replayCount++
		replayed := stored
		replayed.Replayed = true
		return replayed, nil
	}

	// The budget caps only fresh identifiers; a replay above never consumes
	// quota. At the cap the arbiter fails closed without recording anything.
	if len(a.decisions) >= a.cfg.MaxDecisions {
		return ArbiterResult{}, ErrDecisionBudget
	}

	verdict := a.adjudicateLocked(req)
	if a.decisions == nil {
		a.decisions = make(map[string]ArbiterResult)
	}
	a.decisions[req.RequestID] = verdict
	return verdict, nil
}

// adjudicateLocked computes the single deterministic verdict for a new
// request identifier. The caller must hold a.mu.
func (a *AuthnRequestFlagArbiter) adjudicateLocked(req AuthnRequest) ArbiterResult {
	verdict := ArbiterResult{
		RequestID: req.RequestID,
		Outcome:   OutcomeRequestError,
		DecidedAt: a.now,
	}

	definedFlags := FlagForceReauth | FlagPassive
	if req.Flags&definedFlags != req.Flags {
		verdict.Reason = "request carries undefined flag bits"
		return verdict
	}
	if req.Flags&FlagForceReauth != 0 && req.Flags&FlagPassive != 0 {
		verdict.Reason = "force-reauth and passive flags cannot be set together"
		return verdict
	}
	if req.RequestedIndex >= req.IndexCount {
		verdict.Reason = "requested assertion index is outside the index range"
		return verdict
	}

	sessionAuthenticatedAt, sessionExists := a.sessions[req.SessionID]
	age := a.now.Sub(sessionAuthenticatedAt)
	fresh := sessionExists && age < a.cfg.SessionMaxAge

	switch {
	case req.Flags&FlagForceReauth != 0:
		verdict.Outcome = OutcomeReauthRequired
		verdict.Reason = "force re-authentication is required"
	case req.Flags&FlagPassive != 0:
		if fresh {
			verdict.Outcome = OutcomeSuccess
			verdict.Reason = "passive request satisfied by a session within its maximum age"
		} else {
			verdict.Outcome = OutcomeNoPassive
			verdict.Reason = "no fresh session available; passive request cannot trigger interaction"
		}
	default:
		if fresh {
			verdict.Outcome = OutcomeSuccess
			verdict.Reason = "request satisfied by a session within its maximum age"
		} else {
			verdict.Outcome = OutcomeReauthRequired
			verdict.Reason = "session is missing, ended, or at/over its maximum age"
		}
	}

	return verdict
}

// Result returns the recorded verdict for one request identifier.
func (a *AuthnRequestFlagArbiter) Result(requestID string) (ArbiterResult, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	verdict, ok := a.decisions[requestID]
	if !ok {
		return ArbiterResult{}, false
	}
	return verdict, true
}

// ForgetRequest removes one recorded verdict so the identifier can be
// adjudicated again.
func (a *AuthnRequestFlagArbiter) ForgetRequest(requestID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.decisions[requestID]; !ok {
		return ErrRequestNotFound
	}
	delete(a.decisions, requestID)
	return nil
}

// Stats reports sessions and verdict counters.
func (a *AuthnRequestFlagArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := ArbiterStats{
		Sessions:  len(a.sessions),
		Decisions: len(a.decisions),
		Replays:   a.replayCount,
	}
	for _, verdict := range a.decisions {
		switch verdict.Outcome {
		case OutcomeSuccess:
			stats.Successes++
		case OutcomeReauthRequired:
			stats.ReauthRequired++
		case OutcomeNoPassive:
			stats.NoPassive++
		case OutcomeRequestError:
			stats.RequestErrors++
		}
	}
	return stats
}

// Snapshot exports the configuration, injected clock, sessions and verdicts.
func (a *AuthnRequestFlagArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	envelope := snapshotEnvelope{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		Config:    a.cfg,
		Now:       a.now,
		Sessions:  make(map[string]time.Time, len(a.sessions)),
		Decisions: make([]ArbiterResult, 0, len(a.decisions)),
		Replays:   a.replayCount,
	}
	for sessionID, authenticatedAt := range a.sessions {
		envelope.Sessions[sessionID] = authenticatedAt
	}
	requestIDs := make([]string, 0, len(a.decisions))
	for requestID := range a.decisions {
		requestIDs = append(requestIDs, requestID)
	}
	sort.Strings(requestIDs)
	for _, requestID := range requestIDs {
		envelope.Decisions = append(envelope.Decisions, a.decisions[requestID])
	}
	a.mu.Unlock()

	data, err := json.MarshalIndent(envelope, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the arbiter state from a snapshot. Any empty or
// unrecognized payload is rejected with ErrBadSnapshot and leaves the current
// state untouched.
func (a *AuthnRequestFlagArbiter) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	sessions := envelope.Sessions
	if sessions == nil {
		sessions = make(map[string]time.Time)
	}
	for sessionID, authenticatedAt := range sessions {
		if isBlankIdentifier(sessionID) || authenticatedAt.IsZero() {
			return ErrBadSnapshot
		}
	}

	decisions := make(map[string]ArbiterResult, len(envelope.Decisions))
	for _, verdict := range envelope.Decisions {
		if isBlankIdentifier(verdict.RequestID) {
			return ErrBadSnapshot
		}
		switch verdict.Outcome {
		case OutcomeSuccess, OutcomeReauthRequired, OutcomeNoPassive, OutcomeRequestError:
		default:
			return ErrBadSnapshot
		}
		if _, duplicate := decisions[verdict.RequestID]; duplicate {
			return ErrBadSnapshot
		}
		decisions[verdict.RequestID] = verdict
	}

	a.mu.Lock()
	a.cfg = envelope.Config
	a.now = envelope.Now
	a.sessions = sessions
	a.decisions = decisions
	a.replayCount = envelope.Replays
	a.mu.Unlock()
	return nil
}
