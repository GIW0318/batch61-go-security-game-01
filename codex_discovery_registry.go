package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering codex entries, recording discoveries and
// confirming entries.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrFrameOrder     = errors.New("frame order violation")
	ErrEntryExists    = errors.New("entry already exists")
	ErrEntryNotFound  = errors.New("entry not found")
	ErrNotDiscovered  = errors.New("entry not discovered")
	ErrSourceBudget   = errors.New("source budget exhausted")
	ErrFrameBudget    = errors.New("frame registration budget exhausted")
	ErrBadSnapshot    = errors.New("malformed discovery snapshot")
)

// CodexConfig carries the per-entry source budget and the per-frame
// registration budget. A non-positive value means no budget.
type CodexConfig struct {
	MaxSourcesPerEntry       int
	MaxRegistrationsPerFrame int
}

// DiscoveryState is the discovery and confirmation state of one codex entry.
type DiscoveryState string

const (
	// StateUndiscovered marks an entry that was never found.
	StateUndiscovered DiscoveryState = "undiscovered"
	// StateDiscovered marks an entry found at its current revision.
	StateDiscovered DiscoveryState = "discovered"
	// StatePending marks a previously confirmed entry awaiting re-confirmation.
	StatePending DiscoveryState = "pending"
	// StateConfirmed marks an entry confirmed at its current revision.
	StateConfirmed DiscoveryState = "confirmed"
)

// CodexEntryInfo is the current record of one codex entry.
type CodexEntryInfo struct {
	EntryID           string
	Region            string
	Revision          int
	ConfirmedRevision int
	State             DiscoveryState
	Sources           int
}

// RegionStatus summarizes the entries of one region.
type RegionStatus struct {
	Region       string
	Entries      int
	Confirmed    int
	Pending      int
	Undiscovered int
	Complete     bool
}

// CodexStats reports entry and region occupancy.
type CodexStats struct {
	Entries         int
	Discovered      int
	Pending         int
	Confirmed       int
	Regions         int
	CompleteRegions int
	Frame           uint64
}

// CodexDiscoveryRegistry owns codex entries, their discovery sources, the
// revision confirmations and the per-region completion state.
type CodexDiscoveryRegistry struct {
	cfg CodexConfig
	mu  sync.Mutex
}

// NewCodexDiscoveryRegistry builds an empty registry with the given budgets.
func NewCodexDiscoveryRegistry(cfg CodexConfig) *CodexDiscoveryRegistry {
	return &CodexDiscoveryRegistry{cfg: cfg}
}

// Config returns the budgets the registry was built with.
func (r *CodexDiscoveryRegistry) Config() CodexConfig {
	return r.cfg
}

// SetFrame moves the logical frame. Frames must not go backwards.
func (r *CodexDiscoveryRegistry) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current logical frame.
func (r *CodexDiscoveryRegistry) Frame() uint64 {
	return 0
}

// RegisterEntry adds one codex entry at revision one.
func (r *CodexDiscoveryRegistry) RegisterEntry(entryID, region string) error {
	return errNotImplemented
}

// ReviseEntry advances the entry revision and turns confirmed records into
// records awaiting re-confirmation.
func (r *CodexDiscoveryRegistry) ReviseEntry(entryID string) (int, error) {
	return 0, errNotImplemented
}

// Discover records one discovery source for an entry. Repeating the same
// source is idempotent.
func (r *CodexDiscoveryRegistry) Discover(entryID, sourceID string) error {
	return errNotImplemented
}

// Confirm accepts the current revision of a discovered entry.
func (r *CodexDiscoveryRegistry) Confirm(entryID string) error {
	return errNotImplemented
}

// EntryStatus returns one entry record.
func (r *CodexDiscoveryRegistry) EntryStatus(entryID string) (CodexEntryInfo, bool) {
	return CodexEntryInfo{}, false
}

// RegionStatus summarizes one region and reports whether every entry is
// confirmed at its current revision.
func (r *CodexDiscoveryRegistry) RegionStatus(region string) RegionStatus {
	return RegionStatus{}
}

// Regions returns the known regions sorted by name.
func (r *CodexDiscoveryRegistry) Regions() []string {
	return nil
}

// Stats reports entry and region occupancy.
func (r *CodexDiscoveryRegistry) Stats() CodexStats {
	return CodexStats{}
}

// Snapshot exports the configuration, entries, sources and confirmations.
func (r *CodexDiscoveryRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the registry state from a snapshot.
func (r *CodexDiscoveryRegistry) Restore(data []byte) error {
	return errNotImplemented
}
