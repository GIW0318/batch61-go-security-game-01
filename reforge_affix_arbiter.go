package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering equipment, managing affix locks and
// settling reforge previews.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrEquipmentExists    = errors.New("equipment already registered")
	ErrEquipmentUnknown   = errors.New("equipment unknown")
	ErrSlotOutOfRange     = errors.New("affix slot out of range")
	ErrSlotLocked         = errors.New("affix slot already locked")
	ErrSlotUnlocked       = errors.New("affix slot not locked")
	ErrLockLimit          = errors.New("affix lock limit reached")
	ErrInsufficientShards = errors.New("insufficient shards")
	ErrPreviewUnknown     = errors.New("reforge preview unknown")
	ErrPreviewStale       = errors.New("reforge preview stale")
	ErrPreviewDiscarded   = errors.New("reforge preview discarded")
	ErrPoolExhausted      = errors.New("reforge pool exhausted")
	ErrBadSnapshot        = errors.New("malformed reforge snapshot")
)

// Affix is one rolled affix entry on a piece of equipment.
type Affix struct {
	ID   string
	Tier int
}

// ReforgeConfig bounds the number of locked affixes and prices one reforge.
type ReforgeConfig struct {
	MaxLocks    int
	BaseCost    int
	CostPerLock int
}

// ReforgePreview is the proposed affix set produced for one equipment version.
type ReforgePreview struct {
	PreviewID   string
	EquipmentID string
	Cost        int
	Locks       int
	Version     int
	Current     []Affix
	Result      []Affix
}

// ReforgeResult is the outcome of one committed preview.
type ReforgeResult struct {
	PreviewID   string
	EquipmentID string
	Cost        int
	Version     int
	Affixes     []Affix
	Applied     bool
}

// ReforgeStats reports current equipment, preview and shard counters.
type ReforgeStats struct {
	Equipment     int
	Previews      int
	Committed     int
	Discarded     int
	Stale         int
	ShardsSpent   int
	LockedAffixes int
}

type previewState string

const (
	previewPending   previewState = "pending"
	previewCommitted previewState = "committed"
	previewDiscarded previewState = "discarded"
	previewStale     previewState = "stale"
)

const reforgeSnapshotVersion = 1

type equipmentRecord struct {
	ID               string
	Affixes          []Affix
	Locks            map[int]struct{}
	Version          int
	PendingPreviewID string
}

type previewRecord struct {
	ID          string
	EquipmentID string
	Cost        int
	LockCount   int
	Version     int
	Current     []Affix
	Result      []Affix
	State       previewState
	Committed   ReforgeResult
}

type reforgeSnapshot struct {
	Version       int                 `json:"version"`
	Config        ReforgeConfig       `json:"config"`
	Shards        int                 `json:"shards"`
	Pool          []Affix             `json:"pool"`
	PoolCursor    int                 `json:"pool_cursor"`
	NextPreviewID int                 `json:"next_preview_id"`
	Equipments    []equipmentSnapshot `json:"equipments"`
	Previews      []previewSnapshot   `json:"previews"`
}

type equipmentSnapshot struct {
	ID               string  `json:"id"`
	Affixes          []Affix `json:"affixes"`
	LockSlots        []int   `json:"lock_slots"`
	Version          int     `json:"version"`
	PendingPreviewID string  `json:"pending_preview_id"`
}

type previewSnapshot struct {
	ID          string        `json:"id"`
	EquipmentID string        `json:"equipment_id"`
	Cost        int           `json:"cost"`
	LockCount   int           `json:"lock_count"`
	Version     int           `json:"version"`
	Current     []Affix       `json:"current"`
	Result      []Affix       `json:"result"`
	State       previewState  `json:"state"`
	Committed   ReforgeResult `json:"committed"`
}

type reforgePlan struct {
	Result         []Affix
	NextPoolCursor int
}

// ReforgeAffixArbiter owns equipment affix sets, locked slots, the reforge
// pool cursor and all pending or settled previews.
type ReforgeAffixArbiter struct {
	mu sync.RWMutex

	cfg           ReforgeConfig
	shards        int
	pool          []Affix
	poolCursor    int
	nextPreviewID int
	equipments    map[string]*equipmentRecord
	previews      map[string]*previewRecord
}

// NewReforgeAffixArbiter builds an empty arbiter with the given limits.
func NewReforgeAffixArbiter(cfg ReforgeConfig) *ReforgeAffixArbiter {
	return &ReforgeAffixArbiter{
		cfg:        cfg,
		equipments: make(map[string]*equipmentRecord),
		previews:   make(map[string]*previewRecord),
	}
}

// Config returns the limits the arbiter was built with.
func (r *ReforgeAffixArbiter) Config() ReforgeConfig {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.cfg
}

// AddShards credits reforge materials to the arbiter balance.
func (r *ReforgeAffixArbiter) AddShards(amount int) error {
	if amount <= 0 {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.shards += amount
	return nil
}

// Shards returns the current material balance.
func (r *ReforgeAffixArbiter) Shards() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.shards
}

// RegisterEquipment registers one equipment item with its current affixes.
func (r *ReforgeAffixArbiter) RegisterEquipment(equipmentID string, affixes []Affix) error {
	if !hasText(equipmentID) {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.equipments[equipmentID]; exists {
		return ErrEquipmentExists
	}
	if err := validateAffixSet(affixes); err != nil {
		return err
	}

	r.equipments[equipmentID] = &equipmentRecord{
		ID:      equipmentID,
		Affixes: cloneAffixes(affixes),
		Locks:   make(map[int]struct{}),
		Version: 1,
	}
	return nil
}

// Affixes returns a copy of the current affixes of one equipment item.
func (r *ReforgeAffixArbiter) Affixes(equipmentID string) ([]Affix, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return nil, ErrEquipmentUnknown
	}
	return cloneAffixes(equipment.Affixes), nil
}

// Version returns the current version of one equipment item.
func (r *ReforgeAffixArbiter) Version(equipmentID string) (int, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return 0, ErrEquipmentUnknown
	}
	return equipment.Version, nil
}

// LockAffix locks one affix slot so reforge keeps it unchanged.
func (r *ReforgeAffixArbiter) LockAffix(equipmentID string, slot int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return ErrEquipmentUnknown
	}
	if slot < 0 || slot >= len(equipment.Affixes) {
		return ErrSlotOutOfRange
	}
	if _, locked := equipment.Locks[slot]; locked {
		return ErrSlotLocked
	}
	if len(equipment.Locks) >= r.cfg.MaxLocks {
		return ErrLockLimit
	}

	equipment.Locks[slot] = struct{}{}
	return nil
}

// UnlockAffix unlocks one previously locked affix slot.
func (r *ReforgeAffixArbiter) UnlockAffix(equipmentID string, slot int) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return ErrEquipmentUnknown
	}
	if slot < 0 || slot >= len(equipment.Affixes) {
		return ErrSlotOutOfRange
	}
	if _, locked := equipment.Locks[slot]; !locked {
		return ErrSlotUnlocked
	}

	delete(equipment.Locks, slot)
	return nil
}

// Locks returns the number of locked affix slots of one equipment item.
func (r *ReforgeAffixArbiter) Locks(equipmentID string) int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return 0
	}
	return len(equipment.Locks)
}

// SetPool replaces the ordered affix sequence consumed by previews.
func (r *ReforgeAffixArbiter) SetPool(pool []Affix) error {
	for _, affix := range pool {
		if !hasText(affix.ID) {
			return ErrInvalidRequest
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.pool = cloneAffixes(pool)
	r.poolCursor = 0
	return nil
}

// PreviewReforge computes a pending preview for one equipment item.
func (r *ReforgeAffixArbiter) PreviewReforge(equipmentID string) (ReforgePreview, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return ReforgePreview{}, ErrEquipmentUnknown
	}

	lockCount := len(equipment.Locks)
	if lockCount >= r.cfg.MaxLocks {
		return ReforgePreview{}, ErrLockLimit
	}

	cost := reforgeCost(r.cfg, lockCount)
	if r.shards < cost {
		return ReforgePreview{}, ErrInsufficientShards
	}

	plan, err := planReforge(equipment, r.pool, r.poolCursor)
	if err != nil {
		return ReforgePreview{}, err
	}

	r.nextPreviewID++
	previewID := fmt.Sprintf("preview-%d", r.nextPreviewID)
	record := &previewRecord{
		ID:          previewID,
		EquipmentID: equipment.ID,
		Cost:        cost,
		LockCount:   lockCount,
		Version:     equipment.Version,
		Current:     cloneAffixes(equipment.Affixes),
		Result:      cloneAffixes(plan.Result),
		State:       previewPending,
	}
	r.previews[previewID] = record

	if previousID := equipment.PendingPreviewID; previousID != "" {
		if previous, exists := r.previews[previousID]; exists && previous.State == previewPending {
			previous.State = previewDiscarded
		}
	}
	equipment.PendingPreviewID = previewID

	return previewFromRecord(record), nil
}

// CommitPreview applies one pending preview atomically.
func (r *ReforgeAffixArbiter) CommitPreview(previewID string) (ReforgeResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, exists := r.previews[previewID]
	if !exists {
		return ReforgeResult{}, ErrPreviewUnknown
	}
	if record.State == previewCommitted {
		return cloneResult(record.Committed), nil
	}

	equipment, exists := r.equipments[record.EquipmentID]
	if !exists {
		return ReforgeResult{}, ErrEquipmentUnknown
	}
	if record.State == previewStale {
		return ReforgeResult{}, ErrPreviewStale
	}
	if record.State == previewDiscarded {
		return ReforgeResult{}, ErrPreviewDiscarded
	}

	if equipment.Version != record.Version {
		record.State = previewStale
		if equipment.PendingPreviewID == record.ID {
			equipment.PendingPreviewID = ""
		}
		return ReforgeResult{}, ErrPreviewStale
	}

	plan, err := planReforge(equipment, r.pool, r.poolCursor)
	if err != nil {
		return ReforgeResult{}, err
	}
	if r.shards < record.Cost {
		return ReforgeResult{}, ErrInsufficientShards
	}

	r.shards -= record.Cost
	equipment.Affixes = cloneAffixes(plan.Result)
	equipment.Version++
	r.poolCursor = plan.NextPoolCursor

	record.Result = cloneAffixes(plan.Result)
	record.State = previewCommitted
	if equipment.PendingPreviewID == record.ID {
		equipment.PendingPreviewID = ""
	}

	result := ReforgeResult{
		PreviewID:   record.ID,
		EquipmentID: equipment.ID,
		Cost:        record.Cost,
		Version:     equipment.Version,
		Affixes:     cloneAffixes(plan.Result),
		Applied:     true,
	}
	record.Committed = cloneResult(result)
	return cloneResult(result), nil
}

// DiscardPreview retires one pending preview without changing equipment.
func (r *ReforgeAffixArbiter) DiscardPreview(previewID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	record, exists := r.previews[previewID]
	if !exists {
		return ErrPreviewUnknown
	}

	switch record.State {
	case previewCommitted:
		return ErrInvalidRequest
	case previewPending:
		record.State = previewDiscarded
		if equipment, exists := r.equipments[record.EquipmentID]; exists && equipment.PendingPreviewID == record.ID {
			equipment.PendingPreviewID = ""
		}
		return nil
	case previewDiscarded, previewStale:
		return nil
	default:
		return ErrInvalidRequest
	}
}

// UpgradeEquipment raises the equipment version and retires pending previews.
func (r *ReforgeAffixArbiter) UpgradeEquipment(equipmentID string) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	equipment, exists := r.equipments[equipmentID]
	if !exists {
		return 0, ErrEquipmentUnknown
	}

	equipment.Version++
	for _, record := range r.previews {
		if record.EquipmentID == equipmentID && record.State == previewPending {
			record.State = previewStale
		}
	}
	equipment.PendingPreviewID = ""

	return equipment.Version, nil
}

// Stats reports equipment, preview and material counters.
func (r *ReforgeAffixArbiter) Stats() ReforgeStats {
	r.mu.RLock()
	defer r.mu.RUnlock()

	stats := ReforgeStats{Equipment: len(r.equipments)}
	for _, equipment := range r.equipments {
		stats.LockedAffixes += len(equipment.Locks)
	}

	for _, record := range r.previews {
		stats.Previews++
		switch record.State {
		case previewCommitted:
			stats.Committed++
			stats.ShardsSpent += record.Cost
		case previewDiscarded:
			stats.Discarded++
		case previewStale:
			stats.Stale++
		}
	}
	return stats
}

// Snapshot exports equipment, locks, shards, pool cursor and previews.
func (r *ReforgeAffixArbiter) Snapshot() ([]byte, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := reforgeSnapshot{
		Version:       reforgeSnapshotVersion,
		Config:        r.cfg,
		Shards:        r.shards,
		Pool:          cloneAffixes(r.pool),
		PoolCursor:    r.poolCursor,
		NextPreviewID: r.nextPreviewID,
	}

	equipmentIDs := make([]string, 0, len(r.equipments))
	for equipmentID := range r.equipments {
		equipmentIDs = append(equipmentIDs, equipmentID)
	}
	sort.Strings(equipmentIDs)

	for _, equipmentID := range equipmentIDs {
		equipment := r.equipments[equipmentID]
		lockSlots := make([]int, 0, len(equipment.Locks))
		for slot := range equipment.Locks {
			lockSlots = append(lockSlots, slot)
		}
		sort.Ints(lockSlots)

		snapshot.Equipments = append(snapshot.Equipments, equipmentSnapshot{
			ID:               equipment.ID,
			Affixes:          cloneAffixes(equipment.Affixes),
			LockSlots:        lockSlots,
			Version:          equipment.Version,
			PendingPreviewID: equipment.PendingPreviewID,
		})
	}

	previewIDs := make([]string, 0, len(r.previews))
	for previewID := range r.previews {
		previewIDs = append(previewIDs, previewID)
	}
	sort.Strings(previewIDs)

	for _, previewID := range previewIDs {
		record := r.previews[previewID]
		snapshot.Previews = append(snapshot.Previews, previewSnapshot{
			ID:          record.ID,
			EquipmentID: record.EquipmentID,
			Cost:        record.Cost,
			LockCount:   record.LockCount,
			Version:     record.Version,
			Current:     cloneAffixes(record.Current),
			Result:      cloneAffixes(record.Result),
			State:       record.State,
			Committed:   cloneResult(record.Committed),
		})
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode reforge snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot.
func (r *ReforgeAffixArbiter) Restore(data []byte) error {
	var snapshot reforgeSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	restored, err := validateReforgeSnapshot(&snapshot)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	r.cfg = restored.cfg
	r.shards = restored.shards
	r.pool = restored.pool
	r.poolCursor = restored.poolCursor
	r.nextPreviewID = restored.nextPreviewID
	r.equipments = restored.equipments
	r.previews = restored.previews
	return nil
}

func validateAffixSet(affixes []Affix) error {
	if len(affixes) == 0 {
		return ErrInvalidRequest
	}

	seen := make(map[string]struct{}, len(affixes))
	for _, affix := range affixes {
		if !hasText(affix.ID) {
			return ErrInvalidRequest
		}
		if _, duplicated := seen[affix.ID]; duplicated {
			return ErrInvalidRequest
		}
		seen[affix.ID] = struct{}{}
	}
	return nil
}

func reforgeCost(cfg ReforgeConfig, lockCount int) int {
	return cfg.BaseCost + lockCount*cfg.CostPerLock
}

func planReforge(equipment *equipmentRecord, pool []Affix, cursor int) (reforgePlan, error) {
	affixCount := len(equipment.Affixes)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(pool) {
		return reforgePlan{}, ErrPoolExhausted
	}

	result := cloneAffixes(equipment.Affixes)
	usedIDs := make(map[string]struct{}, affixCount)
	for slot := range equipment.Locks {
		if slot >= 0 && slot < affixCount {
			usedIDs[equipment.Affixes[slot].ID] = struct{}{}
		}
	}

	for slot := 0; slot < affixCount; slot++ {
		if _, locked := equipment.Locks[slot]; locked {
			continue
		}

		selected := false
		for cursor < len(pool) {
			candidate := pool[cursor]
			cursor++

			if !hasText(candidate.ID) {
				return reforgePlan{}, ErrInvalidRequest
			}
			if _, duplicated := usedIDs[candidate.ID]; duplicated {
				continue
			}

			result[slot] = candidate
			usedIDs[candidate.ID] = struct{}{}
			selected = true
			break
		}

		if !selected {
			return reforgePlan{}, ErrPoolExhausted
		}
	}

	return reforgePlan{Result: result, NextPoolCursor: cursor}, nil
}

func previewFromRecord(record *previewRecord) ReforgePreview {
	return ReforgePreview{
		PreviewID:   record.ID,
		EquipmentID: record.EquipmentID,
		Cost:        record.Cost,
		Locks:       record.LockCount,
		Version:     record.Version,
		Current:     cloneAffixes(record.Current),
		Result:      cloneAffixes(record.Result),
	}
}

func cloneAffixes(affixes []Affix) []Affix {
	if affixes == nil {
		return nil
	}
	cloned := make([]Affix, len(affixes))
	copy(cloned, affixes)
	return cloned
}

func cloneResult(result ReforgeResult) ReforgeResult {
	result.Affixes = cloneAffixes(result.Affixes)
	return result
}

func hasText(value string) bool {
	return strings.TrimSpace(value) != ""
}

func badReforgeSnapshot(reason string) error {
	return fmt.Errorf("%w: %s", ErrBadSnapshot, reason)
}

func validateReforgeSnapshot(snapshot *reforgeSnapshot) (*ReforgeAffixArbiter, error) {
	if snapshot.Version != reforgeSnapshotVersion {
		return nil, badReforgeSnapshot("unsupported snapshot version")
	}
	if snapshot.Shards < 0 {
		return nil, badReforgeSnapshot("negative shard balance")
	}
	if snapshot.PoolCursor < 0 || snapshot.PoolCursor > len(snapshot.Pool) {
		return nil, badReforgeSnapshot("invalid pool cursor")
	}
	if snapshot.NextPreviewID < 0 {
		return nil, badReforgeSnapshot("invalid preview sequence")
	}

	restored := NewReforgeAffixArbiter(snapshot.Config)
	restored.shards = snapshot.Shards
	restored.pool = cloneAffixes(snapshot.Pool)
	for _, affix := range restored.pool {
		if !hasText(affix.ID) {
			return nil, badReforgeSnapshot("pool affix has empty identifier")
		}
	}
	restored.poolCursor = snapshot.PoolCursor
	restored.nextPreviewID = snapshot.NextPreviewID

	for _, equipmentSnapshot := range snapshot.Equipments {
		if !hasText(equipmentSnapshot.ID) {
			return nil, badReforgeSnapshot("equipment has empty identifier")
		}
		if _, exists := restored.equipments[equipmentSnapshot.ID]; exists {
			return nil, badReforgeSnapshot("duplicate equipment")
		}
		if equipmentSnapshot.Version < 1 {
			return nil, badReforgeSnapshot("invalid equipment version")
		}
		if err := validateAffixSet(equipmentSnapshot.Affixes); err != nil {
			return nil, badReforgeSnapshot("invalid equipment affixes")
		}

		locks := make(map[int]struct{}, len(equipmentSnapshot.LockSlots))
		seenSlots := make(map[int]struct{}, len(equipmentSnapshot.LockSlots))
		for _, slot := range equipmentSnapshot.LockSlots {
			if slot < 0 || slot >= len(equipmentSnapshot.Affixes) {
				return nil, badReforgeSnapshot("locked slot out of range")
			}
			if _, duplicated := seenSlots[slot]; duplicated {
				return nil, badReforgeSnapshot("duplicate locked slot")
			}
			seenSlots[slot] = struct{}{}
			locks[slot] = struct{}{}
		}

		restored.equipments[equipmentSnapshot.ID] = &equipmentRecord{
			ID:               equipmentSnapshot.ID,
			Affixes:          cloneAffixes(equipmentSnapshot.Affixes),
			Locks:            locks,
			Version:          equipmentSnapshot.Version,
			PendingPreviewID: equipmentSnapshot.PendingPreviewID,
		}
	}

	for _, previewSnapshot := range snapshot.Previews {
		if !hasText(previewSnapshot.ID) {
			return nil, badReforgeSnapshot("preview has empty identifier")
		}
		if _, exists := restored.previews[previewSnapshot.ID]; exists {
			return nil, badReforgeSnapshot("duplicate preview")
		}
		equipment, exists := restored.equipments[previewSnapshot.EquipmentID]
		if !exists {
			return nil, badReforgeSnapshot("preview references unknown equipment")
		}
		if previewSnapshot.Version < 1 {
			return nil, badReforgeSnapshot("invalid preview version")
		}
		if len(previewSnapshot.Current) != len(equipment.Affixes) || len(previewSnapshot.Result) != len(equipment.Affixes) {
			return nil, badReforgeSnapshot("preview affix length mismatch")
		}
		switch previewSnapshot.State {
		case previewPending, previewCommitted, previewDiscarded, previewStale:
		default:
			return nil, badReforgeSnapshot("invalid preview state")
		}

		record := &previewRecord{
			ID:          previewSnapshot.ID,
			EquipmentID: previewSnapshot.EquipmentID,
			Cost:        previewSnapshot.Cost,
			LockCount:   previewSnapshot.LockCount,
			Version:     previewSnapshot.Version,
			Current:     cloneAffixes(previewSnapshot.Current),
			Result:      cloneAffixes(previewSnapshot.Result),
			State:       previewSnapshot.State,
			Committed:   cloneResult(previewSnapshot.Committed),
		}
		if record.State == previewCommitted {
			committed := record.Committed
			if !committed.Applied ||
				committed.PreviewID != record.ID ||
				committed.EquipmentID != record.EquipmentID ||
				committed.Version < 1 ||
				len(committed.Affixes) != len(record.Result) {
				return nil, badReforgeSnapshot("invalid committed preview result")
			}
		}
		restored.previews[record.ID] = record
	}

	for _, equipment := range restored.equipments {
		if equipment.PendingPreviewID == "" {
			continue
		}
		record, exists := restored.previews[equipment.PendingPreviewID]
		if !exists || record.EquipmentID != equipment.ID || record.State != previewPending {
			return nil, badReforgeSnapshot("equipment pending preview mismatch")
		}
	}
	for _, record := range restored.previews {
		if record.State != previewPending {
			continue
		}
		equipment := restored.equipments[record.EquipmentID]
		if equipment == nil || equipment.PendingPreviewID != record.ID {
			return nil, badReforgeSnapshot("pending preview is not registered")
		}
	}

	return restored, nil
}
