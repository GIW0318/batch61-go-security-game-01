package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring the zone, moving units and advancing the
// shrink schedule.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrUnitExists     = errors.New("unit already registered")
	ErrUnitUnknown    = errors.New("unit unknown")
	ErrFrameOrder     = errors.New("frame moved backwards")
	ErrFrameBudget    = errors.New("unit frame budget exhausted")
	ErrBadSnapshot    = errors.New("malformed safe zone snapshot")
)

// SafeZoneConfig fixes the zone center, initial radius, hysteresis band and
// per-frame unit budget.
type SafeZoneConfig struct {
	CenterX          float64
	CenterY          float64
	InitialRadius    float64
	Hysteresis       float64
	MaxUnitsPerFrame int
}

// ZoneStage is one shrink-and-hold step of the zone schedule.
type ZoneStage struct {
	ShrinkFrames   int64
	HoldFrames     int64
	TargetRadius   float64
	DamagePerFrame int
}

// ZoneState is the observable boundary state at one logical frame.
type ZoneState struct {
	Frame  int64
	Stage  int
	Radius float64
	Phase  string
}

// UnitStatus is the zone judgement and accumulated damage of one unit.
type UnitStatus struct {
	UnitID  string
	X       float64
	Y       float64
	Outside bool
	Damage  int
}

// ZoneStats reports unit and damage counters plus the current boundary.
type ZoneStats struct {
	Units        int
	OutsideUnits int
	TotalDamage  int
	Stage        int
	Frame        int64
}

// SafeZoneSupervisor owns the stage schedule, the moving boundary and every
// unit's in-or-out judgement.
type SafeZoneSupervisor struct {
	cfg SafeZoneConfig
}

// NewSafeZoneSupervisor builds an empty supervisor with the given geometry.
func NewSafeZoneSupervisor(cfg SafeZoneConfig) *SafeZoneSupervisor {
	return &SafeZoneSupervisor{cfg: cfg}
}

// Config returns the geometry the supervisor was built with.
func (s *SafeZoneSupervisor) Config() SafeZoneConfig {
	return s.cfg
}

// SetStages replaces the ordered shrink schedule.
func (s *SafeZoneSupervisor) SetStages(stages []ZoneStage) error {
	return errNotImplemented
}

// AddUnit registers one unit at its current position.
func (s *SafeZoneSupervisor) AddUnit(unitID string, x, y float64) error {
	return errNotImplemented
}

// RemoveUnit drops one registered unit.
func (s *SafeZoneSupervisor) RemoveUnit(unitID string) error {
	return errNotImplemented
}

// MoveUnit updates the position of one registered unit.
func (s *SafeZoneSupervisor) MoveUnit(unitID string, x, y float64) error {
	return errNotImplemented
}

// Advance processes every logical frame up to the requested frame.
func (s *SafeZoneSupervisor) Advance(frame int64) (ZoneState, error) {
	return ZoneState{}, errNotImplemented
}

// Current returns the boundary state without advancing time.
func (s *SafeZoneSupervisor) Current() ZoneState {
	return ZoneState{}
}

// Unit returns the zone judgement of one unit.
func (s *SafeZoneSupervisor) Unit(unitID string) (UnitStatus, error) {
	return UnitStatus{}, errNotImplemented
}

// Stats reports unit, outside and damage counters.
func (s *SafeZoneSupervisor) Stats() ZoneStats {
	return ZoneStats{}
}

// Snapshot exports the geometry, schedule, boundary and unit statuses.
func (s *SafeZoneSupervisor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole supervisor state from a snapshot.
func (s *SafeZoneSupervisor) Restore(data []byte) error {
	return errNotImplemented
}
