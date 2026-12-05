package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while loading a camera path and planning crop windows.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrNoPath         = errors.New("camera path not loaded")
	ErrPathBudget     = errors.New("camera path budget exhausted")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrFrameLocked    = errors.New("frame already locked")
	ErrBadSnapshot    = errors.New("malformed stabilization snapshot")
)

// Window planning stages reported for one frame.
const (
	WindowStatePending   = "未锁定"
	WindowStateSmoothing = "平滑中"
	WindowStateClamped   = "边界收缩"
	WindowStateLocked    = "锁定"
)

// StabilizationConfig carries the frame geometry, the crop window geometry and
// the smoothing radius.
type StabilizationConfig struct {
	FrameWidth    int
	FrameHeight   int
	WindowWidth   int
	WindowHeight  int
	WindowRadius  int
	MaxPathFrames int
}

// CameraSample is one frame of camera displacement.
type CameraSample struct {
	Frame int
	DX    int
	DY    int
}

// PathPoint is one raw and smoothed camera path point.
type PathPoint struct {
	Frame   int
	RawX    int
	RawY    int
	SmoothX int
	SmoothY int
}

// WindowPlan is one locked crop window.
type WindowPlan struct {
	Frame         int
	CenterX       int
	CenterY       int
	Width         int
	Height        int
	CompensationX int
	CompensationY int
	Clamped       bool
	State         string
}

// StabilizationStats reports path and plan counters.
type StabilizationStats struct {
	PathFrames    int
	SmoothFrames  int
	PlannedFrames int
	ClampedFrames int
	LockedFrames  int
}

// StabilizationWindowPlanner owns the raw camera path, the smoothed path and
// the locked crop windows.
type StabilizationWindowPlanner struct {
	cfg      StabilizationConfig
	mu       sync.Mutex
	loaded   bool
	samples  []CameraSample
	raw      []PathPoint
	smoothed []PathPoint
	windows  []WindowPlan
}

// snapshotPayload is the serialized form of a planner state.
type snapshotPayload struct {
	Config   StabilizationConfig
	Samples  []CameraSample
	Raw      []PathPoint
	Smoothed []PathPoint
	Windows  []WindowPlan
}

// NewStabilizationWindowPlanner builds an empty planner with the given config.
func NewStabilizationWindowPlanner(cfg StabilizationConfig) *StabilizationWindowPlanner {
	return &StabilizationWindowPlanner{cfg: cfg}
}

// Config returns the geometry the planner was built with.
func (p *StabilizationWindowPlanner) Config() StabilizationConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// validateConfig checks the frame and window geometry.
func (p *StabilizationWindowPlanner) validateConfig() error {
	cfg := p.cfg
	if cfg.FrameWidth <= 0 || cfg.FrameHeight <= 0 ||
		cfg.WindowWidth <= 0 || cfg.WindowHeight <= 0 {
		return ErrInvalidRequest
	}
	if cfg.WindowWidth > cfg.FrameWidth || cfg.WindowHeight > cfg.FrameHeight {
		return ErrInvalidRequest
	}
	if cfg.WindowRadius < 0 {
		return ErrInvalidRequest
	}
	return nil
}

// buildRawPath accumulates the per-frame camera displacements starting from the
// origin at frame zero.
func buildRawPath(samples []CameraSample) []PathPoint {
	raw := make([]PathPoint, len(samples))
	x, y := 0, 0
	for i, sample := range samples {
		x += sample.DX
		y += sample.DY
		raw[i] = PathPoint{Frame: sample.Frame, RawX: x, RawY: y}
	}
	return raw
}

// smoothRawPath averages the raw positions inside the radius window of every
// frame using only frames that actually exist at the sequence ends.
func smoothRawPath(raw []PathPoint, radius int) []PathPoint {
	smoothed := make([]PathPoint, len(raw))
	for i := range raw {
		lo := i - radius
		if lo < 0 {
			lo = 0
		}
		hi := i + radius
		if hi > len(raw)-1 {
			hi = len(raw) - 1
		}
		sumX, sumY := 0, 0
		for j := lo; j <= hi; j++ {
			sumX += raw[j].RawX
			sumY += raw[j].RawY
		}
		count := hi - lo + 1
		smoothed[i] = PathPoint{
			Frame:   raw[i].Frame,
			RawX:    raw[i].RawX,
			RawY:    raw[i].RawY,
			SmoothX: sumX / count,
			SmoothY: sumY / count,
		}
	}
	return smoothed
}

// LoadPath validates and stores one complete camera displacement path.
func (p *StabilizationWindowPlanner) LoadPath(samples []CameraSample) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := p.validateConfig(); err != nil {
		return err
	}
	if len(samples) == 0 {
		return ErrInvalidRequest
	}
	for i, sample := range samples {
		if sample.Frame != i {
			return ErrInvalidRequest
		}
	}
	if p.cfg.MaxPathFrames > 0 && len(samples) > p.cfg.MaxPathFrames {
		return ErrPathBudget
	}

	// Build the replacement state fully before committing so a rejected path
	// never disturbs an already loaded one.
	storedSamples := append([]CameraSample(nil), samples...)
	raw := buildRawPath(storedSamples)
	smoothed := smoothRawPath(raw, p.cfg.WindowRadius)

	p.loaded = true
	p.samples = storedSamples
	p.raw = raw
	p.smoothed = smoothed
	p.windows = nil
	return nil
}

// SmoothPath returns the smoothed path derived from the loaded camera path.
func (p *StabilizationWindowPlanner) SmoothPath() ([]PathPoint, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.loaded {
		return nil, ErrNoPath
	}
	return append([]PathPoint(nil), p.smoothed...), nil
}

// clampCompensation shrinks one compensation axis to the movable margin and
// reports whether the value had to be clamped. Each frame is clamped on its
// own: no overflow from a previous frame carries into this one.
func clampCompensation(comp, margin int) (int, bool) {
	if comp > margin {
		return margin, true
	}
	if comp < -margin {
		return -margin, true
	}
	return comp, false
}

// PlanFrame plans and locks the crop window of one frame.
func (p *StabilizationWindowPlanner) PlanFrame(index int) (WindowPlan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if !p.loaded {
		return WindowPlan{}, ErrNoPath
	}
	if index < 0 || index >= len(p.smoothed) {
		return WindowPlan{}, ErrInvalidRequest
	}
	if index != len(p.windows) {
		if index < len(p.windows) {
			return WindowPlan{}, ErrFrameLocked
		}
		return WindowPlan{}, ErrFrameOrder
	}

	point := p.smoothed[index]
	compX := point.SmoothX - point.RawX
	compY := point.SmoothY - point.RawY

	marginX := (p.cfg.FrameWidth - p.cfg.WindowWidth) / 2
	marginY := (p.cfg.FrameHeight - p.cfg.WindowHeight) / 2

	compX, clampedX := clampCompensation(compX, marginX)
	compY, clampedY := clampCompensation(compY, marginY)
	clamped := clampedX || clampedY

	baseCenterX := p.cfg.FrameWidth / 2
	baseCenterY := p.cfg.FrameHeight / 2
	plan := WindowPlan{
		Frame:         index,
		CenterX:       baseCenterX + compX,
		CenterY:       baseCenterY + compY,
		Width:         p.cfg.WindowWidth,
		Height:        p.cfg.WindowHeight,
		CompensationX: compX,
		CompensationY: compY,
		Clamped:       clamped,
		State:         WindowStateLocked,
	}
	if clamped {
		plan.State = WindowStateClamped
	}

	p.windows = append(p.windows, plan)
	return plan, nil
}

// Window returns the locked window of one frame.
func (p *StabilizationWindowPlanner) Window(index int) (WindowPlan, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if index < 0 || index >= len(p.windows) {
		return WindowPlan{}, false
	}
	return p.windows[index], true
}

// Stage returns the planning stage of one frame.
func (p *StabilizationWindowPlanner) Stage(index int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.loaded || index < 0 || index >= len(p.smoothed) {
		return ""
	}
	if index < len(p.windows) {
		return p.windows[index].State
	}
	return WindowStatePending
}

// LockedCount returns how many frames have been planned.
func (p *StabilizationWindowPlanner) LockedCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.windows)
}

// PathLen returns the number of loaded path frames.
func (p *StabilizationWindowPlanner) PathLen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.smoothed)
}

// Stats reports path, smoothing, clamp and lock counters.
func (p *StabilizationWindowPlanner) Stats() StabilizationStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := StabilizationStats{
		PathFrames:    len(p.smoothed),
		SmoothFrames:  len(p.smoothed),
		PlannedFrames: len(p.windows),
		LockedFrames:  len(p.windows),
	}
	for _, plan := range p.windows {
		if plan.Clamped {
			stats.ClampedFrames++
		}
	}
	return stats
}

// Snapshot exports the path, smoothed points and locked windows.
func (p *StabilizationWindowPlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	payload := snapshotPayload{
		Config:   p.cfg,
		Samples:  append([]CameraSample(nil), p.samples...),
		Raw:      append([]PathPoint(nil), p.raw...),
		Smoothed: append([]PathPoint(nil), p.smoothed...),
		Windows:  append([]WindowPlan(nil), p.windows...),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole planner state from a snapshot.
func (p *StabilizationWindowPlanner) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if len(payload.Smoothed) == 0 || len(payload.Samples) != len(payload.Smoothed) ||
		len(payload.Raw) != len(payload.Smoothed) || len(payload.Windows) > len(payload.Smoothed) {
		return ErrBadSnapshot
	}
	for i, sample := range payload.Samples {
		if sample.Frame != i {
			return ErrBadSnapshot
		}
	}
	for i, plan := range payload.Windows {
		if plan.Frame != i {
			return ErrBadSnapshot
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	p.cfg = payload.Config
	p.loaded = true
	p.samples = append([]CameraSample(nil), payload.Samples...)
	p.raw = append([]PathPoint(nil), payload.Raw...)
	p.smoothed = append([]PathPoint(nil), payload.Smoothed...)
	p.windows = append([]WindowPlan(nil), payload.Windows...)
	return nil
}
