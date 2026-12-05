package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	snapshotKind    = "credential-acceptance-snapshot"
	snapshotVersion = 1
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

// credentialEntry records the local-policy state of one credential.
type credentialEntry struct {
	protected bool
}

// partyState holds the credentials and last applied generation of one
// relying party.
type partyState struct {
	credentials map[string]*credentialEntry
	generation  int
}

// CredentialAcceptanceSignal stores local credentials per relying party and
// applies acceptable credential lists with a monotonic generation.
type CredentialAcceptanceSignal struct {
	cfg            AcceptanceConfig
	handle         string
	parties        map[string]*partyState
	appliedSignals int
	staleSignals   int
	ignoredSignals int
	removedTotal   int
	mu             sync.Mutex
}

// NewCredentialAcceptanceSignal builds an empty authenticator store.
func NewCredentialAcceptanceSignal(cfg AcceptanceConfig) *CredentialAcceptanceSignal {
	return &CredentialAcceptanceSignal{
		cfg:     cfg,
		parties: make(map[string]*partyState),
	}
}

// Config returns the configured per-party bound.
func (c *CredentialAcceptanceSignal) Config() AcceptanceConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// RegisterHandle sets the local user handle.
func (c *CredentialAcceptanceSignal) RegisterHandle(handle string) error {
	if strings.TrimSpace(handle) == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case c.handle == "":
		c.handle = handle
		return nil
	case c.handle == handle:
		return nil
	default:
		return ErrHandleExists
	}
}

// AddCredential adds one local credential for a relying party.
func (c *CredentialAcceptanceSignal) AddCredential(relyingParty, credentialID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.handle == "" {
		return ErrHandleMissing
	}
	if strings.TrimSpace(relyingParty) == "" || strings.TrimSpace(credentialID) == "" {
		return ErrInvalidRequest
	}
	party := c.parties[relyingParty]
	if party != nil {
		if _, exists := party.credentials[credentialID]; exists {
			return ErrCredentialExists
		}
	}
	if c.cfg.MaxCredentialsPerParty > 0 && party != nil &&
		len(party.credentials) >= c.cfg.MaxCredentialsPerParty {
		return ErrCredentialBudget
	}
	if party == nil {
		party = &partyState{credentials: make(map[string]*credentialEntry)}
		c.parties[relyingParty] = party
	}
	party.credentials[credentialID] = &credentialEntry{protected: false}
	return nil
}

// SetProtection marks one local credential as protected by local policy.
func (c *CredentialAcceptanceSignal) SetProtection(relyingParty, credentialID string, protected bool) error {
	if strings.TrimSpace(relyingParty) == "" || strings.TrimSpace(credentialID) == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	party := c.parties[relyingParty]
	if party == nil {
		return ErrCredentialUnknown
	}
	entry, exists := party.credentials[credentialID]
	if !exists {
		return ErrCredentialUnknown
	}
	entry.protected = protected
	return nil
}

// ApplySignal applies one acceptable credential list.
func (c *CredentialAcceptanceSignal) ApplySignal(sig AcceptanceSignal) (SignalResult, error) {
	if strings.TrimSpace(sig.UserHandle) == "" || strings.TrimSpace(sig.RelyingParty) == "" ||
		sig.Generation < 1 {
		return SignalResult{}, ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(sig.CredentialIDs))
	for _, id := range sig.CredentialIDs {
		if _, dup := seen[id]; dup {
			return SignalResult{}, ErrInvalidRequest
		}
		seen[id] = struct{}{}
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	party := c.parties[sig.RelyingParty]
	currentGeneration := 0
	if party != nil {
		currentGeneration = party.generation
	}

	if sig.UserHandle != c.handle {
		c.ignoredSignals++
		return SignalResult{
			Applied:    false,
			Reason:     ReasonHandleMismatch,
			Generation: currentGeneration,
		}, nil
	}

	if sig.Generation <= currentGeneration {
		c.staleSignals++
		return SignalResult{
			Applied:    false,
			Reason:     ReasonStale,
			Generation: currentGeneration,
		}, nil
	}

	if party == nil {
		party = &partyState{credentials: make(map[string]*credentialEntry)}
		c.parties[sig.RelyingParty] = party
	}

	accepted := make(map[string]struct{}, len(sig.CredentialIDs))
	for _, id := range sig.CredentialIDs {
		accepted[id] = struct{}{}
	}

	// Compute the new credential set before mutating anything, so a failure
	// can never leave a half-cleaned party behind.
	next := make(map[string]*credentialEntry, len(party.credentials))
	removed := 0
	for id, entry := range party.credentials {
		if _, listed := accepted[id]; !listed && !entry.protected {
			removed++
			continue
		}
		next[id] = entry
	}
	party.credentials = next
	party.generation = sig.Generation

	c.appliedSignals++
	c.removedTotal += removed

	return SignalResult{
		Applied:    true,
		Reason:     ReasonApplied,
		Generation: sig.Generation,
		Removed:    removed,
		Kept:       len(next),
	}, nil
}

// Lookup returns the local credentials of one relying party in lexical order.
func (c *CredentialAcceptanceSignal) Lookup(relyingParty string) ([]AuthenticatorCredential, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	creds := make([]AuthenticatorCredential, 0)
	party := c.parties[relyingParty]
	if party == nil {
		return creds, nil
	}
	for id, entry := range party.credentials {
		creds = append(creds, AuthenticatorCredential{
			UserHandle:   c.handle,
			RelyingParty: relyingParty,
			CredentialID: id,
			Protected:    entry.protected,
		})
	}
	sort.Slice(creds, func(i, j int) bool {
		return creds[i].CredentialID < creds[j].CredentialID
	})
	return creds, nil
}

// Generation returns the applied generation of one relying party.
func (c *CredentialAcceptanceSignal) Generation(relyingParty string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if party := c.parties[relyingParty]; party != nil {
		return party.generation
	}
	return 0
}

// Stats reports handles, credentials and signal counters.
func (c *CredentialAcceptanceSignal) Stats() AcceptanceStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := AcceptanceStats{
		RelyingParties: len(c.parties),
		AppliedSignals: c.appliedSignals,
		StaleSignals:   c.staleSignals,
		IgnoredSignals: c.ignoredSignals,
		RemovedTotal:   c.removedTotal,
	}
	for _, party := range c.parties {
		for _, entry := range party.credentials {
			stats.Credentials++
			if entry.protected {
				stats.Protected++
			}
		}
	}
	return stats
}

// snapshotCredential is the persisted form of one credential entry.
type snapshotCredential struct {
	CredentialID string `json:"credential_id"`
	Protected    bool   `json:"protected"`
}

// snapshotParty is the persisted form of one relying-party state.
type snapshotParty struct {
	RelyingParty string               `json:"relying_party"`
	Generation   int                  `json:"generation"`
	Credentials  []snapshotCredential `json:"credentials"`
}

// snapshotEnvelope is the on-wire snapshot format.
type snapshotEnvelope struct {
	Kind    string           `json:"kind"`
	Version int              `json:"version"`
	Config  AcceptanceConfig `json:"config"`
	Handle  string           `json:"handle"`
	Parties []snapshotParty  `json:"parties"`
	Applied int              `json:"applied_signals"`
	Stale   int              `json:"stale_signals"`
	Ignored int              `json:"ignored_signals"`
	Removed int              `json:"removed_total"`
}

// Snapshot exports the handle, local credentials, protection marks and
// generations.
func (c *CredentialAcceptanceSignal) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	envelope := snapshotEnvelope{
		Kind:    snapshotKind,
		Version: snapshotVersion,
		Config:  c.cfg,
		Handle:  c.handle,
		Parties: make([]snapshotParty, 0, len(c.parties)),
		Applied: c.appliedSignals,
		Stale:   c.staleSignals,
		Ignored: c.ignoredSignals,
		Removed: c.removedTotal,
	}
	for name, party := range c.parties {
		record := snapshotParty{
			RelyingParty: name,
			Generation:   party.generation,
			Credentials:  make([]snapshotCredential, 0, len(party.credentials)),
		}
		for id, entry := range party.credentials {
			record.Credentials = append(record.Credentials, snapshotCredential{
				CredentialID: id,
				Protected:    entry.protected,
			})
		}
		sort.Slice(record.Credentials, func(i, j int) bool {
			return record.Credentials[i].CredentialID < record.Credentials[j].CredentialID
		})
		envelope.Parties = append(envelope.Parties, record)
	}
	sort.Slice(envelope.Parties, func(i, j int) bool {
		return envelope.Parties[i].RelyingParty < envelope.Parties[j].RelyingParty
	})
	return json.Marshal(envelope)
}

// Restore replaces the authenticator state from a snapshot.
func (c *CredentialAcceptanceSignal) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Kind != snapshotKind || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	parties := make(map[string]*partyState, len(envelope.Parties))
	for _, record := range envelope.Parties {
		if strings.TrimSpace(record.RelyingParty) == "" {
			return ErrBadSnapshot
		}
		if _, dup := parties[record.RelyingParty]; dup {
			return ErrBadSnapshot
		}
		party := &partyState{
			generation:  record.Generation,
			credentials: make(map[string]*credentialEntry, len(record.Credentials)),
		}
		for _, cred := range record.Credentials {
			if strings.TrimSpace(cred.CredentialID) == "" {
				return ErrBadSnapshot
			}
			if _, dup := party.credentials[cred.CredentialID]; dup {
				return ErrBadSnapshot
			}
			party.credentials[cred.CredentialID] = &credentialEntry{protected: cred.Protected}
		}
		parties[record.RelyingParty] = party
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = envelope.Config
	c.handle = envelope.Handle
	c.parties = parties
	c.appliedSignals = envelope.Applied
	c.staleSignals = envelope.Stale
	c.ignoredSignals = envelope.Ignored
	c.removedTotal = envelope.Removed
	return nil
}
