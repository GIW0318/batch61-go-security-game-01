package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering handles, credentials and signals.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrHandleExists      = errors.New("handle already registered")
	ErrHandleMissing     = errors.New("user handle not registered")
	ErrCredentialExists  = errors.New("credential already exists")
	ErrCredentialUnknown = errors.New("credential not found")
	ErrCredentialBudget  = errors.New("credential budget exhausted")
	ErrBadSnapshot       = errors.New("malformed acceptance snapshot")
)

// SignalResult reasons reported by ApplySignal.
const (
	ReasonApplied        = "applied"
	ReasonStale          = "stale_generation"
	ReasonHandleMismatch = "handle_mismatch"
)

// AcceptanceConfig carries the per-relying-party credential bound.
type AcceptanceConfig struct {
	MaxCredentialsPerParty int
}

// AcceptanceSignal is one acceptable credential list pushed by a relying
// party.
type AcceptanceSignal struct {
	UserHandle    string
	RelyingParty  string
	Generation    int
	CredentialIDs []string
}

// AuthenticatorCredential is one credential stored by the authenticator.
type AuthenticatorCredential struct {
	UserHandle   string
	RelyingParty string
	CredentialID string
	Protected    bool
}

// SignalResult reports one signal outcome.
type SignalResult struct {
	Applied    bool
	Reason     string
	Generation int
	Removed    int
	Kept       int
}

// AcceptanceStats summarizes handles, credentials and applied signals.
type AcceptanceStats struct {
	RelyingParties int
	Credentials    int
	Protected      int
	AppliedSignals int
	StaleSignals   int
	IgnoredSignals int
	RemovedTotal   int
}

// CredentialAcceptanceSignal stores local credentials per relying party and
// applies acceptable credential lists with a monotonic generation.
type CredentialAcceptanceSignal struct {
	cfg    AcceptanceConfig
	handle string
	mu     sync.Mutex
}

// NewCredentialAcceptanceSignal builds an empty authenticator store.
func NewCredentialAcceptanceSignal(cfg AcceptanceConfig) *CredentialAcceptanceSignal {
	return &CredentialAcceptanceSignal{cfg: cfg}
}

// Config returns the configured per-party bound.
func (c *CredentialAcceptanceSignal) Config() AcceptanceConfig {
	return c.cfg
}

// RegisterHandle sets the local user handle.
func (c *CredentialAcceptanceSignal) RegisterHandle(handle string) error {
	return errNotImplemented
}

// AddCredential adds one local credential for a relying party.
func (c *CredentialAcceptanceSignal) AddCredential(relyingParty, credentialID string) error {
	return errNotImplemented
}

// SetProtection marks one local credential as protected by local policy.
func (c *CredentialAcceptanceSignal) SetProtection(relyingParty, credentialID string, protected bool) error {
	return errNotImplemented
}

// ApplySignal applies one acceptable credential list.
func (c *CredentialAcceptanceSignal) ApplySignal(sig AcceptanceSignal) (SignalResult, error) {
	return SignalResult{}, errNotImplemented
}

// Lookup returns the local credentials of one relying party in lexical order.
func (c *CredentialAcceptanceSignal) Lookup(relyingParty string) ([]AuthenticatorCredential, error) {
	return nil, errNotImplemented
}

// Generation returns the applied generation of one relying party.
func (c *CredentialAcceptanceSignal) Generation(relyingParty string) int {
	return 0
}

// Stats reports handles, credentials and signal counters.
func (c *CredentialAcceptanceSignal) Stats() AcceptanceStats {
	return AcceptanceStats{}
}

// Snapshot exports the handle, local credentials, protection marks and
// generations.
func (c *CredentialAcceptanceSignal) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the authenticator state from a snapshot.
func (c *CredentialAcceptanceSignal) Restore(data []byte) error {
	return errNotImplemented
}
