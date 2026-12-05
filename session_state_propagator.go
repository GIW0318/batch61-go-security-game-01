package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while maintaining browser session generations and the
// relying-party level handles derived from them.
var (
	ErrInvalidRequest           = errors.New("invalid request")
	ErrRelyingPartyExists       = errors.New("relying party already registered")
	ErrRelyingPartyNotFound     = errors.New("relying party not found")
	ErrRelyingPartyUnknown      = errors.New("relying party unknown")
	ErrSessionExists            = errors.New("session already active")
	ErrNoSession                = errors.New("no active browser session")
	ErrGenerationConflict       = errors.New("session generation conflict")
	ErrHandleUnknown            = errors.New("session state handle unknown")
	ErrHandleNotForRelyingParty = errors.New("session state handle belongs to another relying party")
	ErrBadSnapshot              = errors.New("malformed session state snapshot")
)

// HandleState is the state of one derived session state handle.
type HandleState string

const (
	// HandleValid marks a handle of the current session generation.
	HandleValid HandleState = "valid"
	// HandleChanged marks a handle of an older generation.
	HandleChanged HandleState = "changed"
	// HandleInvalid marks a handle invalidated by logout or party removal.
	HandleInvalid HandleState = "invalid"
)

// PropagatorConfig carries the bound on retained handle records.
type PropagatorConfig struct {
	MaxHandles int
}

// SessionHandle is one relying-party view of a browser session generation.
type SessionHandle struct {
	HandleID       string
	BrowserID      string
	RelyingPartyID string
	Generation     int
	State          HandleState
}

// PropagatorStats reports sessions, relying parties and handle states.
type PropagatorStats struct {
	Sessions       int
	RelyingParties int
	ValidHandles   int
	ChangedHandles int
	InvalidHandles int
	Evicted        int
}

// SessionStatePropagator owns browser session generations, the relying party
// registry and the derived session state handles.
type SessionStatePropagator struct {
	cfg PropagatorConfig
	mu  sync.Mutex
}

// NewSessionStatePropagator builds an empty propagator with the given bound.
func NewSessionStatePropagator(cfg PropagatorConfig) *SessionStatePropagator {
	return &SessionStatePropagator{cfg: cfg}
}

// Config returns the limits the propagator was built with.
func (s *SessionStatePropagator) Config() PropagatorConfig {
	return s.cfg
}

// RegisterRelyingParty adds one relying party to the registry.
func (s *SessionStatePropagator) RegisterRelyingParty(rpID string) error {
	return errNotImplemented
}

// RemoveRelyingParty removes one relying party and invalidates its handles.
func (s *SessionStatePropagator) RemoveRelyingParty(rpID string) error {
	return errNotImplemented
}

// Login starts a new browser session generation and returns it.
func (s *SessionStatePropagator) Login(browserID string) (int, error) {
	return 0, errNotImplemented
}

// Logout ends the browser session and invalidates its handles.
func (s *SessionStatePropagator) Logout(browserID string) error {
	return errNotImplemented
}

// Advance moves a browser session to the next generation when the caller
// still observes the expected generation.
func (s *SessionStatePropagator) Advance(browserID string, expectedGeneration int) (int, error) {
	return 0, errNotImplemented
}

// IssueHandle derives one relying-party level handle for the current browser
// session generation.
func (s *SessionStatePropagator) IssueHandle(browserID, rpID string) (SessionHandle, error) {
	return SessionHandle{}, errNotImplemented
}

// LookupHandle returns one handle as seen by the requesting relying party.
func (s *SessionStatePropagator) LookupHandle(rpID, handleID string) (SessionHandle, error) {
	return SessionHandle{}, errNotImplemented
}

// Stats reports sessions, relying parties and handle states.
func (s *SessionStatePropagator) Stats() PropagatorStats {
	return PropagatorStats{}
}

// Snapshot exports the configuration, generation counters, sessions, relying
// parties and handles.
func (s *SessionStatePropagator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the propagator state from a snapshot.
func (s *SessionStatePropagator) Restore(data []byte) error {
	return errNotImplemented
}
