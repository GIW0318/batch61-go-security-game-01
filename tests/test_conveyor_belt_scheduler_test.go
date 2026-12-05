package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-dev-13"
)

func newBelt(t *testing.T, cfg impl.BeltConfig, segments int) *impl.ConveyorBeltScheduler {
	t.Helper()
	s := impl.NewConveyorBeltScheduler(cfg)
	for i := 0; i < segments; i++ {
		if _, err := s.AddSegment(); err != nil {
			t.Fatalf("AddSegment %d failed: %v", i, err)
		}
	}
	return s
}

func mustEnqueue(t *testing.T, s *impl.ConveyorBeltScheduler, branch, itemID string) {
	t.Helper()
	if err := s.Enqueue(branch, itemID); err != nil {
		t.Fatalf("Enqueue(%q, %q) failed: %v", branch, itemID, err)
	}
}

func mustAdvanceBelt(t *testing.T, s *impl.ConveyorBeltScheduler) impl.FrameReport {
	t.Helper()
	report, err := s.Advance()
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	return report
}

func itemSegment(t *testing.T, s *impl.ConveyorBeltScheduler, itemID string) int {
	t.Helper()
	for _, item := range s.Items() {
		if item.ID == itemID {
			return item.Segment
		}
	}
	t.Fatalf("item %q is not on the belt", itemID)
	return -1
}

func TestConfigAndAddSegment(t *testing.T) {
	bad := impl.NewConveyorBeltScheduler(impl.BeltConfig{MaxSegments: 0, SegmentLimit: 1, BranchLimit: 1, MaxMovesPerFrame: 1})
	if _, err := bad.AddSegment(); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("invalid config error = %v, want ErrInvalidConfig", err)
	}
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 2)
	if _, err := s.AddSegment(); !errors.Is(err, impl.ErrSegmentLimit) {
		t.Fatalf("third segment error = %v, want ErrSegmentLimit", err)
	}
	if cfg := s.Config(); cfg.MaxSegments != 2 || cfg.MaxMovesPerFrame != 4 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
}

func TestAddSegmentAndInitialStats(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 3, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 2)
	stats := s.Stats()
	if stats.Segments != 2 || stats.Items != 0 || stats.Staged != 0 || stats.Delivered != 0 {
		t.Fatalf("initial stats = %+v, want two empty segments", stats)
	}
	if stats.Frame != 0 || !stats.EntryOpen || stats.BlockedSegments != 0 || stats.Phase != "A" {
		t.Fatalf("initial stats = %+v, want frame 0 with an open entry and phase A", stats)
	}
	if s.Phase() != "A" {
		t.Fatalf("Phase = %q, want A", s.Phase())
	}
	seg, ok := s.Segment(1)
	if !ok || seg.Index != 1 || len(seg.Items) != 0 || seg.Blocked {
		t.Fatalf("Segment(1) = %+v/%v, want an empty unblocked segment", seg, ok)
	}
	if _, ok := s.Segment(5); ok {
		t.Fatal("Segment(5) reported a missing segment")
	}
}

func TestEnqueueValidatesBranchAndID(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 1)
	if err := s.Enqueue("C", "item-1"); !errors.Is(err, impl.ErrInvalidBranch) {
		t.Fatalf("invalid branch error = %v, want ErrInvalidBranch", err)
	}
	if err := s.Enqueue("A", ""); !errors.Is(err, impl.ErrInvalidItem) {
		t.Fatalf("empty item error = %v, want ErrInvalidItem", err)
	}
	mustEnqueue(t, s, "A", "item-1")
	if err := s.Enqueue("B", "item-1"); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate item error = %v, want ErrItemExists", err)
	}
	if err := s.Enqueue("A", "item-1"); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("second duplicate item error = %v, want ErrItemExists", err)
	}
	if stats := s.Stats(); stats.Staged != 1 {
		t.Fatalf("staged items = %d, want 1", stats.Staged)
	}
}

func TestEnqueueStagesPerBranch(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 1, MaxMovesPerFrame: 4}, 1)
	mustEnqueue(t, s, "A", "a-1")
	if err := s.Enqueue("A", "a-2"); !errors.Is(err, impl.ErrBranchFull) {
		t.Fatalf("full branch error = %v, want ErrBranchFull", err)
	}
	if stats := s.Stats(); stats.Staged != 1 {
		t.Fatalf("staged items after rejection = %d, want 1", stats.Staged)
	}
	mustEnqueue(t, s, "B", "b-1")
	if stats := s.Stats(); stats.Staged != 2 {
		t.Fatalf("staged items after second branch = %d, want 2", stats.Staged)
	}
}

func TestAdvanceInjectsMatchingPhase(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 1)
	mustEnqueue(t, s, "A", "a-1")
	report := mustAdvanceBelt(t, s)
	if report.Frame != 1 || report.Phase != "A" || report.Moved != 1 {
		t.Fatalf("report = %+v, want frame 1 phase A with one move", report)
	}
	if len(report.Injected) != 1 || report.Injected[0] != "a-1" {
		t.Fatalf("injected = %v, want a-1", report.Injected)
	}
	if !report.EntryOpen {
		t.Fatal("entry closed on an unblocked belt")
	}
	if s.Phase() != "B" {
		t.Fatalf("next phase = %q, want B", s.Phase())
	}
	seg, ok := s.Segment(0)
	if !ok || len(seg.Items) != 1 || seg.Items[0] != "a-1" {
		t.Fatalf("segment 0 = %+v/%v, want a-1", seg, ok)
	}
}

func TestAdvanceAlternatesPhases(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 1)
	mustEnqueue(t, s, "A", "a-1")
	first := mustAdvanceBelt(t, s)
	if first.Phase != "A" || len(first.Injected) != 1 {
		t.Fatalf("first report = %+v, want phase A", first)
	}
	mustEnqueue(t, s, "B", "b-1")
	second := mustAdvanceBelt(t, s)
	if second.Phase != "B" || len(second.Injected) != 1 || second.Injected[0] != "b-1" {
		t.Fatalf("second report = %+v, want phase B with b-1", second)
	}
	if third := mustAdvanceBelt(t, s); third.Phase != "A" || len(third.Injected) != 0 {
		t.Fatalf("third report = %+v, want phase A without an item", third)
	}
}

func TestItemMovesOneSegmentPerFrame(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 4, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 3)
	mustEnqueue(t, s, "A", "item-1")
	mustAdvanceBelt(t, s)
	if seg := itemSegment(t, s, "item-1"); seg != 0 {
		t.Fatalf("item segment after injection = %d, want 0", seg)
	}
	mustAdvanceBelt(t, s)
	if seg := itemSegment(t, s, "item-1"); seg != 1 {
		t.Fatalf("item segment after second frame = %d, want 1", seg)
	}
	mustAdvanceBelt(t, s)
	if seg := itemSegment(t, s, "item-1"); seg != 2 {
		t.Fatalf("item segment after third frame = %d, want 2", seg)
	}
	report := mustAdvanceBelt(t, s)
	if len(report.Delivered) != 1 || report.Delivered[0] != "item-1" {
		t.Fatalf("delivery = %v, want item-1", report.Delivered)
	}
	if got := s.Delivered(); len(got) != 1 || got[0] != "item-1" {
		t.Fatalf("Delivered() = %v, want item-1", got)
	}
}

func TestSegmentLimitBlocksInjection(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 1, BranchLimit: 2, MaxMovesPerFrame: 4}, 2)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	mustEnqueue(t, s, "B", "b-1")
	if err := s.SetBlocked(1, true); err != nil {
		t.Fatalf("SetBlocked failed: %v", err)
	}
	report := mustAdvanceBelt(t, s)
	if len(report.Injected) != 0 {
		t.Fatalf("injected = %v, want none while segment 0 is full", report.Injected)
	}
	if seg := itemSegment(t, s, "a-1"); seg != 0 {
		t.Fatalf("a-1 segment = %d, want it stuck at 0", seg)
	}
	if stats := s.Stats(); stats.Staged != 1 || stats.Items != 1 {
		t.Fatalf("stats = %+v, want b-1 staged and a-1 on the belt", stats)
	}
}

func TestBlockedSegmentClosesEntry(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 1)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	if err := s.SetBlocked(0, true); err != nil {
		t.Fatalf("SetBlocked failed: %v", err)
	}
	report := mustAdvanceBelt(t, s)
	if report.EntryOpen {
		t.Fatal("entry stayed open with a blocked segment")
	}
	if len(report.Blocked) != 1 || report.Blocked[0] != 0 {
		t.Fatalf("blocked segments = %v, want [0]", report.Blocked)
	}
	if err := s.Enqueue("A", "a-2"); !errors.Is(err, impl.ErrEntryClosed) {
		t.Fatalf("enqueue on closed entry error = %v, want ErrEntryClosed", err)
	}
	if stats := s.Stats(); stats.EntryOpen {
		t.Fatalf("stats entry state = %+v, want a closed entry", stats)
	}
}

func TestBlockedSegmentFreezesItems(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 2)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	mustAdvanceBelt(t, s)
	if seg := itemSegment(t, s, "a-1"); seg != 1 {
		t.Fatalf("item segment before block = %d, want 1", seg)
	}
	if err := s.SetBlocked(1, true); err != nil {
		t.Fatalf("SetBlocked failed: %v", err)
	}
	report := mustAdvanceBelt(t, s)
	if report.Moved != 0 || len(report.Delivered) != 0 {
		t.Fatalf("report = %+v, want no movement from a blocked segment", report)
	}
	if seg := itemSegment(t, s, "a-1"); seg != 1 {
		t.Fatalf("blocked item segment = %d, want 1", seg)
	}
}

func TestSetBlockedValidation(t *testing.T) {
	s := impl.NewConveyorBeltScheduler(impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4})
	if err := s.SetBlocked(0, true); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("unknown segment block error = %v, want ErrSegmentNotFound", err)
	}
	if _, err := s.AddSegment(); err != nil {
		t.Fatalf("AddSegment failed: %v", err)
	}
	if err := s.SetBlocked(0, true); err != nil {
		t.Fatalf("SetBlocked(true) failed: %v", err)
	}
	if err := s.SetBlocked(0, true); err != nil {
		t.Fatalf("idempotent SetBlocked(true) failed: %v", err)
	}
	seg, ok := s.Segment(0)
	if !ok || !seg.Blocked {
		t.Fatalf("segment after block = %+v/%v, want blocked", seg, ok)
	}
	if err := s.SetBlocked(0, false); err != nil {
		t.Fatalf("SetBlocked(false) failed: %v", err)
	}
	seg, _ = s.Segment(0)
	if seg.Blocked {
		t.Fatal("segment stayed blocked after unblocking")
	}
}

func TestMoveBudgetCapsFrame(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 4, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 1}, 3)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	mustEnqueue(t, s, "B", "b-1")
	report := mustAdvanceBelt(t, s)
	if report.Moved != 1 {
		t.Fatalf("moved = %d, want the budget of 1", report.Moved)
	}
	if len(report.Injected) != 0 {
		t.Fatalf("injected = %v, want none after the budget is spent", report.Injected)
	}
	if seg := itemSegment(t, s, "a-1"); seg != 1 {
		t.Fatalf("a-1 segment = %d, want 1", seg)
	}
	if stats := s.Stats(); stats.Staged != 1 {
		t.Fatalf("staged items = %d, want b-1 waiting", stats.Staged)
	}
}

func TestDeliveredItemsLeaveBelt(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 2)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	mustAdvanceBelt(t, s)
	report := mustAdvanceBelt(t, s)
	if len(report.Delivered) != 1 || report.Delivered[0] != "a-1" {
		t.Fatalf("report delivery = %v, want a-1", report.Delivered)
	}
	if stats := s.Stats(); stats.Items != 0 || stats.Delivered != 1 {
		t.Fatalf("stats after delivery = %+v, want an empty belt and one delivery", stats)
	}
}

func TestSnapshotRestorePreservesBelt(t *testing.T) {
	cfg := impl.BeltConfig{MaxSegments: 3, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}
	s := newBelt(t, cfg, 2)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	mustEnqueue(t, s, "B", "b-1")
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBelt(t, cfg, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if len(restored.Items()) != 1 || restored.Items()[0].ID != "a-1" {
		t.Fatalf("restored items = %+v, want a-1", restored.Items())
	}
	mustAdvanceBelt(t, restored)
	stats := restored.Stats()
	if stats.Frame != 2 || stats.Items != 2 || stats.Staged != 0 || stats.Phase != "A" {
		t.Fatalf("stats after restored advance = %+v, want frame 2 with two items", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newBelt(t, impl.BeltConfig{MaxSegments: 2, SegmentLimit: 2, BranchLimit: 2, MaxMovesPerFrame: 4}, 1)
	mustEnqueue(t, s, "A", "a-1")
	mustAdvanceBelt(t, s)
	before := s.Stats()
	if err := s.Restore([]byte("not-a-belt")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", s.Stats(), before)
	}
	if len(s.Items()) != 1 || s.Items()[0].ID != "a-1" {
		t.Fatalf("items after bad restore = %+v, want a-1", s.Items())
	}
}
