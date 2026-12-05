package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// ScreenReflectionMarcher owns the depth buffer, the per-frame step budget and
// the settled reflection results.
type ScreenReflectionMarcher struct {
	cfg ReflectionConfig
	mu  sync.Mutex
}

// NewScreenReflectionMarcher builds a marcher with the supplied configuration.
func NewScreenReflectionMarcher(cfg ReflectionConfig) *ScreenReflectionMarcher {
	return &ScreenReflectionMarcher{cfg: cfg}
}

// Config returns the dimensions and budgets the marcher was built with.
func (m *ScreenReflectionMarcher) Config() ReflectionConfig {
	return m.cfg
}

// BeginFrame opens one logical frame and resets its step budget.
func (m *ScreenReflectionMarcher) BeginFrame(frameID uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// EndFrame closes the current logical frame.
func (m *ScreenReflectionMarcher) EndFrame() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// Resize rebuilds the depth buffer with the given dimensions.
func (m *ScreenReflectionMarcher) Resize(width, height int) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// SetDepth writes one depth sample.
func (m *ScreenReflectionMarcher) SetDepth(x, y int, depth float64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}

// DepthAt reads one depth sample; unwritten samples report the far depth.
func (m *ScreenReflectionMarcher) DepthAt(x, y int) (float64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return 0, false
}

// Trace marches one reflection request and records its settled result.
func (m *ScreenReflectionMarcher) Trace(req ReflectionRequest) (ReflectionHit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ReflectionHit{}, errNotImplemented
}

// Result returns the settled result of one request identifier.
func (m *ScreenReflectionMarcher) Result(id uint64) (ReflectionHit, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ReflectionHit{}, false
}

// Stats reports cumulative request, hit and step counters.
func (m *ScreenReflectionMarcher) Stats() ReflectionStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ReflectionStats{}
}

// ClearDepth restores every depth sample to the far depth.
func (m *ScreenReflectionMarcher) ClearDepth() {
	m.mu.Lock()
	defer m.mu.Unlock()
}

// Snapshot exports the depth buffer, frame cursor, counters and results.
func (m *ScreenReflectionMarcher) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return nil, errNotImplemented
}

// Restore replaces the buffer, frame cursor, counters and results.
func (m *ScreenReflectionMarcher) Restore(data []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return errNotImplemented
}
