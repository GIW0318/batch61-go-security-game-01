package task

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
)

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

	state    MeterState
	exposure float64
	target   float64

	frozen bool

	frameOpen    bool
	frameID      uint64
	frameCut     bool
	frameSamples int
	frameHist    []int

	hasLastFrame bool
	lastFrameID  uint64
	lastHist     []int

	stats MeterStats
}

// NewAutoExposureMeter builds a meter with the supplied configuration.
func NewAutoExposureMeter(cfg ExposureConfig) *AutoExposureMeter {
	buckets := cfg.Buckets
	if buckets < 0 {
		buckets = 0
	}
	return &AutoExposureMeter{
		cfg:       cfg,
		state:     MeterIdle,
		exposure:  clampExposure(cfg, cfg.InitialExposure),
		frameHist: make([]int, buckets),
		lastHist:  nil,
	}
}

// Config returns the limits the meter was built with.
func (m *AutoExposureMeter) Config() ExposureConfig {
	return m.cfg
}

// State reports the current metering state.
func (m *AutoExposureMeter) State() MeterState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// Exposure returns the exposure applied to the current frame.
func (m *AutoExposureMeter) Exposure() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.exposure
}

// Target returns the exposure target computed from the last completed frame.
func (m *AutoExposureMeter) Target() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.target
}

// BeginFrame opens a logical frame. Frame identifiers must increase strictly.
func (m *AutoExposureMeter) BeginFrame(frameID uint64, sceneCut bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.frameOpen {
		return ErrFrameOpen
	}
	if m.hasLastFrame && frameID <= m.lastFrameID {
		return ErrFrameOutOfOrder
	}
	m.frameOpen = true
	m.frameID = frameID
	m.frameCut = sceneCut
	m.frameSamples = 0
	for i := range m.frameHist {
		m.frameHist[i] = 0
	}
	m.hasLastFrame = true
	m.lastFrameID = frameID
	if m.state == MeterIdle {
		m.state = MeterMetering
	}
	return nil
}

// AddSample records one luminance sample for the open frame.
func (m *AutoExposureMeter) AddSample(luma float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.frameOpen {
		return ErrNoFrame
	}
	if math.IsNaN(luma) || luma < 0 || luma > 1 {
		return ErrLumaOutOfRange
	}
	if m.cfg.MaxSamplesPerFrame > 0 && m.frameSamples >= m.cfg.MaxSamplesPerFrame {
		return ErrSampleBudget
	}
	m.frameHist[bucketIndex(m.cfg.Buckets, luma)]++
	m.frameSamples++
	return nil
}

// EndFrame closes the open frame, computes the histogram target and advances
// the exposure toward it.
func (m *AutoExposureMeter) EndFrame() (FrameResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.frameOpen {
		return FrameResult{}, ErrNoFrame
	}
	result := FrameResult{
		FrameID:  m.frameID,
		Samples:  m.frameSamples,
		Target:   m.target,
		Exposure: m.exposure,
		SceneCut: m.frameCut,
		State:    m.state,
	}

	total := 0
	for _, count := range m.frameHist {
		total += count
	}

	if !m.frozen && total > 0 {
		m.target = m.quantileTarget(total)
		clamped := clampExposure(m.cfg, m.target)
		switch {
		case m.frameCut:
			m.exposure = clamped
		default:
			diff := clamped - m.exposure
			if math.Abs(diff) <= m.cfg.StepPerFrame {
				m.exposure = clamped
			} else {
				step := m.cfg.StepPerFrame
				if diff < 0 {
					step = -step
				}
				m.exposure += step
				m.stats.StepCount++
				result.StepLimited = true
			}
		}
		m.exposure = clampExposure(m.cfg, m.exposure)
		if math.Abs(clampExposure(m.cfg, m.target)-m.exposure) <= m.cfg.StableEpsilon {
			m.state = MeterStable
		} else {
			m.state = MeterMetering
		}
	}

	result.Target = m.target
	result.Exposure = m.exposure
	result.State = m.state

	m.lastHist = append(m.lastHist[:0], m.frameHist...)
	m.stats.Frames++
	m.stats.Samples += m.frameSamples
	if m.frameCut {
		m.stats.SceneCuts++
	}

	m.frameOpen = false
	m.frameSamples = 0
	return result, nil
}

// Freeze keeps accumulating histograms without changing the exposure.
func (m *AutoExposureMeter) Freeze() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.frozen {
		return nil
	}
	m.frozen = true
	m.state = MeterFrozen
	m.stats.FreezeCount++
	return nil
}

// Unfreeze resumes exposure adaptation and discards pending samples.
func (m *AutoExposureMeter) Unfreeze() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.frozen {
		return nil
	}
	m.frozen = false
	for i := range m.frameHist {
		m.frameHist[i] = 0
	}
	m.frameSamples = 0
	if m.stats.Frames == 0 {
		m.state = MeterIdle
	} else if math.Abs(clampExposure(m.cfg, m.target)-m.exposure) <= m.cfg.StableEpsilon {
		m.state = MeterStable
	} else {
		m.state = MeterMetering
	}
	return nil
}

// Histogram returns a copy of the last completed frame histogram.
func (m *AutoExposureMeter) Histogram() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastHist == nil {
		return nil
	}
	out := make([]int, len(m.lastHist))
	copy(out, m.lastHist)
	return out
}

// Stats reports cumulative frame, sample and adaptation counters.
func (m *AutoExposureMeter) Stats() MeterStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

type meterSnapshot struct {
	Exposure     float64    `json:"exposure"`
	Target       float64    `json:"target"`
	State        MeterState `json:"state"`
	Frozen       bool       `json:"frozen"`
	HasLastFrame bool       `json:"has_last_frame"`
	LastFrameID  uint64     `json:"last_frame_id"`
	Histogram    []int      `json:"histogram"`
	Stats        MeterStats `json:"stats"`
}

// Snapshot exports exposure, target, state, frame cursor and counters.
func (m *AutoExposureMeter) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := meterSnapshot{
		Exposure:     m.exposure,
		Target:       m.target,
		State:        m.state,
		Frozen:       m.frozen,
		HasLastFrame: m.hasLastFrame,
		LastFrameID:  m.lastFrameID,
		Histogram:    append([]int(nil), m.lastHist...),
		Stats:        m.stats,
	}
	return json.Marshal(snap)
}

// Restore replaces the metering state from a snapshot.
func (m *AutoExposureMeter) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var snap meterSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	switch snap.State {
	case MeterIdle, MeterMetering, MeterStable, MeterFrozen:
	default:
		return ErrBadSnapshot
	}
	if math.IsNaN(snap.Exposure) || math.IsInf(snap.Exposure, 0) ||
		math.IsNaN(snap.Target) || math.IsInf(snap.Target, 0) {
		return ErrBadSnapshot
	}
	if snap.Histogram != nil && len(snap.Histogram) != m.cfg.Buckets {
		return ErrBadSnapshot
	}
	for _, count := range snap.Histogram {
		if count < 0 {
			return ErrBadSnapshot
		}
	}

	m.exposure = snap.Exposure
	m.target = snap.Target
	m.state = snap.State
	m.frozen = snap.Frozen
	m.hasLastFrame = snap.HasLastFrame
	m.lastFrameID = snap.LastFrameID
	m.lastHist = append(m.lastHist[:0], snap.Histogram...)
	m.stats = snap.Stats
	m.frameOpen = false
	m.frameSamples = 0
	for i := range m.frameHist {
		m.frameHist[i] = 0
	}
	return nil
}

// bucketIndex maps a luma in [0,1] to its histogram bucket. Luma 1.0 falls
// into the last bucket.
func bucketIndex(buckets int, luma float64) int {
	if buckets <= 0 {
		return 0
	}
	idx := int(luma * float64(buckets))
	if idx >= buckets {
		idx = buckets - 1
	}
	if idx < 0 {
		idx = 0
	}
	return idx
}

// quantileTarget derives the exposure target from the current frame histogram:
// the first bucket whose cumulative count reaches quantile*total wins, and the
// target exposure is the reference luma divided by that bucket's center luma.
func (m *AutoExposureMeter) quantileTarget(total int) float64 {
	threshold := m.cfg.TargetQuantile * float64(total)
	cumulative := 0
	bucket := 0
	for i, count := range m.frameHist {
		cumulative += count
		if float64(cumulative) >= threshold {
			bucket = i
			break
		}
	}
	center := (float64(bucket) + 0.5) / float64(m.cfg.Buckets)
	if center <= 0 {
		center = 0.5 / float64(m.cfg.Buckets)
	}
	return m.cfg.ReferenceLuma / center
}

func clampExposure(cfg ExposureConfig, value float64) float64 {
	if value < cfg.MinExposure {
		return cfg.MinExposure
	}
	if value > cfg.MaxExposure {
		return cfg.MaxExposure
	}
	return value
}
