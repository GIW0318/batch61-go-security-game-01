package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-render-05"
)

func validTileConfig() impl.TileConfig {
	return impl.TileConfig{
		TileSize:        10,
		TilesX:          4,
		TilesY:          4,
		PerTileLimit:    4,
		OverflowLimit:   4,
		MaxTotalIndices: 64,
	}
}

func newTileAssigner(cfg impl.TileConfig) *impl.TileIndexAssigner {
	return impl.NewTileIndexAssigner(cfg)
}

func screenTriangle(id, minX, minY, maxX, maxY int) impl.ScreenTriangle {
	return impl.ScreenTriangle{
		ID: id,
		V0: impl.Vec2{X: minX, Y: minY},
		V1: impl.Vec2{X: maxX, Y: minY},
		V2: impl.Vec2{X: minX, Y: maxY},
	}
}

func mustBeginFrame(t *testing.T, a *impl.TileIndexAssigner, frame uint64) {
	t.Helper()
	if err := a.BeginFrame(frame); err != nil {
		t.Fatalf("BeginFrame(%d) failed: %v", frame, err)
	}
}

func mustAddTriangle(t *testing.T, a *impl.TileIndexAssigner, tri impl.ScreenTriangle) {
	t.Helper()
	if err := a.AddTriangle(tri); err != nil {
		t.Fatalf("AddTriangle(%+v) failed: %v", tri, err)
	}
}

func mustBuild(t *testing.T, a *impl.TileIndexAssigner) {
	t.Helper()
	if err := a.Build(); err != nil {
		t.Fatalf("Build failed: %v", err)
	}
}

func TestConfigValidation(t *testing.T) {
	base := validTileConfig()
	cases := []struct {
		name string
		cfg  impl.TileConfig
	}{
		{"zero tile size", func() impl.TileConfig { c := base; c.TileSize = 0; return c }()},
		{"zero tile columns", func() impl.TileConfig { c := base; c.TilesX = 0; return c }()},
		{"zero per tile limit", func() impl.TileConfig { c := base; c.PerTileLimit = 0; return c }()},
		{"negative overflow limit", func() impl.TileConfig { c := base; c.OverflowLimit = -1; return c }()},
		{"zero global budget", func() impl.TileConfig { c := base; c.MaxTotalIndices = 0; return c }()},
	}
	for _, tc := range cases {
		a := newTileAssigner(tc.cfg)
		if err := a.BeginFrame(1); !errors.Is(err, impl.ErrInvalidConfig) {
			t.Fatalf("%s error = %v, want ErrInvalidConfig", tc.name, err)
		}
	}
	a := newTileAssigner(base)
	if err := a.BeginFrame(1); err != nil {
		t.Fatalf("valid config failed: %v", err)
	}
}

func TestBeginFrameRequiresIncreasingFrame(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	if err := a.BeginFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated frame error = %v, want ErrFrameOrder", err)
	}
	if err := a.BeginFrame(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("regressed frame error = %v, want ErrFrameOrder", err)
	}
	mustBeginFrame(t, a, 2)
}

func TestAddTriangleValidation(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	if err := a.AddTriangle(screenTriangle(1, 1, 1, 5, 5)); !errors.Is(err, impl.ErrNoFrame) {
		t.Fatalf("add before frame error = %v, want ErrNoFrame", err)
	}
	mustBeginFrame(t, a, 1)
	if err := a.AddTriangle(screenTriangle(0, 1, 1, 5, 5)); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("zero identifier error = %v, want ErrInvalidTriangle", err)
	}
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 5, 5))
	if err := a.AddTriangle(screenTriangle(1, 2, 2, 6, 6)); !errors.Is(err, impl.ErrDuplicateTriangle) {
		t.Fatalf("duplicate identifier error = %v, want ErrDuplicateTriangle", err)
	}
}

func TestAddTriangleRejectsOutOfGrid(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	if err := a.AddTriangle(screenTriangle(1, 50, 50, 60, 60)); !errors.Is(err, impl.ErrOutOfGrid) {
		t.Fatalf("right side triangle error = %v, want ErrOutOfGrid", err)
	}
	if err := a.AddTriangle(screenTriangle(2, -20, -20, -5, -5)); !errors.Is(err, impl.ErrOutOfGrid) {
		t.Fatalf("negative triangle error = %v, want ErrOutOfGrid", err)
	}
}

func TestBuildRequiresTriangles(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	if err := a.Build(); !errors.Is(err, impl.ErrNoTriangles) {
		t.Fatalf("empty build error = %v, want ErrNoTriangles", err)
	}
}

func TestBuildAssignsSingleTile(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)
	bin, ok := a.BinAt(0, 0)
	if !ok {
		t.Fatal("tile (0,0) is missing from the committed bins")
	}
	if !reflect.DeepEqual(bin.Indices, []int{1}) || len(bin.Overflow) != 0 || bin.Dropped != 0 {
		t.Fatalf("tile bin = %+v, want only index 1 in the main area", bin)
	}
	want := impl.TileStats{Frame: 1, Triangles: 1, Tiles: 1, Assigned: 1, Overflowed: 0, Dropped: 0, Committed: true}
	if got := a.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
}

func TestBuildSpansMultipleTiles(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 21, 19))
	mustBuild(t, a)
	for _, tile := range []impl.TileCoord{{X: 0, Y: 0}, {X: 1, Y: 0}, {X: 2, Y: 0}, {X: 0, Y: 1}, {X: 1, Y: 1}, {X: 2, Y: 1}} {
		bin, ok := a.BinAt(tile.X, tile.Y)
		if !ok {
			t.Fatalf("tile %+v is missing from the committed bins", tile)
		}
		if !reflect.DeepEqual(bin.Indices, []int{1}) {
			t.Fatalf("tile %+v indices = %v, want [1]", tile, bin.Indices)
		}
	}
	if _, ok := a.BinAt(3, 3); ok {
		t.Fatal("uncovered tile (3,3) was committed")
	}
	if stats := a.Stats(); stats.Tiles != 6 || stats.Assigned != 6 {
		t.Fatalf("stats = %+v, want six covered tiles", stats)
	}
}

func TestPerTileLimitUsesOverflow(t *testing.T) {
	cfg := validTileConfig()
	cfg.PerTileLimit = 1
	cfg.OverflowLimit = 3
	a := newTileAssigner(cfg)
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 5, 5))
	mustAddTriangle(t, a, screenTriangle(2, 2, 2, 6, 6))
	mustBuild(t, a)
	bin, ok := a.BinAt(0, 0)
	if !ok {
		t.Fatal("tile (0,0) is missing from the committed bins")
	}
	if !reflect.DeepEqual(bin.Indices, []int{1}) {
		t.Fatalf("main indices = %v, want [1]", bin.Indices)
	}
	if !reflect.DeepEqual(bin.Overflow, []int{2}) {
		t.Fatalf("overflow chain = %v, want [2]", bin.Overflow)
	}
	if stats := a.Stats(); stats.Assigned != 1 || stats.Overflowed != 1 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want one assigned and one overflowed", stats)
	}
}

func TestGlobalBudgetRejectsAndKeepsPreviousBins(t *testing.T) {
	cfg := validTileConfig()
	cfg.MaxTotalIndices = 2
	a := newTileAssigner(cfg)
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)
	mustBeginFrame(t, a, 2)
	mustAddTriangle(t, a, screenTriangle(2, 1, 1, 21, 19))
	if err := a.Build(); !errors.Is(err, impl.ErrBuildOverflow) {
		t.Fatalf("oversized build error = %v, want ErrBuildOverflow", err)
	}
	bin, ok := a.BinAt(0, 0)
	if !ok || !reflect.DeepEqual(bin.Indices, []int{1}) {
		t.Fatalf("tile after failed build = %+v/%v, want the previous index 1", bin, ok)
	}
	if stats := a.Stats(); stats.Frame != 1 || stats.Triangles != 1 || !stats.Committed {
		t.Fatalf("stats after failed build = %+v, want the previous committed frame", stats)
	}
	if bins := a.FrameBins(); len(bins) != 1 {
		t.Fatalf("committed bins after failed build = %d, want 1", len(bins))
	}
}

func TestHalfBuiltFrameIsInvisible(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	if bins := a.FrameBins(); len(bins) != 0 {
		t.Fatalf("bins before build = %d, want 0", len(bins))
	}
	if _, ok := a.BinAt(0, 0); ok {
		t.Fatal("a partially built tile was visible")
	}
	if stats := a.Stats(); stats.Committed || stats.Frame != 0 || stats.Triangles != 0 {
		t.Fatalf("stats before build = %+v, want an uncommitted empty state", stats)
	}
}

func TestStatsReportCommittedFrame(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 11, 8))
	mustBuild(t, a)
	want := impl.TileStats{Frame: 1, Triangles: 1, Tiles: 2, Assigned: 2, Overflowed: 0, Dropped: 0, Committed: true}
	if got := a.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
}

func TestSnapshotRestorePreservesBinsAndCollection(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)
	mustBeginFrame(t, a, 2)
	mustAddTriangle(t, a, screenTriangle(2, 11, 11, 18, 18))
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTileAssigner(impl.TileConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.Frame != 1 || stats.Triangles != 1 || !stats.Committed {
		t.Fatalf("restored stats = %+v, want the committed frame 1", stats)
	}
	if count := restored.TriangleCount(); count != 1 {
		t.Fatalf("restored collection count = %d, want 1", count)
	}
	mustBuild(t, restored)
	bin, ok := restored.BinAt(1, 1)
	if !ok || !reflect.DeepEqual(bin.Indices, []int{2}) {
		t.Fatalf("tile (1,1) after restore = %+v/%v, want index 2", bin, ok)
	}
	if bin, ok := restored.BinAt(0, 0); !ok || !reflect.DeepEqual(bin.Indices, []int{1}) {
		t.Fatalf("tile (0,0) after restore = %+v/%v, want the previous index 1", bin, ok)
	}
	if stats := restored.Stats(); stats.Frame != 2 || stats.Tiles != 2 || stats.Assigned != 2 {
		t.Fatalf("stats after restored build = %+v, want frame 2 with two tiles", stats)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)
	if err := a.Restore([]byte("not-a-tile-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := a.Stats(); stats.Frame != 1 || stats.Triangles != 1 {
		t.Fatalf("stats after malformed restore = %+v, want frame 1", stats)
	}
	if _, ok := a.BinAt(0, 0); !ok {
		t.Fatal("committed bin disappeared after a malformed restore")
	}
}

func TestResetClearsAllState(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)
	if err := a.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	if stats := a.Stats(); stats.Committed || stats.Frame != 0 || stats.Triangles != 0 {
		t.Fatalf("stats after reset = %+v, want a cleared state", stats)
	}
	if bins := a.FrameBins(); len(bins) != 0 {
		t.Fatalf("bins after reset = %d, want 0", len(bins))
	}
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(2, 1, 1, 5, 5))
	mustBuild(t, a)
	if bin, ok := a.BinAt(0, 0); !ok || !reflect.DeepEqual(bin.Indices, []int{2}) {
		t.Fatalf("tile after reset rebuild = %+v/%v, want index 2", bin, ok)
	}
}

func TestConcurrentStatsSeeConsistentState(t *testing.T) {
	a := newTileAssigner(validTileConfig())
	mustBeginFrame(t, a, 1)
	mustAddTriangle(t, a, screenTriangle(1, 1, 1, 8, 8))
	mustBuild(t, a)

	const workers = 8
	const reads = 50
	var wg sync.WaitGroup
	var mu sync.Mutex
	observed := make([]impl.TileStats, 0, workers*reads)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < reads; j++ {
				stats := a.Stats()
				bins := a.FrameBins()
				if len(bins) > 1 {
					stats.Frame = ^uint64(0)
				}
				mu.Lock()
				observed = append(observed, stats)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	for _, stats := range observed {
		if stats.Frame == ^uint64(0) {
			t.Fatal("reader observed more than one committed tile bin")
		}
		if stats.Committed {
			if stats.Frame != 1 || stats.Triangles != 1 || stats.Assigned != 1 {
				t.Fatalf("reader observed committed stats %+v, want the complete frame 1", stats)
			}
		} else if stats.Frame != 0 || stats.Triangles != 0 {
			t.Fatalf("reader observed uncommitted stats %+v, want an empty state", stats)
		}
	}
	final := a.Stats()
	if !final.Committed || final.Frame != 1 || final.Assigned != 1 {
		t.Fatalf("final stats = %+v, want the complete frame 1", final)
	}
}
