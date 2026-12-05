package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-av-03"
)

func stabilizationConfig() impl.StabilizationConfig {
	return impl.StabilizationConfig{
		FrameWidth:    100,
		FrameHeight:   80,
		WindowWidth:   60,
		WindowHeight:  40,
		WindowRadius:  1,
		MaxPathFrames: 16,
	}
}

func newStabilizationPlanner(cfg impl.StabilizationConfig) *impl.StabilizationWindowPlanner {
	return impl.NewStabilizationWindowPlanner(cfg)
}

func stabilizationPath(dx, dy []int) []impl.CameraSample {
	samples := make([]impl.CameraSample, len(dx))
	for i := range dx {
		samples[i] = impl.CameraSample{Frame: i, DX: dx[i], DY: dy[i]}
	}
	return samples
}

func loadStabilizationPath(t *testing.T, p *impl.StabilizationWindowPlanner, samples []impl.CameraSample) {
	t.Helper()
	if err := p.LoadPath(samples); err != nil {
		t.Fatalf("LoadPath failed: %v", err)
	}
}

func planStabilizationFrame(t *testing.T, p *impl.StabilizationWindowPlanner, index int) impl.WindowPlan {
	t.Helper()
	plan, err := p.PlanFrame(index)
	if err != nil {
		t.Fatalf("PlanFrame(%d) failed: %v", index, err)
	}
	return plan
}

func TestConfigAndEmptyState(t *testing.T) {
	cfg := stabilizationConfig()
	p := newStabilizationPlanner(cfg)
	if got := p.Config(); got != cfg {
		t.Fatalf("Config = %+v, want %+v", got, cfg)
	}
	if got := p.PathLen(); got != 0 {
		t.Fatalf("PathLen = %d, want 0", got)
	}
	if got := p.LockedCount(); got != 0 {
		t.Fatalf("LockedCount = %d, want 0", got)
	}
	if got := p.Stage(0); got != "" {
		t.Fatalf("Stage(0) = %q, want empty for an unknown frame", got)
	}
	if got := p.Stats(); got != (impl.StabilizationStats{}) {
		t.Fatalf("Stats = %+v, want zero", got)
	}
	if _, err := p.SmoothPath(); !errors.Is(err, impl.ErrNoPath) {
		t.Fatalf("SmoothPath without path error = %v, want ErrNoPath", err)
	}
	if _, err := p.PlanFrame(0); !errors.Is(err, impl.ErrNoPath) {
		t.Fatalf("PlanFrame without path error = %v, want ErrNoPath", err)
	}
	if _, ok := p.Window(0); ok {
		t.Fatal("Window reported a plan before any path was loaded")
	}
}

func TestLoadPathValidates(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	if err := p.LoadPath(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty path error = %v, want ErrInvalidRequest", err)
	}
	gap := []impl.CameraSample{{Frame: 0}, {Frame: 2}}
	if err := p.LoadPath(gap); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("gap path error = %v, want ErrInvalidRequest", err)
	}
	badCfg := stabilizationConfig()
	badCfg.WindowWidth = 120
	if err := newStabilizationPlanner(badCfg).LoadPath(stabilizationPath([]int{0, 0}, []int{0, 0})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized window error = %v, want ErrInvalidRequest", err)
	}
	badRadius := stabilizationConfig()
	badRadius.WindowRadius = -1
	if err := newStabilizationPlanner(badRadius).LoadPath(stabilizationPath([]int{0, 0}, []int{0, 0})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative radius error = %v, want ErrInvalidRequest", err)
	}
	if got := p.PathLen(); got != 0 {
		t.Fatalf("PathLen after rejected paths = %d, want 0", got)
	}
	valid := stabilizationPath([]int{0, 0, 0}, []int{0, 0, 0})
	loadStabilizationPath(t, p, valid)
	if got := p.PathLen(); got != 3 {
		t.Fatalf("PathLen = %d, want 3", got)
	}
}

func TestLoadPathBudget(t *testing.T) {
	cfg := stabilizationConfig()
	cfg.MaxPathFrames = 4
	p := newStabilizationPlanner(cfg)
	tooLong := stabilizationPath([]int{0, 0, 0, 0, 0}, []int{0, 0, 0, 0, 0})
	if err := p.LoadPath(tooLong); !errors.Is(err, impl.ErrPathBudget) {
		t.Fatalf("path budget error = %v, want ErrPathBudget", err)
	}
	if got := p.PathLen(); got != 0 {
		t.Fatalf("PathLen after budget rejection = %d, want 0", got)
	}
	loadStabilizationPath(t, p, tooLong[:4])
	if got := p.PathLen(); got != 4 {
		t.Fatalf("PathLen = %d, want 4", got)
	}
}

func TestSmoothPathInterior(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 3, 3, 3}, []int{0, 0, 0, 0}))
	points, err := p.SmoothPath()
	if err != nil {
		t.Fatalf("SmoothPath failed: %v", err)
	}
	if len(points) != 4 {
		t.Fatalf("smooth points = %d, want 4", len(points))
	}
	if points[1].RawX != 3 || points[1].SmoothX != 3 {
		t.Fatalf("point 1 = %+v, want raw 3 and smooth 3", points[1])
	}
	if points[2].RawX != 6 || points[2].SmoothX != 6 {
		t.Fatalf("point 2 = %+v, want raw 6 and smooth 6", points[2])
	}
	if points[1].Frame != 1 || points[2].Frame != 2 {
		t.Fatalf("point frames = %d/%d, want 1/2", points[1].Frame, points[2].Frame)
	}
}

func TestPlanOrderAndLock(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 0}, []int{0, 0, 0, 0}))
	if _, err := p.PlanFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("out-of-order plan error = %v, want ErrFrameOrder", err)
	}
	first := planStabilizationFrame(t, p, 0)
	if first.Frame != 0 || first.Width != 60 || first.Height != 40 {
		t.Fatalf("first plan = %+v, want frame 0 with a 60x40 window", first)
	}
	if first.CenterX != 50 || first.CenterY != 40 || first.CompensationX != 0 || first.Clamped {
		t.Fatalf("first plan geometry = %+v, want the centered unclamped window", first)
	}
	if first.State != impl.WindowStateLocked {
		t.Fatalf("first plan state = %q, want %q", first.State, impl.WindowStateLocked)
	}
	if _, err := p.PlanFrame(0); !errors.Is(err, impl.ErrFrameLocked) {
		t.Fatalf("repeated plan error = %v, want ErrFrameLocked", err)
	}
	planStabilizationFrame(t, p, 1)
	if got := p.LockedCount(); got != 2 {
		t.Fatalf("LockedCount = %d, want 2", got)
	}
	window, ok := p.Window(0)
	if !ok || window != first {
		t.Fatalf("Window(0) = %+v/%v, want %+v", window, ok, first)
	}
}

func TestPlanBeforeLoadRejected(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	if _, err := p.PlanFrame(0); !errors.Is(err, impl.ErrNoPath) {
		t.Fatalf("plan before load error = %v, want ErrNoPath", err)
	}
	if _, err := p.SmoothPath(); !errors.Is(err, impl.ErrNoPath) {
		t.Fatalf("smooth before load error = %v, want ErrNoPath", err)
	}
	if got := p.LockedCount(); got != 0 {
		t.Fatalf("LockedCount = %d, want 0", got)
	}
}

func TestPlanIndexRangeRejected(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0}, []int{0, 0, 0}))
	if _, err := p.PlanFrame(3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past-end plan error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.PlanFrame(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative plan error = %v, want ErrInvalidRequest", err)
	}
	if got := p.LockedCount(); got != 0 {
		t.Fatalf("LockedCount = %d, want 0", got)
	}
}

func TestClampKeepsWindowSize(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 40, -40, 0, 0, 0}, []int{0, 0, 0, 0, 0, 0, 0, 0}))
	planStabilizationFrame(t, p, 0)
	planStabilizationFrame(t, p, 1)
	planStabilizationFrame(t, p, 2)
	clamped := planStabilizationFrame(t, p, 3)
	if !clamped.Clamped {
		t.Fatalf("frame 3 plan = %+v, want it clamped", clamped)
	}
	if clamped.Width != 60 || clamped.Height != 40 {
		t.Fatalf("clamped window size = %dx%d, want 60x40", clamped.Width, clamped.Height)
	}
	if clamped.CompensationX != -20 || clamped.CenterX != 30 {
		t.Fatalf("clamped compensation/center = %d/%d, want -20/30", clamped.CompensationX, clamped.CenterX)
	}
	if left := clamped.CenterX - clamped.Width/2; left != 0 {
		t.Fatalf("clamped window left = %d, want 0", left)
	}
	if clamped.State != impl.WindowStateClamped {
		t.Fatalf("clamped state = %q, want %q", clamped.State, impl.WindowStateClamped)
	}
	if stats := p.Stats(); stats.ClampedFrames != 1 {
		t.Fatalf("ClampedFrames = %d, want 1", stats.ClampedFrames)
	}
}

func TestWindowWithinFrame(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 40, -40, 0, 0, 0}, []int{0, 0, 0, 0, 0, 0, 0, 0}))
	planStabilizationFrame(t, p, 0)
	planStabilizationFrame(t, p, 1)
	plan := planStabilizationFrame(t, p, 2)
	if plan.Clamped {
		t.Fatalf("frame 2 plan = %+v, want it unclamped", plan)
	}
	if plan.CompensationX != 13 || plan.CenterX != 63 {
		t.Fatalf("frame 2 compensation/center = %d/%d, want 13/63", plan.CompensationX, plan.CenterX)
	}
	if plan.Width != 60 || plan.Height != 40 {
		t.Fatalf("frame 2 window = %dx%d, want 60x40", plan.Width, plan.Height)
	}
	if left := plan.CenterX - plan.Width/2; left < 0 {
		t.Fatalf("window left = %d, want it inside the frame", left)
	}
	if right := plan.CenterX + plan.Width/2; right > 100 {
		t.Fatalf("window right = %d, want it inside the frame", right)
	}
}

func TestWindowQuery(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0}, []int{0, 0, 0}))
	if _, ok := p.Window(0); ok {
		t.Fatal("Window(0) reported a plan before planning")
	}
	plan := planStabilizationFrame(t, p, 0)
	if got, ok := p.Window(0); !ok || got != plan {
		t.Fatalf("Window(0) = %+v/%v, want %+v", got, ok, plan)
	}
	if _, ok := p.Window(1); ok {
		t.Fatal("Window(1) reported an unplanned frame")
	}
	if _, ok := p.Window(9); ok {
		t.Fatal("Window(9) reported an out-of-range frame")
	}
}

func TestStageStrings(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 40, -40, 0, 0, 0}, []int{0, 0, 0, 0, 0, 0, 0, 0}))
	if got := p.Stage(0); got != impl.WindowStatePending {
		t.Fatalf("Stage(0) = %q, want %q", got, impl.WindowStatePending)
	}
	if got := p.Stage(8); got != "" {
		t.Fatalf("Stage(8) = %q, want empty", got)
	}
	planStabilizationFrame(t, p, 0)
	if got := p.Stage(0); got != impl.WindowStateLocked {
		t.Fatalf("Stage(0) after plan = %q, want %q", got, impl.WindowStateLocked)
	}
	planStabilizationFrame(t, p, 1)
	planStabilizationFrame(t, p, 2)
	planStabilizationFrame(t, p, 3)
	if got := p.Stage(3); got != impl.WindowStateClamped {
		t.Fatalf("Stage(3) = %q, want %q", got, impl.WindowStateClamped)
	}
}

func TestStatsAccumulate(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 40, -40, 0, 0, 0}, []int{0, 0, 0, 0, 0, 0, 0, 0}))
	for i := 0; i < 4; i++ {
		planStabilizationFrame(t, p, i)
	}
	stats := p.Stats()
	if stats.PathFrames != 8 || stats.SmoothFrames != 8 {
		t.Fatalf("path counters = %+v, want 8/8", stats)
	}
	if stats.PlannedFrames != 4 || stats.LockedFrames != 4 || stats.ClampedFrames != 1 {
		t.Fatalf("plan counters = %+v, want four planned, four locked and one clamped", stats)
	}
	if got := p.LockedCount(); got != 4 {
		t.Fatalf("LockedCount = %d, want 4", got)
	}
}

func TestConcurrentPlanSingleWinner(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0}, []int{0, 0, 0}))
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.PlanFrame(0)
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
		if !errors.Is(err, impl.ErrFrameOrder) && !errors.Is(err, impl.ErrFrameLocked) {
			t.Fatalf("concurrent plan error = %v, want an order or lock error", err)
		}
	}
	if success != 1 {
		t.Fatalf("successful plans = %d, want exactly 1", success)
	}
	if got := p.LockedCount(); got != 1 {
		t.Fatalf("LockedCount = %d, want 1", got)
	}
	if stats := p.Stats(); stats.ClampedFrames != 0 {
		t.Fatalf("ClampedFrames = %d, want 0", stats.ClampedFrames)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0, 40, -40, 0, 0, 0}, []int{0, 0, 0, 0, 0, 0, 0, 0}))
	for i := 0; i < 4; i++ {
		planStabilizationFrame(t, p, i)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newStabilizationPlanner(stabilizationConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != p.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), p.Config())
	}
	if restored.PathLen() != 8 || restored.LockedCount() != 4 {
		t.Fatalf("restored path/locked = %d/%d, want 8/4", restored.PathLen(), restored.LockedCount())
	}
	if !reflect.DeepEqual(restored.Stats(), p.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	gotPoints, err := restored.SmoothPath()
	if err != nil {
		t.Fatalf("restored SmoothPath failed: %v", err)
	}
	wantPoints, err := p.SmoothPath()
	if err != nil {
		t.Fatalf("source SmoothPath failed: %v", err)
	}
	if !reflect.DeepEqual(gotPoints, wantPoints) {
		t.Fatalf("restored smooth path = %+v, want %+v", gotPoints, wantPoints)
	}
	window, ok := restored.Window(3)
	if !ok || !window.Clamped || window.Width != 60 || window.CenterX != 30 {
		t.Fatalf("restored window(3) = %+v/%v, want the clamped 60 wide window", window, ok)
	}
	if got := restored.Stage(3); got != impl.WindowStateClamped {
		t.Fatalf("restored Stage(3) = %q, want %q", got, impl.WindowStateClamped)
	}
	planStabilizationFrame(t, restored, 4)
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	p := newStabilizationPlanner(stabilizationConfig())
	loadStabilizationPath(t, p, stabilizationPath([]int{0, 0, 0}, []int{0, 0, 0}))
	planStabilizationFrame(t, p, 0)
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := p.PathLen(); got != 3 {
		t.Fatalf("PathLen after bad restore = %d, want 3", got)
	}
	if got := p.LockedCount(); got != 1 {
		t.Fatalf("LockedCount after bad restore = %d, want 1", got)
	}
	if window, ok := p.Window(0); !ok || window.Width != 60 {
		t.Fatalf("window after bad restore = %+v/%v, want the locked 60 wide window", window, ok)
	}
}
