package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-render-04"
)

func newCuller(quota int) *impl.MeshletConeCuller {
	return impl.NewMeshletConeCuller(impl.CullConfig{VisibleQuota: quota})
}

func boxPlanes() []impl.Plane {
	return []impl.Plane{
		{Normal: impl.Vec3i{X: 1}, Offset: 10},
		{Normal: impl.Vec3i{X: -1}, Offset: 10},
		{Normal: impl.Vec3i{Y: 1}, Offset: 10},
		{Normal: impl.Vec3i{Y: -1}, Offset: 10},
		{Normal: impl.Vec3i{Z: 1}, Offset: 10},
		{Normal: impl.Vec3i{Z: -1}, Offset: 10},
	}
}

func frontSpec(id string, priority int) impl.MeshletSpec {
	return impl.MeshletSpec{
		ID:       id,
		Priority: priority,
		Sphere:   impl.Sphere{Center: impl.Vec3i{}, Radius: 1},
		Cone:     impl.NormalCone{Axis: impl.Vec3i{Z: 1}, CosPermille: 500},
	}
}

func mustAddMeshlet(t *testing.T, c *impl.MeshletConeCuller, spec impl.MeshletSpec) {
	t.Helper()
	if err := c.AddMeshlet(spec); err != nil {
		t.Fatalf("AddMeshlet(%q) failed: %v", spec.ID, err)
	}
}

func mustCamera(t *testing.T, c *impl.MeshletConeCuller, eye impl.Vec3i) {
	t.Helper()
	if err := c.SetCamera(eye, boxPlanes()); err != nil {
		t.Fatalf("SetCamera failed: %v", err)
	}
}

func mustEvaluate(t *testing.T, c *impl.MeshletConeCuller) impl.CullResult {
	t.Helper()
	result, err := c.Evaluate()
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	return result
}

func TestAddMeshletValidatesSpec(t *testing.T) {
	c := newCuller(2)
	if err := c.AddMeshlet(impl.MeshletSpec{}); !errors.Is(err, impl.ErrInvalidMeshlet) {
		t.Fatalf("blank meshlet error = %v, want ErrInvalidMeshlet", err)
	}
	badRadius := frontSpec("m1", 1)
	badRadius.Sphere.Radius = -1
	if err := c.AddMeshlet(badRadius); !errors.Is(err, impl.ErrInvalidMeshlet) {
		t.Fatalf("negative radius error = %v, want ErrInvalidMeshlet", err)
	}
	zeroAxis := frontSpec("m1", 1)
	zeroAxis.Cone.Axis = impl.Vec3i{}
	if err := c.AddMeshlet(zeroAxis); !errors.Is(err, impl.ErrInvalidMeshlet) {
		t.Fatalf("zero cone axis error = %v, want ErrInvalidMeshlet", err)
	}
	wideCosine := frontSpec("m1", 1)
	wideCosine.Cone.CosPermille = 1001
	if err := c.AddMeshlet(wideCosine); !errors.Is(err, impl.ErrInvalidMeshlet) {
		t.Fatalf("oversized cone cosine error = %v, want ErrInvalidMeshlet", err)
	}
	if err := c.AddMeshlet(frontSpec("m1", 1)); err != nil {
		t.Fatalf("valid meshlet failed: %v", err)
	}
}

func TestAddMeshletRejectsDuplicate(t *testing.T) {
	c := newCuller(2)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	if err := c.AddMeshlet(frontSpec("m1", 5)); !errors.Is(err, impl.ErrMeshletExists) {
		t.Fatalf("duplicate meshlet error = %v, want ErrMeshletExists", err)
	}
}

func TestMeshletChangesAreSealedAfterEvaluation(t *testing.T) {
	c := newCuller(2)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	mustEvaluate(t, c)
	if err := c.AddMeshlet(frontSpec("m2", 2)); !errors.Is(err, impl.ErrFrameSealed) {
		t.Fatalf("add after evaluation error = %v, want ErrFrameSealed", err)
	}
	if err := c.RemoveMeshlet("m1"); !errors.Is(err, impl.ErrFrameSealed) {
		t.Fatalf("remove after evaluation error = %v, want ErrFrameSealed", err)
	}
	if err := c.SetCamera(impl.Vec3i{Z: 100}, boxPlanes()); !errors.Is(err, impl.ErrFrameSealed) {
		t.Fatalf("camera after evaluation error = %v, want ErrFrameSealed", err)
	}
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame(2) failed: %v", err)
	}
	if err := c.AddMeshlet(frontSpec("m2", 2)); err != nil {
		t.Fatalf("add in the next frame failed: %v", err)
	}
}

func TestRemoveUnknownMeshlet(t *testing.T) {
	c := newCuller(2)
	if err := c.RemoveMeshlet("ghost"); !errors.Is(err, impl.ErrMeshletUnknown) {
		t.Fatalf("unknown removal error = %v, want ErrMeshletUnknown", err)
	}
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	if err := c.RemoveMeshlet("m1"); err != nil {
		t.Fatalf("RemoveMeshlet failed: %v", err)
	}
	if err := c.RemoveMeshlet("m1"); !errors.Is(err, impl.ErrMeshletUnknown) {
		t.Fatalf("second removal error = %v, want ErrMeshletUnknown", err)
	}
}

func TestSetFrameRejectsNonIncreasingFrames(t *testing.T) {
	c := newCuller(2)
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	if err := c.SetFrame(1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated frame error = %v, want ErrFrameOrder", err)
	}
	if err := c.SetFrame(0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("regressed frame error = %v, want ErrFrameOrder", err)
	}
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame(2) failed: %v", err)
	}
}

func TestSetCameraValidatesPlanes(t *testing.T) {
	c := newCuller(2)
	if err := c.SetCamera(impl.Vec3i{Z: 100}, nil); !errors.Is(err, impl.ErrInvalidCamera) {
		t.Fatalf("empty plane list error = %v, want ErrInvalidCamera", err)
	}
	if err := c.SetCamera(impl.Vec3i{Z: 100}, []impl.Plane{{}}); !errors.Is(err, impl.ErrInvalidCamera) {
		t.Fatalf("zero plane normal error = %v, want ErrInvalidCamera", err)
	}
	if err := c.SetCamera(impl.Vec3i{Z: 100}, boxPlanes()); err != nil {
		t.Fatalf("valid camera failed: %v", err)
	}
}

func TestEvaluateRequiresCamera(t *testing.T) {
	c := newCuller(2)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	if _, err := c.Evaluate(); !errors.Is(err, impl.ErrCameraMissing) {
		t.Fatalf("evaluation without camera error = %v, want ErrCameraMissing", err)
	}
}

func TestConeRejectsBackfacedMeshlet(t *testing.T) {
	c := newCuller(2)
	spec := frontSpec("back", 1)
	spec.Cone.Axis = impl.Vec3i{Z: -1}
	mustAddMeshlet(t, c, spec)
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	if got := mustEvaluate(t, c); len(got.Visible) != 0 {
		t.Fatalf("visible meshlets = %v, want none for a backfaced cone", got.Visible)
	}
	if status, ok := c.StatusOf("back"); !ok || status != impl.CullHidden {
		t.Fatalf("status = %q/%v, want hidden", status, ok)
	}
	if stats := c.Stats(); stats.Hidden != 1 || stats.Visible != 0 {
		t.Fatalf("stats = %+v, want one hidden meshlet", stats)
	}
}

func TestConeRejectsWideAngleMeshlet(t *testing.T) {
	c := newCuller(4)
	near := frontSpec("near", 1)
	near.Cone.Axis = impl.Vec3i{X: 2, Y: 1}
	far := frontSpec("far", 1)
	far.Cone.Axis = impl.Vec3i{X: 1}
	mustAddMeshlet(t, c, near)
	mustAddMeshlet(t, c, far)
	mustCamera(t, c, impl.Vec3i{X: 100, Y: 200})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	mustEvaluate(t, c)
	if status, _ := c.StatusOf("near"); status != impl.CullVisible {
		t.Fatalf("near cone status = %q, want visible", status)
	}
	if status, _ := c.StatusOf("far"); status != impl.CullHidden {
		t.Fatalf("wide cone status = %q, want hidden", status)
	}
}

func TestFrustumRejectsOutsideSphere(t *testing.T) {
	c := newCuller(2)
	spec := frontSpec("outside", 1)
	spec.Sphere.Center = impl.Vec3i{X: 100}
	spec.Cone.Axis = impl.Vec3i{X: -1}
	mustAddMeshlet(t, c, spec)
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	mustEvaluate(t, c)
	if status, _ := c.StatusOf("outside"); status != impl.CullHidden {
		t.Fatalf("outside sphere status = %q, want hidden", status)
	}
	if stats := c.Stats(); stats.Visible != 0 || stats.Hidden != 1 {
		t.Fatalf("stats = %+v, want one hidden meshlet", stats)
	}
}

func TestQuotaKeepsHigherPriority(t *testing.T) {
	c := newCuller(1)
	mustAddMeshlet(t, c, frontSpec("a", 1))
	mustAddMeshlet(t, c, frontSpec("b", 5))
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	result := mustEvaluate(t, c)
	if !reflect.DeepEqual(result.Visible, []string{"b"}) {
		t.Fatalf("visible = %v, want [b] because it has the higher priority", result.Visible)
	}
	if !reflect.DeepEqual(result.OverQuota, []string{"a"}) {
		t.Fatalf("over quota = %v, want [a]", result.OverQuota)
	}
	if stats := c.Stats(); stats.Visible != 1 || stats.OverQuota != 1 || stats.Hidden != 0 {
		t.Fatalf("stats = %+v, want one visible and one over quota", stats)
	}
}

func TestEvaluateIsIdempotentWithinFrame(t *testing.T) {
	c := newCuller(2)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	first := mustEvaluate(t, c)
	second := mustEvaluate(t, c)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("repeated evaluation diverged: %+v vs %+v", first, second)
	}
	result, ok := c.Result()
	if !ok || !reflect.DeepEqual(result, first) {
		t.Fatalf("Result = %+v/%v, want the first evaluation", result, ok)
	}
	if status, _ := c.StatusOf("m1"); status != impl.CullVisible {
		t.Fatalf("status = %q, want visible", status)
	}
}

func TestStatusAndStatsReflectEvaluation(t *testing.T) {
	c := newCuller(1)
	mustAddMeshlet(t, c, frontSpec("v", 1))
	back := frontSpec("h", 2)
	back.Cone.Axis = impl.Vec3i{Z: -1}
	mustAddMeshlet(t, c, back)
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	mustEvaluate(t, c)
	if status, _ := c.StatusOf("v"); status != impl.CullVisible {
		t.Fatalf("visible status = %q, want visible", status)
	}
	if status, _ := c.StatusOf("h"); status != impl.CullHidden {
		t.Fatalf("hidden status = %q, want hidden", status)
	}
	if _, ok := c.StatusOf("ghost"); ok {
		t.Fatal("unknown meshlet reported a status")
	}
	want := impl.CullerStats{Meshlets: 2, Visible: 1, Hidden: 1, OverQuota: 0, Frame: 1}
	if got := c.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
	if ids := c.VisibleIDs(); !reflect.DeepEqual(ids, []string{"v"}) {
		t.Fatalf("visible IDs = %v, want [v]", ids)
	}
}

func TestSnapshotRestorePreservesResult(t *testing.T) {
	c := newCuller(1)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	first := mustEvaluate(t, c)
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCuller(9)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().VisibleQuota != 1 {
		t.Fatalf("restored quota = %d, want 1", restored.Config().VisibleQuota)
	}
	if got := restored.Stats(); got != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", got, c.Stats())
	}
	result, ok := restored.Result()
	if !ok || !reflect.DeepEqual(result, first) {
		t.Fatalf("restored result = %+v/%v, want %+v", result, ok, first)
	}
	if status, _ := restored.StatusOf("m1"); status != impl.CullVisible {
		t.Fatalf("restored status = %q, want visible", status)
	}
	if err := restored.SetFrame(2); err != nil {
		t.Fatalf("SetFrame after restore failed: %v", err)
	}
	next := mustEvaluate(t, restored)
	if next.Frame != 2 || len(next.Visible) != 1 {
		t.Fatalf("next frame result = %+v, want frame 2 with one visible meshlet", next)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	c := newCuller(1)
	mustAddMeshlet(t, c, frontSpec("m1", 1))
	mustCamera(t, c, impl.Vec3i{Z: 100})
	if err := c.SetFrame(1); err != nil {
		t.Fatalf("SetFrame(1) failed: %v", err)
	}
	mustEvaluate(t, c)
	if err := c.Restore([]byte("not-a-culler-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := c.Stats(); stats.Frame != 1 || stats.Visible != 1 {
		t.Fatalf("stats after malformed restore = %+v, want frame 1 with one visible meshlet", stats)
	}
	if _, ok := c.Result(); !ok {
		t.Fatal("result disappeared after a malformed restore")
	}
}
