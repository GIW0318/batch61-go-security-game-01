package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

// ReforgeAffixArbiter owns equipment affix sets, locked slots, the reforge
// pool cursor and all pending or settled previews.
type ReforgeAffixArbiter struct {
	cfg ReforgeConfig
}

// NewReforgeAffixArbiter builds an empty arbiter with the given limits.
func NewReforgeAffixArbiter(cfg ReforgeConfig) *ReforgeAffixArbiter {
	return &ReforgeAffixArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (r *ReforgeAffixArbiter) Config() ReforgeConfig {
	return r.cfg
}

// AddShards credits reforge materials to the arbiter balance.
func (r *ReforgeAffixArbiter) AddShards(amount int) error {
	return errNotImplemented
}

// Shards returns the current material balance.
func (r *ReforgeAffixArbiter) Shards() int {
	return 0
}

// RegisterEquipment registers one equipment item with its current affixes.
func (r *ReforgeAffixArbiter) RegisterEquipment(equipmentID string, affixes []Affix) error {
	return errNotImplemented
}

// Affixes returns a copy of the current affixes of one equipment item.
func (r *ReforgeAffixArbiter) Affixes(equipmentID string) ([]Affix, error) {
	return nil, errNotImplemented
}

// Version returns the current version of one equipment item.
func (r *ReforgeAffixArbiter) Version(equipmentID string) (int, error) {
	return 0, errNotImplemented
}

// LockAffix locks one affix slot so reforge keeps it unchanged.
func (r *ReforgeAffixArbiter) LockAffix(equipmentID string, slot int) error {
	return errNotImplemented
}

// UnlockAffix unlocks one previously locked affix slot.
func (r *ReforgeAffixArbiter) UnlockAffix(equipmentID string, slot int) error {
	return errNotImplemented
}

// Locks returns the number of locked affix slots of one equipment item.
func (r *ReforgeAffixArbiter) Locks(equipmentID string) int {
	return 0
}

// SetPool replaces the ordered affix sequence consumed by previews.
func (r *ReforgeAffixArbiter) SetPool(pool []Affix) error {
	return errNotImplemented
}

// PreviewReforge computes a pending preview for one equipment item.
func (r *ReforgeAffixArbiter) PreviewReforge(equipmentID string) (ReforgePreview, error) {
	return ReforgePreview{}, errNotImplemented
}

// CommitPreview applies one pending preview atomically.
func (r *ReforgeAffixArbiter) CommitPreview(previewID string) (ReforgeResult, error) {
	return ReforgeResult{}, errNotImplemented
}

// DiscardPreview retires one pending preview without changing equipment.
func (r *ReforgeAffixArbiter) DiscardPreview(previewID string) error {
	return errNotImplemented
}

// UpgradeEquipment raises the equipment version and retires pending previews.
func (r *ReforgeAffixArbiter) UpgradeEquipment(equipmentID string) (int, error) {
	return 0, errNotImplemented
}

// Stats reports equipment, preview and material counters.
func (r *ReforgeAffixArbiter) Stats() ReforgeStats {
	return ReforgeStats{}
}

// Snapshot exports equipment, locks, shards, pool cursor and previews.
func (r *ReforgeAffixArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (r *ReforgeAffixArbiter) Restore(data []byte) error {
	return errNotImplemented
}
