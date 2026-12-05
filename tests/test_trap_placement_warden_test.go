package task

import (
	"errors"
	"math"
	"testing"

	impl "gsb/batch61-go-game-dev-12"
)

func newWarden(maxTraps, maxTriggers, material int) *impl.TrapPlacementWarden {
	return impl.NewTrapPlacementWarden(impl.WardenConfig{
		MaxTrapsPerCamp:     maxTraps,
		MaxTriggersPerFrame: maxTriggers,
		MaterialPerCamp:     material,
	})
}

func mustPlace(t *testing.T, w *impl.TrapPlacementWarden, spec impl.TrapSpec) impl.TrapInfo {
	t.Helper()
	info, err := w.PlaceTrap(spec)
	if err != nil {
		t.Fatalf("PlaceTrap(%+v) failed: %v", spec, err)
	}
	return info
}

func mustAdvance(t *testing.T, w *impl.TrapPlacementWarden) impl.WardenFrame {
	t.Helper()
	frame, err := w.AdvanceFrame()
	if err != nil {
		t.Fatalf("AdvanceFrame failed: %v", err)
	}
	return frame
}

func mustTrigger(t *testing.T, w *impl.TrapPlacementWarden, campID, targetID string, x, y float64) []impl.TriggerRecord {
	t.Helper()
	records, err := w.Trigger(campID, targetID, x, y)
	if err != nil {
		t.Fatalf("Trigger(%q, %q) failed: %v", campID, targetID, err)
	}
	return records
}

func armedSpec(id, camp string, x, y, radius float64, damage, cost int) impl.TrapSpec {
	return impl.TrapSpec{
		ID:     id,
		CampID: camp,
		Kind:   impl.TrapSpike,
		X:      x,
		Y:      y,
		Radius: radius,
		Damage: damage,
		Cost:   cost,
	}
}

func TestPlaceTrapValidatesSpec(t *testing.T) {
	w := newWarden(4, 4, 10)
	bad := []impl.TrapSpec{
		{ID: "", CampID: "camp-a", Kind: impl.TrapSpike, Radius: 1, Damage: 1},
		{ID: "t1", CampID: "", Kind: impl.TrapSpike, Radius: 1, Damage: 1},
		{ID: "t1", CampID: "camp-a", Kind: impl.TrapKind(99), Radius: 1, Damage: 1},
		{ID: "t1", CampID: "camp-a", Kind: impl.TrapSpike, X: math.NaN(), Radius: 1, Damage: 1},
		{ID: "t1", CampID: "camp-a", Kind: impl.TrapSpike, Radius: 0, Damage: 1},
		{ID: "t1", CampID: "camp-a", Kind: impl.TrapSpike, Radius: 1, ArmingFrames: -1, Damage: 1},
		{ID: "t1", CampID: "camp-a", Kind: impl.TrapSpike, Radius: 1, Damage: 0},
	}
	for _, spec := range bad {
		if _, err := w.PlaceTrap(spec); !errors.Is(err, impl.ErrInvalidTrap) {
			t.Fatalf("PlaceTrap(%+v) error = %v, want ErrInvalidTrap", spec, err)
		}
	}
	info := mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	if info.ID != "t1" || info.State != impl.TrapArmed || info.PlacedFrame != 0 {
		t.Fatalf("placed trap = %+v, want an armed frame-0 trap", info)
	}
}

func TestPlaceTrapDeductsMaterialAtomically(t *testing.T) {
	w := newWarden(4, 4, 5)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 3))
	if got := w.Material("camp-a"); got != 2 {
		t.Fatalf("material after placement = %d, want 2", got)
	}
	if _, err := w.PlaceTrap(armedSpec("t2", "camp-a", 10, 0, 2, 5, 3)); !errors.Is(err, impl.ErrInsufficientMaterial) {
		t.Fatalf("second placement error = %v, want ErrInsufficientMaterial", err)
	}
	if got := w.Material("camp-a"); got != 2 {
		t.Fatalf("material after rejected placement = %d, want 2", got)
	}
	if _, ok := w.Trap("camp-a", "t2"); ok {
		t.Fatal("rejected placement still created a trap")
	}
	if got := w.Stats(); got.ActiveTraps != 1 {
		t.Fatalf("active traps = %d, want 1", got.ActiveTraps)
	}
	if err := w.DepositMaterial("camp-a", 4); err != nil {
		t.Fatalf("DepositMaterial failed: %v", err)
	}
	mustPlace(t, w, armedSpec("t2", "camp-a", 10, 0, 2, 5, 6))
	if got := w.Material("camp-a"); got != 0 {
		t.Fatalf("material after exact payment = %d, want 0", got)
	}
}

func TestPlaceTrapEnforcesCampLimit(t *testing.T) {
	w := newWarden(1, 4, 100)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	before := w.Material("camp-a")
	if _, err := w.PlaceTrap(armedSpec("t2", "camp-a", 10, 0, 2, 5, 1)); !errors.Is(err, impl.ErrTrapLimit) {
		t.Fatalf("over-limit placement error = %v, want ErrTrapLimit", err)
	}
	if got := w.Material("camp-a"); got != before {
		t.Fatalf("material after over-limit placement = %d, want %d", got, before)
	}
	if err := w.RemoveTrap("camp-a", "t1"); err != nil {
		t.Fatalf("RemoveTrap failed: %v", err)
	}
	mustPlace(t, w, armedSpec("t2", "camp-a", 10, 0, 2, 5, 1))
	if got := w.Stats(); got.ActiveTraps != 1 {
		t.Fatalf("active traps after replacement slot = %d, want 1", got.ActiveTraps)
	}
}

func TestArmingTransitions(t *testing.T) {
	w := newWarden(4, 4, 10)
	spec := armedSpec("t1", "camp-a", 0, 0, 2, 5, 1)
	spec.ArmingFrames = 2
	info := mustPlace(t, w, spec)
	if info.State != impl.TrapArming || info.ArmedFrame != 2 || info.PlacedFrame != 0 {
		t.Fatalf("placing trap = %+v, want arming until frame 2", info)
	}
	frame := mustAdvance(t, w)
	if frame.Frame != 1 || len(frame.Armed) != 0 {
		t.Fatalf("first frame = %+v, want frame 1 without arming", frame)
	}
	if got, _ := w.Trap("camp-a", "t1"); got.State != impl.TrapArming {
		t.Fatalf("trap at frame 1 = %+v, want TrapArming", got)
	}
	frame = mustAdvance(t, w)
	if frame.Frame != 2 || len(frame.Armed) != 1 || frame.Armed[0] != "t1" {
		t.Fatalf("second frame = %+v, want t1 armed", frame)
	}
	if got, _ := w.Trap("camp-a", "t1"); got.State != impl.TrapArmed {
		t.Fatalf("trap at frame 2 = %+v, want TrapArmed", got)
	}
}

func TestTriggerRequiresArmedAndInRange(t *testing.T) {
	w := newWarden(4, 4, 10)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 7, 1))
	if records := mustTrigger(t, w, "camp-a", "target-1", 10, 0); len(records) != 0 {
		t.Fatalf("out-of-range trigger records = %+v, want none", records)
	}
	if got, _ := w.Trap("camp-a", "t1"); got.State != impl.TrapArmed {
		t.Fatalf("trap after out-of-range trigger = %+v, want TrapArmed", got)
	}
	records := mustTrigger(t, w, "camp-a", "target-1", 1, 0)
	if len(records) != 1 {
		t.Fatalf("in-range trigger records = %+v, want one", records)
	}
	record := records[0]
	if record.TrapID != "t1" || record.TargetID != "target-1" || record.Damage != 7 || record.Distance != 1 {
		t.Fatalf("trigger record = %+v, want t1 at distance 1 with damage 7", record)
	}
	if got, _ := w.Trap("camp-a", "t1"); got.State != impl.TrapTriggered {
		t.Fatalf("trap after trigger = %+v, want TrapTriggered", got)
	}
}

func TestTriggerMarksTrapOnce(t *testing.T) {
	w := newWarden(4, 4, 10)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	if records := mustTrigger(t, w, "camp-a", "target-1", 0, 0); len(records) != 1 {
		t.Fatalf("first trigger records = %+v, want one", records)
	}
	if records := mustTrigger(t, w, "camp-a", "target-2", 0, 0); len(records) != 0 {
		t.Fatalf("second trigger records = %+v, want none", records)
	}
	stats := w.Stats()
	if stats.TriggeredTraps != 1 || stats.ActiveTraps != 0 || stats.TriggersThisFrame != 1 {
		t.Fatalf("stats after trigger = %+v, want one triggered trap", stats)
	}
}

func TestTriggerBudgetPerFrame(t *testing.T) {
	w := newWarden(4, 1, 100)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 1, 5, 1))
	mustPlace(t, w, armedSpec("t2", "camp-a", 100, 0, 1, 5, 1))
	if records := mustTrigger(t, w, "camp-a", "target-1", 0, 0); len(records) != 1 {
		t.Fatalf("first trigger records = %+v, want one", records)
	}
	if _, err := w.Trigger("camp-a", "target-2", 100, 0); !errors.Is(err, impl.ErrTriggerBudget) {
		t.Fatalf("second trigger error = %v, want ErrTriggerBudget", err)
	}
	mustAdvance(t, w)
	if records := mustTrigger(t, w, "camp-a", "target-2", 100, 0); len(records) != 1 {
		t.Fatalf("trigger after frame advance records = %+v, want one", records)
	}
}

func TestExpireAfterFrames(t *testing.T) {
	w := newWarden(4, 4, 10)
	spec := armedSpec("t1", "camp-a", 0, 0, 2, 5, 1)
	spec.ExpireFrames = 2
	info := mustPlace(t, w, spec)
	if info.State != impl.TrapArmed || info.ExpireFrame != 2 {
		t.Fatalf("placed trap = %+v, want armed with expiry at frame 2", info)
	}
	if frame := mustAdvance(t, w); len(frame.Expired) != 0 {
		t.Fatalf("first frame expired = %v, want none", frame.Expired)
	}
	if got, _ := w.Trap("camp-a", "t1"); got.State != impl.TrapArmed {
		t.Fatalf("trap at frame 1 = %+v, want TrapArmed", got)
	}
	frame := mustAdvance(t, w)
	if len(frame.Expired) != 1 || frame.Expired[0] != "t1" {
		t.Fatalf("second frame expired = %v, want t1", frame.Expired)
	}
	stats := w.Stats()
	if stats.ExpiredTraps != 1 || stats.ActiveTraps != 0 {
		t.Fatalf("stats after expiry = %+v, want one expired trap and no active trap", stats)
	}
}

func TestRemoveTrapDoesNotRefund(t *testing.T) {
	w := newWarden(4, 4, 10)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 3))
	before := w.Material("camp-a")
	if err := w.RemoveTrap("camp-b", "t1"); !errors.Is(err, impl.ErrTrapNotFound) {
		t.Fatalf("wrong-camp removal error = %v, want ErrTrapNotFound", err)
	}
	if err := w.RemoveTrap("camp-a", "t1"); err != nil {
		t.Fatalf("RemoveTrap failed: %v", err)
	}
	if got := w.Material("camp-a"); got != before {
		t.Fatalf("material after removal = %d, want %d", got, before)
	}
	if _, ok := w.Trap("camp-a", "t1"); ok {
		t.Fatal("removed trap is still visible")
	}
	if err := w.RemoveTrap("camp-a", "t1"); !errors.Is(err, impl.ErrTrapNotFound) {
		t.Fatalf("second removal error = %v, want ErrTrapNotFound", err)
	}
}

func TestReplaceTrapChargesMaterialAtomically(t *testing.T) {
	w := newWarden(4, 4, 10)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 2))
	replacement := armedSpec("t2", "camp-a", 5, 0, 2, 9, 4)
	info, err := w.ReplaceTrap("camp-a", "t1", replacement)
	if err != nil {
		t.Fatalf("ReplaceTrap failed: %v", err)
	}
	if info.ID != "t2" || info.Damage != 9 {
		t.Fatalf("replacement trap = %+v, want t2 with damage 9", info)
	}
	if _, ok := w.Trap("camp-a", "t1"); ok {
		t.Fatal("old trap survived replacement")
	}
	if got := w.Material("camp-a"); got != 4 {
		t.Fatalf("material after replacement = %d, want 4", got)
	}
	mustPlace(t, w, armedSpec("t3", "camp-a", 9, 0, 2, 5, 1))
	if _, err := w.ReplaceTrap("camp-a", "t3", armedSpec("t4", "camp-a", 9, 0, 2, 5, 9)); !errors.Is(err, impl.ErrInsufficientMaterial) {
		t.Fatalf("unaffordable replacement error = %v, want ErrInsufficientMaterial", err)
	}
	if _, ok := w.Trap("camp-a", "t3"); !ok {
		t.Fatal("failed replacement removed the old trap")
	}
	if got := w.Material("camp-a"); got != 3 {
		t.Fatalf("material after failed replacement = %d, want 3", got)
	}
}

func TestTrapsAndLookupAreScopedAndSorted(t *testing.T) {
	w := newWarden(8, 4, 100)
	mustPlace(t, w, armedSpec("t3", "camp-a", 0, 0, 2, 5, 1))
	mustPlace(t, w, armedSpec("t1", "camp-a", 10, 0, 2, 5, 1))
	mustPlace(t, w, armedSpec("t2", "camp-b", 20, 0, 2, 5, 1))
	traps := w.Traps("camp-a")
	if len(traps) != 2 || traps[0].ID != "t1" || traps[1].ID != "t3" {
		t.Fatalf("camp traps = %+v, want t1 then t3", traps)
	}
	if info, ok := w.Trap("camp-a", "t3"); !ok || info.CampID != "camp-a" {
		t.Fatalf("Trap(camp-a, t3) = %+v/%v, want the camp-a trap", info, ok)
	}
	if _, ok := w.Trap("camp-b", "t3"); ok {
		t.Fatal("trap leaked into another camp")
	}
	if got := w.Traps("camp-missing"); len(got) != 0 {
		t.Fatalf("unknown camp traps = %+v, want none", got)
	}
}

func TestDepositMaterialValidation(t *testing.T) {
	w := newWarden(4, 4, 5)
	if got := w.Material("camp-a"); got != 5 {
		t.Fatalf("initial material = %d, want 5", got)
	}
	if err := w.DepositMaterial("camp-a", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative deposit error = %v, want ErrInvalidRequest", err)
	}
	if err := w.DepositMaterial("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty camp deposit error = %v, want ErrInvalidRequest", err)
	}
	if got := w.Material("camp-a"); got != 5 {
		t.Fatalf("material after rejected deposits = %d, want 5", got)
	}
	if err := w.DepositMaterial("camp-a", 3); err != nil {
		t.Fatalf("DepositMaterial failed: %v", err)
	}
	if got := w.Material("camp-a"); got != 8 {
		t.Fatalf("material after deposit = %d, want 8", got)
	}
}

func TestStatsTracksCampsAndStates(t *testing.T) {
	w := newWarden(8, 4, 100)
	if cfg := w.Config(); cfg.MaxTrapsPerCamp != 8 || cfg.MaxTriggersPerFrame != 4 || cfg.MaterialPerCamp != 100 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
	spec := armedSpec("t2", "camp-a", 5, 0, 2, 5, 1)
	spec.ArmingFrames = 2
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	mustPlace(t, w, spec)
	mustPlace(t, w, armedSpec("t3", "camp-b", 100, 0, 2, 5, 1))
	mustTrigger(t, w, "camp-b", "target-1", 100, 0)
	stats := w.Stats()
	if stats.Camps != 2 || stats.ActiveTraps != 2 || stats.ArmedTraps != 1 || stats.TriggeredTraps != 1 || stats.TriggersThisFrame != 1 {
		t.Fatalf("stats = %+v, want two camps, two active, one armed and one triggered", stats)
	}
	mustAdvance(t, w)
	mustAdvance(t, w)
	stats = w.Stats()
	if stats.Frame != 2 || stats.ArmedTraps != 2 || stats.TriggersThisFrame != 0 {
		t.Fatalf("stats after arming = %+v, want frame 2 with two armed traps", stats)
	}
}

func TestSnapshotRestorePreservesWarden(t *testing.T) {
	w := newWarden(8, 4, 50)
	spec := armedSpec("t2", "camp-a", 5, 0, 2, 5, 1)
	spec.ArmingFrames = 2
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 7, 1))
	mustPlace(t, w, spec)
	mustAdvance(t, w)
	mustTrigger(t, w, "camp-a", "target-1", 0, 0)
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWarden(8, 4, 50)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
	if restored.Material("camp-a") != w.Material("camp-a") {
		t.Fatalf("restored material = %d, want %d", restored.Material("camp-a"), w.Material("camp-a"))
	}
	if info, ok := restored.Trap("camp-a", "t1"); !ok || info.State != impl.TrapTriggered {
		t.Fatalf("restored triggered trap = %+v/%v, want TrapTriggered", info, ok)
	}
	mustAdvance(t, restored)
	if info, ok := restored.Trap("camp-a", "t2"); !ok || info.State != impl.TrapArmed {
		t.Fatalf("restored arming trap = %+v/%v, want TrapArmed at frame 2", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	w := newWarden(4, 4, 10)
	mustPlace(t, w, armedSpec("t1", "camp-a", 0, 0, 2, 5, 1))
	mustTrigger(t, w, "camp-a", "target-1", 0, 0)
	before := w.Stats()
	if err := w.Restore([]byte("not-a-warden")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if w.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", w.Stats(), before)
	}
	if info, ok := w.Trap("camp-a", "t1"); !ok || info.State != impl.TrapTriggered {
		t.Fatalf("trap after bad restore = %+v/%v, want TrapTriggered", info, ok)
	}
}
