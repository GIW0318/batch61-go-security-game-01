package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while metering frames and adapting the exposure value.
var (
	ErrInvalidConfig   = errors.New("invalid exposure config")
	ErrFrameOpen       = errors.New("frame already open")
	ErrFrameOutOfOrder = errors.New("frame id out of order")
	ErrNoFrame         = errors.New("no frame open")
	ErrLumaOutOfRange  = errors.New("luma sample out of range")
	ErrSampleBudget    = errors.New("frame sample budget exhausted")
	ErrBadSnapshot     = errors.New("malformed exposure snapshot")
)

// MeterState is the metering state of the exposure meter.
type MeterState string

const (
	MeterIdle     MeterState = "idle"
	MeterMetering MeterState = "metering"
	MeterStable   MeterState = "stable"
	MeterFrozen   MeterState = "frozen"
)

// ExposureConfig carries the histogram width, quantile target, exposure bounds
// and the per-frame adaptation step.
type ExposureConfig struct {
	Buckets            int
	TargetQuantile     float64
	ReferenceLuma      float64
	MinExposure        float64
	MaxExposure        float64
	StepPerFrame       float64
	InitialExposure    float64
	MaxSamplesPerFrame int
	StableEpsilon      float64
}

// FrameResult reports what one completed logical frame produced.
type FrameResult struct {
	FrameID     uint64
	Samples     int
	Target      float64
	Exposure    float64
	SceneCut    bool
	StepLimited bool
	State       MeterState
}

// MeterStats reports cumulative metering counters.
type MeterStats struct {
	Frames      int
	Samples     int
	SceneCuts   int
	FreezeCount int
	StepCount   int
}

// AutoExposureMeter owns the luminance histogram and the exposure adaptation
// state for one camera.
type AutoExposureMeter struct {
	cfg ExposureConfig
	mu  sync.Mutex
}

// NewAutoExposureMeter builds a meter with the supplied configuration.
func NewAutoExposureMeter(cfg ExposureConfig) *AutoExposureMeter {
	return &AutoExposureMeter{cfg: cfg}
}

// Config returns the limits the meter was built with.
func (m *AutoExposureMeter) Config() ExposureConfig {
	return m.cfg
}

// State reports the current metering state.
func (m *AutoExposureMeter) State() MeterState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ""
}

// Exposure returns the exposure applied to the current frame.
func (m *AutoExposureMeter) Exposure() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return 0
}

// Target returns the exposure target computed from the last completed frame.
func (m *AutoExposureMeter) Target() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return 0
}

// BeginFrame opens a logical frame. Frame identifiers must increase strictly.
func (m *AutoExposureMeter) BeginFrame(frameID uint64, sceneCut bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// AddSample records one luminance sample for the open frame.
func (m *AutoExposureMeter) AddSample(luma float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// EndFrame closes the open frame, computes the histogram target and advances
// the exposure toward it.
func (m *AutoExposureMeter) EndFrame() (FrameResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return FrameResult{}, errNotImplemented
}

// Freeze keeps accumulating histograms without changing the exposure.
func (m *AutoExposureMeter) Freeze() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// Unfreeze resumes exposure adaptation and discards pending samples.
func (m *AutoExposureMeter) Unfreeze() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// Histogram returns a copy of the last completed frame histogram.
func (m *AutoExposureMeter) Histogram() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return nil
}

// Stats reports cumulative frame, sample and adaptation counters.
func (m *AutoExposureMeter) Stats() MeterStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return MeterStats{}
}

// Snapshot exports exposure, target, state, frame cursor and counters.
func (m *AutoExposureMeter) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return nil, errNotImplemented
}

// Restore replaces the metering state from a snapshot.
func (m *AutoExposureMeter) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}
