package task

import (
	"errors"
	"math"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-render-09"
)

const trailEpsilon = 1e-9

func trailConfig() impl.TrailConfig {
	return impl.TrailConfig{
		MaxAnchors:         4,
		MinSpacing:         2,
		LifetimeFrames:     3,
		BaseWidth:          6,
		MaxSamplesPerFrame: 4,
	}
}

func newTrailBuilder() *impl.TrailRibbonBuilder {
	return impl.NewTrailRibbonBuilder(trailConfig())
}

func beginTrailFrame(t *testing.T, b *impl.TrailRibbonBuilder, frameID uint64) {
	t.Helper()
	if err := b.BeginFrame(frameID); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frameID, err)
	}
}

func mustSpawn(t *testing.T, b *impl.TrailRibbonBuilder, trailID string, x, y float64) {
	t.Helper()
	if err := b.Spawn(trailID, x, y); err != nil {
		t.Fatalf("Spawn(%q) failed: %v", trailID, err)
	}
}

func mustSample(t *testing.T, b *impl.TrailRibbonBuilder, trailID string, x, y float64) impl.SampleResult {
	t.Helper()
	result, err := b.Sample(trailID, x, y)
	if err != nil {
		t.Fatalf("Sample(%q, %v, %v) failed: %v", trailID, x, y, err)
	}
	return result
}

func nearTrail(a, b float64) bool {
	return math.Abs(a-b) <= trailEpsilon
}

func TestConfigAndFrameBasics(t *testing.T) {
	b := newTrailBuilder()
	if cfg := b.Config(); cfg.MaxAnchors != 4 || cfg.MinSpacing != 2 || cfg.LifetimeFrames != 3 {
		t.Fatalf("Config = %+v, want four anchors, spacing two and lifetime three", cfg)
	}
	if err := b.Spawn("trail", 0, 0); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("spawn without frame error = %v, want ErrNoFrame", err)
	}
	beginTrailFrame(t, b, 1)
	if err := b.Spawn("", 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank trail error = %v, want ErrInvalidRequest", err)
	}
	mustSpawn(t, b, "trail", 0, 0)
	if got := b.AnchorCount("trail"); got != 1 {
		t.Fatalf("anchor count = %d, want 1", got)
	}
	if state, ok := b.State("trail"); !ok || state != impl.TrailSampling {
		t.Fatalf("state = %q/%v, want sampling", state, ok)
	}
	if err := b.BeginFrame(2); !errors.Is(err, impl.ErrFrameOpen) {
		t.Fatalf("second BeginFrame error = %v, want ErrFrameOpen", err)
	}
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	if err := b.EndFrame(); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("second EndFrame error = %v, want ErrNoFrame", err)
	}
}

func TestFrameOrdering(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 5)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	if err := b.BeginFrame(4); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("decreasing frame error = %v, want ErrFrameOutOfOrder", err)
	}
	if err := b.BeginFrame(5); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("repeated frame error = %v, want ErrFrameOutOfOrder", err)
	}
	beginTrailFrame(t, b, 6)
}

func TestSpawnValidation(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	if err := b.Spawn("", 1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank spawn error = %v, want ErrInvalidRequest", err)
	}
	mustSpawn(t, b, "trail", 1, 1)
	if err := b.Spawn("trail", 2, 2); !errors.Is(err, impl.ErrTrailExists) {
		t.Fatalf("duplicate spawn error = %v, want ErrTrailExists", err)
	}
	if _, err := b.Sample("ghost", 3, 3); !errors.Is(err, impl.ErrTrailNotFound) {
		t.Fatalf("unknown trail sample error = %v, want ErrTrailNotFound", err)
	}
}

func TestSampleHonoursMinimumSpacing(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	first := mustSample(t, b, "trail", 3, 4)
	if !first.Appended || !nearTrail(first.Distance, 5) || first.Anchors != 2 {
		t.Fatalf("first sample = %+v, want appended at distance five", first)
	}
	second := mustSample(t, b, "trail", 4, 4)
	if second.Appended || !nearTrail(second.Distance, 1) || second.Anchors != 2 {
		t.Fatalf("close sample = %+v, want skipped at distance one", second)
	}
	third := mustSample(t, b, "trail", 7, 4)
	if !third.Appended || third.Anchors != 3 {
		t.Fatalf("far sample = %+v, want appended with three anchors", third)
	}
}

func TestAnchorCapEvictsOldest(t *testing.T) {
	cfg := trailConfig()
	cfg.MaxAnchors = 3
	b := impl.NewTrailRibbonBuilder(cfg)
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	mustSample(t, b, "trail", 3, 0)
	mustSample(t, b, "trail", 6, 0)
	last := mustSample(t, b, "trail", 9, 0)
	if last.Dropped != 1 || last.Anchors != 3 {
		t.Fatalf("capped sample = %+v, want one drop and three anchors", last)
	}
	anchors, ok := b.Anchors("trail")
	if !ok || len(anchors) != 3 || !nearTrail(anchors[0].X, 3) || !nearTrail(anchors[2].X, 9) {
		t.Fatalf("anchors = %+v/%v, want 3, 6 and 9", anchors, ok)
	}
}

func TestLifetimeExpiryOnFrameAdvance(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 2)
	mustSample(t, b, "trail", 3, 0)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 3)
	mustSample(t, b, "trail", 6, 0)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 4)
	mustSample(t, b, "trail", 9, 0)
	if got := b.AnchorCount("trail"); got != 3 {
		t.Fatalf("anchor count after expiry = %d, want 3", got)
	}
	anchors, ok := b.Anchors("trail")
	if !ok || !nearTrail(anchors[0].X, 3) {
		t.Fatalf("oldest anchor = %+v/%v, want x 3", anchors, ok)
	}
	if stats := b.Stats(); stats.Expired != 1 {
		t.Fatalf("expired count = %d, want 1", stats.Expired)
	}
}

func TestRibbonWidthShrinksWithRemainingLifetime(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 2)
	mustSample(t, b, "trail", 3, 0)
	mesh, err := b.Ribbon("trail")
	if err != nil {
		t.Fatalf("Ribbon failed: %v", err)
	}
	if len(mesh.Widths) != 2 {
		t.Fatalf("width count = %d, want 2", len(mesh.Widths))
	}
	if !nearTrail(mesh.Widths[0], 4) || !nearTrail(mesh.Widths[1], 6) {
		t.Fatalf("widths = %v, want [4 6]", mesh.Widths)
	}
	if len(mesh.Quads) != 1 || len(mesh.Vertices) != 4 {
		t.Fatalf("mesh = %+v, want one quad with four vertices", mesh)
	}
}

func TestCollectAndFinishTransitions(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	mustSample(t, b, "trail", 3, 0)
	if err := b.Collect("trail"); err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if state, ok := b.State("trail"); !ok || state != impl.TrailCollecting {
		t.Fatalf("state after collect = %q/%v, want collecting", state, ok)
	}
	if err := b.Collect("trail"); err != nil {
		t.Fatalf("second Collect failed: %v", err)
	}
	if err := b.Finish("trail"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if state, ok := b.State("trail"); !ok || state != impl.TrailGone {
		t.Fatalf("state after finish = %q/%v, want gone", state, ok)
	}
	if got := b.AnchorCount("trail"); got != 0 {
		t.Fatalf("anchor count after finish = %d, want 0", got)
	}
	if _, err := b.Ribbon("trail"); !errors.Is(err, impl.ErrTrailGone) {
		t.Fatalf("ribbon after finish error = %v, want ErrTrailGone", err)
	}
	if _, err := b.Sample("trail", 6, 0); !errors.Is(err, impl.ErrTrailGone) {
		t.Fatalf("sample after finish error = %v, want ErrTrailGone", err)
	}
}

func TestSampleBudgetPerFrame(t *testing.T) {
	cfg := trailConfig()
	cfg.MaxSamplesPerFrame = 2
	b := impl.NewTrailRibbonBuilder(cfg)
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	mustSample(t, b, "trail", 3, 0)
	mustSample(t, b, "trail", 6, 0)
	if _, err := b.Sample("trail", 9, 0); !errors.Is(err, impl.ErrSampleBudget) {
		t.Fatalf("sample over budget error = %v, want ErrSampleBudget", err)
	}
	if got := b.AnchorCount("trail"); got != 3 {
		t.Fatalf("anchor count = %d, want 3", got)
	}
}

func TestAnchorsReturnsCopy(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	mustSample(t, b, "trail", 3, 0)
	anchors, ok := b.Anchors("trail")
	if !ok || len(anchors) != 2 {
		t.Fatalf("anchors = %+v/%v, want two anchors", anchors, ok)
	}
	anchors[0].X = 99
	again, ok := b.Anchors("trail")
	if !ok || !nearTrail(again[0].X, 0) {
		t.Fatalf("anchors after mutation = %+v/%v, want the original first anchor", again, ok)
	}
}

func TestRemoveTrail(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	if err := b.Remove("trail"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if got := b.AnchorCount("trail"); got != 0 {
		t.Fatalf("anchor count after remove = %d, want 0", got)
	}
	if _, ok := b.State("trail"); ok {
		t.Fatal("removed trail still reports a state")
	}
	if _, err := b.Ribbon("trail"); !errors.Is(err, impl.ErrTrailNotFound) {
		t.Fatalf("ribbon after remove error = %v, want ErrTrailNotFound", err)
	}
	if err := b.Remove("trail"); !errors.Is(err, impl.ErrTrailNotFound) {
		t.Fatalf("second remove error = %v, want ErrTrailNotFound", err)
	}
}

func TestStatsCountAppendedAndSkippedSamples(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	mustSample(t, b, "trail", 3, 0)
	mustSample(t, b, "trail", 4, 0)
	mustSample(t, b, "trail", 3, 2.5)
	stats := b.Stats()
	if stats.Trails != 1 || stats.Anchors != 3 {
		t.Fatalf("trail stats = %+v, want one trail with three anchors", stats)
	}
	if stats.Appended != 2 || stats.Skipped != 1 || stats.Samples != 3 {
		t.Fatalf("sample stats = %+v, want two appended and one skipped from three samples", stats)
	}
	if stats.Dropped != 0 || stats.Expired != 0 {
		t.Fatalf("loss stats = %+v, want no drops and no expiry", stats)
	}
}

func TestSnapshotRestorePreservesTrailsAndFrame(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 2)
	mustSample(t, b, "trail", 3, 0)
	if err := b.Collect("trail"); err != nil {
		t.Fatalf("Collect failed: %v", err)
	}
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTrailBuilder()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if state, ok := restored.State("trail"); !ok || state != impl.TrailCollecting {
		t.Fatalf("restored state = %q/%v, want collecting", state, ok)
	}
	if got := restored.AnchorCount("trail"); got != 2 {
		t.Fatalf("restored anchor count = %d, want 2", got)
	}
	if err := restored.BeginFrame(2); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("restored frame ordering error = %v, want ErrFrameOutOfOrder", err)
	}
	beginTrailFrame(t, restored, 3)
	mesh, err := restored.Ribbon("trail")
	if err != nil {
		t.Fatalf("Ribbon after restore failed: %v", err)
	}
	if !nearTrail(mesh.Widths[0], 2) || !nearTrail(mesh.Widths[1], 4) {
		t.Fatalf("restored widths = %v, want [2 4]", mesh.Widths)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsTrails(t *testing.T) {
	b := newTrailBuilder()
	beginTrailFrame(t, b, 1)
	mustSpawn(t, b, "trail", 0, 0)
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := b.AnchorCount("trail"); got != 1 {
		t.Fatalf("anchor count after rejected restore = %d, want 1", got)
	}
	if err := b.EndFrame(); err != nil {
		t.Fatalf("EndFrame failed: %v", err)
	}
	beginTrailFrame(t, b, 2)
}

func TestRibbonReplayIsDeterministic(t *testing.T) {
	run := func() impl.RibbonMesh {
		b := newTrailBuilder()
		beginTrailFrame(t, b, 1)
		mustSpawn(t, b, "trail", 0, 0)
		mustSample(t, b, "trail", 3, 0)
		mustSample(t, b, "trail", 6, 2)
		if err := b.Collect("trail"); err != nil {
			t.Fatalf("Collect failed: %v", err)
		}
		mesh, err := b.Ribbon("trail")
		if err != nil {
			t.Fatalf("Ribbon failed: %v", err)
		}
		return mesh
	}
	first := run()
	second := run()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replayed ribbons differ: %+v vs %+v", first, second)
	}
}
