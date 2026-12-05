package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-av-07"
)

func newPlanner(width, height int, format impl.ChromaFormat, maxSegments int, maxFrames uint64) *impl.ChromaSitingPlanner {
	return impl.NewChromaSitingPlanner(impl.SitingConfig{
		Width:       width,
		Height:      height,
		Format:      format,
		MaxSegments: maxSegments,
		MaxFrames:   maxFrames,
	})
}

func mustSegment(t *testing.T, p *impl.ChromaSitingPlanner, id int, from, to uint64, siting impl.ChromaSiting) {
	t.Helper()
	if err := p.DefineSegment(id, from, to, siting); err != nil {
		t.Fatalf("DefineSegment(%d, %d, %d) failed: %v", id, from, to, err)
	}
}

func TestDefineSegmentValidatesRangeAndDuplicates(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{Horizontal: impl.PhaseZero, Vertical: impl.PhaseZero})
	if err := p.DefineSegment(1, 1, 10, impl.ChromaSiting{}); !errors.Is(err, impl.ErrSegmentExists) {
		t.Fatalf("duplicate segment error = %v, want ErrSegmentExists", err)
	}
	if err := p.DefineSegment(2, 11, 3, impl.ChromaSiting{}); !errors.Is(err, impl.ErrInvalidRange) {
		t.Fatalf("reversed range error = %v, want ErrInvalidRange", err)
	}
	badPhase := impl.ChromaSiting{Horizontal: impl.SitingPhase(2)}
	if err := p.DefineSegment(2, 11, 20, badPhase); !errors.Is(err, impl.ErrInvalidSiting) {
		t.Fatalf("invalid siting error = %v, want ErrInvalidSiting", err)
	}
}

func TestDefineSegmentRejectsGapOverlapAndBudget(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 2, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if err := p.DefineSegment(2, 12, 20, impl.ChromaSiting{}); !errors.Is(err, impl.ErrSegmentGap) {
		t.Fatalf("gap error = %v, want ErrSegmentGap", err)
	}
	if err := p.DefineSegment(2, 5, 15, impl.ChromaSiting{}); !errors.Is(err, impl.ErrSegmentOverlap) {
		t.Fatalf("overlap error = %v, want ErrSegmentOverlap", err)
	}
	mustSegment(t, p, 2, 11, 20, impl.ChromaSiting{})
	if err := p.DefineSegment(3, 21, 30, impl.ChromaSiting{}); !errors.Is(err, impl.ErrSegmentBudget) {
		t.Fatalf("segment budget error = %v, want ErrSegmentBudget", err)
	}
}

func TestSegmentAtFindsDefinedFrames(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	mustSegment(t, p, 2, 11, 20, impl.ChromaSiting{Horizontal: impl.PhaseHalf})
	if p.SegmentCount() != 2 {
		t.Fatalf("segment count = %d, want 2", p.SegmentCount())
	}
	first, ok := p.SegmentAt(1)
	if !ok || first.ID != 1 || first.FromFrame != 1 || first.ToFrame != 10 || first.Frames != 10 {
		t.Fatalf("segment at frame 1 = %+v/%v, want segment 1 with ten frames", first, ok)
	}
	if _, ok := p.SegmentAt(10); !ok {
		t.Fatal("frame 10 was not found")
	}
	second, ok := p.SegmentAt(11)
	if !ok || second.ID != 2 || second.Siting.Horizontal != impl.PhaseHalf {
		t.Fatalf("segment at frame 11 = %+v/%v, want segment 2 with half phase", second, ok)
	}
	if _, ok := p.SegmentAt(0); ok {
		t.Fatal("frame 0 unexpectedly found")
	}
	if _, ok := p.SegmentAt(21); ok {
		t.Fatal("frame 21 unexpectedly found")
	}
}

func TestConvertFrameRequiresSegment(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	if _, err := p.ConvertFrame(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero frame error = %v, want ErrInvalidRequest", err)
	}
	if _, err := p.ConvertFrame(1); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("frame without segment error = %v, want ErrSegmentNotFound", err)
	}
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, err := p.ConvertFrame(11); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("frame after last segment error = %v, want ErrSegmentNotFound", err)
	}
}

func TestConvertFrameOrderAndIdempotency(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 20, impl.ChromaSiting{})
	first, err := p.ConvertFrame(5)
	if err != nil {
		t.Fatalf("ConvertFrame(5) failed: %v", err)
	}
	again, err := p.ConvertFrame(5)
	if err != nil {
		t.Fatalf("second ConvertFrame(5) failed: %v", err)
	}
	if again != first {
		t.Fatalf("second plan = %+v, want %+v", again, first)
	}
	if _, err := p.ConvertFrame(3); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward conversion error = %v, want ErrFrameOrder", err)
	}
	stats := p.Stats()
	if stats.ConvertedFrames != 1 || stats.LastFrameID != 5 {
		t.Fatalf("stats = %+v, want one converted frame", stats)
	}
}

func TestConvertFramePlanShape420(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	plan, err := p.ConvertFrame(5)
	if err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	if plan.ChromaCols != 32 || plan.ChromaRows != 16 || plan.Samples != 512 {
		t.Fatalf("plan = %+v, want 32 by 16 chroma samples", plan)
	}
	if plan.SegmentID != 1 || plan.Siting != (impl.ChromaSiting{}) || !plan.Rebuilt {
		t.Fatalf("plan = %+v, want segment 1 with the zero siting", plan)
	}
}

func TestConvertFramePlanShape422(t *testing.T) {
	p := newPlanner(64, 32, impl.Format422, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	plan, err := p.ConvertFrame(1)
	if err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	if plan.ChromaCols != 32 || plan.ChromaRows != 32 || plan.Samples != 1024 {
		t.Fatalf("plan = %+v, want 32 by 32 chroma samples", plan)
	}
}

func TestRedefineExistingSegmentRejected(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	zero := impl.ChromaSiting{Horizontal: impl.PhaseZero, Vertical: impl.PhaseZero}
	mustSegment(t, p, 1, 1, 10, zero)
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	half := impl.ChromaSiting{Horizontal: impl.PhaseHalf, Vertical: impl.PhaseHalf}
	if err := p.DefineSegment(1, 1, 10, half); !errors.Is(err, impl.ErrSegmentExists) {
		t.Fatalf("redefine error = %v, want ErrSegmentExists", err)
	}
	plan, ok := p.CachedPlan(1)
	if !ok || plan.Siting != zero {
		t.Fatalf("cached plan = %+v/%v, want the original zero siting", plan, ok)
	}
}

func TestChromaSampleRequiresConvertedFrame(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, ok := p.ChromaSample(1, 5, 3); ok {
		t.Fatal("sample before conversion unexpectedly found")
	}
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	if _, ok := p.ChromaSample(1, 32, 3); ok {
		t.Fatal("column 32 unexpectedly accepted")
	}
	if _, ok := p.ChromaSample(1, 5, 16); ok {
		t.Fatal("row 16 unexpectedly accepted")
	}
	if _, ok := p.ChromaSample(1, 5, 3); !ok {
		t.Fatal("sample inside the frame not found")
	}
}

func TestChromaSample420CoordinatesPhaseZero(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	mapping, ok := p.ChromaSample(1, 5, 3)
	if !ok {
		t.Fatal("ChromaSample(5, 3) not found")
	}
	if mapping.ChromaX != 5 || mapping.ChromaY != 3 || mapping.LumaX != 10 || mapping.LumaY != 6 {
		t.Fatalf("mapping = %+v, want chroma (5,3) at luma (10,6)", mapping)
	}
	if mapping.ReplicatedX || mapping.ReplicatedY {
		t.Fatalf("mapping = %+v, want no replication", mapping)
	}
}

func TestChromaSample422CoordinatesPhaseZero(t *testing.T) {
	p := newPlanner(64, 32, impl.Format422, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	mapping, ok := p.ChromaSample(1, 5, 3)
	if !ok {
		t.Fatal("ChromaSample(5, 3) not found")
	}
	if mapping.LumaX != 10 || mapping.LumaY != 3 {
		t.Fatalf("mapping = %+v, want luma (10,3)", mapping)
	}
	if mapping.ReplicatedX || mapping.ReplicatedY {
		t.Fatalf("mapping = %+v, want no replication", mapping)
	}
}

func TestRowPlanFieldsPhaseZero(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 4, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	row, ok := p.RowPlan(1, 0)
	if !ok {
		t.Fatal("RowPlan(0) not found")
	}
	if row.Samples != 32 || row.FirstLumaX != 0 || row.LastLumaX != 62 || row.LastReplicated {
		t.Fatalf("row plan = %+v, want 32 samples from luma 0 to 62", row)
	}
	if row.Siting != (impl.ChromaSiting{}) {
		t.Fatalf("row siting = %+v, want the zero siting", row.Siting)
	}
	if _, ok := p.RowPlan(1, 16); ok {
		t.Fatal("row 16 unexpectedly found in a 420 plan")
	}
}

func TestSegmentSwitchKeepsCachedPlans(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 2, 0)
	zero := impl.ChromaSiting{Horizontal: impl.PhaseZero, Vertical: impl.PhaseZero}
	half := impl.ChromaSiting{Horizontal: impl.PhaseHalf, Vertical: impl.PhaseHalf}
	mustSegment(t, p, 1, 1, 10, zero)
	mustSegment(t, p, 2, 11, 20, half)
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame(1) failed: %v", err)
	}
	second, err := p.ConvertFrame(11)
	if err != nil {
		t.Fatalf("ConvertFrame(11) failed: %v", err)
	}
	if second.SegmentID != 2 || second.Siting != half || !second.Rebuilt {
		t.Fatalf("segment 2 plan = %+v, want a fresh half-phase plan", second)
	}
	first, ok := p.CachedPlan(1)
	if !ok || first.SegmentID != 1 || first.Siting != zero {
		t.Fatalf("cached segment 1 plan = %+v/%v, want the original zero siting", first, ok)
	}
	rebuilt, err := p.RebuildSegment(1)
	if err != nil {
		t.Fatalf("RebuildSegment failed: %v", err)
	}
	if rebuilt != 1 {
		t.Fatalf("rebuilt frames = %d, want 1", rebuilt)
	}
	first, ok = p.CachedPlan(1)
	if !ok || !first.Rebuilt {
		t.Fatalf("plan after rebuild = %+v/%v, want rebuilt", first, ok)
	}
	if stats := p.Stats(); stats.RebuiltSegments != 3 || stats.ConvertedFrames != 2 {
		t.Fatalf("stats = %+v, want three segment builds and two frames", stats)
	}
}

func TestSnapshotRestorePreservesPlans(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 2, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	mustSegment(t, p, 2, 11, 20, impl.ChromaSiting{Horizontal: impl.PhaseHalf})
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame(1) failed: %v", err)
	}
	if _, err := p.ConvertFrame(11); err != nil {
		t.Fatalf("ConvertFrame(11) failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPlanner(64, 32, impl.Format420, 2, 0)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != p.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), p.Config())
	}
	stored, ok := restored.CachedPlan(1)
	if !ok || stored.SegmentID != 1 {
		t.Fatalf("restored plan = %+v/%v, want segment 1", stored, ok)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	next, err := restored.ConvertFrame(12)
	if err != nil {
		t.Fatalf("conversion after restore failed: %v", err)
	}
	if next.SegmentID != 2 {
		t.Fatalf("conversion after restore segment = %d, want 2", next.SegmentID)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	p := newPlanner(64, 32, impl.Format420, 2, 0)
	mustSegment(t, p, 1, 1, 10, impl.ChromaSiting{})
	if _, err := p.ConvertFrame(1); err != nil {
		t.Fatalf("ConvertFrame failed: %v", err)
	}
	before := p.Stats()
	if err := p.Restore([]byte("not-a-siting-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := p.CachedPlan(1); !ok {
		t.Fatal("cached plan lost after bad restore")
	}
	if p.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", p.Stats(), before)
	}
}
