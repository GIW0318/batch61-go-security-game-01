package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-render-06"
)

const exposureEpsilon = 1e-9

func exposureConfig() impl.ExposureConfig {
	return impl.ExposureConfig{
		Buckets:            4,
		TargetQuantile:     0.5,
		ReferenceLuma:      0.2,
		MinExposure:        0.1,
		MaxExposure:        8,
		StepPerFrame:       0.5,
		InitialExposure:    1.0,
		MaxSamplesPerFrame: 8,
		StableEpsilon:      0.001,
	}
}

func newExposureMeter() *impl.AutoExposureMeter {
	return impl.NewAutoExposureMeter(exposureConfig())
}

func mustFrame(t *testing.T, m *impl.AutoExposureMeter, frameID uint64, sceneCut bool) {
	t.Helper()
	if err := m.BeginFrame(frameID, sceneCut); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frameID, err)
	}
}

func mustSample(t *testing.T, m *impl.AutoExposureMeter, luma float64) {
	t.Helper()
	if err := m.AddSample(luma); err != nil {
		t.Fatalf("AddSample(%v) failed: %v", luma, err)
	}
}

func mustEndFrame(t *testing.T, m *impl.AutoExposureMeter) impl.FrameResult {
	t.Helper()
	result, err := m.EndFrame()
	if err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	return result
}

func nearlyEqual(a, b float64) bool {
	return math.Abs(a-b) <= exposureEpsilon
}

func TestMeterStartsIdleWithConfiguredBounds(t *testing.T) {
	m := newExposureMeter()
	if got := m.Config().Buckets; got != 4 {
		t.Fatalf("Config().Buckets = %d, want 4", got)
	}
	if got := m.Config().StepPerFrame; !nearlyEqual(got, 0.5) {
		t.Fatalf("Config().StepPerFrame = %v, want 0.5", got)
	}
	if got := m.State(); got != impl.MeterIdle {
		t.Fatalf("initial state = %q, want %q", got, impl.MeterIdle)
	}
	if got := m.Exposure(); !nearlyEqual(got, 1.0) {
		t.Fatalf("initial exposure = %v, want 1.0", got)
	}
	if got := m.Target(); got != 0 {
		t.Fatalf("initial target = %v, want 0", got)
	}
	mustFrame(t, m, 1, false)
	if got := m.State(); got != impl.MeterMetering {
		t.Fatalf("state after first frame opened = %q, want %q", got, impl.MeterMetering)
	}
}

func TestBeginFrameEnforcesOrderingAndOpenFrame(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 10, false)
	if err := m.BeginFrame(11, false); !errors.Is(err, impl.ErrFrameOpen) {
		t.Fatalf("second BeginFrame error = %v, want ErrFrameOpen", err)
	}
	mustEndFrame(t, m)
	if err := m.BeginFrame(9, false); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("decreasing frame error = %v, want ErrFrameOutOfOrder", err)
	}
	if _, err := m.EndFrame(); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("EndFrame without frame error = %v, want ErrNoFrame", err)
	}
	if err := m.AddSample(0.5); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("AddSample without frame error = %v, want ErrNoFrame", err)
	}
}

func TestAddSampleMapsLumaIntoBuckets(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	for _, luma := range []float64{0.0, 0.24, 0.25, 1.0} {
		mustSample(t, m, luma)
	}
	if err := m.AddSample(-0.01); !errors.Is(err, impl.ErrLumaOutOfRange) {
		t.Fatalf("negative luma error = %v, want ErrLumaOutOfRange", err)
	}
	if err := m.AddSample(1.01); !errors.Is(err, impl.ErrLumaOutOfRange) {
		t.Fatalf("luma above one error = %v, want ErrLumaOutOfRange", err)
	}
	result := mustEndFrame(t, m)
	if result.FrameID != 1 || result.Samples != 4 {
		t.Fatalf("frame result = %+v, want frame 1 with four samples", result)
	}
	want := []int{2, 1, 0, 1}
	got := m.Histogram()
	if len(got) != len(want) {
		t.Fatalf("histogram length = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("histogram = %v, want %v", got, want)
		}
	}
}

func TestEndFrameComputesTargetFromQuantile(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.0)
	mustSample(t, m, 0.3)
	mustSample(t, m, 0.4)
	result := mustEndFrame(t, m)
	wantTarget := 0.2 / 0.375
	if !nearlyEqual(result.Target, wantTarget) {
		t.Fatalf("frame target = %v, want %v", result.Target, wantTarget)
	}
	if !nearlyEqual(m.Target(), wantTarget) {
		t.Fatalf("meter target = %v, want %v", m.Target(), wantTarget)
	}
	if !nearlyEqual(result.Exposure, wantTarget) {
		t.Fatalf("frame exposure = %v, want %v", result.Exposure, wantTarget)
	}
	if result.StepLimited {
		t.Fatal("frame reported a limited step although the target was within one step")
	}
}

func TestExposureStepsTowardBrighterTarget(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.1)
	first := mustEndFrame(t, m)
	if !nearlyEqual(first.Exposure, 1.5) {
		t.Fatalf("first exposure = %v, want 1.5", first.Exposure)
	}
	if !first.StepLimited {
		t.Fatal("first frame should be step limited")
	}
	if !nearlyEqual(first.Target, 1.6) {
		t.Fatalf("first target = %v, want 1.6", first.Target)
	}
	mustFrame(t, m, 2, false)
	mustSample(t, m, 0.1)
	second := mustEndFrame(t, m)
	if !nearlyEqual(second.Exposure, 1.6) {
		t.Fatalf("second exposure = %v, want 1.6", second.Exposure)
	}
	if second.StepLimited {
		t.Fatal("second frame should have reached the target")
	}
	if second.State != impl.MeterStable {
		t.Fatalf("second state = %q, want %q", second.State, impl.MeterStable)
	}
}

func TestExposureClampsToMaxBound(t *testing.T) {
	cfg := exposureConfig()
	cfg.MaxExposure = 1.2
	m := impl.NewAutoExposureMeter(cfg)
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.1)
	result := mustEndFrame(t, m)
	if !nearlyEqual(result.Exposure, 1.2) {
		t.Fatalf("clamped exposure = %v, want 1.2", result.Exposure)
	}
	if !nearlyEqual(result.Target, 1.6) {
		t.Fatalf("unclamped target = %v, want 1.6", result.Target)
	}
	mustFrame(t, m, 2, false)
	mustSample(t, m, 0.1)
	second := mustEndFrame(t, m)
	if !nearlyEqual(second.Exposure, 1.2) {
		t.Fatalf("exposure at bound = %v, want 1.2", second.Exposure)
	}
	if second.State != impl.MeterStable {
		t.Fatalf("state at bound = %q, want %q", second.State, impl.MeterStable)
	}
}

func TestSceneCutJumpsDirectlyToTarget(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, true)
	mustSample(t, m, 0.1)
	result := mustEndFrame(t, m)
	if !result.SceneCut {
		t.Fatal("frame result should carry the scene cut flag")
	}
	if !nearlyEqual(result.Exposure, 1.6) {
		t.Fatalf("scene cut exposure = %v, want 1.6", result.Exposure)
	}
	if result.StepLimited {
		t.Fatal("scene cut should not be step limited")
	}
	if result.State != impl.MeterStable {
		t.Fatalf("scene cut state = %q, want %q", result.State, impl.MeterStable)
	}
}

func TestFreezeKeepsExposureWhileHistogramGrows(t *testing.T) {
	m := newExposureMeter()
	if err := m.Freeze(); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	if got := m.State(); got != impl.MeterFrozen {
		t.Fatalf("state after freeze = %q, want %q", got, impl.MeterFrozen)
	}
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.9)
	result := mustEndFrame(t, m)
	if !nearlyEqual(result.Exposure, 1.0) {
		t.Fatalf("frozen exposure = %v, want 1.0", result.Exposure)
	}
	if result.Samples != 1 {
		t.Fatalf("frozen samples = %d, want 1", result.Samples)
	}
	if got := m.Histogram(); len(got) != 4 || got[3] != 1 {
		t.Fatalf("frozen histogram = %v, want one sample in the last bucket", got)
	}
	if stats := m.Stats(); stats.FreezeCount != 1 {
		t.Fatalf("freeze count = %d, want 1", stats.FreezeCount)
	}
	if err := m.Unfreeze(); err != nil {
		t.Fatalf("Unfreeze failed: %v", err)
	}
	if got := m.State(); got != impl.MeterMetering {
		t.Fatalf("state after unfreeze = %q, want %q", got, impl.MeterMetering)
	}
}

func TestUnfreezeResumesStepwiseAdaptation(t *testing.T) {
	m := newExposureMeter()
	if err := m.Freeze(); err != nil {
		t.Fatalf("Freeze failed: %v", err)
	}
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
	if err := m.Unfreeze(); err != nil {
		t.Fatalf("Unfreeze failed: %v", err)
	}
	mustFrame(t, m, 2, false)
	mustSample(t, m, 0.9)
	second := mustEndFrame(t, m)
	if !nearlyEqual(second.Exposure, 0.5) {
		t.Fatalf("exposure after one resumed frame = %v, want 0.5", second.Exposure)
	}
	if !second.StepLimited {
		t.Fatal("resumed frame should be step limited")
	}
	mustFrame(t, m, 3, false)
	mustSample(t, m, 0.9)
	third := mustEndFrame(t, m)
	if !nearlyEqual(third.Exposure, 0.2/0.875) {
		t.Fatalf("settled exposure = %v, want %v", third.Exposure, 0.2/0.875)
	}
}

func TestSampleBudgetPerFrame(t *testing.T) {
	cfg := exposureConfig()
	cfg.MaxSamplesPerFrame = 3
	m := impl.NewAutoExposureMeter(cfg)
	mustFrame(t, m, 1, false)
	for i := 0; i < 3; i++ {
		mustSample(t, m, 0.5)
	}
	if err := m.AddSample(0.5); !errors.Is(err, impl.ErrSampleBudget) {
		t.Fatalf("sample over budget error = %v, want ErrSampleBudget", err)
	}
	result := mustEndFrame(t, m)
	if result.Samples != 3 {
		t.Fatalf("samples = %d, want 3", result.Samples)
	}
	if got := m.Histogram(); got[2] != 3 {
		t.Fatalf("histogram = %v, want three samples in bucket 2", got)
	}
}

func TestStableWhenTargetAlreadyMatchesExposure(t *testing.T) {
	cfg := exposureConfig()
	cfg.InitialExposure = 1.6
	m := impl.NewAutoExposureMeter(cfg)
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.1)
	result := mustEndFrame(t, m)
	if !nearlyEqual(result.Exposure, 1.6) {
		t.Fatalf("exposure = %v, want 1.6", result.Exposure)
	}
	if result.StepLimited {
		t.Fatal("matching target should not be step limited")
	}
	if result.State != impl.MeterStable {
		t.Fatalf("state = %q, want %q", result.State, impl.MeterStable)
	}
}

func TestStatsCountFramesSamplesAndCuts(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.9)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
	mustFrame(t, m, 2, true)
	mustSample(t, m, 0.9)
	mustSample(t, m, 0.9)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
	stats := m.Stats()
	if stats.Frames != 2 || stats.Samples != 5 || stats.SceneCuts != 1 {
		t.Fatalf("stats = %+v, want two frames, five samples and one cut", stats)
	}
	if stats.StepCount != 1 {
		t.Fatalf("step count = %d, want 1", stats.StepCount)
	}
	if stats.FreezeCount != 0 {
		t.Fatalf("freeze count = %d, want 0", stats.FreezeCount)
	}
}

func TestSnapshotRestoreContinuesFrameOrder(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
	if !nearlyEqual(m.Exposure(), 0.5) {
		t.Fatalf("exposure before snapshot = %v, want 0.5", m.Exposure())
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newExposureMeter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !nearlyEqual(restored.Exposure(), 0.5) {
		t.Fatalf("restored exposure = %v, want 0.5", restored.Exposure())
	}
	if got := restored.Histogram(); len(got) != 4 || got[3] != 1 {
		t.Fatalf("restored histogram = %v, want one sample in the last bucket", got)
	}
	if err := restored.BeginFrame(1, false); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("restored frame order error = %v, want ErrFrameOutOfOrder", err)
	}
	mustFrame(t, restored, 2, false)
	mustSample(t, restored, 0.1)
	result := mustEndFrame(t, restored)
	if !nearlyEqual(result.Exposure, 1.0) {
		t.Fatalf("exposure after restore = %v, want 1.0", result.Exposure)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	m := newExposureMeter()
	mustFrame(t, m, 1, false)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if !nearlyEqual(m.Exposure(), 0.5) {
		t.Fatalf("exposure after rejected restore = %v, want 0.5", m.Exposure())
	}
	if got := m.Histogram(); len(got) != 4 || got[3] != 1 {
		t.Fatalf("histogram after rejected restore = %v, want the previous frame", got)
	}
	mustFrame(t, m, 2, false)
	mustSample(t, m, 0.9)
	mustEndFrame(t, m)
}

func TestConcurrentSamplesStayWithinBudget(t *testing.T) {
	cfg := exposureConfig()
	cfg.MaxSamplesPerFrame = 64
	m := impl.NewAutoExposureMeter(cfg)
	mustFrame(t, m, 1, false)
	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- m.AddSample(0.5)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent AddSample error = %v, want nil", err)
		}
	}
	result := mustEndFrame(t, m)
	if result.Samples != workers {
		t.Fatalf("samples = %d, want %d", result.Samples, workers)
	}
	if got := m.Histogram(); got[2] != workers {
		t.Fatalf("histogram = %v, want %d samples in bucket 2", got, workers)
	}
}
