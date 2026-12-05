package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-render-08"
)

func shadowConfig() impl.ShadowConfig {
	return impl.ShadowConfig{
		MaxVerticesPerLight: 32,
		ShadowDistance:      10,
		Epsilon:             1e-9,
	}
}

func newCaster() *impl.ShadowVolumeCaster {
	return impl.NewShadowVolumeCaster(shadowConfig())
}

func cubeMesh() ([]impl.Vec3, [][3]int) {
	vertices := []impl.Vec3{
		{X: -1, Y: -1, Z: -1},
		{X: 1, Y: -1, Z: -1},
		{X: 1, Y: 1, Z: -1},
		{X: -1, Y: 1, Z: -1},
		{X: -1, Y: -1, Z: 1},
		{X: 1, Y: -1, Z: 1},
		{X: 1, Y: 1, Z: 1},
		{X: -1, Y: 1, Z: 1},
	}
	triangles := [][3]int{
		{0, 3, 2}, {0, 2, 1},
		{4, 5, 6}, {4, 6, 7},
		{0, 4, 7}, {0, 7, 3},
		{1, 2, 6}, {1, 6, 5},
		{0, 1, 5}, {0, 5, 4},
		{3, 7, 6}, {3, 6, 2},
	}
	return vertices, triangles
}

func mustShadowMesh(t *testing.T, c *impl.ShadowVolumeCaster) {
	t.Helper()
	vertices, triangles := cubeMesh()
	if err := c.SetMesh(vertices, triangles); err != nil {
		t.Fatalf("SetMesh failed: %v", err)
	}
}

func mustLight(t *testing.T, c *impl.ShadowVolumeCaster, lightID string, dir impl.Vec3) {
	t.Helper()
	if err := c.AddLight(lightID, dir); err != nil {
		t.Fatalf("AddLight(%q) failed: %v", lightID, err)
	}
}

func mustBuild(t *testing.T, c *impl.ShadowVolumeCaster, lightID string) impl.ShadowVolume {
	t.Helper()
	volume, err := c.BuildVolume(lightID)
	if err != nil {
		t.Fatalf("BuildVolume(%q) failed: %v", lightID, err)
	}
	return volume
}

var keyLight = impl.Vec3{X: 0.5, Y: 0.25, Z: 0.75}

func TestConfigAndLightValidation(t *testing.T) {
	c := newCaster()
	if cfg := c.Config(); cfg.MaxVerticesPerLight != 32 || cfg.ShadowDistance != 10 {
		t.Fatalf("Config = %+v, want budget 32 and distance 10", cfg)
	}
	if err := c.AddLight("", keyLight); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank light error = %v, want ErrInvalidRequest", err)
	}
	if err := c.AddLight("key", impl.Vec3{}); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("zero direction error = %v, want ErrInvalidDirection", err)
	}
	mustLight(t, c, "key", keyLight)
	if err := c.AddLight("key", keyLight); !errors.Is(err, impl.ErrLightExists) {
		t.Fatalf("duplicate light error = %v, want ErrLightExists", err)
	}
	if err := c.SetLightDirection("missing", keyLight); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown light error = %v, want ErrLightNotFound", err)
	}
	if err := c.SetLightDirection("key", impl.Vec3{}); !errors.Is(err, impl.ErrInvalidDirection) {
		t.Fatalf("zero turn direction error = %v, want ErrInvalidDirection", err)
	}
	if err := c.RemoveLight("missing"); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("unknown removal error = %v, want ErrLightNotFound", err)
	}
}

func TestSetMeshValidatesIndicesAndDegenerateTriangles(t *testing.T) {
	c := newCaster()
	vertices, triangles := cubeMesh()
	if err := c.SetMesh(nil, nil); !errors.Is(err, impl.ErrInvalidMesh) {
		t.Fatalf("empty mesh error = %v, want ErrInvalidMesh", err)
	}
	badIndex := append([][3]int{}, triangles...)
	badIndex[0] = [3]int{0, 3, 8}
	if err := c.SetMesh(vertices, badIndex); !errors.Is(err, impl.ErrInvalidTriangle) {
		t.Fatalf("bad index error = %v, want ErrInvalidTriangle", err)
	}
	duplicate := append([][3]int{}, triangles...)
	duplicate[1] = [3]int{0, 0, 1}
	if err := c.SetMesh(vertices, duplicate); !errors.Is(err, impl.ErrDegenerateTriangle) {
		t.Fatalf("duplicate vertex error = %v, want ErrDegenerateTriangle", err)
	}
	mustShadowMesh(t, c)
	stats := c.Stats()
	if stats.Vertices != 8 || stats.Triangles != 12 {
		t.Fatalf("mesh stats = %+v, want eight vertices and twelve triangles", stats)
	}
}

func TestPrepareRequiresMeshAndLight(t *testing.T) {
	c := newCaster()
	if _, err := c.Prepare("key"); !errors.Is(err, impl.ErrNoMesh) {
		t.Fatalf("prepare without mesh error = %v, want ErrNoMesh", err)
	}
	mustShadowMesh(t, c)
	if _, err := c.Prepare("key"); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("prepare without light error = %v, want ErrLightNotFound", err)
	}
	mustLight(t, c, "key", keyLight)
	silhouette, err := c.Prepare("key")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if len(silhouette.Edges) != 6 {
		t.Fatalf("silhouette edge count = %d, want 6", len(silhouette.Edges))
	}
}

func TestPrepareExtractsSortedSilhouetteEdges(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	silhouette, err := c.Prepare("key")
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	want := []impl.ShadowEdge{
		{A: 1, B: 2},
		{A: 1, B: 5},
		{A: 2, B: 3},
		{A: 3, B: 7},
		{A: 4, B: 5},
		{A: 4, B: 7},
	}
	if len(silhouette.Edges) != len(want) {
		t.Fatalf("edges = %+v, want %+v", silhouette.Edges, want)
	}
	for i := range want {
		if silhouette.Edges[i] != want[i] {
			t.Fatalf("edges = %+v, want %+v", silhouette.Edges, want)
		}
	}
	if silhouette.DegenerateEdges != 0 {
		t.Fatalf("degenerate edges = %d, want 0", silhouette.DegenerateEdges)
	}
	if silhouette.MeshVersion != 1 {
		t.Fatalf("mesh version = %d, want 1", silhouette.MeshVersion)
	}
}

func TestBuildVolumeUsesFullBudget(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	if err := c.BeginFrame(1); err != nil {
		t.Fatalf("BeginFrame failed: %v", err)
	}
	volume := mustBuild(t, c, "key")
	if len(volume.Vertices) != 24 {
		t.Fatalf("vertex count = %d, want 24", len(volume.Vertices))
	}
	if volume.Quads != 6 || volume.SilhouetteEdges != 6 {
		t.Fatalf("volume = %+v, want six quads from six edges", volume)
	}
	if volume.Incomplete || volume.Status != impl.VolumeBuilt {
		t.Fatalf("volume status = %+v, want a complete built volume", volume)
	}
	if volume.TruncatedEdges != 0 || volume.DegenerateEdges != 0 {
		t.Fatalf("volume counters = %+v, want no skipped edges", volume)
	}
	if volume.Frame != 1 || volume.MeshVersion != 1 || volume.DirectionVersion != 1 {
		t.Fatalf("volume lineage = %+v, want frame 1 and versions 1", volume)
	}
	first := volume.Vertices[0]
	if first != (impl.Vec3{X: 1, Y: -1, Z: -1}) {
		t.Fatalf("first extruded vertex = %+v, want the first edge endpoint", first)
	}
}

func TestBuildVolumeTruncatesAtVertexBudget(t *testing.T) {
	cfg := shadowConfig()
	cfg.MaxVerticesPerLight = 12
	c := impl.NewShadowVolumeCaster(cfg)
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	volume := mustBuild(t, c, "key")
	if len(volume.Vertices) != 12 {
		t.Fatalf("vertex count = %d, want 12", len(volume.Vertices))
	}
	if volume.Quads != 3 {
		t.Fatalf("quad count = %d, want 3", volume.Quads)
	}
	if volume.TruncatedEdges != 3 || volume.SilhouetteEdges != 6 {
		t.Fatalf("edge counters = %+v, want six edges with three dropped", volume)
	}
	if !volume.Incomplete || volume.Status != impl.VolumeIncomplete {
		t.Fatalf("volume = %+v, want an incomplete volume", volume)
	}
}

func TestCompleteVolumeReusedAcrossFrames(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	if err := c.BeginFrame(1); err != nil {
		t.Fatalf("BeginFrame failed: %v", err)
	}
	first := mustBuild(t, c, "key")
	second := mustBuild(t, c, "key")
	if len(second.Vertices) != len(first.Vertices) || second.Vertices[0] != first.Vertices[0] {
		t.Fatalf("reused volume = %+v, want the first build %+v", second, first)
	}
	if stats := c.Stats(); stats.VolumeBuilds != 1 {
		t.Fatalf("build count after reuse = %d, want 1", stats.VolumeBuilds)
	}
	if err := c.BeginFrame(2); err != nil {
		t.Fatalf("second BeginFrame failed: %v", err)
	}
	mustBuild(t, c, "key")
	if stats := c.Stats(); stats.VolumeBuilds != 1 {
		t.Fatalf("build count after next frame = %d, want 1", stats.VolumeBuilds)
	}
	if err := c.BeginFrame(2); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("repeated frame error = %v, want ErrFrameOutOfOrder", err)
	}
}

func TestSetMeshInvalidatesBuiltVolumes(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustBuild(t, c, "key")
	if _, ok := c.Volume("key"); !ok {
		t.Fatal("built volume is missing before the mesh change")
	}
	mustShadowMesh(t, c)
	if _, ok := c.Volume("key"); ok {
		t.Fatal("mesh change kept the stale volume")
	}
	mustBuild(t, c, "key")
	if stats := c.Stats(); stats.VolumeBuilds != 2 {
		t.Fatalf("build count after mesh change = %d, want 2", stats.VolumeBuilds)
	}
}

func TestSetLightDirectionInvalidatesVolume(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustBuild(t, c, "key")
	if err := c.SetLightDirection("key", impl.Vec3{X: 0.25, Y: 0.5, Z: 0.375}); err != nil {
		t.Fatalf("SetLightDirection failed: %v", err)
	}
	if _, ok := c.Volume("key"); ok {
		t.Fatal("direction change kept the stale volume")
	}
	volume := mustBuild(t, c, "key")
	if volume.DirectionVersion != 2 {
		t.Fatalf("direction version = %d, want 2", volume.DirectionVersion)
	}
	if stats := c.Stats(); stats.VolumeBuilds != 2 {
		t.Fatalf("build count after direction change = %d, want 2", stats.VolumeBuilds)
	}
}

func TestInvalidateVolumesForcesRebuild(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustBuild(t, c, "key")
	c.InvalidateVolumes()
	if _, ok := c.Volume("key"); ok {
		t.Fatal("invalidation kept a built volume")
	}
	mustBuild(t, c, "key")
	if stats := c.Stats(); stats.VolumeBuilds != 2 {
		t.Fatalf("build count after invalidation = %d, want 2", stats.VolumeBuilds)
	}
}

func TestRemoveLightDropsVolumeAndRegistryEntry(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustLight(t, c, "fill", impl.Vec3{X: -0.5, Y: 0.5, Z: 0.25})
	mustBuild(t, c, "key")
	if err := c.RemoveLight("key"); err != nil {
		t.Fatalf("RemoveLight failed: %v", err)
	}
	if _, ok := c.Volume("key"); ok {
		t.Fatal("removed light kept its volume")
	}
	if _, err := c.BuildVolume("key"); !errors.Is(err, impl.ErrLightNotFound) {
		t.Fatalf("build after removal error = %v, want ErrLightNotFound", err)
	}
	if stats := c.Stats(); stats.Lights != 1 {
		t.Fatalf("light count = %d, want 1", stats.Lights)
	}
}

func TestExtrudeRequiresPreparedSilhouette(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	if _, err := c.Extrude("key"); !errors.Is(err, impl.ErrNotPrepared) {
		t.Fatalf("extrude before prepare error = %v, want ErrNotPrepared", err)
	}
	if _, err := c.Prepare("key"); err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	volume, err := c.Extrude("key")
	if err != nil {
		t.Fatalf("Extrude failed: %v", err)
	}
	if volume.Quads != 6 || len(volume.Vertices) != 24 {
		t.Fatalf("volume = %+v, want six quads and 24 vertices", volume)
	}
}

func TestStatsAggregateMeshAndVolumeCounters(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustBuild(t, c, "key")
	stats := c.Stats()
	if stats.Lights != 1 || stats.Vertices != 8 || stats.Triangles != 12 {
		t.Fatalf("mesh stats = %+v, want one light over eight vertices and twelve triangles", stats)
	}
	if stats.SilhouetteEdges != 6 || stats.DegenerateEdges != 0 {
		t.Fatalf("edge stats = %+v, want six live edges", stats)
	}
	if stats.IncompleteVolumes != 0 || stats.VolumeBuilds != 1 {
		t.Fatalf("volume stats = %+v, want one complete build", stats)
	}
}

func TestSnapshotRestorePreservesMeshAndVolumes(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	if err := c.BeginFrame(3); err != nil {
		t.Fatalf("BeginFrame failed: %v", err)
	}
	volume := mustBuild(t, c, "key")
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCaster()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stored, ok := restored.Volume("key")
	if !ok || len(stored.Vertices) != len(volume.Vertices) {
		t.Fatalf("restored volume = %+v/%v, want a copy of the built volume", stored, ok)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	if err := restored.BeginFrame(3); !errors.Is(err, impl.ErrFrameOutOfOrder) {
		t.Fatalf("restored frame ordering error = %v, want ErrFrameOutOfOrder", err)
	}
	if err := restored.BeginFrame(4); err != nil {
		t.Fatalf("next restored frame failed: %v", err)
	}
	mustBuild(t, restored, "key")
	if stats := restored.Stats(); stats.VolumeBuilds != 1 {
		t.Fatalf("build count after restore = %d, want 1", stats.VolumeBuilds)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsVolumes(t *testing.T) {
	c := newCaster()
	mustShadowMesh(t, c)
	mustLight(t, c, "key", keyLight)
	mustBuild(t, c, "key")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := c.Volume("key"); !ok {
		t.Fatal("rejected restore dropped the built volume")
	}
	mustBuild(t, c, "key")
	if stats := c.Stats(); stats.VolumeBuilds != 1 {
		t.Fatalf("build count after rejected restore = %d, want 1", stats.VolumeBuilds)
	}
}
