package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch61-go-game-render-07"
)

const reflectionEpsilon = 1e-9

func reflectionConfig() impl.ReflectionConfig {
	return impl.ReflectionConfig{
		Width:              8,
		Height:             6,
		MaxSteps:           6,
		StepSize:           0.5,
		ThicknessLimit:     0.05,
		EdgeFadePixels:     2,
		StepBudgetPerFrame: 100,
		FarDepth:           1.0,
		NearDepth:          0.0,
	}
}

func newMarcher() *impl.ScreenReflectionMarcher {
	return impl.NewScreenReflectionMarcher(reflectionConfig())
}

func beginMarchFrame(t *testing.T, m *impl.ScreenReflectionMarcher, frameID uint64) {
	t.Helper()
	if err := m.BeginFrame(frameID); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frameID, err)
	}
}

func mustSetDepth(t *testing.T, m *impl.ScreenReflectionMarcher, x, y int, depth float64) {
	t.Helper()
	if err := m.SetDepth(x, y, depth); err != nil {
		t.Fatalf("SetDepth(%d, %d, %v) failed: %v", x, y, depth, err)
	}
}

func nearFloat(a, b float64) bool {
	return math.Abs(a-b) <= reflectionEpsilon
}

func TestConfigAndFrameBasics(t *testing.T) {
	m := newMarcher()
	cfg := m.Config()
	if cfg.Width != 8 || cfg.Height != 6 || cfg.MaxSteps != 6 {
		t.Fatalf("Config = %+v, want an 8x6 buffer with six steps", cfg)
	}
	if stats := m.Stats(); stats.Requests != 0 || stats.StepsUsed != 0 {
		t.Fatalf("initial stats = %+v, want zero counters", stats)
	}
	beginMarchFrame(t, m, 1)
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	if err := m.EndFrame(); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("second EndFrame error = %v, want ErrNoFrame", err)
	}
}

func TestFrameOrderingAndOpenFrame(t *testing.T) {
	m := newMarcher()
	beginMarchFrame(t, m, 5)
	if err := m.BeginFrame(6); !errors.Is(err, impl.ErrFrameOpen) {
		t.Fatalf("second BeginFrame error = %v, want ErrFrameOpen", err)
	}
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	if err := m.BeginFrame(4); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("decreasing frame error = %v, want ErrFrameOutOfOrder", err)
	}
	beginMarchFrame(t, m, 6)
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame for frame 6 failed: %v", err)
	}
}

func TestDepthBufferValidation(t *testing.T) {
	m := newMarcher()
	depth, ok := m.DepthAt(0, 0)
	if !ok || !nearFloat(depth, 1.0) {
		t.Fatalf("initial depth = %v/%v, want far depth 1.0", depth, ok)
	}
	mustSetDepth(t, m, 0, 0, 0.4)
	depth, ok = m.DepthAt(0, 0)
	if !ok || !nearFloat(depth, 0.4) {
		t.Fatalf("written depth = %v/%v, want 0.4", depth, ok)
	}
	if _, ok := m.DepthAt(-1, 0); ok {
		t.Fatal("negative column reported a valid sample")
	}
	if err := m.SetDepth(-1, 0, 0.5); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("negative column error = %v, want ErrOutOfBounds", err)
	}
	if err := m.SetDepth(8, 0, 0.5); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("column past width error = %v, want ErrOutOfBounds", err)
	}
	if err := m.SetDepth(0, 6, 0.5); !errors.Is(err, impl.ErrOutOfBounds) {
		t.Fatalf("row past height error = %v, want ErrOutOfBounds", err)
	}
	if err := m.SetDepth(0, 0, -0.1); !errors.Is(err, impl.ErrDepthOutOfRange) {
		t.Fatalf("depth below near error = %v, want ErrDepthOutOfRange", err)
	}
	if err := m.SetDepth(0, 0, 1.1); !errors.Is(err, impl.ErrDepthOutOfRange) {
		t.Fatalf("depth above far error = %v, want ErrDepthOutOfRange", err)
	}
	m.ClearDepth()
	depth, ok = m.DepthAt(0, 0)
	if !ok || !nearFloat(depth, 1.0) {
		t.Fatalf("depth after clear = %v/%v, want far depth 1.0", depth, ok)
	}
}

func TestTraceRequiresOpenFrameAndValidRequest(t *testing.T) {
	m := newMarcher()
	req := impl.ReflectionRequest{ID: 1, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.1, DepthStep: 0.01}
	if _, err := m.Trace(req); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("trace without frame error = %v, want ErrNoFrame", err)
	}
	beginMarchFrame(t, m, 1)
	blankID := req
	blankID.ID = 0
	if _, err := m.Trace(blankID); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero request id error = %v, want ErrInvalidRequest", err)
	}
	noDirection := req
	noDirection.ID = 2
	noDirection.DirX = 0
	noDirection.DirY = 0
	if _, err := m.Trace(noDirection); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero direction error = %v, want ErrInvalidRequest", err)
	}
}

func TestTraceMissAfterBudgetExhaustion(t *testing.T) {
	m := newMarcher()
	beginMarchFrame(t, m, 1)
	req := impl.ReflectionRequest{ID: 7, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.1, DepthStep: 0.01}
	hit, err := m.Trace(req)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if hit.Hit {
		t.Fatal("ray against the far plane should miss")
	}
	if hit.Steps != 6 {
		t.Fatalf("miss steps = %d, want 6", hit.Steps)
	}
	if !hit.Fallback {
		t.Fatal("missed ray should fall back to environment reflection")
	}
	if stats := m.Stats(); stats.Misses != 1 || stats.StepsUsed != 6 || stats.Fallbacks != 1 {
		t.Fatalf("stats = %+v, want one miss with six steps and one fallback", stats)
	}
}

func TestTraceHitBehindGeometry(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 3, 2, 0.30)
	beginMarchFrame(t, m, 1)
	req := impl.ReflectionRequest{ID: 8, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.27, DepthStep: 0.02}
	hit, err := m.Trace(req)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if !hit.Hit {
		t.Fatalf("ray should hit the depth sample, got %+v", hit)
	}
	if hit.Steps != 2 {
		t.Fatalf("hit steps = %d, want 2", hit.Steps)
	}
	if !nearFloat(hit.X, 3.25) || !nearFloat(hit.Y, 2.25) {
		t.Fatalf("hit position = (%v, %v), want (3.25, 2.25)", hit.X, hit.Y)
	}
	if !nearFloat(hit.Depth, 0.31) {
		t.Fatalf("hit depth = %v, want 0.31", hit.Depth)
	}
	if !nearFloat(hit.Fade, 1.0) {
		t.Fatalf("hit fade = %v, want 1.0", hit.Fade)
	}
	if hit.Fallback {
		t.Fatal("hit should not fall back to environment reflection")
	}
}

func TestTraceThicknessBeyondLimitPassesThrough(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 3, 2, 0.30)
	beginMarchFrame(t, m, 1)
	req := impl.ReflectionRequest{ID: 9, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.30, DepthStep: 0.04}
	hit, err := m.Trace(req)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if hit.Hit {
		t.Fatalf("ray passed behind thick geometry and should miss, got %+v", hit)
	}
	if hit.Steps != 6 {
		t.Fatalf("steps = %d, want 6", hit.Steps)
	}
	if !hit.Fallback {
		t.Fatal("miss should fall back to environment reflection")
	}
}

func TestTraceEdgeFadeNearBorder(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 0, 1, 0.30)
	beginMarchFrame(t, m, 1)
	req := impl.ReflectionRequest{ID: 10, OriginX: 2.25, OriginY: 1.25, DirX: -1, StartDepth: 0.27, DepthStep: 0.02}
	hit, err := m.Trace(req)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if !hit.Hit {
		t.Fatalf("ray should hit near the border, got %+v", hit)
	}
	if !nearFloat(hit.X, 0.75) || !nearFloat(hit.Y, 1.25) {
		t.Fatalf("hit position = (%v, %v), want (0.75, 1.25)", hit.X, hit.Y)
	}
	if !nearFloat(hit.Fade, 0) {
		t.Fatalf("border fade = %v, want 0", hit.Fade)
	}
}

func TestIdempotentTraceSettlesOnce(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 3, 2, 0.30)
	beginMarchFrame(t, m, 1)
	first := impl.ReflectionRequest{ID: 11, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.27, DepthStep: 0.02}
	hit, err := m.Trace(first)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if hit.Steps != 2 {
		t.Fatalf("first hit steps = %d, want 2", hit.Steps)
	}
	repeat := impl.ReflectionRequest{ID: 11, OriginX: 5.25, OriginY: 4.25, DirX: -1, StartDepth: 0.9, DepthStep: 0.5}
	again, err := m.Trace(repeat)
	if err != nil {
		t.Fatalf("repeated Trace failed: %v", err)
	}
	if again != hit {
		t.Fatalf("repeated result = %+v, want %+v", again, hit)
	}
	stats := m.Stats()
	if stats.Requests != 1 || stats.StepsUsed != 2 {
		t.Fatalf("stats after repeat = %+v, want one request and two steps", stats)
	}
	if stored, ok := m.Result(11); !ok || stored != hit {
		t.Fatalf("Result(11) = %+v/%v, want %+v", stored, ok, hit)
	}
}

func TestFrameStepBudgetRejectsOversizedTrace(t *testing.T) {
	cfg := reflectionConfig()
	cfg.StepBudgetPerFrame = 8
	m := impl.NewScreenReflectionMarcher(cfg)
	beginMarchFrame(t, m, 1)
	first := impl.ReflectionRequest{ID: 1, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.1, DepthStep: 0.01}
	if _, err := m.Trace(first); err != nil {
		t.Fatalf("first Trace failed: %v", err)
	}
	second := impl.ReflectionRequest{ID: 2, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.1, DepthStep: 0.01}
	if _, err := m.Trace(second); !errors.Is(err, impl.ErrStepBudget) {
		t.Fatalf("oversized trace error = %v, want ErrStepBudget", err)
	}
	if _, ok := m.Result(2); ok {
		t.Fatal("rejected trace was recorded as settled")
	}
	if stats := m.Stats(); stats.Requests != 1 || stats.StepsUsed != 6 {
		t.Fatalf("stats after rejection = %+v, want one request and six steps", stats)
	}
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginMarchFrame(t, m, 2)
	if _, err := m.Trace(second); err != nil {
		t.Fatalf("Trace in the next frame failed: %v", err)
	}
	if stats := m.Stats(); stats.Requests != 2 || stats.StepsUsed != 12 {
		t.Fatalf("stats after next frame = %+v, want two requests and twelve steps", stats)
	}
}

func TestStatsCountHitsAndMisses(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 3, 2, 0.30)
	beginMarchFrame(t, m, 1)
	hitReq := impl.ReflectionRequest{ID: 1, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.27, DepthStep: 0.02}
	if _, err := m.Trace(hitReq); err != nil {
		t.Fatalf("hit Trace failed: %v", err)
	}
	missReq := impl.ReflectionRequest{ID: 2, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.1, DepthStep: 0.01}
	if _, err := m.Trace(missReq); err != nil {
		t.Fatalf("miss Trace failed: %v", err)
	}
	stats := m.Stats()
	if stats.Requests != 2 || stats.Hits != 1 || stats.Misses != 1 {
		t.Fatalf("request stats = %+v, want two requests with one hit and one miss", stats)
	}
	if stats.StepsUsed != 8 || stats.Fallbacks != 1 {
		t.Fatalf("step stats = %+v, want eight steps and one fallback", stats)
	}
}

func TestResizeRebuildsFarBuffer(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 0, 0, 0.4)
	if err := m.Resize(4, 4); err != nil {
		t.Fatalf("Resize failed: %v", err)
	}
	depth, ok := m.DepthAt(0, 0)
	if !ok || !nearFloat(depth, 1.0) {
		t.Fatalf("depth after resize = %v/%v, want far depth 1.0", depth, ok)
	}
	if cfg := m.Config(); cfg.Width != 4 || cfg.Height != 4 {
		t.Fatalf("config after resize = %+v, want 4x4", cfg)
	}
	if err := m.Resize(0, 4); !errors.Is(err, impl.ErrInvalidSize) {
		t.Fatalf("zero width error = %v, want ErrInvalidSize", err)
	}
	if err := m.Resize(4, -1); !errors.Is(err, impl.ErrInvalidSize) {
		t.Fatalf("negative height error = %v, want ErrInvalidSize", err)
	}
}

func TestSnapshotRestorePreservesBufferAndResults(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 3, 2, 0.30)
	beginMarchFrame(t, m, 1)
	req := impl.ReflectionRequest{ID: 8, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.27, DepthStep: 0.02}
	hit, err := m.Trace(req)
	if err != nil {
		t.Fatalf("Trace failed: %v", err)
	}
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMarcher()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	depth, ok := restored.DepthAt(3, 2)
	if !ok || !nearFloat(depth, 0.30) {
		t.Fatalf("restored depth = %v/%v, want 0.30", depth, ok)
	}
	stored, ok := restored.Result(8)
	if !ok || stored != hit {
		t.Fatalf("restored result = %+v/%v, want %+v", stored, ok, hit)
	}
	if err := restored.BeginFrame(1); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("restored frame ordering error = %v, want ErrFrameOutOfOrder", err)
	}
	beginMarchFrame(t, restored, 2)
	again, err := restored.Trace(req)
	if err != nil {
		t.Fatalf("repeat Trace after restore failed: %v", err)
	}
	if again != hit {
		t.Fatalf("repeat result after restore = %+v, want %+v", again, hit)
	}
	if restored.Stats() != m.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsBuffer(t *testing.T) {
	m := newMarcher()
	mustSetDepth(t, m, 2, 1, 0.42)
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	depth, ok := m.DepthAt(2, 1)
	if !ok || !nearFloat(depth, 0.42) {
		t.Fatalf("depth after rejected restore = %v/%v, want 0.42", depth, ok)
	}
	beginMarchFrame(t, m, 1)
	if err := m.EndFrame(); err != nil {
		t.Fatalf("EndFrame after rejected restore failed: %v", err)
	}
}

func TestReplayProducesIdenticalHits(t *testing.T) {
	run := func() (impl.ReflectionHit, impl.ReflectionStats) {
		m := newMarcher()
		if err := m.SetDepth(3, 2, 0.30); err != nil {
			t.Fatalf("SetDepth failed: %v", err)
		}
		if err := m.BeginFrame(1); err != nil {
			t.Fatalf("BeginFrame failed: %v", err)
		}
		req := impl.ReflectionRequest{ID: 5, OriginX: 2.25, OriginY: 2.25, DirX: 1, StartDepth: 0.27, DepthStep: 0.02}
		hit, err := m.Trace(req)
		if err != nil {
			t.Fatalf("Trace failed: %v", err)
		}
		return hit, m.Stats()
	}
	firstHit, firstStats := run()
	secondHit, secondStats := run()
	if firstHit != secondHit {
		t.Fatalf("replay hits differ: %+v vs %+v", firstHit, secondHit)
	}
	if firstStats != secondStats {
		t.Fatalf("replay stats differ: %+v vs %+v", firstStats, secondStats)
	}
}
