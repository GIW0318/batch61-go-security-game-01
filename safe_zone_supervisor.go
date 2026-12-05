package task

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
)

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

const (
	phaseWaiting   = "waiting"
	phaseShrinking = "shrinking"
	phaseHolding   = "holding"
	phaseFinished  = "finished"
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

// unitState is the mutable per-unit judgement carried across frames.
type unitState struct {
	unitID  string
	x       float64
	y       float64
	outside bool
	damage  int
}

// boundaryPoint is the deterministic boundary derived purely from a frame
// number, so replay and snapshot restore never drift from the schedule.
type boundaryPoint struct {
	stage  int
	phase  string
	radius float64
	damage int
}

// SafeZoneSupervisor owns the stage schedule, the moving boundary and every
// unit's in-or-out judgement.
type SafeZoneSupervisor struct {
	mu          sync.Mutex
	cfg         SafeZoneConfig
	stages      []ZoneStage
	units       map[string]*unitState
	frame       int64
	stageIdx    int
	radius      float64
	phase       string
	totalDamage int
}

// NewSafeZoneSupervisor builds an empty supervisor with the given geometry.
func NewSafeZoneSupervisor(cfg SafeZoneConfig) *SafeZoneSupervisor {
	return &SafeZoneSupervisor{
		cfg:      cfg,
		units:    make(map[string]*unitState),
		frame:    0,
		stageIdx: 0,
		radius:   cfg.InitialRadius,
		phase:    phaseWaiting,
	}
}

// Config returns the geometry the supervisor was built with.
func (s *SafeZoneSupervisor) Config() SafeZoneConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetStages replaces the ordered shrink schedule and rewinds the boundary to
// its initial waiting state while keeping registered unit positions.
func (s *SafeZoneSupervisor) SetStages(stages []ZoneStage) error {
	if len(stages) == 0 {
		return ErrInvalidRequest
	}
	prevRadius := s.cfg.InitialRadius
	for _, stage := range stages {
		if stage.ShrinkFrames <= 0 || stage.HoldFrames < 0 || stage.TargetRadius <= 0 {
			return ErrInvalidRequest
		}
		if !(stage.TargetRadius < prevRadius) {
			return ErrInvalidRequest
		}
		prevRadius = stage.TargetRadius
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.stages = append([]ZoneStage(nil), stages...)
	s.frame = 0
	s.stageIdx = 0
	s.radius = s.cfg.InitialRadius
	s.phase = phaseWaiting
	s.totalDamage = 0
	for _, unit := range s.units {
		unit.damage = 0
		unit.outside = s.judgeInitial(unit.x, unit.y, s.radius)
	}
	return nil
}

// AddUnit registers one unit at its current position.
func (s *SafeZoneSupervisor) AddUnit(unitID string, x, y float64) error {
	if strings.TrimSpace(unitID) == "" {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.units[unitID]; exists {
		return ErrUnitExists
	}
	s.units[unitID] = &unitState{
		unitID:  unitID,
		x:       x,
		y:       y,
		outside: s.judgeInitial(x, y, s.radius),
	}
	return nil
}

// RemoveUnit drops one registered unit.
func (s *SafeZoneSupervisor) RemoveUnit(unitID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.units[unitID]; !exists {
		return ErrUnitUnknown
	}
	delete(s.units, unitID)
	return nil
}

// MoveUnit updates the position of one registered unit. The new position is
// judged against the boundary on the next settled frame.
func (s *SafeZoneSupervisor) MoveUnit(unitID string, x, y float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, exists := s.units[unitID]
	if !exists {
		return ErrUnitUnknown
	}
	unit.x = x
	unit.y = y
	return nil
}

// Advance processes every logical frame up to the requested frame.
func (s *SafeZoneSupervisor) Advance(frame int64) (ZoneState, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if frame < s.frame {
		return ZoneState{}, ErrFrameOrder
	}
	if frame == s.frame {
		return s.currentLocked(), nil
	}
	if len(s.stages) == 0 {
		return ZoneState{}, ErrInvalidRequest
	}
	// Reject the whole jump before touching any state so a budget failure can
	// never leave the boundary ahead of the damage settlement.
	if len(s.units) > s.cfg.MaxUnitsPerFrame {
		return ZoneState{}, ErrFrameBudget
	}

	for next := s.frame + 1; next <= frame; next++ {
		point := s.boundaryAt(next)
		for _, unit := range s.units {
			s.settleUnit(unit, point)
		}
		s.frame = next
		s.stageIdx = point.stage
		s.radius = point.radius
		s.phase = point.phase
	}
	return s.currentLocked(), nil
}

// Current returns the boundary state without advancing time.
func (s *SafeZoneSupervisor) Current() ZoneState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.currentLocked()
}

// Unit returns the zone judgement of one unit.
func (s *SafeZoneSupervisor) Unit(unitID string) (UnitStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	unit, exists := s.units[unitID]
	if !exists {
		return UnitStatus{}, ErrUnitUnknown
	}
	return UnitStatus{
		UnitID:  unit.unitID,
		X:       unit.x,
		Y:       unit.y,
		Outside: unit.outside,
		Damage:  unit.damage,
	}, nil
}

// Stats reports unit, outside and damage counters.
func (s *SafeZoneSupervisor) Stats() ZoneStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	outside := 0
	for _, unit := range s.units {
		if unit.outside {
			outside++
		}
	}
	return ZoneStats{
		Units:        len(s.units),
		OutsideUnits: outside,
		TotalDamage:  s.totalDamage,
		Stage:        s.stageIdx,
		Frame:        s.frame,
	}
}

// snapshotUnit is the serializable per-unit record.
type snapshotUnit struct {
	UnitID  string  `json:"unit_id"`
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Outside bool    `json:"outside"`
	Damage  int     `json:"damage"`
}

// snapshotPayload preserves everything required to resume from a frame.
type snapshotPayload struct {
	Config      SafeZoneConfig `json:"config"`
	Stages      []ZoneStage    `json:"stages"`
	Frame       int64          `json:"frame"`
	Stage       int            `json:"stage"`
	Radius      float64        `json:"radius"`
	Phase       string         `json:"phase"`
	TotalDamage int            `json:"total_damage"`
	Units       []snapshotUnit `json:"units"`
}

// Snapshot exports the geometry, schedule, boundary and unit statuses.
func (s *SafeZoneSupervisor) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		Config:      s.cfg,
		Stages:      append([]ZoneStage(nil), s.stages...),
		Frame:       s.frame,
		Stage:       s.stageIdx,
		Radius:      s.radius,
		Phase:       s.phase,
		TotalDamage: s.totalDamage,
		Units:       make([]snapshotUnit, 0, len(s.units)),
	}
	for _, unit := range s.units {
		payload.Units = append(payload.Units, snapshotUnit{
			UnitID:  unit.unitID,
			X:       unit.x,
			Y:       unit.y,
			Outside: unit.outside,
			Damage:  unit.damage,
		})
	}
	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole supervisor state from a snapshot.
func (s *SafeZoneSupervisor) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Frame < 0 || payload.Stage < 0 || payload.Radius < 0 {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	units := make(map[string]*unitState, len(payload.Units))
	for _, record := range payload.Units {
		units[record.UnitID] = &unitState{
			unitID:  record.UnitID,
			x:       record.X,
			y:       record.Y,
			outside: record.Outside,
			damage:  record.Damage,
		}
	}
	s.cfg = payload.Config
	s.stages = append([]ZoneStage(nil), payload.Stages...)
	s.units = units
	s.frame = payload.Frame
	s.stageIdx = payload.Stage
	s.radius = payload.Radius
	s.phase = payload.Phase
	s.totalDamage = payload.TotalDamage
	return nil
}

// currentLocked builds the observable state; the caller holds the lock.
func (s *SafeZoneSupervisor) currentLocked() ZoneState {
	return ZoneState{
		Frame:  s.frame,
		Stage:  s.stageIdx,
		Radius: s.radius,
		Phase:  s.phase,
	}
}

// boundaryAt derives the boundary that must be in effect at frame. Stage zero
// is the waiting stage; configured stages are numbered from one.
func (s *SafeZoneSupervisor) boundaryAt(frame int64) boundaryPoint {
	if frame <= 0 || len(s.stages) == 0 {
		return boundaryPoint{stage: 0, phase: phaseWaiting, radius: s.cfg.InitialRadius}
	}

	var offset int64
	prevRadius := s.cfg.InitialRadius
	for idx, stage := range s.stages {
		stageNo := idx + 1
		shrinkEnd := offset + stage.ShrinkFrames
		if frame <= shrinkEnd {
			step := frame - offset
			radius := prevRadius + (stage.TargetRadius-prevRadius)*
				float64(step)/float64(stage.ShrinkFrames)
			if step == stage.ShrinkFrames {
				radius = stage.TargetRadius
			}
			return boundaryPoint{
				stage:  stageNo,
				phase:  phaseShrinking,
				radius: radius,
				damage: stage.DamagePerFrame,
			}
		}
		holdEnd := shrinkEnd + stage.HoldFrames
		if frame <= holdEnd {
			return boundaryPoint{
				stage:  stageNo,
				phase:  phaseHolding,
				radius: stage.TargetRadius,
				damage: stage.DamagePerFrame,
			}
		}
		offset = holdEnd
		prevRadius = stage.TargetRadius
	}

	last := s.stages[len(s.stages)-1]
	return boundaryPoint{
		stage:  len(s.stages),
		phase:  phaseFinished,
		radius: last.TargetRadius,
		damage: 0,
	}
}

// settleUnit applies the hysteresis judgement for one settled frame and
// accumulates stage damage while a unit remains outside the boundary.
func (s *SafeZoneSupervisor) settleUnit(unit *unitState, point boundaryPoint) {
	if point.phase == phaseFinished {
		return
	}
	distance := s.distanceToCenter(unit.x, unit.y)
	switch {
	case distance > point.radius+s.cfg.Hysteresis:
		unit.outside = true
	case distance < point.radius-s.cfg.Hysteresis:
		unit.outside = false
	}
	if unit.outside {
		unit.damage += point.damage
		s.totalDamage += point.damage
	} else if unit.damage != 0 {
		unit.damage = 0
	}
}

// judgeInitial places a freshly registered unit: the hysteresis band itself
// counts as inside until movement settles the judgement.
func (s *SafeZoneSupervisor) judgeInitial(x, y, radius float64) bool {
	return s.distanceToCenter(x, y) > radius+s.cfg.Hysteresis
}

func (s *SafeZoneSupervisor) distanceToCenter(x, y float64) float64 {
	dx := x - s.cfg.CenterX
	dy := y - s.cfg.CenterY
	return math.Sqrt(dx*dx + dy*dy)
}
