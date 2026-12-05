package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-render-02"
)

func newOptimizer(size int) *impl.VertexCacheOptimizer {
	return impl.NewVertexCacheOptimizer(impl.VertexCacheConfig{CacheSize: size})
}

func mustLoadTriangles(t *testing.T, o *impl.VertexCacheOptimizer, triangles ...impl.Triangle) {
	t.Helper()
	if err := o.LoadTriangles(triangles); err != nil {
		t.Fatalf("LoadTriangles(%v) failed: %v", triangles, err)
	}
}

func mustAdvance(t *testing.T, o *impl.VertexCacheOptimizer, limit int) []impl.Triangle {
	t.Helper()
	out, err := o.Advance(limit)
	if err != nil {
		t.Fatalf("Advance(%d) failed: %v", limit, err)
	}
	return out
}

func needTriangle(t *testing.T, got, want impl.Triangle) {
	t.Helper()
	if got != want {
		t.Fatalf("triangle = %+v, want %+v", got, want)
	}
}

func TestLoadTrianglesRejectsInvalidInput(t *testing.T) {
	badConfig := newOptimizer(0)
	if err := badConfig.LoadTriangles([]impl.Triangle{{A: 0, B: 1, C: 2}}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("zero cache size error = %v, want ErrInvalidConfig", err)
	}
	o := newOptimizer(4)
	if err := o.LoadTriangles(nil); !errors.Is(err, impl.ErrEmptyInput) {
		t.Fatalf("empty input error = %v, want ErrEmptyInput", err)
	}
	if err := o.LoadTriangles([]impl.Triangle{{A: -1, B: 0, C: 1}}); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("negative index error = %v, want ErrInvalidTriangle", err)
	}
	if err := o.LoadTriangles([]impl.Triangle{{A: 2, B: 2, C: 3}}); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("repeated index error = %v, want ErrInvalidTriangle", err)
	}
}

func TestLoadTrianglesRejectsSecondLoad(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o, impl.Triangle{A: 0, B: 1, C: 2})
	if err := o.LoadTriangles([]impl.Triangle{{A: 0, B: 1, C: 2}}); !errors.Is(err, impl.ErrAlreadyLoaded) {
		t.Fatalf("second load error = %v, want ErrAlreadyLoaded", err)
	}
}

func TestAdvanceRequiresLoadedTriangles(t *testing.T) {
	o := newOptimizer(4)
	if _, err := o.Advance(1); !errors.Is(err, impl.ErrNotLoaded) {
		t.Fatalf("advance before load error = %v, want ErrNotLoaded", err)
	}
	mustLoadTriangles(t, o, impl.Triangle{A: 0, B: 1, C: 2})
	if _, err := o.Advance(0); !errors.Is(err, impl.ErrInvalidAdvance) {
		t.Fatalf("zero advance error = %v, want ErrInvalidAdvance", err)
	}
}

func TestAdvanceClampsToRemaining(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 3, B: 4, C: 5},
	)
	out := mustAdvance(t, o, 10)
	if len(out) != 2 {
		t.Fatalf("clamped advance produced %d triangles, want 2", len(out))
	}
	if !o.IsComplete() {
		t.Fatal("optimizer is not complete after processing every triangle")
	}
	if _, err := o.Advance(1); !errors.Is(err, impl.ErrComplete) {
		t.Fatalf("advance after completion error = %v, want ErrComplete", err)
	}
}

func TestFirstAdvanceBuildsCacheAndHits(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 0, B: 1, C: 3},
	)
	out := mustAdvance(t, o, 2)
	if len(out) != 2 {
		t.Fatalf("advance produced %d triangles, want 2", len(out))
	}
	if hits := o.TotalHits(); hits != 2 {
		t.Fatalf("total hits = %d, want 2", hits)
	}
	if contents := o.CacheContents(); len(contents) != 4 {
		t.Fatalf("cache contents = %v, want four vertices", contents)
	}
}

func TestGreedyPrefersHighestHits(t *testing.T) {
	o := newOptimizer(3)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 1, B: 2, C: 3},
		impl.Triangle{A: 4, B: 5, C: 6},
	)
	needTriangle(t, mustAdvance(t, o, 1)[0], impl.Triangle{A: 0, B: 1, C: 2})
	needTriangle(t, mustAdvance(t, o, 1)[0], impl.Triangle{A: 1, B: 2, C: 3})
	if hits := o.TotalHits(); hits != 2 {
		t.Fatalf("total hits = %d, want 2 after the greedy pick", hits)
	}
}

func TestTieBreaksByInputOrder(t *testing.T) {
	o := newOptimizer(3)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 3, B: 4, C: 5},
		impl.Triangle{A: 0, B: 1, C: 2},
	)
	needTriangle(t, mustAdvance(t, o, 1)[0], impl.Triangle{A: 3, B: 4, C: 5})
}

func TestBatchProgressAndOutput(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 3, B: 4, C: 5},
		impl.Triangle{A: 6, B: 7, C: 8},
	)
	out := mustAdvance(t, o, 2)
	if len(out) != 2 || len(o.Output()) != 2 {
		t.Fatalf("output sizes = %d/%d, want 2/2", len(out), len(o.Output()))
	}
	if remaining := o.Remaining(); remaining != 1 {
		t.Fatalf("remaining = %d, want 1", remaining)
	}
	if o.IsComplete() {
		t.Fatal("optimizer reported complete with one triangle left")
	}
	if stats := o.Stats(); stats.Processed != 2 || stats.Remaining != 1 {
		t.Fatalf("stats = %+v, want two processed and one remaining", stats)
	}
}

func TestCacheEvictsLeastRecentlyUsed(t *testing.T) {
	o := newOptimizer(2)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 0, B: 3, C: 4},
	)
	mustAdvance(t, o, 1)
	if contents := o.CacheContents(); !reflect.DeepEqual(contents, []int{1, 2}) {
		t.Fatalf("cache after first triangle = %v, want [1 2]", contents)
	}
	mustAdvance(t, o, 1)
	if contents := o.CacheContents(); !reflect.DeepEqual(contents, []int{3, 4}) {
		t.Fatalf("cache after eviction = %v, want [3 4]", contents)
	}
	if hits := o.TotalHits(); hits != 0 {
		t.Fatalf("total hits = %d, want 0 for two disjoint triangles", hits)
	}
}

func TestHitsAccumulateAcrossAdvanceCalls(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 0, B: 1, C: 3},
		impl.Triangle{A: 0, B: 1, C: 4},
	)
	mustAdvance(t, o, 1)
	out := mustAdvance(t, o, 2)
	needTriangle(t, out[0], impl.Triangle{A: 0, B: 1, C: 3})
	needTriangle(t, out[1], impl.Triangle{A: 0, B: 1, C: 4})
	if hits := o.TotalHits(); hits != 4 {
		t.Fatalf("total hits = %d, want 4", hits)
	}
}

func TestStatsReportCounts(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 3, B: 4, C: 5},
		impl.Triangle{A: 6, B: 7, C: 8},
	)
	mustAdvance(t, o, 2)
	want := impl.VertexCacheStats{
		Loaded:    3,
		Processed: 2,
		Remaining: 1,
		Hits:      0,
		Misses:    6,
		CacheSize: 4,
		Complete:  false,
	}
	if got := o.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
}

func TestSnapshotRestorePreservesProgress(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 0, B: 1, C: 3},
		impl.Triangle{A: 0, B: 1, C: 4},
	)
	mustAdvance(t, o, 1)
	data, err := o.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newOptimizer(8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().CacheSize != 4 {
		t.Fatalf("restored cache size = %d, want 4", restored.Config().CacheSize)
	}
	if restored.Remaining() != 2 || restored.IsComplete() {
		t.Fatalf("restored progress = remaining %d complete %v, want remaining 2 incomplete", restored.Remaining(), restored.IsComplete())
	}
	if !reflect.DeepEqual(restored.CacheContents(), o.CacheContents()) {
		t.Fatalf("restored cache = %v, want %v", restored.CacheContents(), o.CacheContents())
	}
	if restored.TotalHits() != o.TotalHits() {
		t.Fatalf("restored hits = %d, want %d", restored.TotalHits(), o.TotalHits())
	}
	out := mustAdvance(t, restored, 1)
	if len(out) != 1 {
		t.Fatalf("advance after restore produced %d triangles, want 1", len(out))
	}
	if restored.IsComplete() {
		t.Fatal("restored optimizer completed after a single advance")
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 3, B: 4, C: 5},
		impl.Triangle{A: 6, B: 7, C: 8},
	)
	mustAdvance(t, o, 1)
	beforeHits := o.TotalHits()
	if err := o.Restore([]byte("not-a-vertex-cache-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if remaining := o.Remaining(); remaining != 2 {
		t.Fatalf("remaining after malformed restore = %d, want 2", remaining)
	}
	if hits := o.TotalHits(); hits != beforeHits {
		t.Fatalf("hits after malformed restore = %d, want %d", hits, beforeHits)
	}
}

func TestResetReturnsToUnloadedState(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o, impl.Triangle{A: 0, B: 1, C: 2})
	mustAdvance(t, o, 1)
	if err := o.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if _, err := o.Advance(1); !errors.Is(err, impl.ErrNotLoaded) {
		t.Fatalf("advance after reset error = %v, want ErrNotLoaded", err)
	}
	mustLoadTriangles(t, o,
		impl.Triangle{A: 9, B: 8, C: 7},
		impl.Triangle{A: 6, B: 5, C: 4},
	)
	if remaining := o.Remaining(); remaining != 2 {
		t.Fatalf("remaining after reload = %d, want 2", remaining)
	}
}

func TestAdvanceRejectsNegativeLimit(t *testing.T) {
	o := newOptimizer(4)
	mustLoadTriangles(t, o,
		impl.Triangle{A: 0, B: 1, C: 2},
		impl.Triangle{A: 3, B: 4, C: 5},
	)
	if _, err := o.Advance(-3); !errors.Is(err, impl.ErrInvalidAdvance) {
		t.Fatalf("negative advance error = %v, want ErrInvalidAdvance", err)
	}
	if remaining := o.Remaining(); remaining != 2 {
		t.Fatalf("remaining after rejected advance = %d, want 2", remaining)
	}
}
