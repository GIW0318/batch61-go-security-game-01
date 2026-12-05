package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while planning temporal denoise blends.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrBlockBudget    = errors.New("block budget exhausted")
	ErrBadSnapshot    = errors.New("malformed denoise snapshot")
)

// Reset modes reported for a submitted frame.
const (
	ResetNone     = ""
	ResetNormal   = "normal"
	ResetSceneCut = "scene-cut"
)

// DenoiseConfig carries the block geometry, motion threshold, history weights
// and per-frame block bounds.
type DenoiseConfig struct {
	BlockPixels      int
	StaticThreshold  int
	StaticHistoryNum int
	MovingHistoryNum int
	WeightDen        int
	MaxBlocks        int
	MaxBlendBlocks   int
}

// Block is one pixel block of a submitted frame.
type Block struct {
	Samples []int
	Motion  int
}

// Frame is one submitted frame laid out as a row-major block grid.
type Frame struct {
	Index  int
	Cols   int
	Rows   int
	Blocks []Block
}

// BlockResult is the committed result of one block.
type BlockResult struct {
	Row           int
	Col           int
	Samples       []int
	HistoryWeight int
	Deferred      bool
}

// FrameResult is the committed result of one frame.
type FrameResult struct {
	Frame       int
	Blocks      []BlockResult
	Reset       string
	Deferred    int
	HistoryUsed bool
}

// HistoryBlock is the stored history of one block.
type HistoryBlock struct {
	Row     int
	Col     int
	Samples []int
	Frames  int
}

// DenoiseStats reports planner occupancy.
type DenoiseStats struct {
	Frames         int
	Blocks         int
	DeferredBlocks int
	Resets         int
	SceneCuts      int
	HistoryBlocks  int
}

// TemporalDenoisePlanner owns the block history and the frame level blend
// planning state.
type TemporalDenoisePlanner struct {
	cfg DenoiseConfig
	mu  sync.Mutex
}

// NewTemporalDenoisePlanner builds an empty planner with the given config.
func NewTemporalDenoisePlanner(cfg DenoiseConfig) *TemporalDenoisePlanner {
	return &TemporalDenoisePlanner{cfg: cfg}
}

// Config returns the configuration the planner was built with.
func (p *TemporalDenoisePlanner) Config() DenoiseConfig {
	return p.cfg
}

// SubmitFrame validates and plans one frame against the stored history.
func (p *TemporalDenoisePlanner) SubmitFrame(frame Frame) (FrameResult, error) {
	return FrameResult{}, errNotImplemented
}

// Reset drops the stored history and starts a normal reset for the next frame.
func (p *TemporalDenoisePlanner) Reset() error {
	return errNotImplemented
}

// MarkSceneCut drops the stored history and marks the next frame as a scene
// cut.
func (p *TemporalDenoisePlanner) MarkSceneCut() error {
	return errNotImplemented
}

// PendingReset returns the reset mode that will be applied to the next frame.
func (p *TemporalDenoisePlanner) PendingReset() string {
	return ResetNone
}

// HistoryFrames returns the number of frames accumulated into the history.
func (p *TemporalDenoisePlanner) HistoryFrames() int {
	return 0
}

// BlockHistory returns the stored history of one block.
func (p *TemporalDenoisePlanner) BlockHistory(row, col int) (HistoryBlock, bool) {
	return HistoryBlock{}, false
}

// Stats reports frame, block and reset counters.
func (p *TemporalDenoisePlanner) Stats() DenoiseStats {
	return DenoiseStats{}
}

// Snapshot exports history samples, reset state and counters.
func (p *TemporalDenoisePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole planner state from a snapshot.
func (p *TemporalDenoisePlanner) Restore(data []byte) error {
	return errNotImplemented
}
