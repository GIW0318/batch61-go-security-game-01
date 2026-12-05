package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while configuring regions, fronts and snapshots.
var (
	ErrInvalidConfig  = errors.New("invalid weather config")
	ErrInvalidRegion  = errors.New("invalid region")
	ErrRegionExists   = errors.New("region already exists")
	ErrRegionNotFound = errors.New("region not found")
	ErrInvalidFront   = errors.New("invalid weather front")
	ErrFrontActive    = errors.New("a weather front is already active")
	ErrNoFront        = errors.New("no active weather front")
	ErrRegionLimit    = errors.New("weather route exceeds the active region limit")
	ErrBadSnapshot    = errors.New("malformed weather snapshot")
)

// WeatherKind identifies one weather state.
type WeatherKind string

const (
	WeatherClear WeatherKind = "clear"
	WeatherRain  WeatherKind = "rain"
	WeatherStorm WeatherKind = "storm"
	WeatherFog   WeatherKind = "fog"
	WeatherHeat  WeatherKind = "heat"
)

// WeatherModifier is the gameplay correction carried by one weather kind.
type WeatherModifier struct {
	Kind        WeatherKind
	MoveScale   float64
	VisionScale float64
}

// WeightedModifier is one weather correction at a given weight.
type WeightedModifier struct {
	Kind   WeatherKind
	Weight float64
}

// RegionWeather is the current weather view of one region.
type RegionWeather struct {
	RegionID  string
	Base      WeatherKind
	Modifiers []WeightedModifier
}

// FrontState is the public view of the active weather front.
type FrontState struct {
	Kind     WeatherKind
	Route    []string
	Elapsed  int
	Position int
	Active   bool
}

// WeatherFrame summarizes one advanced frame.
type WeatherFrame struct {
	Frame   int
	Front   FrontState
	Regions []RegionWeather
}

// WeatherStats reports the scheduler occupancy.
type WeatherStats struct {
	Regions        int
	Frame          int
	Active         bool
	OverlapRegions int
	ModifierCount  int
}

// WeatherConfig carries the transition, tail and route bounds.
type WeatherConfig struct {
	TransitionFrames int
	TailFrames       int
	FramesPerRegion  int
	MaxActiveRegions int
}

// valid reports whether the transition, tail and route bounds are usable.
func (cfg WeatherConfig) valid() bool {
	return cfg.TransitionFrames > 0 &&
		cfg.TailFrames > 0 &&
		cfg.FramesPerRegion > 0 &&
		cfg.MaxActiveRegions > 0 &&
		cfg.TransitionFrames <= cfg.FramesPerRegion
}

// modifierTable is the fixed correction table indexed by weather kind.
var modifierTable = map[WeatherKind]WeatherModifier{
	WeatherClear: {Kind: WeatherClear, MoveScale: 1, VisionScale: 1},
	WeatherRain:  {Kind: WeatherRain, MoveScale: 0.85, VisionScale: 0.8},
	WeatherStorm: {Kind: WeatherStorm, MoveScale: 0.7, VisionScale: 0.6},
	WeatherFog:   {Kind: WeatherFog, MoveScale: 0.9, VisionScale: 0.5},
	WeatherHeat:  {Kind: WeatherHeat, MoveScale: 0.8, VisionScale: 0.9},
}

func knownWeather(kind WeatherKind) bool {
	_, ok := modifierTable[kind]
	return ok
}

type regionEntry struct {
	id   string
	base WeatherKind
}

type frontState struct {
	kind    WeatherKind
	route   []string
	elapsed int
}

// WeatherFrontScheduler owns regions, one moving weather front and the
// per-region weighted modifiers. All modifier weights are derived from the
// current elapsed frame and the route, so queries never depend on call order.
type WeatherFrontScheduler struct {
	cfg     WeatherConfig
	mu      sync.Mutex
	regions []regionEntry
	index   map[string]int
	frame   int
	front   *frontState
}

// NewWeatherFrontScheduler builds an empty scheduler with the given bounds.
func NewWeatherFrontScheduler(cfg WeatherConfig) *WeatherFrontScheduler {
	return &WeatherFrontScheduler{cfg: cfg, index: map[string]int{}}
}

// Config returns the bounds the scheduler was built with.
func (s *WeatherFrontScheduler) Config() WeatherConfig {
	return s.cfg
}

// AddRegion registers one region and its base weather.
func (s *WeatherFrontScheduler) AddRegion(regionID string, base WeatherKind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if regionID == "" || !knownWeather(base) {
		return ErrInvalidRegion
	}
	if _, ok := s.index[regionID]; ok {
		return ErrRegionExists
	}
	s.index[regionID] = len(s.regions)
	s.regions = append(s.regions, regionEntry{id: regionID, base: base})
	return nil
}

// StartFront starts one weather front along the given region route.
func (s *WeatherFrontScheduler) StartFront(kind WeatherKind, route []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.valid() {
		return ErrInvalidConfig
	}
	if s.front != nil {
		return ErrFrontActive
	}
	if len(route) == 0 {
		return ErrInvalidFront
	}
	for _, regionID := range route {
		if _, ok := s.index[regionID]; !ok {
			return ErrRegionNotFound
		}
	}
	if !knownWeather(kind) {
		return ErrInvalidFront
	}
	if len(route) > s.cfg.MaxActiveRegions {
		return ErrRegionLimit
	}
	s.front = &frontState{
		kind:  kind,
		route: append([]string(nil), route...),
	}
	return nil
}

// Advance moves the front by one frame and recomputes region weights.
func (s *WeatherFrontScheduler) Advance() (WeatherFrame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.cfg.valid() {
		return WeatherFrame{}, ErrInvalidConfig
	}
	if s.front == nil {
		return WeatherFrame{}, ErrNoFront
	}
	s.frame++
	s.front.elapsed++
	lifetime := len(s.front.route)*s.cfg.FramesPerRegion + s.cfg.TailFrames
	if s.front.elapsed >= lifetime {
		s.front = nil
	}
	return s.buildFrameLocked(), nil
}

// Region returns the current weather view of one region.
func (s *WeatherFrontScheduler) Region(regionID string) (RegionWeather, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx, ok := s.index[regionID]
	if !ok {
		return RegionWeather{}, false
	}
	return s.regionViewLocked(s.regions[idx]), true
}

// Front returns the active front, if any.
func (s *WeatherFrontScheduler) Front() (FrontState, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.front == nil {
		return FrontState{}, false
	}
	return s.frontStateLocked(), true
}

// Modifier returns the built-in correction of one weather kind.
func (s *WeatherFrontScheduler) Modifier(kind WeatherKind) (WeatherModifier, bool) {
	mod, ok := modifierTable[kind]
	return mod, ok
}

// Stats reports regions, frame, active front and overlap counts.
func (s *WeatherFrontScheduler) Stats() WeatherStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := WeatherStats{
		Regions: len(s.regions),
		Frame:   s.frame,
		Active:  s.front != nil,
	}
	for _, reg := range s.regions {
		mods := s.regionViewLocked(reg).Modifiers
		stats.ModifierCount += len(mods)
		if len(mods) > 1 {
			stats.OverlapRegions++
		}
	}
	return stats
}

// Reset clears the frame and the active front while keeping regions.
func (s *WeatherFrontScheduler) Reset() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.front = nil
	s.frame = 0
	return nil
}

func (s *WeatherFrontScheduler) buildFrameLocked() WeatherFrame {
	frame := WeatherFrame{
		Frame:   s.frame,
		Regions: make([]RegionWeather, 0, len(s.regions)),
	}
	for _, reg := range s.regions {
		frame.Regions = append(frame.Regions, s.regionViewLocked(reg))
	}
	if s.front != nil {
		frame.Front = s.frontStateLocked()
	}
	return frame
}

func (s *WeatherFrontScheduler) frontStateLocked() FrontState {
	position := s.front.elapsed / s.cfg.FramesPerRegion
	if last := len(s.front.route) - 1; position > last {
		position = last
	}
	return FrontState{
		Kind:     s.front.kind,
		Route:    append([]string(nil), s.front.route...),
		Elapsed:  s.front.elapsed,
		Position: position,
		Active:   true,
	}
}

// latestSlotLocked returns the most recent route slot carrying regionID whose
// arrival has already happened. Earlier passes are ignored so a repeated
// region never keeps residual weights from a previous pass.
func (s *WeatherFrontScheduler) latestSlotLocked(regionID string) int {
	slot := -1
	for i, id := range s.front.route {
		if id == regionID && i*s.cfg.FramesPerRegion < s.front.elapsed {
			slot = i
		}
	}
	return slot
}

// regionViewLocked derives the modifiers of one region purely from elapsed.
func (s *WeatherFrontScheduler) regionViewLocked(reg regionEntry) RegionWeather {
	view := RegionWeather{RegionID: reg.id, Base: reg.base}
	baseOnly := []WeightedModifier{{Kind: reg.base, Weight: 1}}
	if s.front == nil {
		view.Modifiers = baseOnly
		return view
	}
	slot := s.latestSlotLocked(reg.id)
	if slot < 0 {
		view.Modifiers = baseOnly
		return view
	}
	local := s.front.elapsed - slot*s.cfg.FramesPerRegion
	newKind := s.front.kind
	switch {
	case local < s.cfg.TransitionFrames:
		frontWeight := float64(local) / float64(s.cfg.TransitionFrames)
		view.Modifiers = blendModifiers(reg.base, newKind, frontWeight)
	case local <= s.cfg.FramesPerRegion:
		view.Modifiers = []WeightedModifier{{Kind: newKind, Weight: 1}}
	default:
		decay := local - s.cfg.FramesPerRegion
		if decay >= s.cfg.TailFrames {
			view.Modifiers = baseOnly
			return view
		}
		frontWeight := 1 - float64(decay)/float64(s.cfg.TailFrames)
		view.Modifiers = blendModifiers(reg.base, newKind, frontWeight)
	}
	return view
}

// blendModifiers layers the front correction over the base correction. When
// both kinds are identical a single full-weight modifier is emitted.
func blendModifiers(base, front WeatherKind, frontWeight float64) []WeightedModifier {
	if base == front {
		return []WeightedModifier{{Kind: base, Weight: 1}}
	}
	return []WeightedModifier{
		{Kind: base, Weight: 1 - frontWeight},
		{Kind: front, Weight: frontWeight},
	}
}

type snapshotRegion struct {
	ID   string      `json:"id"`
	Base WeatherKind `json:"base"`
}

type snapshotFront struct {
	Kind     WeatherKind `json:"kind"`
	Route    []string    `json:"route"`
	Elapsed  int         `json:"elapsed"`
	Position int         `json:"position"`
	Active   bool        `json:"active"`
}

type snapshotFormat struct {
	Version int              `json:"version"`
	Config  WeatherConfig    `json:"config"`
	Frame   int              `json:"frame"`
	Regions []snapshotRegion `json:"regions"`
	Front   *snapshotFront   `json:"front,omitempty"`
}

// Snapshot exports regions, base weather and the full front state.
func (s *WeatherFrontScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := snapshotFormat{
		Version: 1,
		Config:  s.cfg,
		Frame:   s.frame,
		Regions: make([]snapshotRegion, 0, len(s.regions)),
	}
	for _, reg := range s.regions {
		payload.Regions = append(payload.Regions, snapshotRegion{ID: reg.id, Base: reg.base})
	}
	if s.front != nil {
		state := s.frontStateLocked()
		payload.Front = &snapshotFront{
			Kind:     state.Kind,
			Route:    state.Route,
			Elapsed:  state.Elapsed,
			Position: state.Position,
			Active:   state.Active,
		}
	}
	return json.Marshal(payload)
}

// Restore replaces the scheduler state from a snapshot.
func (s *WeatherFrontScheduler) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotFormat
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != 1 || payload.Config != s.cfg || payload.Frame < 0 {
		return ErrBadSnapshot
	}
	regions := make([]regionEntry, 0, len(payload.Regions))
	index := map[string]int{}
	for _, reg := range payload.Regions {
		if reg.ID == "" || !knownWeather(reg.Base) {
			return ErrBadSnapshot
		}
		if _, dup := index[reg.ID]; dup {
			return ErrBadSnapshot
		}
		index[reg.ID] = len(regions)
		regions = append(regions, regionEntry{id: reg.ID, base: reg.Base})
	}
	var front *frontState
	if payload.Front != nil {
		f := payload.Front
		if !f.Active || !knownWeather(f.Kind) || len(f.Route) == 0 ||
			len(f.Route) > s.cfg.MaxActiveRegions || f.Elapsed < 0 {
			return ErrBadSnapshot
		}
		for _, regionID := range f.Route {
			if _, ok := index[regionID]; !ok {
				return ErrBadSnapshot
			}
		}
		lifetime := len(f.Route)*s.cfg.FramesPerRegion + s.cfg.TailFrames
		if f.Elapsed >= lifetime {
			return ErrBadSnapshot
		}
		position := f.Elapsed / s.cfg.FramesPerRegion
		if last := len(f.Route) - 1; position > last {
			position = last
		}
		if f.Position != position {
			return ErrBadSnapshot
		}
		front = &frontState{
			kind:    f.Kind,
			route:   append([]string(nil), f.Route...),
			elapsed: f.Elapsed,
		}
	}
	s.regions = regions
	s.index = index
	s.frame = payload.Frame
	s.front = front
	return nil
}
