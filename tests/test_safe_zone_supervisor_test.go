package task

import (
	"errors"
	"math"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-19"
)

func zoneStages() []impl.ZoneStage {
	return []impl.ZoneStage{
		{ShrinkFrames: 10, HoldFrames: 3, TargetRadius: 60, DamagePerFrame: 2},
		{ShrinkFrames: 10, HoldFrames: 0, TargetRadius: 30, DamagePerFrame: 5},
	}
}

func newZone(t *testing.T) *impl.SafeZoneSupervisor {
	t.Helper()
	s := impl.NewSafeZoneSupervisor(impl.SafeZoneConfig{
		CenterX:          0,
		CenterY:          0,
		InitialRadius:    100,
		Hysteresis:       5,
		MaxUnitsPerFrame: 10,
	})
	if err := s.SetStages(zoneStages()); err != nil {
		t.Fatalf("SetStages failed: %v", err)
	}
	return s
}

func mustAddUnit(t *testing.T, s *impl.SafeZoneSupervisor, unitID string, x, y float64) {
	t.Helper()
	if err := s.AddUnit(unitID, x, y); err != nil {
		t.Fatalf("AddUnit(%q, %v, %v) failed: %v", unitID, x, y, err)
	}
}

func mustAdvance(t *testing.T, s *impl.SafeZoneSupervisor, frame int64) impl.ZoneState {
	t.Helper()
	state, err := s.Advance(frame)
	if err != nil {
		t.Fatalf("Advance(%d) failed: %v", frame, err)
	}
	return state
}

func mustUnit(t *testing.T, s *impl.SafeZoneSupervisor, unitID string) impl.UnitStatus {
	t.Helper()
	unit, err := s.Unit(unitID)
	if err != nil {
		t.Fatalf("Unit(%q) failed: %v", unitID, err)
	}
	return unit
}

func near(got, want float64) bool {
	return math.Abs(got-want) < 1e-9
}

func TestConfigAndStagesValidation(t *testing.T) {
	s := impl.NewSafeZoneSupervisor(impl.SafeZoneConfig{
		CenterX:          3,
		CenterY:          4,
		InitialRadius:    100,
		Hysteresis:       5,
		MaxUnitsPerFrame: 8,
	})
	cfg := s.Config()
	if cfg.CenterX != 3 || cfg.CenterY != 4 || cfg.InitialRadius != 100 || cfg.Hysteresis != 5 || cfg.MaxUnitsPerFrame != 8 {
		t.Fatalf("Config = %+v, want the constructed geometry", cfg)
	}
	if err := s.SetStages(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty stages error = %v, want ErrInvalidRequest", err)
	}
	if err := s.SetStages([]impl.ZoneStage{{ShrinkFrames: 0, HoldFrames: 1, TargetRadius: 60, DamagePerFrame: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero shrink error = %v, want ErrInvalidRequest", err)
	}
	if err := s.SetStages([]impl.ZoneStage{
		{ShrinkFrames: 5, HoldFrames: 1, TargetRadius: 60, DamagePerFrame: 1},
		{ShrinkFrames: 5, HoldFrames: 1, TargetRadius: 70, DamagePerFrame: 1},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("non-decreasing radius error = %v, want ErrInvalidRequest", err)
	}
	if err := s.SetStages(zoneStages()); err != nil {
		t.Fatalf("valid stages failed: %v", err)
	}
}

func TestAddUnitValidation(t *testing.T) {
	s := newZone(t)
	if err := s.AddUnit(" ", 0, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank unit error = %v, want ErrInvalidRequest", err)
	}
	mustAddUnit(t, s, "unit-1", 10, 10)
	if err := s.AddUnit("unit-1", 20, 20); !errors.Is(err, impl.ErrUnitExists) {
		t.Fatalf("duplicate unit error = %v, want ErrUnitExists", err)
	}
	if err := s.RemoveUnit("unit-ghost"); !errors.Is(err, impl.ErrUnitUnknown) {
		t.Fatalf("unknown remove error = %v, want ErrUnitUnknown", err)
	}
	if err := s.RemoveUnit("unit-1"); err != nil {
		t.Fatalf("RemoveUnit failed: %v", err)
	}
	if stats := s.Stats(); stats.Units != 0 {
		t.Fatalf("Units = %d, want 0", stats.Units)
	}
}

func TestInitialZoneState(t *testing.T) {
	s := newZone(t)
	state := s.Current()
	if state.Frame != 0 || state.Stage != 0 || state.Phase != "waiting" || !near(state.Radius, 100) {
		t.Fatalf("Current = %+v, want frame 0 waiting at radius 100", state)
	}
	stats := s.Stats()
	if stats.Frame != 0 || stats.Stage != 0 || stats.Units != 0 || stats.TotalDamage != 0 {
		t.Fatalf("Stats = %+v, want an empty zone at frame 0", stats)
	}
}

func TestAdvanceRequiresForwardFrame(t *testing.T) {
	s := newZone(t)
	if _, err := s.Advance(-1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("negative frame error = %v, want ErrFrameOrder", err)
	}
	state := mustAdvance(t, s, 3)
	if state.Frame != 3 {
		t.Fatalf("frame = %d, want 3", state.Frame)
	}
	if _, err := s.Advance(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if state := s.Current(); state.Frame != 3 {
		t.Fatalf("frame after rejected advance = %d, want 3", state.Frame)
	}
}

func TestAdvanceInterpolatesShrink(t *testing.T) {
	s := newZone(t)
	state := mustAdvance(t, s, 5)
	if !near(state.Radius, 80) {
		t.Fatalf("radius at frame 5 = %v, want 80", state.Radius)
	}
	if state.Stage != 1 || state.Phase != "shrinking" {
		t.Fatalf("state = %+v, want stage 1 shrinking", state)
	}
	state = mustAdvance(t, s, 10)
	if !near(state.Radius, 60) {
		t.Fatalf("radius at shrink end = %v, want 60", state.Radius)
	}
}

func TestShrinkThenHold(t *testing.T) {
	s := newZone(t)
	state := mustAdvance(t, s, 11)
	if state.Phase != "holding" || !near(state.Radius, 60) {
		t.Fatalf("state = %+v, want holding at radius 60", state)
	}
	state = mustAdvance(t, s, 13)
	if state.Phase != "holding" || !near(state.Radius, 60) {
		t.Fatalf("state at hold end = %+v, want holding at radius 60", state)
	}
}

func TestStageAdvancesToNext(t *testing.T) {
	s := newZone(t)
	state := mustAdvance(t, s, 14)
	if state.Stage != 2 || state.Phase != "shrinking" {
		t.Fatalf("state = %+v, want stage 2 shrinking", state)
	}
	if !near(state.Radius, 57) {
		t.Fatalf("radius at frame 14 = %v, want 57", state.Radius)
	}
}

func TestUnitInsideNoDamage(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-in", 0, 0)
	mustAdvance(t, s, 5)
	unit := mustUnit(t, s, "unit-in")
	if unit.Outside || unit.Damage != 0 {
		t.Fatalf("unit = %+v, want inside without damage", unit)
	}
	if stats := s.Stats(); stats.OutsideUnits != 0 || stats.TotalDamage != 0 {
		t.Fatalf("stats = %+v, want no outside units and no damage", stats)
	}
}

func TestUnitOutsideTakesDamage(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-out", 200, 0)
	mustAdvance(t, s, 5)
	unit := mustUnit(t, s, "unit-out")
	if !unit.Outside {
		t.Fatalf("unit = %+v, want outside", unit)
	}
	if unit.Damage != 10 {
		t.Fatalf("unit damage = %d, want 10", unit.Damage)
	}
	if stats := s.Stats(); stats.OutsideUnits != 1 || stats.TotalDamage != 10 {
		t.Fatalf("stats = %+v, want one outside unit and ten damage", stats)
	}
}

func TestDamageAccumulatesAcrossFrames(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-out", 200, 0)
	mustAdvance(t, s, 3)
	if unit := mustUnit(t, s, "unit-out"); unit.Damage != 6 {
		t.Fatalf("damage after three frames = %d, want 6", unit.Damage)
	}
	mustAdvance(t, s, 5)
	unit := mustUnit(t, s, "unit-out")
	if unit.Damage != 10 {
		t.Fatalf("damage after five frames = %d, want 10", unit.Damage)
	}
	if stats := s.Stats(); stats.TotalDamage != 10 {
		t.Fatalf("total damage = %d, want 10", stats.TotalDamage)
	}
}

func TestFrameUnitBudget(t *testing.T) {
	s := impl.NewSafeZoneSupervisor(impl.SafeZoneConfig{
		InitialRadius:    100,
		Hysteresis:       5,
		MaxUnitsPerFrame: 1,
	})
	if err := s.SetStages(zoneStages()); err != nil {
		t.Fatalf("SetStages failed: %v", err)
	}
	mustAddUnit(t, s, "unit-1", 200, 0)
	mustAddUnit(t, s, "unit-2", 210, 0)
	if _, err := s.Advance(1); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("over budget error = %v, want ErrFrameBudget", err)
	}
	if state := s.Current(); state.Frame != 0 {
		t.Fatalf("frame after rejected advance = %d, want 0", state.Frame)
	}
	if stats := s.Stats(); stats.TotalDamage != 0 {
		t.Fatalf("total damage after rejected advance = %d, want 0", stats.TotalDamage)
	}
	if unit := mustUnit(t, s, "unit-1"); unit.Damage != 0 {
		t.Fatalf("unit damage after rejected advance = %d, want 0", unit.Damage)
	}
}

func TestUnknownUnit(t *testing.T) {
	s := newZone(t)
	if _, err := s.Unit("unit-ghost"); !errors.Is(err, impl.ErrUnitUnknown) {
		t.Fatalf("unknown unit error = %v, want ErrUnitUnknown", err)
	}
	if err := s.MoveUnit("unit-ghost", 1, 1); !errors.Is(err, impl.ErrUnitUnknown) {
		t.Fatalf("unknown move error = %v, want ErrUnitUnknown", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-in", 10, 10)
	mustAddUnit(t, s, "unit-out", 200, 0)
	mustAdvance(t, s, 5)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSafeZoneSupervisor(impl.SafeZoneConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Current() != s.Current() {
		t.Fatalf("restored state = %+v, want %+v", restored.Current(), s.Current())
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if got, want := mustUnit(t, restored, "unit-out"), mustUnit(t, s, "unit-out"); got != want {
		t.Fatalf("restored outside unit = %+v, want %+v", got, want)
	}
	state := mustAdvance(t, restored, 6)
	if !near(state.Radius, 76) {
		t.Fatalf("restored radius at frame 6 = %v, want 76", state.Radius)
	}
	if unit := mustUnit(t, restored, "unit-out"); unit.Damage != 12 {
		t.Fatalf("restored damage at frame 6 = %d, want 12", unit.Damage)
	}
}

func TestStats(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-in", 0, 0)
	mustAddUnit(t, s, "unit-out", 200, 0)
	mustAdvance(t, s, 5)
	stats := s.Stats()
	if stats.Units != 2 || stats.OutsideUnits != 1 || stats.TotalDamage != 10 || stats.Stage != 1 || stats.Frame != 5 {
		t.Fatalf("stats = %+v, want two units, one outside, ten damage at stage 1 frame 5", stats)
	}
}

func TestConcurrentAdvanceSettlesOnce(t *testing.T) {
	s := newZone(t)
	mustAddUnit(t, s, "unit-out", 200, 0)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Advance(5)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent advance error = %v, want nil", err)
		}
	}
	if state := s.Current(); state.Frame != 5 || !near(state.Radius, 80) {
		t.Fatalf("state after concurrent advances = %+v, want frame 5 at radius 80", state)
	}
	if unit := mustUnit(t, s, "unit-out"); unit.Damage != 10 {
		t.Fatalf("damage after concurrent advances = %d, want 10", unit.Damage)
	}
}
