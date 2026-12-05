package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-render-01"
)

func newMorphArbiter(max int) *impl.MorphTargetArbiter {
	return impl.NewMorphTargetArbiter(impl.MorphConfig{MaxActive: max})
}

func morphDefinition(id, channel string, priority int, deltas ...impl.VertexDelta) impl.MorphTargetDefinition {
	return impl.MorphTargetDefinition{ID: id, Channel: channel, Priority: priority, Deltas: deltas}
}

func mustMorphRegister(t *testing.T, a *impl.MorphTargetArbiter, def impl.MorphTargetDefinition) {
	t.Helper()
	if err := a.Register(def); err != nil {
		t.Fatalf("Register(%q) failed: %v", def.ID, err)
	}
}

func mustMorphActive(t *testing.T, a *impl.MorphTargetArbiter, id string, weight int) {
	t.Helper()
	if err := a.Activate(id); err != nil {
		t.Fatalf("Activate(%q) failed: %v", id, err)
	}
	if err := a.SetWeight(id, weight); err != nil {
		t.Fatalf("SetWeight(%q, %d) failed: %v", id, weight, err)
	}
}

func morphInfo(t *testing.T, a *impl.MorphTargetArbiter, id string) impl.MorphTargetInfo {
	t.Helper()
	for _, info := range a.Targets() {
		if info.ID == id {
			return info
		}
	}
	t.Fatalf("target %q is not registered", id)
	return impl.MorphTargetInfo{}
}

func morphScenario(t *testing.T) *impl.MorphTargetArbiter {
	t.Helper()
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("a", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}}))
	mustMorphRegister(t, a, morphDefinition("b", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 20}}))
	mustMorphActive(t, a, "a", 300)
	mustMorphActive(t, a, "b", 200)
	return a
}

func TestRegisterValidatesDefinition(t *testing.T) {
	a := newMorphArbiter(2)
	if err := a.Register(impl.MorphTargetDefinition{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank definition error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Register(impl.MorphTargetDefinition{ID: "t1", Channel: " ", Priority: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank channel error = %v, want ErrInvalidRequest", err)
	}
	if err := a.Register(impl.MorphTargetDefinition{ID: "t1", Channel: "face", Priority: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
	duplicateVertex := []impl.VertexDelta{
		{Vertex: 0, Offset: impl.Vec3{X: 1}},
		{Vertex: 0, Offset: impl.Vec3{X: 2}},
	}
	if err := a.Register(morphDefinition("t1", "face", 0, duplicateVertex...)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate vertex delta error = %v, want ErrInvalidRequest", err)
	}
}

func TestRegisterKeepsFirstDefinition(t *testing.T) {
	a := newMorphArbiter(2)
	first := morphDefinition("t1", "face", 3, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}})
	mustMorphRegister(t, a, first)
	second := morphDefinition("t1", "body", 9, impl.VertexDelta{Vertex: 1, Offset: impl.Vec3{X: 99}})
	if err := a.Register(second); !errors.Is(err, impl.ErrTargetExists) {
		t.Fatalf("duplicate target error = %v, want ErrTargetExists", err)
	}
	infos := a.Targets()
	if len(infos) != 1 {
		t.Fatalf("registered targets = %d, want 1", len(infos))
	}
	if infos[0].Priority != 3 || infos[0].Channel != "face" || infos[0].State != impl.MorphRegistered {
		t.Fatalf("kept definition = %+v, want the first face target in the registered state", infos[0])
	}
}

func TestActivateUnknownTarget(t *testing.T) {
	a := newMorphArbiter(2)
	if err := a.Activate("ghost"); !errors.Is(err, impl.ErrTargetUnknown) {
		t.Fatalf("unknown activation error = %v, want ErrTargetUnknown", err)
	}
	mustMorphRegister(t, a, morphDefinition("t1", "face", 0))
	if err := a.Activate("t1"); err != nil {
		t.Fatalf("Activate(t1) failed: %v", err)
	}
	if info := morphInfo(t, a, "t1"); info.State != impl.MorphActive {
		t.Fatalf("state after activation = %q, want active", info.State)
	}
}

func TestSetWeightBounds(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("t1", "face", 0))
	mustMorphActive(t, a, "t1", 100)
	if err := a.SetWeight("t1", -1); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("negative weight error = %v, want ErrInvalidWeight", err)
	}
	if err := a.SetWeight("t1", 1001); !errors.Is(err, impl.ErrInvalidWeight) {
		t.Fatalf("oversized weight error = %v, want ErrInvalidWeight", err)
	}
	if err := a.SetWeight("t1", 400); err != nil {
		t.Fatalf("SetWeight(t1, 400) failed: %v", err)
	}
	if info := morphInfo(t, a, "t1"); info.Weight != 400 {
		t.Fatalf("stored weight = %d, want 400", info.Weight)
	}
}

func TestQuotaSelectsHighestWeights(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("a", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 1}}))
	mustMorphRegister(t, a, morphDefinition("b", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 1}}))
	mustMorphRegister(t, a, morphDefinition("c", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 1}}))
	mustMorphActive(t, a, "a", 100)
	mustMorphActive(t, a, "b", 300)
	mustMorphActive(t, a, "c", 200)
	comp, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
	if !reflect.DeepEqual(comp.Selected, []string{"b", "c"}) {
		t.Fatalf("selected = %v, want [b c]", comp.Selected)
	}
	if comp.Weights["b"] != 600 || comp.Weights["c"] != 400 {
		t.Fatalf("normalized weights = %v, want b=600 c=400", comp.Weights)
	}
	stats := a.Stats()
	if stats.Active != 2 || stats.Excluded != 1 || stats.Frame != 1 {
		t.Fatalf("stats = %+v, want two active, one excluded and frame 1", stats)
	}
	if err := a.SetWeight("a", 400); err != nil {
		t.Fatalf("SetWeight(a, 400) failed: %v", err)
	}
	comp, err = a.CommitFrame()
	if err != nil {
		t.Fatalf("second CommitFrame failed: %v", err)
	}
	if !reflect.DeepEqual(comp.Selected, []string{"a", "b"}) {
		t.Fatalf("second selected = %v, want [a b]", comp.Selected)
	}
}

func TestQuotaUnlimitedWhenNonPositive(t *testing.T) {
	a := newMorphArbiter(0)
	for _, id := range []string{"a", "b", "c"} {
		mustMorphRegister(t, a, morphDefinition(id, "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 1}}))
	}
	mustMorphActive(t, a, "a", 100)
	mustMorphActive(t, a, "b", 200)
	mustMorphActive(t, a, "c", 300)
	comp, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame with no quota failed: %v", err)
	}
	if len(comp.Selected) != 3 {
		t.Fatalf("selected = %v, want all three targets", comp.Selected)
	}
	if stats := a.Stats(); stats.Excluded != 0 {
		t.Fatalf("excluded = %d, want 0 when the quota is unlimited", stats.Excluded)
	}
}

func TestWeightsAreNormalizedPerFrame(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("a", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 4}}))
	mustMorphRegister(t, a, morphDefinition("b", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 4}}))
	mustMorphActive(t, a, "a", 100)
	mustMorphActive(t, a, "b", 300)
	comp, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
	if comp.Weights["a"] != 250 || comp.Weights["b"] != 750 {
		t.Fatalf("normalized weights = %v, want a=250 b=750", comp.Weights)
	}
	if got := comp.Deltas[0]; got != (impl.Vec3{X: 4}) {
		t.Fatalf("vertex 0 delta = %+v, want X=4", got)
	}
}

func TestHighestPriorityChannelWinsPerVertex(t *testing.T) {
	a := newMorphArbiter(2)
	low := morphDefinition("a", "body", 0,
		impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}},
		impl.VertexDelta{Vertex: 1, Offset: impl.Vec3{X: 10}},
	)
	high := morphDefinition("b", "face", 5,
		impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 4}},
	)
	mustMorphRegister(t, a, low)
	mustMorphRegister(t, a, high)
	mustMorphActive(t, a, "a", 500)
	mustMorphActive(t, a, "b", 500)
	comp, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
	if got := comp.Deltas[0]; got != (impl.Vec3{X: 2}) {
		t.Fatalf("shared vertex delta = %+v, want the high priority contribution X=2", got)
	}
	if got := comp.Deltas[1]; got != (impl.Vec3{X: 5}) {
		t.Fatalf("exclusive vertex delta = %+v, want X=5", got)
	}
	if len(comp.Deltas) != 2 {
		t.Fatalf("delta vertices = %v, want exactly two", comp.Deltas)
	}
}

func TestSparseDeltasOnlyTouchListedVertices(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("a", "face", 0,
		impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}},
		impl.VertexDelta{Vertex: 2, Offset: impl.Vec3{Y: 20}},
	))
	mustMorphRegister(t, a, morphDefinition("b", "face", 0,
		impl.VertexDelta{Vertex: 1, Offset: impl.Vec3{Z: 30}},
	))
	mustMorphActive(t, a, "a", 500)
	mustMorphActive(t, a, "b", 500)
	comp, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
	if len(comp.Deltas) != 3 {
		t.Fatalf("delta vertices = %v, want exactly three", comp.Deltas)
	}
	for _, vertex := range []int{0, 1, 2} {
		if _, ok := comp.Deltas[vertex]; !ok {
			t.Fatalf("vertex %d missing from %v", vertex, comp.Deltas)
		}
	}
	if _, ok := comp.Deltas[3]; ok {
		t.Fatalf("unlisted vertex 3 appeared in %v", comp.Deltas)
	}
}

func TestCommitFrameIsDeterministic(t *testing.T) {
	first, err := morphScenario(t).CommitFrame()
	if err != nil {
		t.Fatalf("first CommitFrame failed: %v", err)
	}
	second, err := morphScenario(t).CommitFrame()
	if err != nil {
		t.Fatalf("second CommitFrame failed: %v", err)
	}
	if first.Frame != 1 || second.Frame != 1 {
		t.Fatalf("frames = %d/%d, want 1/1", first.Frame, second.Frame)
	}
	if !reflect.DeepEqual(first.Selected, second.Selected) ||
		!reflect.DeepEqual(first.Weights, second.Weights) ||
		!reflect.DeepEqual(first.Deltas, second.Deltas) {
		t.Fatalf("two identical arbiters diverged: %+v vs %+v", first, second)
	}
}

func TestCommitFrameAdvancesEveryCall(t *testing.T) {
	a := morphScenario(t)
	first, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("first CommitFrame failed: %v", err)
	}
	second, err := a.CommitFrame()
	if err != nil {
		t.Fatalf("second CommitFrame failed: %v", err)
	}
	if first.Frame != 1 || second.Frame != 2 {
		t.Fatalf("frames = %d/%d, want 1/2", first.Frame, second.Frame)
	}
	if !reflect.DeepEqual(first.Selected, second.Selected) ||
		!reflect.DeepEqual(first.Weights, second.Weights) ||
		!reflect.DeepEqual(first.Deltas, second.Deltas) {
		t.Fatalf("unchanged weights produced different compositions: %+v vs %+v", first, second)
	}
}

func TestFadeOutStopsTarget(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("t1", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}}))
	mustMorphActive(t, a, "t1", 1000)
	if err := a.FadeOut("t1", 2); err != nil {
		t.Fatalf("FadeOut failed: %v", err)
	}
	if _, err := a.CommitFrame(); err != nil {
		t.Fatalf("CommitFrame during fade failed: %v", err)
	}
	info := morphInfo(t, a, "t1")
	if info.State != impl.MorphFading || info.Weight != 500 || info.FadeLeft != 1 {
		t.Fatalf("fading target = %+v, want weight 500 with one fade frame left", info)
	}
	if _, err := a.CommitFrame(); err != nil {
		t.Fatalf("CommitFrame at fade end failed: %v", err)
	}
	info = morphInfo(t, a, "t1")
	if info.State != impl.MorphStopped || info.Weight != 0 || info.Selected {
		t.Fatalf("stopped target = %+v, want zero weight and not selected", info)
	}
	if stats := a.Stats(); stats.Stopped != 1 {
		t.Fatalf("stopped count = %d, want 1", stats.Stopped)
	}
}

func TestUnregisterRemovesTarget(t *testing.T) {
	a := newMorphArbiter(2)
	mustMorphRegister(t, a, morphDefinition("t1", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}}))
	mustMorphActive(t, a, "t1", 500)
	if err := a.Unregister("t1"); err != nil {
		t.Fatalf("Unregister failed: %v", err)
	}
	if infos := a.Targets(); len(infos) != 0 {
		t.Fatalf("targets after unregister = %+v, want none", infos)
	}
	if err := a.SetWeight("t1", 100); !errors.Is(err, impl.ErrTargetUnknown) {
		t.Fatalf("weight of removed target error = %v, want ErrTargetUnknown", err)
	}
	if stats := a.Stats(); stats.Registered != 0 {
		t.Fatalf("registered count = %d, want 0", stats.Registered)
	}
}

func TestConcurrentCommitsGetUniqueFrames(t *testing.T) {
	a := newMorphArbiter(1)
	mustMorphRegister(t, a, morphDefinition("t1", "face", 0, impl.VertexDelta{Vertex: 0, Offset: impl.Vec3{X: 10}}))
	mustMorphActive(t, a, "t1", 500)

	const workers = 30
	type commitResult struct {
		frame uint64
		err   error
	}
	results := make(chan commitResult, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			comp, err := a.CommitFrame()
			results <- commitResult{frame: comp.Frame, err: err}
		}()
	}
	wg.Wait()
	close(results)
	seen := make(map[uint64]bool, workers)
	for result := range results {
		if result.err != nil {
			t.Fatalf("concurrent CommitFrame error = %v, want nil", result.err)
		}
		if seen[result.frame] {
			t.Fatalf("frame %d was committed twice", result.frame)
		}
		seen[result.frame] = true
	}
	if len(seen) != workers {
		t.Fatalf("committed frames = %d, want %d", len(seen), workers)
	}
	if stats := a.Stats(); stats.Frame != workers {
		t.Fatalf("frame after concurrent commits = %d, want %d", stats.Frame, workers)
	}
}

func TestSnapshotRestoreAndMalformedPayload(t *testing.T) {
	a := morphScenario(t)
	if _, err := a.CommitFrame(); err != nil {
		t.Fatalf("CommitFrame failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMorphArbiter(1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Frame != 1 {
		t.Fatalf("restored frame = %d, want 1", stats.Frame)
	}
	if info := morphInfo(t, restored, "a"); info.Weight != 300 {
		t.Fatalf("restored weight a = %d, want 300", info.Weight)
	}
	comp, err := restored.CommitFrame()
	if err != nil {
		t.Fatalf("CommitFrame after restore failed: %v", err)
	}
	if comp.Frame != 2 {
		t.Fatalf("frame after restore = %d, want 2", comp.Frame)
	}
	if err := restored.Restore([]byte("not-a-morph-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := restored.Stats(); stats.Frame != 2 {
		t.Fatalf("frame after malformed restore = %d, want 2", stats.Frame)
	}
	if info := morphInfo(t, restored, "a"); info.Weight != 300 {
		t.Fatalf("weight after malformed restore = %d, want 300", info.Weight)
	}
}
