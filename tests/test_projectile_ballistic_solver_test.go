package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-dev-05"
)

func newSolver(cfg impl.BallisticConfig) *impl.ProjectileBallisticSolver {
	return impl.NewProjectileBallisticSolver(cfg)
}

func mustTarget(t *testing.T, s *impl.ProjectileBallisticSolver, targetID string, center impl.Vec2, radius float64) {
	t.Helper()
	if err := s.RegisterTarget(targetID, center, radius); err != nil {
		t.Fatalf("RegisterTarget(%q) failed: %v", targetID, err)
	}
}

func mustLaunch(t *testing.T, s *impl.ProjectileBallisticSolver, projectileID string, origin, velocity impl.Vec2, penetrations, ttlFrames int) impl.Projectile {
	t.Helper()
	projectile, err := s.Launch(projectileID, origin, velocity, penetrations, ttlFrames)
	if err != nil {
		t.Fatalf("Launch(%q) failed: %v", projectileID, err)
	}
	return projectile
}

func mustAdvance(t *testing.T, s *impl.ProjectileBallisticSolver) []impl.HitRecord {
	t.Helper()
	hits, err := s.AdvanceFrame()
	if err != nil {
		t.Fatalf("AdvanceFrame failed: %v", err)
	}
	return hits
}

func TestConfigAndFrameAreDeterministic(t *testing.T) {
	cfg := impl.BallisticConfig{
		StepLength:       2.5,
		MaxStepsPerFrame: 4,
		MaxPenetrations:  3,
		MaxProjectiles:   5,
		MaxTargets:       6,
		MaxRange:         80,
	}
	s := newSolver(cfg)
	if s.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", s.Config(), cfg)
	}
	s.SetFrame(3)
	if got := s.Frame(); got != 3 {
		t.Fatalf("Frame = %d, want 3", got)
	}
	s.SetFrame(9)
	if got := s.Frame(); got != 9 {
		t.Fatalf("Frame after second set = %d, want 9", got)
	}
}

func TestRegisterTargetValidatesAndCaps(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   2,
		MaxTargets:       1,
		MaxRange:         100,
	})
	if err := s.RegisterTarget("", impl.Vec2{X: 10}, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if err := s.RegisterTarget("target-1", impl.Vec2{X: 10}, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero radius error = %v, want ErrInvalidRequest", err)
	}
	mustTarget(t, s, "target-1", impl.Vec2{X: 10}, 1)
	if err := s.RegisterTarget("target-1", impl.Vec2{X: 20}, 1); !errors.Is(err, impl.ErrTargetExists) {
		t.Fatalf("duplicate target error = %v, want ErrTargetExists", err)
	}
	if err := s.RegisterTarget("target-2", impl.Vec2{X: 30}, 1); !errors.Is(err, impl.ErrTargetBudget) {
		t.Fatalf("target budget error = %v, want ErrTargetBudget", err)
	}
	if err := s.RemoveTarget("target-missing"); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("unknown remove error = %v, want ErrTargetNotFound", err)
	}
}

func TestRemoveTargetClearsTarget(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   2,
		MaxTargets:       2,
		MaxRange:         100,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 10}, 1)
	if err := s.RemoveTarget("target-1"); err != nil {
		t.Fatalf("RemoveTarget failed: %v", err)
	}
	if stats := s.Stats(); stats.Targets != 0 {
		t.Fatalf("targets after removal = %d, want 0", stats.Targets)
	}
	if err := s.RemoveTarget("target-1"); !errors.Is(err, impl.ErrTargetNotFound) {
		t.Fatalf("second remove error = %v, want ErrTargetNotFound", err)
	}
}

func TestLaunchValidatesProjectileParameters(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 2,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	if _, err := s.Launch("", impl.Vec2{}, impl.Vec2{X: 1}, 1, 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank projectile error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Launch("projectile-1", impl.Vec2{}, impl.Vec2{}, 1, 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero velocity error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Launch("projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 0, 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero penetration error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Launch("projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 3, 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("penetration overflow error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Launch("projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidRequest", err)
	}
	if stats := s.Stats(); stats.Active != 0 {
		t.Fatalf("active projectiles after rejected launches = %d, want 0", stats.Active)
	}
}

func TestDuplicateLaunchRejected(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 1, 5)
	if _, err := s.Launch("projectile-1", impl.Vec2{}, impl.Vec2{X: 2}, 1, 5); !errors.Is(err, impl.ErrProjectileExists) {
		t.Fatalf("duplicate launch error = %v, want ErrProjectileExists", err)
	}
}

func TestProjectileBudgetCapsActiveProjectiles(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   1,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 1, 5)
	if _, err := s.Launch("projectile-2", impl.Vec2{}, impl.Vec2{X: 1}, 1, 5); !errors.Is(err, impl.ErrProjectileBudget) {
		t.Fatalf("projectile budget error = %v, want ErrProjectileBudget", err)
	}
	if stats := s.Stats(); stats.Active != 1 {
		t.Fatalf("active projectiles = %d, want 1", stats.Active)
	}
}

func TestAdvanceMovesWithoutHit(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       5,
		MaxStepsPerFrame: 4,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 1, 10)
	mustAdvance(t, s)
	mustAdvance(t, s)
	projectile, ok := s.Inspect("projectile-1")
	if !ok {
		t.Fatal("Inspect missed the projectile")
	}
	if projectile.Position != (impl.Vec2{X: 20}) || projectile.State != impl.ProjectileFlying {
		t.Fatalf("projectile = %+v, want flying at x=20", projectile)
	}
	if len(projectile.Hits) != 0 {
		t.Fatalf("hits = %+v, want none", projectile.Hits)
	}
	if stats := s.Stats(); stats.Frames != 2 {
		t.Fatalf("frames = %d, want 2", stats.Frames)
	}
}

func TestHitRecordsAndDeductsPenetration(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 25}, 2)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 2, 10)
	mustAdvance(t, s)
	mustAdvance(t, s)
	hits := mustAdvance(t, s)
	if len(hits) != 1 || hits[0].TargetID != "target-1" || hits[0].Frame != 3 {
		t.Fatalf("third-frame hits = %+v, want one hit on target-1 at frame 3", hits)
	}
	projectile, _ := s.Inspect("projectile-1")
	if projectile.PenetrationsLeft != 1 || len(projectile.Hits) != 1 || projectile.State != impl.ProjectileFlying {
		t.Fatalf("projectile after hit = %+v, want one penetration left and flying", projectile)
	}
	if projectile.Hits[0].EntryDistance != 3 {
		t.Fatalf("entry distance = %v, want 3", projectile.Hits[0].EntryDistance)
	}
}

func TestSameTargetHitOnlyOnce(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  5,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         200,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 25}, 10)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 5, 10)
	for i := 0; i < 5; i++ {
		mustAdvance(t, s)
	}
	projectile, _ := s.Inspect("projectile-1")
	if len(projectile.Hits) != 1 {
		t.Fatalf("hits = %+v, want the target hit only once", projectile.Hits)
	}
	if projectile.PenetrationsLeft != 4 {
		t.Fatalf("penetrations left = %d, want 4", projectile.PenetrationsLeft)
	}
}

func TestHitsSortedByEntryDistance(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       100,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  3,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         200,
	})
	mustTarget(t, s, "target-near", impl.Vec2{X: 20}, 1)
	mustTarget(t, s, "target-far", impl.Vec2{X: 60}, 1)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 100}, 3, 5)
	hits := mustAdvance(t, s)
	if len(hits) != 2 {
		t.Fatalf("hits = %+v, want two", hits)
	}
	if hits[0].TargetID != "target-near" || hits[1].TargetID != "target-far" {
		t.Fatalf("hit order = %q/%q, want near then far", hits[0].TargetID, hits[1].TargetID)
	}
	if hits[0].EntryDistance != 19 || hits[1].EntryDistance != 59 {
		t.Fatalf("entry distances = %v/%v, want 19/59", hits[0].EntryDistance, hits[1].EntryDistance)
	}
	projectile, _ := s.Inspect("projectile-1")
	if projectile.PenetrationsLeft != 1 {
		t.Fatalf("penetrations left = %d, want 1", projectile.PenetrationsLeft)
	}
}

func TestProjectileLandsAtMaxRange(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         15,
	})
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 1, 10)
	mustAdvance(t, s)
	projectile, _ := s.Inspect("projectile-1")
	if projectile.Position.X != 10 || projectile.State != impl.ProjectileFlying {
		t.Fatalf("projectile after first frame = %+v, want flying at x=10", projectile)
	}
	mustAdvance(t, s)
	projectile, _ = s.Inspect("projectile-1")
	if projectile.Position.X != 15 || projectile.State != impl.ProjectileLanded {
		t.Fatalf("projectile after landing = %+v, want landed at x=15", projectile)
	}
	mustAdvance(t, s)
	projectile, _ = s.Inspect("projectile-1")
	if projectile.Position.X != 15 || projectile.State != impl.ProjectileLanded {
		t.Fatalf("landed projectile moved again: %+v", projectile)
	}
}

func TestProjectileExpiresAfterTTL(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       1,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 1}, 1, 2)
	mustAdvance(t, s)
	mustAdvance(t, s)
	projectile, _ := s.Inspect("projectile-1")
	if projectile.Position.X != 2 || projectile.State != impl.ProjectileFlying || s.Frame() != 2 {
		t.Fatalf("projectile before expiry = %+v frame=%d, want flying at x=2 on frame 2", projectile, s.Frame())
	}
	mustAdvance(t, s)
	projectile, _ = s.Inspect("projectile-1")
	if projectile.Position.X != 2 || projectile.State != impl.ProjectileExpired {
		t.Fatalf("projectile after expiry = %+v, want expired at x=2", projectile)
	}
	if stats := s.Stats(); stats.Expired != 1 || stats.Active != 0 {
		t.Fatalf("stats after expiry = %+v, want one expired projectile", stats)
	}
}

func TestStatsReportTargetsAndHits(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 25}, 2)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 2, 10)
	mustAdvance(t, s)
	mustAdvance(t, s)
	mustAdvance(t, s)
	stats := s.Stats()
	if stats.Targets != 1 || stats.Active != 1 || stats.Hits != 1 || stats.Frames != 3 {
		t.Fatalf("stats = %+v, want one target, one active projectile and one hit", stats)
	}
	if stats.Landed != 0 || stats.Expired != 0 || stats.Spent != 0 {
		t.Fatalf("stats = %+v, want no terminal projectiles", stats)
	}
}

func TestSnapshotRestorePreservesFlight(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 25}, 2)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 2, 10)
	mustAdvance(t, s)
	mustAdvance(t, s)
	mustAdvance(t, s)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newSolver(s.Config())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	original, _ := s.Inspect("projectile-1")
	copied, ok := restored.Inspect("projectile-1")
	if !ok || !reflect.DeepEqual(copied, original) {
		t.Fatalf("restored projectile = %+v/%v, want %+v", copied, ok, original)
	}
	mustAdvance(t, restored)
	copied, _ = restored.Inspect("projectile-1")
	if copied.Position.X != 40 || restored.Frame() != 4 {
		t.Fatalf("restored projectile after advance = %+v frame=%d, want x=40 on frame 4", copied, restored.Frame())
	}
	if len(copied.Hits) != 1 {
		t.Fatalf("restored hits = %+v, want the original hit preserved", copied.Hits)
	}
}

func TestRestoreRejectsMalformedAndKeepsFlight(t *testing.T) {
	s := newSolver(impl.BallisticConfig{
		StepLength:       10,
		MaxStepsPerFrame: 1,
		MaxPenetrations:  2,
		MaxProjectiles:   4,
		MaxTargets:       4,
		MaxRange:         100,
	})
	mustTarget(t, s, "target-1", impl.Vec2{X: 25}, 2)
	mustLaunch(t, s, "projectile-1", impl.Vec2{}, impl.Vec2{X: 10}, 1, 10)
	mustAdvance(t, s)
	if err := s.Restore([]byte("not-a-ballistic-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	projectile, ok := s.Inspect("projectile-1")
	if !ok || projectile.Position.X != 10 || projectile.State != impl.ProjectileFlying {
		t.Fatalf("projectile after bad restore = %+v/%v, want flying at x=10", projectile, ok)
	}
	if stats := s.Stats(); stats.Targets != 1 || stats.Frames != 1 {
		t.Fatalf("stats after bad restore = %+v, want one target on frame 1", stats)
	}
}
