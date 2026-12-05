package task

import (
	"encoding/json"
	"errors"
	"math"
	"sync"
)

const maxInt = int(^uint(0) >> 1)

const snapshotMagic = "gsb-screen-reflection-marcher-1"

// Errors reported while resolving screen space reflection rays.
var (
	ErrInvalidRequest  = errors.New("invalid reflection request")
	ErrInvalidSize     = errors.New("invalid buffer size")
	ErrFrameOpen       = errors.New("reflection frame already open")
	ErrFrameOutOfOrder = errors.New("reflection frame id out of order")
	ErrNoFrame         = errors.New("no reflection frame open")
	ErrOutOfBounds     = errors.New("depth sample out of bounds")
	ErrDepthOutOfRange = errors.New("depth sample out of range")
	ErrStepBudget      = errors.New("reflection step budget exhausted")
	ErrBadSnapshot     = errors.New("malformed reflection snapshot")
)

// ReflectionConfig carries the depth buffer dimensions and the marching budget.
type ReflectionConfig struct {
	Width              int
	Height             int
	MaxSteps           int
	StepSize           float64
	ThicknessLimit     float64
	EdgeFadePixels     float64
	StepBudgetPerFrame int
	FarDepth           float64
	NearDepth          float64
}

// ReflectionRequest describes one reflection ray to be marched.
type ReflectionRequest struct {
	ID         uint64
	OriginX    float64
	OriginY    float64
	DirX       float64
	DirY       float64
	StartDepth float64
	DepthStep  float64
}

// ReflectionHit is the settled outcome of one reflection request.
type ReflectionHit struct {
	ID       uint64
	Hit      bool
	Steps    int
	X        float64
	Y        float64
	Depth    float64
	Fade     float64
	Fallback bool
}

// ReflectionStats reports cumulative request and step counters.
type ReflectionStats struct {
	Requests  int
	Hits      int
	Misses    int
	StepsUsed int
	Fallbacks int
}

type reflectionSnapshot struct {
	Magic          string                   `json:"magic"`
	Width          int                      `json:"width"`
	Height         int                      `json:"height"`
	Depths         []float64                `json:"depths"`
	FrameOpen      bool                     `json:"frame_open"`
	FrameID        uint64                   `json:"frame_id"`
	LastFrameID    uint64                   `json:"last_frame_id"`
	HasFrameCursor bool                     `json:"has_frame_cursor"`
	StepsThisFrame int                      `json:"steps_this_frame"`
	Stats          ReflectionStats          `json:"stats"`
	Results        map[uint64]ReflectionHit `json:"results"`
}

// ScreenReflectionMarcher owns the depth buffer, the per-frame step budget and
// the settled reflection results.
type ScreenReflectionMarcher struct {
	cfg            ReflectionConfig
	mu             sync.Mutex
	depth          []float64
	lastFrameID    uint64
	hasFrameCursor bool
	frameOpen      bool
	frameID        uint64
	stepsThisFrame int
	stats          ReflectionStats
	results        map[uint64]ReflectionHit
}

// NewScreenReflectionMarcher builds a marcher with the supplied configuration.
func NewScreenReflectionMarcher(cfg ReflectionConfig) *ScreenReflectionMarcher {
	m := &ScreenReflectionMarcher{
		cfg:     cfg,
		results: make(map[uint64]ReflectionHit),
	}
	m.allocateDepthLocked(cfg.FarDepth)
	return m
}

// Config returns the dimensions and budgets the marcher was built with.
func (m *ScreenReflectionMarcher) Config() ReflectionConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// BeginFrame opens one logical frame and resets its step budget.
func (m *ScreenReflectionMarcher) BeginFrame(frameID uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.frameOpen {
		return ErrFrameOpen
	}
	if m.hasFrameCursor && frameID <= m.lastFrameID {
		return ErrFrameOutOfOrder
	}

	m.frameOpen = true
	m.frameID = frameID
	m.lastFrameID = frameID
	m.hasFrameCursor = true
	m.stepsThisFrame = 0
	return nil
}

// EndFrame closes the current logical frame.
func (m *ScreenReflectionMarcher) EndFrame() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.frameOpen {
		return ErrNoFrame
	}
	m.frameOpen = false
	return nil
}

// Resize rebuilds the depth buffer with the given dimensions.
func (m *ScreenReflectionMarcher) Resize(width, height int) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if width <= 0 || height <= 0 || width > maxInt/height {
		return ErrInvalidSize
	}

	m.cfg.Width = width
	m.cfg.Height = height
	m.allocateDepthLocked(m.cfg.FarDepth)
	return nil
}

// SetDepth writes one depth sample.
func (m *ScreenReflectionMarcher) SetDepth(x, y int, depth float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if x < 0 || y < 0 || x >= m.cfg.Width || y >= m.cfg.Height {
		return ErrOutOfBounds
	}
	if math.IsNaN(depth) || depth < m.cfg.NearDepth || depth > m.cfg.FarDepth {
		return ErrDepthOutOfRange
	}

	m.depth[y*m.cfg.Width+x] = depth
	return nil
}

// DepthAt reads one depth sample; unwritten samples report the far depth.
func (m *ScreenReflectionMarcher) DepthAt(x, y int) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if x < 0 || y < 0 || x >= m.cfg.Width || y >= m.cfg.Height {
		return 0, false
	}
	return m.depth[y*m.cfg.Width+x], true
}

// Trace marches one reflection request and records its settled result.
func (m *ScreenReflectionMarcher) Trace(req ReflectionRequest) (ReflectionHit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if !m.frameOpen {
		return ReflectionHit{}, ErrNoFrame
	}
	if req.ID == 0 || (req.DirX == 0 && req.DirY == 0) {
		return ReflectionHit{}, ErrInvalidRequest
	}
	if settled, ok := m.results[req.ID]; ok {
		return settled, nil
	}

	outcome := m.marchLocked(req)
	remainingBudget := m.cfg.StepBudgetPerFrame - m.stepsThisFrame
	if remainingBudget < 0 || outcome.Steps > remainingBudget {
		return ReflectionHit{}, ErrStepBudget
	}

	outcome.ID = req.ID
	m.stepsThisFrame += outcome.Steps
	m.stats.Requests++
	m.stats.StepsUsed += outcome.Steps
	if outcome.Hit {
		m.stats.Hits++
	} else {
		m.stats.Misses++
		m.stats.Fallbacks++
	}
	m.results[req.ID] = outcome
	return outcome, nil
}

// Result returns the settled result of one request identifier.
func (m *ScreenReflectionMarcher) Result(id uint64) (ReflectionHit, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	hit, ok := m.results[id]
	return hit, ok
}

// Stats reports cumulative request, hit and step counters.
func (m *ScreenReflectionMarcher) Stats() ReflectionStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// ClearDepth restores every depth sample to the far depth.
func (m *ScreenReflectionMarcher) ClearDepth() {
	m.mu.Lock()
	defer m.mu.Unlock()

	for i := range m.depth {
		m.depth[i] = m.cfg.FarDepth
	}
}

// Snapshot exports the depth buffer, frame cursor, counters and results.
func (m *ScreenReflectionMarcher) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	snap := reflectionSnapshot{
		Magic:          snapshotMagic,
		Width:          m.cfg.Width,
		Height:         m.cfg.Height,
		Depths:         append([]float64(nil), m.depth...),
		FrameOpen:      m.frameOpen,
		FrameID:        m.frameID,
		LastFrameID:    m.lastFrameID,
		HasFrameCursor: m.hasFrameCursor,
		StepsThisFrame: m.stepsThisFrame,
		Stats:          m.stats,
		Results:        make(map[uint64]ReflectionHit, len(m.results)),
	}
	for id, hit := range m.results {
		snap.Results[id] = hit
	}
	return json.Marshal(snap)
}

// Restore replaces the buffer, frame cursor, counters and results.
func (m *ScreenReflectionMarcher) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap reflectionSnapshot
	if err := json.Unmarshal(data, &snap); err != nil || snap.Magic != snapshotMagic {
		return ErrBadSnapshot
	}
	if snap.Width <= 0 || snap.Height <= 0 || snap.Width > maxInt/snap.Height ||
		len(snap.Depths) != snap.Width*snap.Height {
		return ErrBadSnapshot
	}
	if snap.Stats.Requests < 0 || snap.Stats.Hits < 0 || snap.Stats.Misses < 0 ||
		snap.Stats.StepsUsed < 0 || snap.Stats.Fallbacks < 0 || snap.StepsThisFrame < 0 {
		return ErrBadSnapshot
	}
	for _, depth := range snap.Depths {
		if math.IsNaN(depth) || depth < m.cfg.NearDepth || depth > m.cfg.FarDepth {
			return ErrBadSnapshot
		}
	}

	results := make(map[uint64]ReflectionHit, len(snap.Results))
	for id, hit := range snap.Results {
		if id == 0 || hit.ID != id {
			return ErrBadSnapshot
		}
		results[id] = hit
	}

	m.cfg.Width = snap.Width
	m.cfg.Height = snap.Height
	m.depth = snap.Depths
	m.frameOpen = snap.FrameOpen
	m.frameID = snap.FrameID
	m.lastFrameID = snap.LastFrameID
	m.hasFrameCursor = snap.HasFrameCursor
	m.stepsThisFrame = snap.StepsThisFrame
	m.stats = snap.Stats
	m.results = results
	return nil
}

func (m *ScreenReflectionMarcher) allocateDepthLocked(fill float64) {
	if m.cfg.Width <= 0 || m.cfg.Height <= 0 || m.cfg.Width > maxInt/m.cfg.Height {
		m.depth = nil
		return
	}
	m.depth = make([]float64, m.cfg.Width*m.cfg.Height)
	for i := range m.depth {
		m.depth[i] = fill
	}
}

func (m *ScreenReflectionMarcher) marchLocked(req ReflectionRequest) ReflectionHit {
	for step := 1; step <= m.cfg.MaxSteps; step++ {
		x := req.OriginX + req.DirX*m.cfg.StepSize*float64(step)
		y := req.OriginY + req.DirY*m.cfg.StepSize*float64(step)
		if !sampleInScreen(x, y, m.cfg.Width, m.cfg.Height) {
			return ReflectionHit{Steps: step, Fallback: true}
		}

		sampleX := int(math.Floor(x))
		sampleY := int(math.Floor(y))
		rayDepth := req.StartDepth + req.DepthStep*float64(step)
		sampleDepth := m.depth[sampleY*m.cfg.Width+sampleX]
		thickness := rayDepth - sampleDepth

		if rayDepth > sampleDepth && thickness <= m.cfg.ThicknessLimit {
			return ReflectionHit{
				Hit:   true,
				Steps: step,
				X:     x,
				Y:     y,
				Depth: rayDepth,
				Fade:  m.edgeFadeLocked(sampleX, sampleY),
			}
		}
	}

	return ReflectionHit{Steps: m.cfg.MaxSteps, Fallback: true}
}

func sampleInScreen(x, y float64, width, height int) bool {
	return !math.IsNaN(x) && !math.IsNaN(y) &&
		x >= 0 && y >= 0 && x < float64(width) && y < float64(height)
}

func (m *ScreenReflectionMarcher) edgeFadeLocked(sampleX, sampleY int) float64 {
	if m.cfg.EdgeFadePixels <= 0 || math.IsNaN(m.cfg.EdgeFadePixels) {
		return 1
	}

	distance := sampleX
	if sampleY < distance {
		distance = sampleY
	}
	if m.cfg.Width-1-sampleX < distance {
		distance = m.cfg.Width - 1 - sampleX
	}
	if m.cfg.Height-1-sampleY < distance {
		distance = m.cfg.Height - 1 - sampleY
	}
	if distance < 0 {
		distance = 0
	}

	edgeDistance := float64(distance)
	if edgeDistance >= m.cfg.EdgeFadePixels {
		return 1
	}
	return edgeDistance / m.cfg.EdgeFadePixels
}
