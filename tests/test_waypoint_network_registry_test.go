package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-09"
)

func newWaypointRegistry(maxJumps, costBudget, costPerHop, maxSites int) *impl.WaypointNetworkRegistry {
	return impl.NewWaypointNetworkRegistry(impl.WaypointConfig{
		MaxJumpsPerFrame: maxJumps,
		FrameCostBudget:  costBudget,
		CostPerHop:       costPerHop,
		MaxSites:         maxSites,
	})
}

func mustAddWaypoint(t *testing.T, r *impl.WaypointNetworkRegistry, waypointID, regionID string) {
	t.Helper()
	if err := r.AddWaypoint(waypointID, regionID); err != nil {
		t.Fatalf("AddWaypoint(%q, %q) failed: %v", waypointID, regionID, err)
	}
}

func mustUnlockWaypoint(t *testing.T, r *impl.WaypointNetworkRegistry, waypointID string) {
	t.Helper()
	if err := r.Unlock(waypointID); err != nil {
		t.Fatalf("Unlock(%q) failed: %v", waypointID, err)
	}
}

func mustJumpWaypoint(t *testing.T, r *impl.WaypointNetworkRegistry, fromID, toID string) impl.TravelResult {
	t.Helper()
	result, err := r.Jump(fromID, toID)
	if err != nil {
		t.Fatalf("Jump(%q, %q) failed: %v", fromID, toID, err)
	}
	return result
}

func TestAddWaypointValidatesAndEnforcesBudget(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 2)
	if err := r.AddWaypoint(" ", "region-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank waypoint error = %v, want ErrInvalidRequest", err)
	}
	if err := r.AddWaypoint("waypoint-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank region error = %v, want ErrInvalidRequest", err)
	}
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	record, ok := r.Lookup("waypoint-1")
	if !ok || record.Unlocked || record.RegionID != "region-1" || record.UnlockFrame != 0 {
		t.Fatalf("new waypoint = %+v/%v, want a locked region-1 waypoint", record, ok)
	}
	if err := r.AddWaypoint("waypoint-1", "region-1"); !errors.Is(err, impl.ErrWaypointExists) {
		t.Fatalf("duplicate waypoint error = %v, want ErrWaypointExists", err)
	}
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	if err := r.AddWaypoint("waypoint-3", "region-1"); !errors.Is(err, impl.ErrWaypointBudget) {
		t.Fatalf("third waypoint error = %v, want ErrWaypointBudget", err)
	}
	stats := r.Stats()
	if stats.Waypoints != 2 || stats.Unlocked != 0 || stats.Edges != 0 {
		t.Fatalf("stats = %+v, want two locked waypoints", stats)
	}
}

func TestAddEdgeValidatesEndpoints(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 8)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	mustAddWaypoint(t, r, "waypoint-3", "region-2")
	if err := r.AddEdge(" ", "waypoint-2"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank endpoint error = %v, want ErrInvalidRequest", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self edge error = %v, want ErrInvalidRequest", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-ghost"); !errors.Is(err, impl.ErrWaypointNotFound) {
		t.Fatalf("unknown endpoint error = %v, want ErrWaypointNotFound", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.AddEdge("waypoint-2", "waypoint-1"); !errors.Is(err, impl.ErrEdgeExists) {
		t.Fatalf("reversed duplicate edge error = %v, want ErrEdgeExists", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-3"); err != nil {
		t.Fatalf("cross-region edge failed: %v", err)
	}
	if stats := r.Stats(); stats.Edges != 2 {
		t.Fatalf("edges = %d, want 2", stats.Edges)
	}
}

func TestUnlockMarksWaypointAtCurrentFrame(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	if err := r.Unlock("waypoint-ghost"); !errors.Is(err, impl.ErrWaypointNotFound) {
		t.Fatalf("unknown unlock error = %v, want ErrWaypointNotFound", err)
	}
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	if err := r.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	record, ok := r.Lookup("waypoint-1")
	if !ok || !record.Unlocked || record.UnlockFrame != 4 {
		t.Fatalf("unlocked waypoint = %+v/%v, want unlocked at frame 4", record, ok)
	}
	if err := r.Unlock("waypoint-1"); !errors.Is(err, impl.ErrWaypointUnlocked) {
		t.Fatalf("second unlock error = %v, want ErrWaypointUnlocked", err)
	}
	if stats := r.Stats(); stats.Unlocked != 1 {
		t.Fatalf("unlocked count = %d, want 1", stats.Unlocked)
	}
}

func TestCrossRegionEdgeActivatesAfterBothUnlocks(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-2")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	if err := r.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-2")
	if _, err := r.Jump("waypoint-1", "waypoint-2"); !errors.Is(err, impl.ErrNotConnected) {
		t.Fatalf("cross-region jump before activation error = %v, want ErrNotConnected", err)
	}
	if err := r.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	result := mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	if result.Hops != 1 || result.Cost != 1 || result.Frame != 3 {
		t.Fatalf("cross-region jump = %+v, want one hop at cost 1 on frame 3", result)
	}
}

func TestSameRegionJumpIsImmediate(t *testing.T) {
	r := newWaypointRegistry(4, 100, 2, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	mustUnlockWaypoint(t, r, "waypoint-2")
	result := mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	if result.Hops != 1 || result.Cost != 2 || result.Frame != 5 {
		t.Fatalf("same-region jump = %+v, want one hop at cost 2 on frame 5", result)
	}
	if len(result.Path) != 2 || result.Path[0] != "waypoint-1" || result.Path[1] != "waypoint-2" {
		t.Fatalf("path = %v, want waypoint-1 then waypoint-2", result.Path)
	}
}

func TestShortestPathCountsHops(t *testing.T) {
	r := newWaypointRegistry(4, 100, 2, 6)
	mustAddWaypoint(t, r, "a", "region-1")
	mustAddWaypoint(t, r, "b", "region-1")
	mustAddWaypoint(t, r, "c", "region-1")
	if err := r.AddEdge("a", "b"); err != nil {
		t.Fatalf("AddEdge a-b failed: %v", err)
	}
	if err := r.AddEdge("b", "c"); err != nil {
		t.Fatalf("AddEdge b-c failed: %v", err)
	}
	if err := r.AddEdge("a", "c"); err != nil {
		t.Fatalf("AddEdge a-c failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "a")
	mustUnlockWaypoint(t, r, "b")
	mustUnlockWaypoint(t, r, "c")
	result := mustJumpWaypoint(t, r, "a", "c")
	if result.Hops != 1 || result.Cost != 2 || len(result.Path) != 2 {
		t.Fatalf("shortest jump = %+v, want the direct one-hop edge", result)
	}
	path, err := r.Path("a", "c")
	if err != nil {
		t.Fatalf("Path failed: %v", err)
	}
	if len(path) != 2 || path[0] != "a" || path[1] != "c" {
		t.Fatalf("path = %v, want the direct edge", path)
	}
}

func TestUnreachableJumpConsumesNoBudget(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	mustUnlockWaypoint(t, r, "waypoint-1")
	mustUnlockWaypoint(t, r, "waypoint-2")
	if _, err := r.Jump("waypoint-1", "waypoint-2"); !errors.Is(err, impl.ErrNotConnected) {
		t.Fatalf("unreachable jump error = %v, want ErrNotConnected", err)
	}
	stats := r.Stats()
	if stats.JumpsThisFrame != 0 || stats.CostThisFrame != 0 || stats.TotalJumps != 0 || stats.TotalCost != 0 {
		t.Fatalf("stats after unreachable jump = %+v, want no consumption", stats)
	}
}

func TestJumpRequiresBothWaypointsUnlocked(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	if _, err := r.Jump("waypoint-1", "waypoint-2"); !errors.Is(err, impl.ErrWaypointLocked) {
		t.Fatalf("locked destination error = %v, want ErrWaypointLocked", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-2")
	if _, err := r.Jump("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("jump after unlock failed: %v", err)
	}
	if _, err := r.Jump("waypoint-2", "waypoint-1"); err != nil {
		t.Fatalf("reverse jump failed: %v", err)
	}
}

func TestMaxJumpsPerFrameResets(t *testing.T) {
	r := newWaypointRegistry(1, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	mustUnlockWaypoint(t, r, "waypoint-2")
	mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	if _, err := r.Jump("waypoint-1", "waypoint-2"); !errors.Is(err, impl.ErrJumpBudget) {
		t.Fatalf("second jump error = %v, want ErrJumpBudget", err)
	}
	if err := r.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := r.Jump("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("jump after frame advance failed: %v", err)
	}
}

func TestCostBudgetTracksAndResets(t *testing.T) {
	r := newWaypointRegistry(4, 20, 2, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	mustAddWaypoint(t, r, "waypoint-3", "region-1")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-3"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	mustUnlockWaypoint(t, r, "waypoint-2")
	mustUnlockWaypoint(t, r, "waypoint-3")
	mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	mustJumpWaypoint(t, r, "waypoint-1", "waypoint-3")
	stats := r.Stats()
	if stats.JumpsThisFrame != 2 || stats.CostThisFrame != 4 || stats.TotalJumps != 2 || stats.TotalCost != 4 {
		t.Fatalf("stats after two jumps = %+v, want two jumps and cost 4", stats)
	}
	if err := r.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	stats = r.Stats()
	if stats.JumpsThisFrame != 0 || stats.CostThisFrame != 0 {
		t.Fatalf("per-frame counters after advance = %+v, want zero", stats)
	}
	if stats.TotalJumps != 2 || stats.TotalCost != 4 {
		t.Fatalf("totals after advance = %+v, want two jumps and cost 4", stats)
	}
	mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	if stats := r.Stats(); stats.TotalJumps != 3 || stats.TotalCost != 6 {
		t.Fatalf("totals after third jump = %+v, want three jumps and cost 6", stats)
	}
}

func TestSetFrameCannotMoveBackwards(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	if err := r.SetFrame(5); err != nil {
		t.Fatalf("SetFrame(5) failed: %v", err)
	}
	if r.Frame() != 5 {
		t.Fatalf("Frame() = %d, want 5", r.Frame())
	}
	if err := r.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward SetFrame error = %v, want ErrFrameOrder", err)
	}
	if r.Frame() != 5 {
		t.Fatalf("Frame() after rejection = %d, want 5", r.Frame())
	}
}

func TestStatsReflectUnlocksAndEdges(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 6)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-1")
	mustAddWaypoint(t, r, "waypoint-3", "region-2")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.AddEdge("waypoint-1", "waypoint-3"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	mustUnlockWaypoint(t, r, "waypoint-3")
	stats := r.Stats()
	if stats.Waypoints != 3 || stats.Unlocked != 2 || stats.Edges != 2 {
		t.Fatalf("stats = %+v, want three waypoints, two unlocked and two edges", stats)
	}
}

func TestSnapshotRestoreKeepsUnlocksAndEdges(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 6)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustAddWaypoint(t, r, "waypoint-2", "region-2")
	if err := r.AddEdge("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("AddEdge failed: %v", err)
	}
	if err := r.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-1")
	if err := r.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustUnlockWaypoint(t, r, "waypoint-2")
	if err := r.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustJumpWaypoint(t, r, "waypoint-1", "waypoint-2")
	before := r.Stats()
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewWaypointNetworkRegistry(impl.WaypointConfig{CostPerHop: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != r.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), r.Config())
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	first, ok := restored.Lookup("waypoint-1")
	if !ok || !first.Unlocked || first.UnlockFrame != 3 {
		t.Fatalf("restored waypoint-1 = %+v/%v, want unlocked at frame 3", first, ok)
	}
	second, ok := restored.Lookup("waypoint-2")
	if !ok || !second.Unlocked || second.UnlockFrame != 4 {
		t.Fatalf("restored waypoint-2 = %+v/%v, want unlocked at frame 4", second, ok)
	}
	if err := restored.SetFrame(6); err != nil {
		t.Fatalf("restored SetFrame failed: %v", err)
	}
	if _, err := restored.Jump("waypoint-1", "waypoint-2"); err != nil {
		t.Fatalf("jump after restore failed: %v", err)
	}
	if stats := restored.Stats(); stats.TotalJumps != 2 || stats.TotalCost != 2 {
		t.Fatalf("totals after restored jump = %+v, want two jumps and cost 2", stats)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	mustUnlockWaypoint(t, r, "waypoint-1")
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := r.Lookup("waypoint-1")
	if !ok || !record.Unlocked {
		t.Fatalf("waypoint after rejected restore = %+v/%v, want the original unlocked waypoint", record, ok)
	}
}

func TestConcurrentUnlockCreatesOneUnlock(t *testing.T) {
	r := newWaypointRegistry(4, 100, 1, 4)
	mustAddWaypoint(t, r, "waypoint-1", "region-1")
	const workers = 32
	var wg sync.WaitGroup
	successes := make(chan struct{}, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Unlock("waypoint-1"); err != nil {
				failures <- err
				return
			}
			successes <- struct{}{}
		}()
	}
	wg.Wait()
	close(successes)
	close(failures)
	for err := range failures {
		if !errors.Is(err, impl.ErrWaypointUnlocked) {
			t.Fatalf("concurrent unlock error = %v, want ErrWaypointUnlocked", err)
		}
	}
	count := 0
	for range successes {
		count++
	}
	if count != 1 {
		t.Fatalf("successful unlocks = %d, want exactly 1", count)
	}
	if stats := r.Stats(); stats.Unlocked != 1 {
		t.Fatalf("unlocked count after concurrency = %d, want 1", stats.Unlocked)
	}
}
