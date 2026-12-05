package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-av-05"
)

func loopConfig() impl.LoopConfig {
	return impl.LoopConfig{MaxSamples: 1000, MaxLoops: 5, MaxFade: 200}
}

func newLoopBuilder(cfg impl.LoopConfig) *impl.SeamlessLoopBuilder {
	return impl.NewSeamlessLoopBuilder(cfg)
}

func loopSamples(n int) []int {
	samples := make([]int, n)
	for i := range samples {
		samples[i] = i
	}
	return samples
}

func linearWeights(fade int) []int {
	weights := make([]int, fade+1)
	for i := range weights {
		weights[i] = i
	}
	return weights
}

func loopRequest(id int, samples []int, start, end, fade, loops int, weights []int) impl.LoopRequest {
	return impl.LoopRequest{
		RequestID: id,
		Samples:   samples,
		LoopStart: start,
		LoopEnd:   end,
		FadeLen:   fade,
		LoopCount: loops,
		Weights:   weights,
	}
}

func beginLoop(t *testing.T, b *impl.SeamlessLoopBuilder, req impl.LoopRequest) {
	t.Helper()
	if err := b.Begin(req); err != nil {
		t.Fatalf("Begin(%d) failed: %v", req.RequestID, err)
	}
}

func sealLoop(t *testing.T, b *impl.SeamlessLoopBuilder) impl.LoopResult {
	t.Helper()
	result, err := b.Seal()
	if err != nil {
		t.Fatalf("Seal failed: %v", err)
	}
	return result
}

func TestConfigAndEmptyState(t *testing.T) {
	cfg := loopConfig()
	b := newLoopBuilder(cfg)
	if got := b.Config(); got != cfg {
		t.Fatalf("Config = %+v, want %+v", got, cfg)
	}
	if got := b.State(); got != impl.LoopStateEmpty {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateEmpty)
	}
	if got := b.RequestID(); got != 0 {
		t.Fatalf("RequestID = %d, want 0", got)
	}
	if got := b.Stats(); got != (impl.LoopStats{}) {
		t.Fatalf("Stats = %+v, want zero", got)
	}
	if _, ok := b.Output(); ok {
		t.Fatal("Output reported a result before any build")
	}
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	if got := b.State(); got != impl.LoopStateBuilding {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateBuilding)
	}
}

func TestBeginValidates(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	validSamples := loopSamples(410)
	cases := []impl.LoopRequest{
		loopRequest(1, nil, 10, 310, 2, 1, []int{0, 1, 3}),
		loopRequest(1, validSamples, -1, 310, 2, 1, []int{0, 1, 3}),
		loopRequest(1, validSamples, 10, 500, 2, 1, []int{0, 1, 3}),
		loopRequest(1, validSamples, 310, 310, 2, 1, []int{0, 1, 3}),
		loopRequest(1, validSamples, 10, 310, 201, 1, make([]int, 202)),
		loopRequest(1, validSamples, 10, 310, 2, 1, []int{0, 3}),
		loopRequest(1, validSamples, 10, 310, 2, 1, []int{0, 3, 2}),
		loopRequest(1, validSamples, 10, 310, 2, 6, []int{0, 1, 3}),
		loopRequest(1, loopSamples(1001), 10, 310, 2, 1, []int{0, 1, 3}),
	}
	for _, req := range cases {
		if err := b.Begin(req); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Begin(%+v) error = %v, want ErrInvalidRequest", req, err)
		}
	}
	if got := b.State(); got != impl.LoopStateEmpty {
		t.Fatalf("State after rejected requests = %q, want %q", got, impl.LoopStateEmpty)
	}
	if got := b.RequestID(); got != 0 {
		t.Fatalf("RequestID after rejected requests = %d, want 0", got)
	}
}

func TestBeginWhileBuildingRejected(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 1, linearWeights(100)))
	if err := b.Begin(loopRequest(2, loopSamples(410), 10, 310, 100, 1, linearWeights(100))); !errors.Is(err, impl.ErrBuildActive) {
		t.Fatalf("second begin error = %v, want ErrBuildActive", err)
	}
	if got := b.State(); got != impl.LoopStateBuilding {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateBuilding)
	}
}

func TestBeginRequestIDReuse(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	sealLoop(t, b)
	if err := b.Begin(loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3})); !errors.Is(err, impl.ErrRequestReused) {
		t.Fatalf("reused id error = %v, want ErrRequestReused", err)
	}
	beginLoop(t, b, loopRequest(2, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	if got := b.RequestID(); got != 1 {
		t.Fatalf("RequestID = %d, want the last sealed id 1", got)
	}
}

func TestSealRequiresBuilding(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	if _, err := b.Seal(); !errors.Is(err, impl.ErrNotBuilding) {
		t.Fatalf("empty seal error = %v, want ErrNotBuilding", err)
	}
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	sealLoop(t, b)
	if _, err := b.Seal(); !errors.Is(err, impl.ErrNotBuilding) {
		t.Fatalf("second seal error = %v, want ErrNotBuilding", err)
	}
	if got := b.State(); got != impl.LoopStateSealed {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateSealed)
	}
}

func TestBuildHeadAndOneLoop(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 1, linearWeights(100)))
	result := sealLoop(t, b)
	if len(result.Samples) != 310 {
		t.Fatalf("output length = %d, want 310", len(result.Samples))
	}
	for i := 0; i < 10; i++ {
		if result.Samples[i] != i {
			t.Fatalf("head sample %d = %d, want %d", i, result.Samples[i], i)
		}
	}
	if result.Samples[10] != 10 {
		t.Fatalf("first loop sample = %d, want 10", result.Samples[10])
	}
	if result.Samples[309] != 109 {
		t.Fatalf("last fade sample = %d, want the loop head sample 109", result.Samples[309])
	}
	if result.FadeUsed != 100 || result.Loops != 1 || !result.Sealed || result.RequestID != 1 {
		t.Fatalf("result metadata = %+v, want fade 100, one loop and sealed", result)
	}
	out, ok := b.Output()
	if !ok || !reflect.DeepEqual(out, result) {
		t.Fatalf("Output = %+v/%v, want %+v", out, ok, result)
	}
}

func TestTwoLoopsSkipFadedHead(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 2, linearWeights(100)))
	result := sealLoop(t, b)
	if len(result.Samples) != 510 {
		t.Fatalf("output length = %d, want 510", len(result.Samples))
	}
	if result.Samples[310] != 110 {
		t.Fatalf("second iteration start = %d, want source sample 110", result.Samples[310])
	}
	if result.Samples[509] != 109 {
		t.Fatalf("second iteration last sample = %d, want the loop head sample 109", result.Samples[509])
	}
	if result.FadeUsed != 100 || result.Loops != 2 {
		t.Fatalf("result metadata = %+v, want fade 100 over two loops", result)
	}
}

func TestFadeSamplesUseWeights(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	samples := make([]int, 410)
	for i := range samples {
		samples[i] = 100
	}
	samples[10] = 50
	samples[11] = 60
	samples[308] = 200
	samples[309] = 210
	beginLoop(t, b, loopRequest(1, samples, 10, 310, 2, 1, []int{0, 1, 3}))
	result := sealLoop(t, b)
	if len(result.Samples) != 310 {
		t.Fatalf("output length = %d, want 310", len(result.Samples))
	}
	if result.Samples[308] != 150 {
		t.Fatalf("first fade sample = %d, want 150", result.Samples[308])
	}
	if result.Samples[309] != 60 {
		t.Fatalf("second fade sample = %d, want the head sample 60", result.Samples[309])
	}
}

func TestInvalidateSealedResult(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	sealLoop(t, b)
	if err := b.Invalidate(); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	if got := b.State(); got != impl.LoopStateInvalidated {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateInvalidated)
	}
	if _, ok := b.Output(); ok {
		t.Fatal("invalidated builder still returned a sealed result")
	}
	if err := b.Invalidate(); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second invalidate error = %v, want ErrInvalidState", err)
	}
	if got := b.Stats().Invalidated; got != 1 {
		t.Fatalf("Invalidated = %d, want 1", got)
	}
}

func TestBeginAfterInvalidateRequiresNewID(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(5, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	sealLoop(t, b)
	if err := b.Invalidate(); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	if err := b.Begin(loopRequest(5, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3})); !errors.Is(err, impl.ErrRequestReused) {
		t.Fatalf("reused id after invalidate error = %v, want ErrRequestReused", err)
	}
	beginLoop(t, b, loopRequest(6, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	if got := b.State(); got != impl.LoopStateBuilding {
		t.Fatalf("State = %q, want %q", got, impl.LoopStateBuilding)
	}
}

func TestOutputOnlyWhenSealed(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	if _, ok := b.Output(); ok {
		t.Fatal("empty builder returned output")
	}
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	if _, ok := b.Output(); ok {
		t.Fatal("building state returned output")
	}
	sealLoop(t, b)
	if _, ok := b.Output(); !ok {
		t.Fatal("sealed builder did not return output")
	}
}

func TestStatsAccumulate(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 1, linearWeights(100)))
	first := sealLoop(t, b)
	beginLoop(t, b, loopRequest(2, loopSamples(410), 10, 310, 100, 2, linearWeights(100)))
	second := sealLoop(t, b)
	stats := b.Stats()
	if stats.Builds != 2 || stats.SealedBuilds != 2 {
		t.Fatalf("build counters = %+v, want two builds and two seals", stats)
	}
	wantSamples := len(first.Samples) + len(second.Samples)
	if stats.OutputSamples != wantSamples {
		t.Fatalf("OutputSamples = %d, want %d", stats.OutputSamples, wantSamples)
	}
	if err := b.Invalidate(); err != nil {
		t.Fatalf("Invalidate failed: %v", err)
	}
	if got := b.Stats().Invalidated; got != 1 {
		t.Fatalf("Invalidated = %d, want 1", got)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 2, linearWeights(100)))
	result := sealLoop(t, b)
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLoopBuilder(loopConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if got := restored.State(); got != impl.LoopStateSealed {
		t.Fatalf("restored State = %q, want %q", got, impl.LoopStateSealed)
	}
	if got := restored.RequestID(); got != 1 {
		t.Fatalf("restored RequestID = %d, want 1", got)
	}
	if !reflect.DeepEqual(restored.Stats(), b.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	out, ok := restored.Output()
	if !ok || !reflect.DeepEqual(out, result) {
		t.Fatalf("restored output = %+v/%v, want %+v", out, ok, result)
	}
	beginLoop(t, restored, loopRequest(2, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 2, 1, []int{0, 1, 3}))
	sealLoop(t, b)
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := b.State(); got != impl.LoopStateSealed {
		t.Fatalf("State after bad restore = %q, want %q", got, impl.LoopStateSealed)
	}
	if _, ok := b.Output(); !ok {
		t.Fatal("sealed output lost after bad restore")
	}
}

func TestOutputIsImmutableCopy(t *testing.T) {
	b := newLoopBuilder(loopConfig())
	beginLoop(t, b, loopRequest(1, loopSamples(410), 10, 310, 100, 1, linearWeights(100)))
	sealLoop(t, b)
	first, ok := b.Output()
	if !ok {
		t.Fatal("sealed builder did not return output")
	}
	if first.Samples[0] != 0 {
		t.Fatalf("first sample = %d, want 0", first.Samples[0])
	}
	first.Samples[0] = 999
	second, ok := b.Output()
	if !ok {
		t.Fatal("sealed builder did not return output after mutation")
	}
	if second.Samples[0] != 0 {
		t.Fatalf("sample after mutating a returned copy = %d, want 0", second.Samples[0])
	}
}
