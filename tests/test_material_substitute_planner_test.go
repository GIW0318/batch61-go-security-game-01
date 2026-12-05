package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-03"
)

func newPlanner(depth, branches int) *impl.MaterialSubstitutePlanner {
	return impl.NewMaterialSubstitutePlanner(impl.SubstituteConfig{
		MaxDepth:        depth,
		MaxPlanBranches: branches,
	})
}

func mustAvailable(t *testing.T, p *impl.MaterialSubstitutePlanner, materialID string, quantity int) {
	t.Helper()
	if err := p.SetAvailable(materialID, quantity); err != nil {
		t.Fatalf("SetAvailable(%q, %d) failed: %v", materialID, quantity, err)
	}
}

func mustSubstitute(t *testing.T, p *impl.MaterialSubstitutePlanner, fromID, toID string, num, den int) {
	t.Helper()
	if err := p.AddSubstitute(fromID, toID, num, den); err != nil {
		t.Fatalf("AddSubstitute(%q, %q) failed: %v", fromID, toID, err)
	}
}

func TestSetAvailableValidatesAndOverwrites(t *testing.T) {
	p := newPlanner(4, 10)
	if err := p.SetAvailable("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
	if err := p.SetAvailable("ore", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative quantity error = %v, want ErrInvalidRequest", err)
	}
	mustAvailable(t, p, "ore", 5)
	if got, ok := p.Available("ore"); !ok || got != 5 {
		t.Fatalf("Available = %d/%v, want 5/true", got, ok)
	}
	if got, ok := p.Available("shard"); ok || got != 0 {
		t.Fatalf("Available unknown = %d/%v, want 0/false", got, ok)
	}
	mustAvailable(t, p, "ore", 2)
	if got, _ := p.Available("ore"); got != 2 {
		t.Fatalf("Available after overwrite = %d, want 2", got)
	}
}

func TestAddSubstituteValidatesAndRejectsDuplicates(t *testing.T) {
	p := newPlanner(4, 10)
	if err := p.AddSubstitute("", "shard", 1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddSubstitute("ore", "", 1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddSubstitute("ore", "shard", 0, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero numerator error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddSubstitute("ore", "shard", 1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero denominator error = %v, want ErrInvalidRequest", err)
	}
	mustSubstitute(t, p, "ore", "shard", 1, 1)
	if err := p.AddSubstitute("ore", "shard", 2, 1); !errors.Is(err, impl.ErrRuleExists) {
		t.Fatalf("duplicate rule error = %v, want ErrRuleExists", err)
	}
}

func TestPlanDirectSatisfaction(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	result, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}})
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if result.State != impl.PlanReserved || result.Replay || result.TotalReserved != 3 {
		t.Fatalf("plan = %+v, want a fresh reservation of three", result)
	}
	if len(result.Lines) != 1 {
		t.Fatalf("plan lines = %+v, want one line", result.Lines)
	}
	want := impl.PlanLine{MaterialID: "ore", Quantity: 3, Direct: true, Depth: 0}
	if result.Lines[0] != want {
		t.Fatalf("plan line = %+v, want %+v", result.Lines[0], want)
	}
	if got, _ := p.Available("ore"); got != 2 {
		t.Fatalf("available after plan = %d, want 2", got)
	}
	if _, ok := p.Inspect("plan-1"); !ok {
		t.Fatal("Inspect missed the reserved plan")
	}
}

func TestPlanRejectsBadInput(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	if _, err := p.Plan("", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.Plan("plan-1", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty demand error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 0}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero demand error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{
		{MaterialID: "ore", Quantity: 1},
		{MaterialID: "ore", Quantity: 1},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate demand error = %v, want ErrInvalidRequest", err)
	}
	if got, _ := p.Available("ore"); got != 5 {
		t.Fatalf("available after rejected plans = %d, want 5", got)
	}
	if stats := p.Stats(); stats.Requests != 0 || stats.ReservedLines != 0 {
		t.Fatalf("stats after rejected plans = %+v, want no records", stats)
	}
}

func TestPlanUnsatisfiableLeavesAvailable(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "shard", 5)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 2}}); !errors.Is(err, impl.ErrUnsatisfiable) {
		t.Fatalf("unsatisfiable plan error = %v, want ErrUnsatisfiable", err)
	}
	if got, _ := p.Available("shard"); got != 5 {
		t.Fatalf("available after failed plan = %d, want 5", got)
	}
	if stats := p.Stats(); stats.ReservedLines != 0 || stats.Requests != 0 || stats.Unsatisfiable != 1 {
		t.Fatalf("stats after failed plan = %+v, want one unsatisfiable without reservation", stats)
	}
	if _, ok := p.Inspect("plan-1"); ok {
		t.Fatal("Inspect reported an unsatisfiable plan")
	}
}

func TestSubstitutionRatioRoundsUp(t *testing.T) {
	p := newPlanner(4, 10)
	mustSubstitute(t, p, "ore", "shard", 2, 1)
	mustAvailable(t, p, "shard", 10)
	result, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}})
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if result.TotalReserved != 6 || len(result.Lines) != 1 {
		t.Fatalf("plan = %+v, want six substituted units", result)
	}
	want := impl.PlanLine{MaterialID: "shard", Quantity: 6, Direct: false, Depth: 1}
	if result.Lines[0] != want {
		t.Fatalf("plan line = %+v, want %+v", result.Lines[0], want)
	}
	if got, _ := p.Available("shard"); got != 4 {
		t.Fatalf("available shard = %d, want 4", got)
	}
}

func TestSubstitutionDepthLimit(t *testing.T) {
	p := newPlanner(2, 10)
	mustSubstitute(t, p, "a", "b", 1, 1)
	mustSubstitute(t, p, "b", "c", 1, 1)
	mustSubstitute(t, p, "c", "d", 1, 1)
	mustAvailable(t, p, "d", 10)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "a", Quantity: 1}}); !errors.Is(err, impl.ErrUnsatisfiable) {
		t.Fatalf("depth limited plan error = %v, want ErrUnsatisfiable", err)
	}
	if got, _ := p.Available("d"); got != 10 {
		t.Fatalf("available d = %d, want 10", got)
	}
	if stats := p.Stats(); stats.ReservedLines != 0 {
		t.Fatalf("stats after depth failure = %+v, want no reservation", stats)
	}
}

func TestSubstituteCandidatePriority(t *testing.T) {
	p := newPlanner(4, 10)
	mustSubstitute(t, p, "a", "b", 1, 1)
	mustSubstitute(t, p, "a", "c", 1, 1)
	mustAvailable(t, p, "c", 10)
	result, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "a", Quantity: 1}})
	if err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if len(result.Lines) != 1 || result.Lines[0].MaterialID != "c" || result.Lines[0].Quantity != 1 {
		t.Fatalf("plan = %+v, want the second rule to supply c", result)
	}
	if got, _ := p.Available("c"); got != 9 {
		t.Fatalf("available c = %d, want 9", got)
	}
}

func TestPlanBranchBudget(t *testing.T) {
	p := newPlanner(4, 1)
	mustAvailable(t, p, "a", 1)
	mustAvailable(t, p, "c", 1)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{
		{MaterialID: "a", Quantity: 1},
		{MaterialID: "c", Quantity: 1},
	}); !errors.Is(err, impl.ErrPlanBudget) {
		t.Fatalf("branch budget error = %v, want ErrPlanBudget", err)
	}
	if a, _ := p.Available("a"); a != 1 {
		t.Fatalf("available a = %d, want 1", a)
	}
	if c, _ := p.Available("c"); c != 1 {
		t.Fatalf("available c = %d, want 1", c)
	}
	if stats := p.Stats(); stats.ReservedLines != 0 {
		t.Fatalf("stats after budget failure = %+v, want no reservation", stats)
	}
}

func TestDuplicatePlanRequestReservesOnce(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	first, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}})
	if err != nil {
		t.Fatalf("first Plan failed: %v", err)
	}
	replay, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}})
	if err != nil {
		t.Fatalf("replayed Plan failed: %v", err)
	}
	if !replay.Replay || replay.TotalReserved != first.TotalReserved || replay.State != impl.PlanReserved {
		t.Fatalf("replayed plan = %+v, want first reservation %+v", replay, first)
	}
	if got, _ := p.Available("ore"); got != 2 {
		t.Fatalf("available after replay = %d, want 2", got)
	}
	if stats := p.Stats(); stats.ReservedLines != 1 || stats.Requests != 1 {
		t.Fatalf("stats after replay = %+v, want one reservation", stats)
	}
}

func TestCommitIsIdempotent(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}}); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	committed, err := p.Commit("plan-1")
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if committed.State != impl.PlanCommitted {
		t.Fatalf("committed plan = %+v, want committed state", committed)
	}
	if got, _ := p.Available("ore"); got != 2 {
		t.Fatalf("available after commit = %d, want 2", got)
	}
	again, err := p.Commit("plan-1")
	if err != nil {
		t.Fatalf("repeated Commit failed: %v", err)
	}
	if again.State != impl.PlanCommitted {
		t.Fatalf("repeated commit = %+v, want committed state", again)
	}
	if got, _ := p.Available("ore"); got != 2 {
		t.Fatalf("available after repeated commit = %d, want 2", got)
	}
	if err := p.Release("plan-1"); !errors.Is(err, impl.ErrPlanCommitted) {
		t.Fatalf("release after commit error = %v, want ErrPlanCommitted", err)
	}
}

func TestReleaseRestoresAvailable(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}}); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	if err := p.Release("plan-1"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if got, _ := p.Available("ore"); got != 5 {
		t.Fatalf("available after release = %d, want 5", got)
	}
	if plan, ok := p.Inspect("plan-1"); !ok || plan.State != impl.PlanReleased {
		t.Fatalf("released plan = %+v/%v, want released state", plan, ok)
	}
	if err := p.Release("plan-1"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("second release error = %v, want ErrPlanNotFound", err)
	}
	if _, err := p.Commit("plan-1"); !errors.Is(err, impl.ErrPlanNotFound) {
		t.Fatalf("commit after release error = %v, want ErrPlanNotFound", err)
	}
}

func TestSnapshotRestorePreservesReservation(t *testing.T) {
	p := newPlanner(4, 10)
	mustSubstitute(t, p, "ore", "shard", 1, 1)
	mustAvailable(t, p, "shard", 5)
	if _, err := p.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}}); err != nil {
		t.Fatalf("Plan failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPlanner(4, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	if got, _ := restored.Available("shard"); got != 2 {
		t.Fatalf("restored available shard = %d, want 2", got)
	}
	plan, ok := restored.Inspect("plan-1")
	if !ok || plan.State != impl.PlanReserved || plan.TotalReserved != 3 {
		t.Fatalf("restored plan = %+v/%v, want reserved three", plan, ok)
	}
	replay, err := restored.Plan("plan-1", []impl.MaterialDemand{{MaterialID: "ore", Quantity: 3}})
	if err != nil {
		t.Fatalf("replayed plan after restore failed: %v", err)
	}
	if !replay.Replay || replay.TotalReserved != 3 {
		t.Fatalf("replayed plan after restore = %+v, want first reservation", replay)
	}
	committed, err := restored.Commit("plan-1")
	if err != nil || committed.State != impl.PlanCommitted {
		t.Fatalf("commit after restore = %+v/%v, want committed", committed, err)
	}
}

func TestRestoreRejectsMalformedAndKeepsAvailable(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 5)
	if err := p.Restore([]byte("not-a-planner-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got, _ := p.Available("ore"); got != 5 {
		t.Fatalf("available after bad restore = %d, want 5", got)
	}
	if stats := p.Stats(); stats.Materials != 1 {
		t.Fatalf("stats after bad restore = %+v, want one material", stats)
	}
}

func TestConcurrentPlansDoNotOversell(t *testing.T) {
	p := newPlanner(4, 10)
	mustAvailable(t, p, "ore", 10)

	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := p.Plan("plan-"+string(rune('a'+index)), []impl.MaterialDemand{{MaterialID: "ore", Quantity: 1}})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	succeeded := 0
	unsatisfiable := 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, impl.ErrUnsatisfiable):
			unsatisfiable++
		default:
			t.Fatalf("concurrent plan error = %v, want nil or ErrUnsatisfiable", err)
		}
	}
	if succeeded != 10 || unsatisfiable != workers-10 {
		t.Fatalf("succeeded/unsatisfiable = %d/%d, want 10/%d", succeeded, unsatisfiable, workers-10)
	}
	if got, _ := p.Available("ore"); got != 0 {
		t.Fatalf("available after concurrent plans = %d, want 0", got)
	}
	if stats := p.Stats(); stats.ReservedLines != 10 || stats.Requests != 10 {
		t.Fatalf("stats after concurrent plans = %+v, want ten reservations", stats)
	}
}
