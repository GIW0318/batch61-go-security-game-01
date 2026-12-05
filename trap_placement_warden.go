package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"sort"
	"sync"
)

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

	frame             int
	materials         map[string]int
	traps             map[string]TrapInfo
	triggersThisFrame int
}

const (
	snapshotMagic   = "trap-placement-warden"
	snapshotVersion = 1
)

type wardenSnapshot struct {
	Magic             string          `json:"magic"`
	Version           int             `json:"version"`
	Frame             *int            `json:"frame"`
	Materials         *map[string]int `json:"materials"`
	Traps             *[]TrapInfo     `json:"traps"`
	TriggersThisFrame *int            `json:"triggers_this_frame"`
}

// NewTrapPlacementWarden builds an empty warden with the given bounds.
func NewTrapPlacementWarden(cfg WardenConfig) *TrapPlacementWarden {
	return &TrapPlacementWarden{
		cfg:       cfg,
		materials: make(map[string]int),
		traps:     make(map[string]TrapInfo),
	}
}

// Config returns the bounds the warden was built with.
func (w *TrapPlacementWarden) Config() WardenConfig {
	return w.cfg
}

// DepositMaterial adds material to one camp.
func (w *TrapPlacementWarden) DepositMaterial(campID string, amount int) error {
	if campID == "" || amount <= 0 {
		return ErrInvalidRequest
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.materials[campID] = w.materialBalance(campID) + amount
	return nil
}

// Material returns the current material balance of one camp.
func (w *TrapPlacementWarden) Material(campID string) int {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.materialBalance(campID)
}

// PlaceTrap validates the specification, charges material and places a trap.
func (w *TrapPlacementWarden) PlaceTrap(spec TrapSpec) (TrapInfo, error) {
	if err := validateTrapSpec(spec); err != nil {
		return TrapInfo{}, err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.traps[spec.ID]; exists {
		return TrapInfo{}, ErrTrapExists
	}
	if w.activeTrapCount(spec.CampID) >= w.cfg.MaxTrapsPerCamp {
		return TrapInfo{}, ErrTrapLimit
	}
	if balance := w.materialBalance(spec.CampID); balance < spec.Cost {
		return TrapInfo{}, ErrInsufficientMaterial
	}

	info := w.newTrapInfo(spec)
	w.materials[spec.CampID] = w.materialBalance(spec.CampID) - spec.Cost
	w.traps[spec.ID] = info
	return info, nil
}

// ReplaceTrap atomically swaps one active trap for a new trap in the same camp.
func (w *TrapPlacementWarden) ReplaceTrap(campID, oldTrapID string, spec TrapSpec) (TrapInfo, error) {
	if err := validateTrapSpec(spec); err != nil {
		return TrapInfo{}, err
	}
	if spec.CampID != campID {
		return TrapInfo{}, ErrInvalidTrap
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	old, exists := w.traps[oldTrapID]
	if !exists || old.CampID != campID || !isActiveTrapState(old.State) {
		return TrapInfo{}, ErrTrapNotFound
	}
	if _, exists := w.traps[spec.ID]; exists {
		return TrapInfo{}, ErrTrapExists
	}
	if balance := w.materialBalance(campID); balance < spec.Cost {
		return TrapInfo{}, ErrInsufficientMaterial
	}

	info := w.newTrapInfo(spec)
	delete(w.traps, oldTrapID)
	w.materials[campID] = w.materialBalance(campID) - spec.Cost
	w.traps[spec.ID] = info
	return info, nil
}

// RemoveTrap removes one trap from a camp without refunding material.
func (w *TrapPlacementWarden) RemoveTrap(campID, trapID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	info, exists := w.traps[trapID]
	if !exists || info.CampID != campID {
		return ErrTrapNotFound
	}
	delete(w.traps, trapID)
	return nil
}

// AdvanceFrame moves the warden clock by one frame and updates arming and
// expiry states.
func (w *TrapPlacementWarden) AdvanceFrame() (WardenFrame, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.frame++
	w.triggersThisFrame = 0
	out := WardenFrame{Frame: w.frame}

	ids := w.sortedTrapIDs()
	for _, id := range ids {
		info := w.traps[id]
		if !isActiveTrapState(info.State) {
			continue
		}
		if info.ExpireFrame != 0 && w.frame >= info.ExpireFrame {
			info.State = TrapExpired
			w.traps[id] = info
			out.Expired = append(out.Expired, id)
			continue
		}
		if info.State == TrapArming && w.frame >= info.ArmedFrame {
			info.State = TrapArmed
			w.traps[id] = info
			out.Armed = append(out.Armed, id)
		}
	}
	out.Triggers = w.triggersThisFrame
	return out, nil
}

// Trigger settles at most one armed trap of a camp for one target.
func (w *TrapPlacementWarden) Trigger(campID, targetID string, x, y float64) ([]TriggerRecord, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.triggersThisFrame >= w.cfg.MaxTriggersPerFrame {
		return nil, ErrTriggerBudget
	}
	if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
		return []TriggerRecord{}, nil
	}

	var best TrapInfo
	bestDistance := 0.0
	bestID := ""
	for _, info := range w.traps {
		if info.CampID != campID || info.State != TrapArmed {
			continue
		}
		distance := math.Hypot(info.X-x, info.Y-y)
		if distance > info.Radius {
			continue
		}
		if bestID == "" || distance < bestDistance || (distance == bestDistance && info.ID < bestID) {
			best = info
			bestDistance = distance
			bestID = info.ID
		}
	}
	if bestID == "" {
		return []TriggerRecord{}, nil
	}

	best.State = TrapTriggered
	w.traps[best.ID] = best
	w.triggersThisFrame++
	return []TriggerRecord{{
		TrapID:   best.ID,
		TargetID: targetID,
		CampID:   campID,
		Frame:    w.frame,
		Damage:   best.Damage,
		Distance: bestDistance,
	}}, nil
}

// Trap returns one trap of one camp.
func (w *TrapPlacementWarden) Trap(campID, trapID string) (TrapInfo, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	info, exists := w.traps[trapID]
	if !exists || info.CampID != campID {
		return TrapInfo{}, false
	}
	return info, true
}

// Traps returns every trap of one camp ordered by trap identifier.
func (w *TrapPlacementWarden) Traps(campID string) []TrapInfo {
	w.mu.Lock()
	defer w.mu.Unlock()

	ids := w.sortedTrapIDs()
	traps := make([]TrapInfo, 0)
	for _, id := range ids {
		info := w.traps[id]
		if info.CampID == campID {
			traps = append(traps, info)
		}
	}
	return traps
}

// Stats reports camps, active traps, states and frame trigger usage.
func (w *TrapPlacementWarden) Stats() WardenStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	camps := make(map[string]struct{}, len(w.materials))
	for campID := range w.materials {
		camps[campID] = struct{}{}
	}

	stats := WardenStats{
		Frame:             w.frame,
		TriggersThisFrame: w.triggersThisFrame,
	}
	for _, info := range w.traps {
		camps[info.CampID] = struct{}{}
		switch info.State {
		case TrapPlacing, TrapArming, TrapArmed:
			stats.ActiveTraps++
		case TrapTriggered:
			stats.TriggeredTraps++
		case TrapExpired:
			stats.ExpiredTraps++
		}
		if info.State == TrapArmed {
			stats.ArmedTraps++
		}
	}
	stats.Camps = len(camps)
	return stats
}

// Snapshot exports the warden clock, material balances and all traps.
func (w *TrapPlacementWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	materials := make(map[string]int, len(w.materials))
	for campID, balance := range w.materials {
		materials[campID] = balance
	}

	ids := w.sortedTrapIDs()
	traps := make([]TrapInfo, 0, len(ids))
	for _, id := range ids {
		traps = append(traps, w.traps[id])
	}

	data, err := json.Marshal(wardenSnapshot{
		Magic:             snapshotMagic,
		Version:           snapshotVersion,
		Frame:             &w.frame,
		Materials:         &materials,
		Traps:             &traps,
		TriggersThisFrame: &w.triggersThisFrame,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the warden state from a snapshot.
func (w *TrapPlacementWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap wardenSnapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion ||
		snap.Frame == nil || snap.Materials == nil || snap.Traps == nil || snap.TriggersThisFrame == nil {
		return ErrBadSnapshot
	}
	if *snap.Frame < 0 || *snap.TriggersThisFrame < 0 {
		return ErrBadSnapshot
	}

	materials := make(map[string]int, len(*snap.Materials))
	for campID, balance := range *snap.Materials {
		if campID == "" {
			return ErrBadSnapshot
		}
		materials[campID] = balance
	}

	traps := make(map[string]TrapInfo, len(*snap.Traps))
	for _, info := range *snap.Traps {
		if err := validateTrapInfo(info); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := traps[info.ID]; exists {
			return ErrBadSnapshot
		}
		traps[info.ID] = info
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.frame = *snap.Frame
	w.materials = materials
	w.traps = traps
	w.triggersThisFrame = *snap.TriggersThisFrame
	return nil
}

func validateTrapSpec(spec TrapSpec) error {
	if spec.ID == "" || spec.CampID == "" {
		return ErrInvalidTrap
	}
	if spec.Kind < TrapSpike || spec.Kind > TrapGlyph {
		return ErrInvalidTrap
	}
	if math.IsNaN(spec.X) || math.IsInf(spec.X, 0) || math.IsNaN(spec.Y) || math.IsInf(spec.Y, 0) {
		return ErrInvalidTrap
	}
	if math.IsNaN(spec.Radius) || math.IsInf(spec.Radius, 0) || spec.Radius <= 0 {
		return ErrInvalidTrap
	}
	if spec.ArmingFrames < 0 || spec.ExpireFrames < 0 {
		return ErrInvalidTrap
	}
	if spec.Damage <= 0 || spec.Cost < 0 {
		return ErrInvalidTrap
	}
	return nil
}

func validateTrapInfo(info TrapInfo) error {
	if info.ID == "" || info.CampID == "" {
		return ErrInvalidTrap
	}
	if info.Kind < TrapSpike || info.Kind > TrapGlyph {
		return ErrInvalidTrap
	}
	if info.State < TrapPlacing || info.State > TrapExpired {
		return ErrInvalidTrap
	}
	if math.IsNaN(info.X) || math.IsInf(info.X, 0) || math.IsNaN(info.Y) || math.IsInf(info.Y, 0) {
		return ErrInvalidTrap
	}
	if math.IsNaN(info.Radius) || math.IsInf(info.Radius, 0) || info.Radius <= 0 {
		return ErrInvalidTrap
	}
	if info.PlacedFrame < 0 || info.ArmedFrame < 0 || info.ExpireFrame < 0 {
		return ErrInvalidTrap
	}
	if info.ArmedFrame < info.PlacedFrame {
		return ErrInvalidTrap
	}
	if info.ExpireFrame != 0 && info.ExpireFrame < info.ArmedFrame {
		return ErrInvalidTrap
	}
	if info.Damage <= 0 || info.Cost < 0 {
		return ErrInvalidTrap
	}
	return nil
}

func isActiveTrapState(state TrapState) bool {
	return state == TrapPlacing || state == TrapArming || state == TrapArmed
}

func (w *TrapPlacementWarden) materialBalance(campID string) int {
	if balance, exists := w.materials[campID]; exists {
		return balance
	}
	return w.cfg.MaterialPerCamp
}

func (w *TrapPlacementWarden) activeTrapCount(campID string) int {
	count := 0
	for _, info := range w.traps {
		if info.CampID == campID && isActiveTrapState(info.State) {
			count++
		}
	}
	return count
}

func (w *TrapPlacementWarden) sortedTrapIDs() []string {
	ids := make([]string, 0, len(w.traps))
	for id := range w.traps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (w *TrapPlacementWarden) newTrapInfo(spec TrapSpec) TrapInfo {
	info := TrapInfo{
		ID:          spec.ID,
		CampID:      spec.CampID,
		Kind:        spec.Kind,
		X:           spec.X,
		Y:           spec.Y,
		Radius:      spec.Radius,
		State:       TrapArmed,
		PlacedFrame: w.frame,
		ArmedFrame:  w.frame + spec.ArmingFrames,
		Damage:      spec.Damage,
		Cost:        spec.Cost,
	}
	if spec.ArmingFrames > 0 {
		info.State = TrapArming
	}
	if spec.ExpireFrames > 0 {
		info.ExpireFrame = info.ArmedFrame + spec.ExpireFrames
	}
	return info
}
