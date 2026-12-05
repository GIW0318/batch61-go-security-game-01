package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg StabilizationConfig
	mu  sync.Mutex
}

// NewStabilizationWindowPlanner builds an empty planner with the given config.
func NewStabilizationWindowPlanner(cfg StabilizationConfig) *StabilizationWindowPlanner {
	return &StabilizationWindowPlanner{cfg: cfg}
}

// Config returns the geometry the planner was built with.
func (p *StabilizationWindowPlanner) Config() StabilizationConfig {
	return p.cfg
}

// LoadPath validates and stores one complete camera displacement path.
func (p *StabilizationWindowPlanner) LoadPath(samples []CameraSample) error {
	return errNotImplemented
}

// SmoothPath returns the smoothed path derived from the loaded camera path.
func (p *StabilizationWindowPlanner) SmoothPath() ([]PathPoint, error) {
	return nil, errNotImplemented
}

// PlanFrame plans and locks the crop window of one frame.
func (p *StabilizationWindowPlanner) PlanFrame(index int) (WindowPlan, error) {
	return WindowPlan{}, errNotImplemented
}

// Window returns the locked window of one frame.
func (p *StabilizationWindowPlanner) Window(index int) (WindowPlan, bool) {
	return WindowPlan{}, false
}

// Stage returns the planning stage of one frame.
func (p *StabilizationWindowPlanner) Stage(index int) string {
	return ""
}

// LockedCount returns how many frames have been planned.
func (p *StabilizationWindowPlanner) LockedCount() int {
	return 0
}

// PathLen returns the number of loaded path frames.
func (p *StabilizationWindowPlanner) PathLen() int {
	return 0
}

// Stats reports path, smoothing, clamp and lock counters.
func (p *StabilizationWindowPlanner) Stats() StabilizationStats {
	return StabilizationStats{}
}

// Snapshot exports the path, smoothed points and locked windows.
func (p *StabilizationWindowPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole planner state from a snapshot.
func (p *StabilizationWindowPlanner) Restore(data []byte) error {
	return errNotImplemented
}
