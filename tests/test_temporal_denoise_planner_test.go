package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-av-02"
)

func denoiseConfig() impl.DenoiseConfig {
	return impl.DenoiseConfig{
		BlockPixels:      1,
		StaticThreshold:  10,
		StaticHistoryNum: 2,
		MovingHistoryNum: 1,
		WeightDen:        4,
		MaxBlocks:        16,
		MaxBlendBlocks:   0,
	}
}

func newDenoisePlanner(cfg impl.DenoiseConfig) *impl.TemporalDenoisePlanner {
	return impl.NewTemporalDenoisePlanner(cfg)
}

func denoiseFrame(index, cols, rows int, samples, motions []int) impl.Frame {
	blocks := make([]impl.Block, len(samples))
	for i := range samples {
		blocks[i] = impl.Block{Samples: []int{samples[i]}, Motion: motions[i]}
	}
	return impl.Frame{Index: index, Cols: cols, Rows: rows, Blocks: blocks}
}

func submitDenoiseFrame(t *testing.T, p *impl.TemporalDenoisePlanner, frame impl.Frame) impl.FrameResult {
	t.Helper()
	result, err := p.SubmitFrame(frame)
	if err != nil {
		t.Fatalf("SubmitFrame(%+v) failed: %v", frame, err)
	}
	return result
}

func TestConfigAndEmptyState(t *testing.T) {
	cfg := denoiseConfig()
	p := newDenoisePlanner(cfg)
	if got := p.Config(); got != cfg {
		t.Fatalf("Config = %+v, want %+v", got, cfg)
	}
	if got := p.Stats(); got != (impl.DenoiseStats{}) {
		t.Fatalf("Stats = %+v, want zero", got)
	}
	if got := p.HistoryFrames(); got != 0 {
		t.Fatalf("HistoryFrames = %d, want 0", got)
	}
	if got := p.PendingReset(); got != impl.ResetNone {
		t.Fatalf("PendingReset = %q, want none", got)
	}
	if _, ok := p.BlockHistory(0, 0); ok {
		t.Fatal("BlockHistory reported history before any frame")
	}
	result := submitDenoiseFrame(t, p, denoiseFrame(0, 1, 1, []int{100}, []int{0}))
	if len(result.Blocks) != 1 || result.Blocks[0].Samples[0] != 100 {
		t.Fatalf("first result = %+v, want one pass-through block", result)
	}
	if result.HistoryUsed || result.Deferred != 0 || result.Reset != impl.ResetNone {
		t.Fatalf("first result flags = %+v, want no history and no reset", result)
	}
	if got := p.HistoryFrames(); got != 1 {
		t.Fatalf("HistoryFrames after first frame = %d, want 1", got)
	}
}

func TestFirstFramePassThrough(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	frame := denoiseFrame(0, 2, 2, []int{10, 20, 30, 40}, []int{0, 20, 0, 20})
	result := submitDenoiseFrame(t, p, frame)
	if len(result.Blocks) != 4 {
		t.Fatalf("result blocks = %d, want 4", len(result.Blocks))
	}
	for i, block := range result.Blocks {
		if block.Samples[0] != frame.Blocks[i].Samples[0] {
			t.Fatalf("block %d sample = %d, want %d", i, block.Samples[0], frame.Blocks[i].Samples[0])
		}
		if block.Deferred || block.HistoryWeight != 0 {
			t.Fatalf("block %d = %+v, want a committed pass-through block", i, block)
		}
	}
	if result.HistoryUsed {
		t.Fatal("first frame reported history usage")
	}
	history, ok := p.BlockHistory(1, 1)
	if !ok || history.Samples[0] != 40 || history.Frames != 1 {
		t.Fatalf("history(1,1) = %+v/%v, want sample 40 on frame 1", history, ok)
	}
	stats := p.Stats()
	if stats.Frames != 1 || stats.Blocks != 4 || stats.HistoryBlocks != 4 || stats.DeferredBlocks != 0 {
		t.Fatalf("Stats = %+v, want one frame and four committed blocks", stats)
	}
}

func TestFrameOrderRejected(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	if _, err := p.SubmitFrame(denoiseFrame(1, 1, 1, []int{100}, []int{0})); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("skipped frame error = %v, want ErrFrameOrder", err)
	}
	submitDenoiseFrame(t, p, denoiseFrame(0, 1, 1, []int{100}, []int{0}))
	if _, err := p.SubmitFrame(denoiseFrame(0, 1, 1, []int{200}, []int{0})); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("duplicate frame error = %v, want ErrFrameOrder", err)
	}
	if stats := p.Stats(); stats.Frames != 1 {
		t.Fatalf("Stats after rejected frames = %+v, want one frame", stats)
	}
	if got := p.HistoryFrames(); got != 1 {
		t.Fatalf("HistoryFrames after rejected frames = %d, want 1", got)
	}
}

func TestFrameShapeRejected(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	cases := []impl.Frame{
		{Index: 0, Cols: 0, Rows: 1, Blocks: []impl.Block{{Samples: []int{1}}}},
		{Index: 0, Cols: 2, Rows: 1, Blocks: []impl.Block{{Samples: []int{1}}}},
		{Index: 0, Cols: 1, Rows: 1, Blocks: []impl.Block{{Samples: []int{1, 2}}}},
		{Index: 0, Cols: 1, Rows: 1, Blocks: []impl.Block{{Samples: []int{1}, Motion: -1}}},
	}
	for _, frame := range cases {
		if _, err := p.SubmitFrame(frame); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("SubmitFrame(%+v) error = %v, want ErrInvalidRequest", frame, err)
		}
	}
	badCfg := denoiseConfig()
	badCfg.WeightDen = 0
	if _, err := newDenoisePlanner(badCfg).SubmitFrame(denoiseFrame(0, 1, 1, []int{1}, []int{0})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad weight denominator error = %v, want ErrInvalidRequest", err)
	}
	if stats := p.Stats(); stats != (impl.DenoiseStats{}) {
		t.Fatalf("Stats after rejected shapes = %+v, want zero", stats)
	}
}

func TestStaticAndMovingBlend(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 2, 1, []int{100, 100}, []int{0, 20}))
	result := submitDenoiseFrame(t, p, denoiseFrame(1, 2, 1, []int{200, 200}, []int{0, 20}))
	if !result.HistoryUsed {
		t.Fatal("second frame did not use history")
	}
	if len(result.Blocks) != 2 {
		t.Fatalf("result blocks = %d, want 2", len(result.Blocks))
	}
	if got := result.Blocks[0]; got.Samples[0] != 150 || got.HistoryWeight != 2 || got.Deferred {
		t.Fatalf("static block = %+v, want sample 150 with weight 2", got)
	}
	if got := result.Blocks[1]; got.Samples[0] != 175 || got.HistoryWeight != 1 || got.Deferred {
		t.Fatalf("moving block = %+v, want sample 175 with weight 1", got)
	}
}

func TestBlockHistoryQuery(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 1, 2, []int{100, 100}, []int{0, 20}))
	submitDenoiseFrame(t, p, denoiseFrame(1, 1, 2, []int{200, 200}, []int{0, 20}))
	staticHistory, ok := p.BlockHistory(0, 0)
	if !ok || staticHistory.Samples[0] != 150 || staticHistory.Frames != 2 || staticHistory.Row != 0 || staticHistory.Col != 0 {
		t.Fatalf("static history = %+v/%v, want sample 150 over two frames", staticHistory, ok)
	}
	movingHistory, ok := p.BlockHistory(1, 0)
	if !ok || movingHistory.Samples[0] != 175 || movingHistory.Frames != 2 {
		t.Fatalf("moving history = %+v/%v, want sample 175 over two frames", movingHistory, ok)
	}
	if _, ok := p.BlockHistory(5, 0); ok {
		t.Fatal("BlockHistory accepted an out-of-range row")
	}
	if _, ok := p.BlockHistory(-1, 0); ok {
		t.Fatal("BlockHistory accepted a negative row")
	}
}

func TestBlockBudgetDefersTail(t *testing.T) {
	cfg := denoiseConfig()
	cfg.MaxBlendBlocks = 1
	p := newDenoisePlanner(cfg)
	submitDenoiseFrame(t, p, denoiseFrame(0, 3, 1, []int{100, 100, 100}, []int{0, 0, 0}))
	result := submitDenoiseFrame(t, p, denoiseFrame(1, 3, 1, []int{200, 200, 200}, []int{0, 0, 0}))
	if result.Deferred != 2 {
		t.Fatalf("Deferred = %d, want 2", result.Deferred)
	}
	if got := result.Blocks[0]; got.Samples[0] != 150 || got.Deferred {
		t.Fatalf("committed block = %+v, want sample 150", got)
	}
	for i := 1; i < 3; i++ {
		got := result.Blocks[i]
		if !got.Deferred || got.Samples[0] != 200 || got.HistoryWeight != 0 {
			t.Fatalf("deferred block %d = %+v, want 200 marked deferred", i, got)
		}
	}
	if history, ok := p.BlockHistory(1, 0); !ok || history.Samples[0] != 100 || history.Frames != 1 {
		t.Fatalf("deferred history = %+v/%v, want the old sample 100", history, ok)
	}
	if history, ok := p.BlockHistory(0, 0); !ok || history.Samples[0] != 150 || history.Frames != 2 {
		t.Fatalf("committed history = %+v/%v, want sample 150 over two frames", history, ok)
	}
	if stats := p.Stats(); stats.DeferredBlocks != 2 || stats.Frames != 2 {
		t.Fatalf("Stats = %+v, want two deferred blocks", stats)
	}
}

func TestBlockCountBudgetRejects(t *testing.T) {
	cfg := denoiseConfig()
	cfg.MaxBlocks = 2
	p := newDenoisePlanner(cfg)
	if _, err := p.SubmitFrame(denoiseFrame(0, 3, 1, []int{1, 2, 3}, []int{0, 0, 0})); !errors.Is(err, impl.ErrBlockBudget) {
		t.Fatalf("block budget error = %v, want ErrBlockBudget", err)
	}
	if stats := p.Stats(); stats != (impl.DenoiseStats{}) {
		t.Fatalf("Stats after block budget = %+v, want zero", stats)
	}
	if got := p.HistoryFrames(); got != 0 {
		t.Fatalf("HistoryFrames after block budget = %d, want 0", got)
	}
	submitDenoiseFrame(t, p, denoiseFrame(0, 2, 1, []int{1, 2}, []int{0, 0}))
	if stats := p.Stats(); stats.Frames != 1 || stats.Blocks != 2 {
		t.Fatalf("Stats after accepted frame = %+v, want one frame and two blocks", stats)
	}
}

func TestPendingResetFlags(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	if err := p.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if got := p.PendingReset(); got != impl.ResetNormal {
		t.Fatalf("PendingReset = %q, want %q", got, impl.ResetNormal)
	}
	if err := p.MarkSceneCut(); err != nil {
		t.Fatalf("MarkSceneCut failed: %v", err)
	}
	if got := p.PendingReset(); got != impl.ResetSceneCut {
		t.Fatalf("PendingReset = %q, want %q", got, impl.ResetSceneCut)
	}
	submitDenoiseFrame(t, p, denoiseFrame(0, 1, 1, []int{100}, []int{0}))
	if got := p.PendingReset(); got != impl.ResetNone {
		t.Fatalf("PendingReset after frame = %q, want none", got)
	}
}

func TestStatsAccumulate(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 2, 1, []int{100, 100}, []int{0, 20}))
	submitDenoiseFrame(t, p, denoiseFrame(1, 2, 1, []int{200, 200}, []int{0, 20}))
	submitDenoiseFrame(t, p, denoiseFrame(2, 2, 1, []int{300, 300}, []int{0, 20}))
	stats := p.Stats()
	if stats.Frames != 3 || stats.Blocks != 6 || stats.HistoryBlocks != 2 || stats.DeferredBlocks != 0 {
		t.Fatalf("Stats = %+v, want three frames and two history blocks", stats)
	}
	if got := p.HistoryFrames(); got != 3 {
		t.Fatalf("HistoryFrames = %d, want 3", got)
	}
}

func TestSnapshotRestorePreservesHistory(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 2, 1, []int{100, 100}, []int{0, 20}))
	submitDenoiseFrame(t, p, denoiseFrame(1, 2, 1, []int{200, 200}, []int{0, 20}))
	if err := p.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDenoisePlanner(denoiseConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != p.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), p.Config())
	}
	if !reflect.DeepEqual(restored.Stats(), p.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	if got := restored.HistoryFrames(); got != 2 {
		t.Fatalf("restored HistoryFrames = %d, want 2", got)
	}
	if got := restored.PendingReset(); got != impl.ResetNormal {
		t.Fatalf("restored PendingReset = %q, want %q", got, impl.ResetNormal)
	}
	history, ok := restored.BlockHistory(0, 0)
	if !ok || history.Samples[0] != 150 || history.Frames != 2 {
		t.Fatalf("restored history(0,0) = %+v/%v, want sample 150 over two frames", history, ok)
	}
	moving, ok := restored.BlockHistory(1, 0)
	if !ok || moving.Samples[0] != 175 || moving.Frames != 2 {
		t.Fatalf("restored history(1,0) = %+v/%v, want sample 175 over two frames", moving, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 1, 1, []int{100}, []int{0}))
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := p.HistoryFrames(); got != 1 {
		t.Fatalf("HistoryFrames after bad restore = %d, want 1", got)
	}
	if history, ok := p.BlockHistory(0, 0); !ok || history.Samples[0] != 100 {
		t.Fatalf("history after bad restore = %+v/%v, want sample 100", history, ok)
	}
	if stats := p.Stats(); stats.Frames != 1 {
		t.Fatalf("Stats after bad restore = %+v, want one frame", stats)
	}
}

func TestConcurrentSubmitSingleWinner(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.SubmitFrame(denoiseFrame(0, 1, 1, []int{100}, []int{0}))
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
			continue
		}
		if !errors.Is(err, impl.ErrFrameOrder) {
			t.Fatalf("concurrent submit error = %v, want ErrFrameOrder", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful submissions = %d, want exactly 1", success)
	}
	if stats := p.Stats(); stats.Frames != 1 {
		t.Fatalf("Stats after concurrent submit = %+v, want one frame", stats)
	}
	if got := p.HistoryFrames(); got != 1 {
		t.Fatalf("HistoryFrames after concurrent submit = %d, want 1", got)
	}
}

func TestMultipleFrameAccumulation(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	submitDenoiseFrame(t, p, denoiseFrame(0, 1, 1, []int{100}, []int{0}))
	second := submitDenoiseFrame(t, p, denoiseFrame(1, 1, 1, []int{200}, []int{0}))
	if second.Blocks[0].Samples[0] != 150 {
		t.Fatalf("second frame sample = %d, want 150", second.Blocks[0].Samples[0])
	}
	third := submitDenoiseFrame(t, p, denoiseFrame(2, 1, 1, []int{300}, []int{0}))
	if third.Blocks[0].Samples[0] != 225 {
		t.Fatalf("third frame sample = %d, want 225", third.Blocks[0].Samples[0])
	}
	history, ok := p.BlockHistory(0, 0)
	if !ok || history.Samples[0] != 225 || history.Frames != 3 {
		t.Fatalf("history = %+v/%v, want sample 225 over three frames", history, ok)
	}
	if got := p.HistoryFrames(); got != 3 {
		t.Fatalf("HistoryFrames = %d, want 3", got)
	}
}

func TestBlockOrderRowMajor(t *testing.T) {
	p := newDenoisePlanner(denoiseConfig())
	result := submitDenoiseFrame(t, p, denoiseFrame(0, 2, 2, []int{1, 2, 3, 4}, []int{0, 0, 0, 0}))
	wantRows := []int{0, 0, 1, 1}
	wantCols := []int{0, 1, 0, 1}
	if len(result.Blocks) != 4 {
		t.Fatalf("result blocks = %d, want 4", len(result.Blocks))
	}
	for i, block := range result.Blocks {
		if block.Row != wantRows[i] || block.Col != wantCols[i] {
			t.Fatalf("block %d position = %d/%d, want %d/%d", i, block.Row, block.Col, wantRows[i], wantCols[i])
		}
		if block.Samples[0] != i+1 {
			t.Fatalf("block %d sample = %d, want %d", i, block.Samples[0], i+1)
		}
	}
}
