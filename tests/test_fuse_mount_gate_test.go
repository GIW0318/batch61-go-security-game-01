package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-12"
)

var fuseNow = time.Date(2026, 10, 8, 9, 15, 0, 0, time.UTC)

func newFuseGate(cfg impl.FuseConfig) *impl.FuseMountGate {
	g := impl.NewFuseMountGate(cfg)
	g.SetNow(fuseNow)
	return g
}

func mustFuseRoot(t *testing.T, g *impl.FuseMountGate, root string) {
	t.Helper()
	if err := g.AddAllowedRoot(root); err != nil {
		t.Fatalf("AddAllowedRoot(%q) failed: %v", root, err)
	}
}

func mustFuseMount(t *testing.T, g *impl.FuseMountGate, req impl.MountRequest) impl.MountRecord {
	t.Helper()
	rec, err := g.Mount(req)
	if err != nil {
		t.Fatalf("Mount(%+v) failed: %v", req, err)
	}
	return rec
}

func TestConfigAndAllowOtherSwitch(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{MaxMountsPerCaller: 2, MaxPathDepth: 4, AllowOtherRoot: "/srv/other"})
	cfg := g.Config()
	if cfg.MaxMountsPerCaller != 2 || cfg.MaxPathDepth != 4 || cfg.AllowOtherRoot != "/srv/other" {
		t.Fatalf("Config = %+v, want the constructor limits", cfg)
	}
	if g.AllowOther() {
		t.Fatal("allow_other starts enabled, want disabled")
	}
	if err := g.SetAllowOther(true); err != nil {
		t.Fatalf("SetAllowOther(true) failed: %v", err)
	}
	if !g.AllowOther() {
		t.Fatal("AllowOther = false after enabling the switch")
	}
	if stats := g.Stats(); stats != (impl.MountStats{}) {
		t.Fatalf("initial stats = %+v, want zero value", stats)
	}
}

func TestAddAllowedRootValidatesAndRejectsDuplicates(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	if err := g.AddAllowedRoot(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddAllowedRoot("srv/a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative root error = %v, want ErrInvalidRequest", err)
	}
	mustFuseRoot(t, g, "/srv/a")
	if err := g.AddAllowedRoot("/srv/a"); !errors.Is(err, impl.ErrRootExists) {
		t.Fatalf("duplicate root error = %v, want ErrRootExists", err)
	}
	if err := g.RemoveAllowedRoot("/srv/b"); !errors.Is(err, impl.ErrRootUnknown) {
		t.Fatalf("unknown root removal error = %v, want ErrRootUnknown", err)
	}
	if stats := g.Stats(); stats.Roots != 1 || stats.Mounts != 0 {
		t.Fatalf("stats = %+v, want one root and no mounts", stats)
	}
}

func TestMountRejectsBlankCallerAndRelativePoint(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	if _, err := g.Mount(impl.MountRequest{Caller: " ", MountPoint: "/srv/a/x"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank caller error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "srv/a/x"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("relative mount point error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty mount point error = %v, want ErrInvalidRequest", err)
	}
	if stats := g.Stats(); stats.Mounts != 0 {
		t.Fatalf("stats after rejected mounts = %+v, want no mounts", stats)
	}
}

func TestMountRejectsPointOutsideAllowedRoots(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/b/x"}); !errors.Is(err, impl.ErrMountDenied) {
		t.Fatalf("outside root error = %v, want ErrMountDenied", err)
	}
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/ab/x"}); !errors.Is(err, impl.ErrMountDenied) {
		t.Fatalf("sibling prefix error = %v, want ErrMountDenied", err)
	}
	if stats := g.Stats(); stats.Denied != 2 {
		t.Fatalf("denied counter = %d, want 2", stats.Denied)
	}
}

func TestMountRecordsTheAcceptedRequest(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/data"})
	if rec.ID == "" || rec.Caller != "c1" {
		t.Fatalf("record = %+v, want a non-empty ID and caller c1", rec)
	}
	if rec.MountPoint != "/srv/a/data" || rec.RealPath != "/srv/a/data" {
		t.Fatalf("record paths = %q/%q, want the cleaned mount point", rec.MountPoint, rec.RealPath)
	}
	if rec.Generation != 1 || !rec.Active {
		t.Fatalf("record = %+v, want an active generation 1 mount", rec)
	}
	if !rec.MountedAt.Equal(fuseNow) {
		t.Fatalf("mounted at = %v, want %v", rec.MountedAt, fuseNow)
	}
	stored, ok := g.Lookup(rec.ID)
	if !ok || stored != rec {
		t.Fatalf("Lookup = %+v/%v, want %+v", stored, ok, rec)
	}
	if stats := g.Stats(); stats.Mounts != 1 || stats.ActiveMounts != 1 || stats.Roots != 1 {
		t.Fatalf("stats = %+v, want one active mount and one root", stats)
	}
}

func TestMountRespectsPathDepth(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{MaxPathDepth: 3})
	mustFuseRoot(t, g, "/srv/a")
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/b/c/d"}); !errors.Is(err, impl.ErrDepthLimit) {
		t.Fatalf("deep mount error = %v, want ErrDepthLimit", err)
	}
	mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/b"})
	if stats := g.Stats(); stats.Mounts != 1 {
		t.Fatalf("stats = %+v, want the shallow mount only", stats)
	}
}

func TestMountLimitAppliesPerCaller(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{MaxMountsPerCaller: 1})
	mustFuseRoot(t, g, "/srv/a")
	mustFuseRoot(t, g, "/srv/b")
	mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/x"})
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/b/y"}); !errors.Is(err, impl.ErrMountLimit) {
		t.Fatalf("second mount error = %v, want ErrMountLimit", err)
	}
	mustFuseMount(t, g, impl.MountRequest{Caller: "c2", MountPoint: "/srv/b/y"})
	if stats := g.Stats(); stats.ActiveMounts != 2 {
		t.Fatalf("active mounts = %d, want 2", stats.ActiveMounts)
	}
}

func TestAllowOtherRejectedWhileSwitchIsOff(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{AllowOtherRoot: "/srv/a/other"})
	mustFuseRoot(t, g, "/srv/a")
	if _, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/other/x", AllowOther: true}); !errors.Is(err, impl.ErrAllowOtherDenied) {
		t.Fatalf("allow_other with switch off error = %v, want ErrAllowOtherDenied", err)
	}
	if stats := g.Stats(); stats.Mounts != 0 || stats.AllowOther != 0 {
		t.Fatalf("stats = %+v, want no mount", stats)
	}
}

func TestAllowOtherRequiresDedicatedRoot(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{AllowOtherRoot: "/srv/a/other"})
	if err := g.SetAllowOther(true); err != nil {
		t.Fatalf("SetAllowOther failed: %v", err)
	}
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/other/x", AllowOther: true})
	if !rec.AllowOther {
		t.Fatalf("record = %+v, want allow_other recorded", rec)
	}
	if _, err := g.Mount(impl.MountRequest{Caller: "c2", MountPoint: "/srv/a/data", AllowOther: true}); !errors.Is(err, impl.ErrAllowOtherDenied) {
		t.Fatalf("allow_other outside dedicated root error = %v, want ErrAllowOtherDenied", err)
	}
	if stats := g.Stats(); stats.AllowOther != 1 || stats.ActiveMounts != 1 {
		t.Fatalf("stats = %+v, want one allow_other mount", stats)
	}
}

func TestUnmountRetiresRecord(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/data"})
	if err := g.Unmount("mount-missing"); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("unknown unmount error = %v, want ErrMountNotFound", err)
	}
	if err := g.Unmount(rec.ID); err != nil {
		t.Fatalf("Unmount failed: %v", err)
	}
	stored, ok := g.Lookup(rec.ID)
	if !ok || stored.Active {
		t.Fatalf("Lookup after unmount = %+v/%v, want an inactive record", stored, ok)
	}
	if err := g.Unmount(rec.ID); !errors.Is(err, impl.ErrMountNotFound) {
		t.Fatalf("second unmount error = %v, want ErrMountNotFound", err)
	}
	if stats := g.Stats(); stats.ActiveMounts != 0 || stats.Mounts != 1 || stats.GenerationMoves != 1 {
		t.Fatalf("stats after unmount = %+v, want one inactive mount and one generation move", stats)
	}
}

func TestDeviceRequestRequiresActiveGeneration(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/data"})
	if err := g.DeviceRequest("/srv/a/data", rec.Generation); err != nil {
		t.Fatalf("DeviceRequest with the active generation failed: %v", err)
	}
	if err := g.DeviceRequest("/srv/a/data", rec.Generation+1); !errors.Is(err, impl.ErrGenerationStale) {
		t.Fatalf("wrong generation error = %v, want ErrGenerationStale", err)
	}
	if err := g.Unmount(rec.ID); err != nil {
		t.Fatalf("Unmount failed: %v", err)
	}
	if err := g.DeviceRequest("/srv/a/data", rec.Generation); !errors.Is(err, impl.ErrGenerationStale) {
		t.Fatalf("descriptor after unmount error = %v, want ErrGenerationStale", err)
	}
	generation, ok := g.Generation("/srv/a/data")
	if !ok || generation != 2 {
		t.Fatalf("Generation = %d/%v, want 2", generation, ok)
	}
	again := mustFuseMount(t, g, impl.MountRequest{Caller: "c2", MountPoint: "/srv/a/data"})
	if again.Generation != 2 {
		t.Fatalf("remounted generation = %d, want 2", again.Generation)
	}
	if err := g.DeviceRequest("/srv/a/data", again.Generation); err != nil {
		t.Fatalf("DeviceRequest with the new generation failed: %v", err)
	}
	if err := g.DeviceRequest("/srv/a/data", rec.Generation); !errors.Is(err, impl.ErrGenerationStale) {
		t.Fatalf("old descriptor after remount error = %v, want ErrGenerationStale", err)
	}
}

func TestRemovingRootKeepsExistingMounts(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/data"})
	if err := g.RemoveAllowedRoot("/srv/a"); err != nil {
		t.Fatalf("RemoveAllowedRoot failed: %v", err)
	}
	if stored, ok := g.Lookup(rec.ID); !ok || !stored.Active {
		t.Fatalf("existing mount after root removal = %+v/%v, want active", stored, ok)
	}
	if _, err := g.Mount(impl.MountRequest{Caller: "c2", MountPoint: "/srv/a/other"}); !errors.Is(err, impl.ErrMountDenied) {
		t.Fatalf("new mount after root removal error = %v, want ErrMountDenied", err)
	}
	if stats := g.Stats(); stats.Roots != 0 || stats.ActiveMounts != 1 {
		t.Fatalf("stats = %+v, want no roots and one active mount", stats)
	}
}

func TestConcurrentMountsRespectPerCallerLimit(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{MaxMountsPerCaller: 2})
	mustFuseRoot(t, g, "/srv/a")
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := g.Mount(impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/m" + string(rune('a'+i))})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	okCount, limitCount := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, impl.ErrMountLimit):
			limitCount++
		default:
			t.Fatalf("concurrent mount error = %v, want nil or ErrMountLimit", err)
		}
	}
	if okCount != 2 || limitCount != workers-2 {
		t.Fatalf("concurrent mounts = %d ok / %d limited, want 2/%d", okCount, limitCount, workers-2)
	}
	if stats := g.Stats(); stats.ActiveMounts != 2 {
		t.Fatalf("active mounts = %d, want 2", stats.ActiveMounts)
	}
}

func TestSnapshotRestoreKeepsMountState(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{MaxMountsPerCaller: 4})
	if err := g.SetAllowOther(true); err != nil {
		t.Fatalf("SetAllowOther failed: %v", err)
	}
	mustFuseRoot(t, g, "/srv/a")
	active := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/one"})
	retired := mustFuseMount(t, g, impl.MountRequest{Caller: "c2", MountPoint: "/srv/a/two"})
	if err := g.Unmount(retired.ID); err != nil {
		t.Fatalf("Unmount failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newFuseGate(impl.FuseConfig{MaxMountsPerCaller: 4})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !restored.AllowOther() {
		t.Fatal("restored gate lost the allow_other switch")
	}
	if stored, ok := restored.Lookup(active.ID); !ok || !stored.Active || stored.Generation != 1 {
		t.Fatalf("restored active mount = %+v/%v, want active generation 1", stored, ok)
	}
	if stored, ok := restored.Lookup(retired.ID); !ok || stored.Active {
		t.Fatalf("restored retired mount = %+v/%v, want inactive", stored, ok)
	}
	if generation, ok := restored.Generation("/srv/a/two"); !ok || generation != 2 {
		t.Fatalf("restored generation = %d/%v, want 2", generation, ok)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if err := restored.DeviceRequest("/srv/a/one", 1); err != nil {
		t.Fatalf("DeviceRequest after restore failed: %v", err)
	}
	if err := restored.Unmount(active.ID); err != nil {
		t.Fatalf("Unmount after restore failed: %v", err)
	}
	if generation, ok := restored.Generation("/srv/a/one"); !ok || generation != 2 {
		t.Fatalf("generation after restored unmount = %d/%v, want 2", generation, ok)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	g := newFuseGate(impl.FuseConfig{})
	mustFuseRoot(t, g, "/srv/a")
	rec := mustFuseMount(t, g, impl.MountRequest{Caller: "c1", MountPoint: "/srv/a/data"})
	before := g.Stats()
	if err := g.Restore([]byte("not-a-mount-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if stored, ok := g.Lookup(rec.ID); !ok || !stored.Active {
		t.Fatalf("mount after bad restore = %+v/%v, want active", stored, ok)
	}
	if after := g.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if err := g.DeviceRequest("/srv/a/data", 1); err != nil {
		t.Fatalf("DeviceRequest after bad restore failed: %v", err)
	}
}
