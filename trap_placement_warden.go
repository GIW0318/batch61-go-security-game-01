package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while placing, arming, triggering and restoring traps.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrInvalidTrap          = errors.New("invalid trap specification")
	ErrTrapExists           = errors.New("trap already exists")
	ErrTrapNotFound         = errors.New("trap not found")
	ErrTrapLimit            = errors.New("camp trap limit reached")
	ErrInsufficientMaterial = errors.New("insufficient material")
	ErrTriggerBudget        = errors.New("frame trigger budget exhausted")
	ErrBadSnapshot          = errors.New("malformed warden snapshot")
)

// TrapKind identifies the effect carried by one trap.
type TrapKind int

const (
	TrapSpike TrapKind = iota
	TrapSnare
	TrapFlame
	TrapGlyph
)

// TrapState is the placement and arming state of one trap.
type TrapState int

const (
	TrapPlacing TrapState = iota
	TrapArming
	TrapArmed
	TrapTriggered
	TrapExpired
)

// TrapSpec describes one trap before it is placed.
type TrapSpec struct {
	ID           string
	CampID       string
	Kind         TrapKind
	X            float64
	Y            float64
	Radius       float64
	ArmingFrames int
	ExpireFrames int
	Damage       int
	Cost         int
}

// TrapInfo is the current public view of one trap.
type TrapInfo struct {
	ID          string
	CampID      string
	Kind        TrapKind
	X           float64
	Y           float64
	Radius      float64
	State       TrapState
	PlacedFrame int
	ArmedFrame  int
	ExpireFrame int
	Damage      int
	Cost        int
}

// TriggerRecord is one settled trigger.
type TriggerRecord struct {
	TrapID   string
	TargetID string
	CampID   string
	Frame    int
	Damage   int
	Distance float64
}

// WardenConfig carries per-camp bounds and the starting material balance.
type WardenConfig struct {
	MaxTrapsPerCamp     int
	MaxTriggersPerFrame int
	MaterialPerCamp     int
}

// WardenFrame summarizes one advanced frame.
type WardenFrame struct {
	Frame    int
	Armed    []string
	Expired  []string
	Triggers int
}

// WardenStats reports the current warden occupancy.
type WardenStats struct {
	Camps             int
	ActiveTraps       int
	ArmedTraps        int
	TriggeredTraps    int
	ExpiredTraps      int
	TriggersThisFrame int
	Frame             int
}

// TrapPlacementWarden owns trap placement, arming, expiry, material balances
// and per-frame trigger settlement.
type TrapPlacementWarden struct {
	cfg WardenConfig
	mu  sync.Mutex
}

// NewTrapPlacementWarden builds an empty warden with the given bounds.
func NewTrapPlacementWarden(cfg WardenConfig) *TrapPlacementWarden {
	return &TrapPlacementWarden{cfg: cfg}
}

// Config returns the bounds the warden was built with.
func (w *TrapPlacementWarden) Config() WardenConfig {
	return w.cfg
}

// DepositMaterial adds material to one camp.
func (w *TrapPlacementWarden) DepositMaterial(campID string, amount int) error {
	return errNotImplemented
}

// Material returns the current material balance of one camp.
func (w *TrapPlacementWarden) Material(campID string) int {
	return 0
}

// PlaceTrap validates the specification, charges material and places a trap.
func (w *TrapPlacementWarden) PlaceTrap(spec TrapSpec) (TrapInfo, error) {
	return TrapInfo{}, errNotImplemented
}

// ReplaceTrap atomically swaps one active trap for a new trap in the same camp.
func (w *TrapPlacementWarden) ReplaceTrap(campID, oldTrapID string, spec TrapSpec) (TrapInfo, error) {
	return TrapInfo{}, errNotImplemented
}

// RemoveTrap removes one trap from a camp without refunding material.
func (w *TrapPlacementWarden) RemoveTrap(campID, trapID string) error {
	return errNotImplemented
}

// AdvanceFrame moves the warden clock by one frame and updates arming and
// expiry states.
func (w *TrapPlacementWarden) AdvanceFrame() (WardenFrame, error) {
	return WardenFrame{}, errNotImplemented
}

// Trigger settles at most one armed trap of a camp for one target.
func (w *TrapPlacementWarden) Trigger(campID, targetID string, x, y float64) ([]TriggerRecord, error) {
	return nil, errNotImplemented
}

// Trap returns one trap of one camp.
func (w *TrapPlacementWarden) Trap(campID, trapID string) (TrapInfo, bool) {
	return TrapInfo{}, false
}

// Traps returns every trap of one camp ordered by trap identifier.
func (w *TrapPlacementWarden) Traps(campID string) []TrapInfo {
	return nil
}

// Stats reports camps, active traps, states and frame trigger usage.
func (w *TrapPlacementWarden) Stats() WardenStats {
	return WardenStats{}
}

// Snapshot exports the warden clock, material balances and all traps.
func (w *TrapPlacementWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the warden state from a snapshot.
func (w *TrapPlacementWarden) Restore(data []byte) error {
	return errNotImplemented
}
