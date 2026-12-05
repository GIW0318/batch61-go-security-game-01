package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-dev-12"
)

func TestAcceptanceArmingBoundaryAndSingleSettlement(t *testing.T) {
	w := newWarden(4, 2, 20)
	spec := armedSpec("t1", "camp-a", 0, 0, 2, 5, 1)
	spec.ArmingFrames = 2
	mustPlace(t, w, spec)

	if records := mustTrigger(t, w, "camp-a", "target-1", 0, 0); len(records) != 0 {
		t.Fatalf("placement-frame trigger records = %+v, want none", records)
	}
	if info, _ := w.Trap("camp-a", "t1"); info.State != impl.TrapArming {
		t.Fatalf("placement-frame state = %v, want TrapArming", info.State)
	}

	mustAdvance(t, w)
	before, _ := w.Trap("camp-a", "t1")
	beforeStats := w.Stats()
	t.Logf("before armed frame: frame=%d state=%v triggersThisFrame=%d", beforeStats.Frame, before.State, beforeStats.TriggersThisFrame)
	if records := mustTrigger(t, w, "camp-a", "target-1", 0, 0); len(records) != 0 {
		t.Fatalf("arming-frame trigger records = %+v, want none", records)
	}

	mustAdvance(t, w)
	after, _ := w.Trap("camp-a", "t1")
	afterStats := w.Stats()
	t.Logf("after armed frame: frame=%d state=%v triggersThisFrame=%d", afterStats.Frame, after.State, afterStats.TriggersThisFrame)
	if after.State != impl.TrapArmed {
		t.Fatalf("armed-frame state = %v, want TrapArmed", after.State)
	}

	records := mustTrigger(t, w, "camp-a", "target-1", 0, 0)
	duplicate := mustTrigger(t, w, "camp-a", "target-1", 0, 0)
	if len(records) != 1 || len(duplicate) != 0 {
		t.Fatalf("settlements = %d then %d, want 1 then 0", len(records), len(duplicate))
	}
	if stats := w.Stats(); stats.TriggersThisFrame != 1 || stats.TriggeredTraps != 1 {
		t.Fatalf("stats after settlement = %+v, want one trigger", stats)
	}
}

func TestAcceptanceReplaceFailureAtLimitKeepsOldTrapAndMaterial(t *testing.T) {
	w := newWarden(1, 2, 5)
	old := mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 2))
	beforeBalance := w.Material("camp-a")

	_, err := w.ReplaceTrap("camp-a", "t1", armedSpec("t2", "camp-a", 5, 0, 2, 9, 4))
	if !errors.Is(err, impl.ErrInsufficientMaterial) {
		t.Fatalf("replace error = %v, want ErrInsufficientMaterial", err)
	}
	after, exists := w.Trap("camp-a", "t1")
	afterBalance := w.Material("camp-a")
	t.Logf("replace failure: old=%+v exists=%v balance=%d -> old=%+v exists=%v balance=%d", old, true, beforeBalance, after, exists, afterBalance)
	if !exists || after != old {
		t.Fatalf("old trap changed after failed replacement: exists=%v after=%+v old=%+v", exists, after, old)
	}
	if afterBalance != beforeBalance {
		t.Fatalf("balance after failed replacement = %d, want %d", afterBalance, beforeBalance)
	}
	if _, exists := w.Trap("camp-a", "t2"); exists {
		t.Fatal("failed replacement created the new trap")
	}
}

func TestAcceptanceSnapshotRestoreKeepsRemainingTriggerBudget(t *testing.T) {
	w := newWarden(4, 3, 20)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	mustPlace(t, w, armedSpec("t2", "camp-a", 10, 0, 2, 7, 1))
	mustTrigger(t, w, "camp-a", "target-1", 0, 0)

	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarden(4, 3, 20)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	stats := restored.Stats()
	remaining := restored.Config().MaxTriggersPerFrame - stats.TriggersThisFrame
	t.Logf("after restore: frame=%d triggersThisFrame=%d max=%d remaining=%d", stats.Frame, stats.TriggersThisFrame, restored.Config().MaxTriggersPerFrame, remaining)
	if stats.TriggersThisFrame != 1 || remaining != 2 {
		t.Fatalf("restored trigger budget = used %d remaining %d, want used 1 remaining 2", stats.TriggersThisFrame, remaining)
	}

	if records := mustTrigger(t, restored, "camp-a", "target-2", 10, 0); len(records) != 1 {
		t.Fatalf("trigger after restore records = %+v, want one", records)
	}
	stats = restored.Stats()
	remaining = restored.Config().MaxTriggersPerFrame - stats.TriggersThisFrame
	t.Logf("after restored-frame trigger: triggersThisFrame=%d remaining=%d", stats.TriggersThisFrame, remaining)
	if stats.TriggersThisFrame != 2 || remaining != 1 {
		t.Fatalf("trigger budget after restore = used %d remaining %d, want used 2 remaining 1", stats.TriggersThisFrame, remaining)
	}
}
