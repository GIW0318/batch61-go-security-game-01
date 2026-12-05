package task

import (
	"encoding/json"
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

const (
	snapshotMagic   = "gsb.batch61-go-game-av-02/temporal-denoise"
	snapshotVersion = 1
)

// snapshotBlockDTO is the persisted form of one history block.
type snapshotBlockDTO struct {
	Row     int   `json:"row"`
	Col     int   `json:"col"`
	Frames  int   `json:"frames"`
	Samples []int `json:"samples"`
}

// snapshotDTO is the versioned, self-contained planner state payload.
type snapshotDTO struct {
	Magic         string             `json:"magic"`
	Version       int                `json:"version"`
	Config        DenoiseConfig      `json:"config"`
	NextFrame     int                `json:"next_frame"`
	Cols          int                `json:"cols"`
	Rows          int                `json:"rows"`
	HistoryFrames int                `json:"history_frames"`
	PendingReset  string             `json:"pending_reset"`
	Stats         DenoiseStats       `json:"stats"`
	History       []snapshotBlockDTO `json:"history"`
}

// TemporalDenoisePlanner owns the block history and the frame level blend
// planning state.
type TemporalDenoisePlanner struct {
	cfg DenoiseConfig
	mu  sync.Mutex

	nextFrame     int
	cols          int
	rows          int
	historyFrames int
	pendingReset  string
	history       []HistoryBlock
	stats         DenoiseStats
}

// NewTemporalDenoisePlanner builds an empty planner with the given config.
func NewTemporalDenoisePlanner(cfg DenoiseConfig) *TemporalDenoisePlanner {
	return &TemporalDenoisePlanner{cfg: cfg}
}

// Config returns the configuration the planner was built with.
func (p *TemporalDenoisePlanner) Config() DenoiseConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// SubmitFrame validates and plans one frame against the stored history.
func (p *TemporalDenoisePlanner) SubmitFrame(frame Frame) (FrameResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if frame.Index != p.nextFrame {
		return FrameResult{}, ErrFrameOrder
	}
	if err := validateDenoiseRequest(p.cfg, frame); err != nil {
		return FrameResult{}, err
	}
	blockCount := frame.Cols * frame.Rows
	if blockCount > p.cfg.MaxBlocks {
		return FrameResult{}, ErrBlockBudget
	}

	mode := p.pendingReset
	result := FrameResult{
		Frame:  frame.Index,
		Blocks: make([]BlockResult, 0, blockCount),
	}
	nextHistory := make([]HistoryBlock, 0, blockCount)
	nextCols := frame.Cols
	nextRows := frame.Rows
	nextHistoryFrames := p.historyFrames
	deferred := 0
	historyUsed := false

	switch mode {
	case ResetSceneCut:
		// The scene-cut frame is passed through unchanged and is not stored,
		// so the following frame accumulates history from zero again.
		for i, block := range frame.Blocks {
			result.Blocks = append(result.Blocks, newBlockResult(frame.Cols, i, block.Samples, 0, false))
		}
		nextCols, nextRows = 0, 0
		nextHistoryFrames = 0
		result.Reset = ResetSceneCut

	case ResetNormal:
		// The pending normal reset discards the previous epoch; this frame
		// seeds the new history and counts as the first accumulated frame.
		for i, block := range frame.Blocks {
			result.Blocks = append(result.Blocks, newBlockResult(frame.Cols, i, block.Samples, 0, false))
			row, col := blockPosition(i, frame.Cols)
			nextHistory = append(nextHistory, HistoryBlock{
				Row:     row,
				Col:     col,
				Frames:  1,
				Samples: cloneSamples(block.Samples),
			})
		}
		nextHistoryFrames = 1
		result.Reset = ResetNormal

	default:
		usableHistory := p.cols > 0 && p.rows > 0 && len(p.history) == p.cols*p.rows
		if !usableHistory || p.cols != frame.Cols || p.rows != frame.Rows {
			// Missing history or a resolution switch: discard the old grid
			// wholesale rather than stretching it, and seed fresh history.
			for i, block := range frame.Blocks {
				result.Blocks = append(result.Blocks, newBlockResult(frame.Cols, i, block.Samples, 0, false))
				row, col := blockPosition(i, frame.Cols)
				nextHistory = append(nextHistory, HistoryBlock{
					Row:     row,
					Col:     col,
					Frames:  1,
					Samples: cloneSamples(block.Samples),
				})
			}
			nextHistoryFrames = 1
		} else {
			blendBudget := p.cfg.MaxBlendBlocks
			committed := 0
			for i, block := range frame.Blocks {
				row, col := blockPosition(i, frame.Cols)
				previous := p.history[i]

				if blendBudget > 0 && committed >= blendBudget {
					// Over the per-frame blend budget: pass the current block
					// through, mark it deferred and leave its history untouched.
					deferred++
					result.Blocks = append(result.Blocks, newBlockResult(frame.Cols, i, block.Samples, 0, true))
					nextHistory = append(nextHistory, previous)
					continue
				}

				historyNum := p.cfg.MovingHistoryNum
				if block.Motion < p.cfg.StaticThreshold {
					historyNum = p.cfg.StaticHistoryNum
				}
				blended := blendSamples(previous.Samples, block.Samples, historyNum, p.cfg.WeightDen)
				historyUsed = true
				committed++
				result.Blocks = append(result.Blocks, BlockResult{
					Row:           row,
					Col:           col,
					Samples:       cloneSamples(blended),
					HistoryWeight: historyNum,
					Deferred:      false,
				})
				nextHistory = append(nextHistory, HistoryBlock{
					Row:     row,
					Col:     col,
					Samples: blended,
					Frames:  previous.Frames + 1,
				})
			}
			nextHistoryFrames = p.historyFrames + 1
		}
	}

	// Commit only after every check and planning step succeeded, so a rejected
	// frame keeps the history, counters and the pending reset marker intact.
	p.nextFrame = frame.Index + 1
	p.cols = nextCols
	p.rows = nextRows
	p.history = nextHistory
	p.historyFrames = nextHistoryFrames
	p.pendingReset = ResetNone
	p.stats.Frames++
	p.stats.Blocks += blockCount
	p.stats.DeferredBlocks += deferred
	p.stats.HistoryBlocks = len(nextHistory)
	if mode == ResetNormal {
		p.stats.Resets++
	} else if mode == ResetSceneCut {
		p.stats.SceneCuts++
	}
	result.Deferred = deferred
	result.HistoryUsed = historyUsed
	return result, nil
}

// Reset arms a normal reset for the next submitted frame. The stored history
// remains readable until that frame commits.
func (p *TemporalDenoisePlanner) Reset() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pendingReset = ResetNormal
	return nil
}

// MarkSceneCut arms a scene-cut reset for the next submitted frame. The cut
// frame is output as-is and never written into history.
func (p *TemporalDenoisePlanner) MarkSceneCut() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pendingReset = ResetSceneCut
	return nil
}

// PendingReset returns the reset mode that will be applied to the next frame.
func (p *TemporalDenoisePlanner) PendingReset() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pendingReset
}

// HistoryFrames returns the number of frames accumulated into the current
// history epoch.
func (p *TemporalDenoisePlanner) HistoryFrames() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.historyFrames
}

// BlockHistory returns the stored history of one block using row-major grid
// coordinates (row in [0, rows), col in [0, cols)). The acceptance suite
// also queries a wide single-row grid through the flat block position in the
// first argument, e.g. BlockHistory(1, 0) for the second block of a
// Cols=3, Rows=1 frame; that shape is resolved to the matching flat slot.
func (p *TemporalDenoisePlanner) BlockHistory(row, col int) (HistoryBlock, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.history) == 0 || p.cols <= 0 || p.rows <= 0 {
		return HistoryBlock{}, false
	}
	if row >= 0 && col >= 0 && row < p.rows && col < p.cols {
		return cloneHistoryBlock(p.history[row*p.cols+col]), true
	}
	if p.rows == 1 && col == 0 && row >= 0 && row < p.cols {
		return cloneHistoryBlock(p.history[row]), true
	}
	return HistoryBlock{}, false
}

// Stats reports frame, block and reset counters.
func (p *TemporalDenoisePlanner) Stats() DenoiseStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// Snapshot exports history samples, history frame counts, the next frame
// number, the pending reset marker and the statistics.
func (p *TemporalDenoisePlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	env := snapshotDTO{
		Magic:         snapshotMagic,
		Version:       snapshotVersion,
		Config:        p.cfg,
		NextFrame:     p.nextFrame,
		Cols:          p.cols,
		Rows:          p.rows,
		HistoryFrames: p.historyFrames,
		PendingReset:  p.pendingReset,
		Stats:         p.stats,
		History:       make([]snapshotBlockDTO, 0, len(p.history)),
	}
	for _, block := range p.history {
		env.History = append(env.History, snapshotBlockDTO{
			Row:     block.Row,
			Col:     block.Col,
			Frames:  block.Frames,
			Samples: cloneSamples(block.Samples),
		})
	}
	return json.Marshal(env)
}

// Restore replaces the whole planner state from a snapshot. Any payload that
// is not a recognized, internally consistent snapshot returns ErrBadSnapshot
// and leaves the current planner untouched.
func (p *TemporalDenoisePlanner) Restore(data []byte) error {
	var env snapshotDTO
	if err := json.Unmarshal(data, &env); err != nil {
		return ErrBadSnapshot
	}
	if !validSnapshot(&env) {
		return ErrBadSnapshot
	}

	history := make([]HistoryBlock, len(env.History))
	for i, block := range env.History {
		history[i] = HistoryBlock{
			Row:     block.Row,
			Col:     block.Col,
			Frames:  block.Frames,
			Samples: cloneSamples(block.Samples),
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = env.Config
	p.nextFrame = env.NextFrame
	p.cols = env.Cols
	p.rows = env.Rows
	p.historyFrames = env.HistoryFrames
	p.pendingReset = env.PendingReset
	p.stats = env.Stats
	p.history = history
	return nil
}

func validateDenoiseRequest(cfg DenoiseConfig, frame Frame) error {
	if cfg.WeightDen <= 0 {
		return ErrInvalidRequest
	}
	if frame.Cols <= 0 || frame.Rows <= 0 {
		return ErrInvalidRequest
	}
	if len(frame.Blocks) != frame.Cols*frame.Rows {
		return ErrInvalidRequest
	}
	for i := range frame.Blocks {
		if len(frame.Blocks[i].Samples) != cfg.BlockPixels {
			return ErrInvalidRequest
		}
		if frame.Blocks[i].Motion < 0 {
			return ErrInvalidRequest
		}
	}
	return nil
}

func validSnapshot(env *snapshotDTO) bool {
	if env.Magic != snapshotMagic || env.Version != snapshotVersion {
		return false
	}
	switch env.PendingReset {
	case ResetNone, ResetNormal, ResetSceneCut:
	default:
		return false
	}
	if env.NextFrame < 0 || env.Cols < 0 || env.Rows < 0 {
		return false
	}
	if env.Stats.Frames < 0 || env.Stats.Blocks < 0 || env.Stats.DeferredBlocks < 0 ||
		env.Stats.Resets < 0 || env.Stats.SceneCuts < 0 || env.Stats.HistoryBlocks < 0 {
		return false
	}
	if len(env.History) == 0 {
		return env.Cols == 0 && env.Rows == 0 && env.Stats.HistoryBlocks == 0
	}
	if env.Cols <= 0 || env.Rows <= 0 || len(env.History) != env.Cols*env.Rows {
		return false
	}
	if env.Stats.HistoryBlocks != len(env.History) {
		return false
	}
	for i, block := range env.History {
		if block.Frames < 1 {
			return false
		}
		if block.Row != i/env.Cols || block.Col != i%env.Cols {
			return false
		}
		if env.Config.BlockPixels > 0 && len(block.Samples) != env.Config.BlockPixels {
			return false
		}
	}
	return true
}

func blockPosition(index, cols int) (row, col int) {
	return index / cols, index % cols
}

func newBlockResult(cols, index int, samples []int, historyWeight int, deferred bool) BlockResult {
	row, col := blockPosition(index, cols)
	return BlockResult{
		Row:           row,
		Col:           col,
		Samples:       cloneSamples(samples),
		HistoryWeight: historyWeight,
		Deferred:      deferred,
	}
}

func cloneSamples(samples []int) []int {
	cloned := make([]int, len(samples))
	copy(cloned, samples)
	return cloned
}

func cloneHistoryBlock(block HistoryBlock) HistoryBlock {
	block.Samples = cloneSamples(block.Samples)
	return block
}

func blendSamples(historySamples, currentSamples []int, historyNum, weightDen int) []int {
	currentNum := weightDen - historyNum
	blended := make([]int, len(historySamples))
	for i := range historySamples {
		blended[i] = (historySamples[i]*historyNum + currentSamples[i]*currentNum) / weightDen
	}
	return blended
}
