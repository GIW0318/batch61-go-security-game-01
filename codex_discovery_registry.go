package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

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

type codexEntry struct {
	entryID           string
	region            string
	revision          int
	confirmedRevision int
	state             DiscoveryState
	sources           map[string]struct{}
}

// CodexDiscoveryRegistry owns codex entries, their discovery sources, the
// revision confirmations and the per-region completion state.
type CodexDiscoveryRegistry struct {
	cfg CodexConfig
	mu  sync.Mutex

	frame              uint64
	frameRegistrations int
	entries            map[string]*codexEntry
}

const snapshotMagic = "codex-discovery-registry-v1"

const snapshotVersion = 1

type discoverySnapshot struct {
	Magic              string                   `json:"magic"`
	Version            int                      `json:"version"`
	Config             CodexConfig              `json:"config"`
	Frame              uint64                   `json:"frame"`
	FrameRegistrations int                      `json:"frame_registrations"`
	Entries            []discoverySnapshotEntry `json:"entries"`
}

type discoverySnapshotEntry struct {
	EntryID           string         `json:"entry_id"`
	Region            string         `json:"region"`
	Revision          int            `json:"revision"`
	ConfirmedRevision int            `json:"confirmed_revision"`
	State             DiscoveryState `json:"state"`
	Sources           []string       `json:"sources"`
}

// NewCodexDiscoveryRegistry builds an empty registry with the given budgets.
func NewCodexDiscoveryRegistry(cfg CodexConfig) *CodexDiscoveryRegistry {
	return &CodexDiscoveryRegistry{
		cfg:     cfg,
		entries: make(map[string]*codexEntry),
	}
}

// Config returns the budgets the registry was built with.
func (r *CodexDiscoveryRegistry) Config() CodexConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetFrame moves the logical frame. Frames must not go backwards.
func (r *CodexDiscoveryRegistry) SetFrame(frame uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame < r.frame {
		return ErrFrameOrder
	}
	if frame != r.frame {
		r.frame = frame
		r.frameRegistrations = 0
	}
	return nil
}

// Frame returns the current logical frame.
func (r *CodexDiscoveryRegistry) Frame() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.frame
}

// RegisterEntry adds one codex entry at revision one.
func (r *CodexDiscoveryRegistry) RegisterEntry(entryID, region string) error {
	if entryID == "" || region == "" {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.entries[entryID]; ok {
		return ErrEntryExists
	}
	r.entries[entryID] = &codexEntry{
		entryID:  entryID,
		region:   region,
		revision: 1,
		state:    StateUndiscovered,
		sources:  make(map[string]struct{}),
	}
	return nil
}

// ReviseEntry advances the entry revision and turns confirmed records into
// records awaiting re-confirmation.
func (r *CodexDiscoveryRegistry) ReviseEntry(entryID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[entryID]
	if !ok {
		return 0, ErrEntryNotFound
	}

	entry.revision++
	switch entry.state {
	case StateDiscovered, StateConfirmed:
		entry.state = StatePending
	case StateUndiscovered, StatePending:
		// Undiscovered entries stay undiscovered; pending entries stay pending.
	default:
		return 0, ErrInvalidRequest
	}
	return entry.revision, nil
}

// Discover records one discovery source for an entry. Repeating the same
// source is idempotent.
func (r *CodexDiscoveryRegistry) Discover(entryID, sourceID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[entryID]
	if !ok {
		return ErrEntryNotFound
	}
	if sourceID == "" {
		return ErrInvalidRequest
	}

	// Re-registering a known source is a no-op and must not consume either
	// source or frame budget.
	if _, ok := entry.sources[sourceID]; ok {
		return nil
	}
	if r.cfg.MaxSourcesPerEntry > 0 && len(entry.sources) >= r.cfg.MaxSourcesPerEntry {
		return ErrSourceBudget
	}
	if r.cfg.MaxRegistrationsPerFrame > 0 && r.frameRegistrations >= r.cfg.MaxRegistrationsPerFrame {
		return ErrFrameBudget
	}

	entry.sources[sourceID] = struct{}{}
	r.frameRegistrations++
	if entry.state == StateUndiscovered {
		entry.state = StateDiscovered
	}
	return nil
}

// Confirm accepts the current revision of a discovered entry.
func (r *CodexDiscoveryRegistry) Confirm(entryID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[entryID]
	if !ok {
		return ErrEntryNotFound
	}

	switch entry.state {
	case StateUndiscovered:
		return ErrNotDiscovered
	case StateDiscovered, StatePending:
		entry.state = StateConfirmed
		entry.confirmedRevision = entry.revision
		return nil
	case StateConfirmed:
		return nil
	default:
		return ErrInvalidRequest
	}
}

// EntryStatus returns one entry record.
func (r *CodexDiscoveryRegistry) EntryStatus(entryID string) (CodexEntryInfo, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entry, ok := r.entries[entryID]
	if !ok {
		return CodexEntryInfo{}, false
	}
	return entryInfo(entry), true
}

// RegionStatus summarizes one region and reports whether every entry is
// confirmed at its current revision.
func (r *CodexDiscoveryRegistry) RegionStatus(region string) RegionStatus {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.regionStatus(region)
}

// Regions returns the known regions sorted by name.
func (r *CodexDiscoveryRegistry) Regions() []string {
	r.mu.Lock()
	defer r.mu.Unlock()

	seen := make(map[string]struct{})
	for _, entry := range r.entries {
		seen[entry.region] = struct{}{}
	}
	regions := make([]string, 0, len(seen))
	for region := range seen {
		regions = append(regions, region)
	}
	sort.Strings(regions)
	return regions
}

// Stats reports entry and region occupancy.
func (r *CodexDiscoveryRegistry) Stats() CodexStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := CodexStats{Frame: r.frame}
	regions := make(map[string]struct{})
	for _, entry := range r.entries {
		stats.Entries++
		regions[entry.region] = struct{}{}
		switch entry.state {
		case StateDiscovered:
			stats.Discovered++
		case StatePending:
			stats.Pending++
		case StateConfirmed:
			stats.Confirmed++
		}
	}
	stats.Regions = len(regions)
	for region := range regions {
		if r.regionStatus(region).Complete {
			stats.CompleteRegions++
		}
	}
	return stats
}

// Snapshot exports the configuration, entries, sources and confirmations.
func (r *CodexDiscoveryRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	entryIDs := make([]string, 0, len(r.entries))
	for entryID := range r.entries {
		entryIDs = append(entryIDs, entryID)
	}
	sort.Strings(entryIDs)

	snapshot := discoverySnapshot{
		Magic:              snapshotMagic,
		Version:            snapshotVersion,
		Config:             r.cfg,
		Frame:              r.frame,
		FrameRegistrations: r.frameRegistrations,
		Entries:            make([]discoverySnapshotEntry, 0, len(entryIDs)),
	}
	for _, entryID := range entryIDs {
		entry := r.entries[entryID]
		sourceIDs := make([]string, 0, len(entry.sources))
		for sourceID := range entry.sources {
			sourceIDs = append(sourceIDs, sourceID)
		}
		sort.Strings(sourceIDs)
		snapshot.Entries = append(snapshot.Entries, discoverySnapshotEntry{
			EntryID:           entry.entryID,
			Region:            entry.region,
			Revision:          entry.revision,
			ConfirmedRevision: entry.confirmedRevision,
			State:             entry.state,
			Sources:           sourceIDs,
		})
	}

	return json.Marshal(snapshot)
}

// Restore replaces the registry state from a snapshot.
func (r *CodexDiscoveryRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot discoverySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	entries, err := validateSnapshotEntries(snapshot.Entries)
	if err != nil {
		return ErrBadSnapshot
	}
	if snapshot.FrameRegistrations < 0 {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = snapshot.Config
	r.frame = snapshot.Frame
	r.frameRegistrations = snapshot.FrameRegistrations
	r.entries = entries
	return nil
}

func entryInfo(entry *codexEntry) CodexEntryInfo {
	return CodexEntryInfo{
		EntryID:           entry.entryID,
		Region:            entry.region,
		Revision:          entry.revision,
		ConfirmedRevision: entry.confirmedRevision,
		State:             entry.state,
		Sources:           len(entry.sources),
	}
}

func (r *CodexDiscoveryRegistry) regionStatus(region string) RegionStatus {
	status := RegionStatus{Region: region}
	allCurrent := true
	for _, entry := range r.entries {
		if entry.region != region {
			continue
		}
		status.Entries++
		switch entry.state {
		case StateConfirmed:
			status.Confirmed++
			if entry.confirmedRevision != entry.revision {
				allCurrent = false
			}
		case StatePending:
			status.Pending++
			allCurrent = false
		case StateUndiscovered:
			status.Undiscovered++
			allCurrent = false
		default:
			allCurrent = false
		}
	}
	status.Complete = status.Entries > 0 && allCurrent
	return status
}

func validateSnapshotEntries(snapshotEntries []discoverySnapshotEntry) (map[string]*codexEntry, error) {
	entries := make(map[string]*codexEntry, len(snapshotEntries))
	for _, snapshotEntry := range snapshotEntries {
		if snapshotEntry.EntryID == "" || snapshotEntry.Region == "" || snapshotEntry.Revision < 1 {
			return nil, ErrBadSnapshot
		}
		if _, ok := entries[snapshotEntry.EntryID]; ok {
			return nil, ErrBadSnapshot
		}

		switch snapshotEntry.State {
		case StateUndiscovered:
			if snapshotEntry.ConfirmedRevision != 0 || len(snapshotEntry.Sources) != 0 {
				return nil, ErrBadSnapshot
			}
		case StateDiscovered:
			if snapshotEntry.ConfirmedRevision != 0 || len(snapshotEntry.Sources) == 0 {
				return nil, ErrBadSnapshot
			}
		case StatePending:
			if snapshotEntry.ConfirmedRevision < 0 || snapshotEntry.ConfirmedRevision >= snapshotEntry.Revision || len(snapshotEntry.Sources) == 0 {
				return nil, ErrBadSnapshot
			}
		case StateConfirmed:
			if snapshotEntry.ConfirmedRevision != snapshotEntry.Revision || len(snapshotEntry.Sources) == 0 {
				return nil, ErrBadSnapshot
			}
		default:
			return nil, ErrBadSnapshot
		}

		sources := make(map[string]struct{}, len(snapshotEntry.Sources))
		for _, sourceID := range snapshotEntry.Sources {
			if sourceID == "" {
				return nil, ErrBadSnapshot
			}
			if _, ok := sources[sourceID]; ok {
				return nil, ErrBadSnapshot
			}
			sources[sourceID] = struct{}{}
		}

		entries[snapshotEntry.EntryID] = &codexEntry{
			entryID:           snapshotEntry.EntryID,
			region:            snapshotEntry.Region,
			revision:          snapshotEntry.Revision,
			confirmedRevision: snapshotEntry.ConfirmedRevision,
			state:             snapshotEntry.State,
			sources:           sources,
		}
	}
	return entries, nil
}
