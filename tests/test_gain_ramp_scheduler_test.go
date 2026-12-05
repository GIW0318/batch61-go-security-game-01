package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-av-06"
)

func newRampScheduler(maxEvents, maxActiveRamps, maxRampLength int) *impl.GainRampScheduler {
	return impl.NewGainRampScheduler(impl.RampConfig{
		MaxEvents:      maxEvents,
		MaxActiveRamps: maxActiveRamps,
		MaxRampLength:  maxRampLength,
	})
}

func mustBeginBlock(t *testing.T, s *impl.GainRampScheduler, blockID uint64, samples, channels int) {
	t.Helper()
	if err := s.BeginBlock(blockID, samples, channels); err != nil {
		t.Fatalf("BeginBlock(%d, %d, %d) failed: %v", blockID, samples, channels, err)
	}
}

func mustSchedule(t *testing.T, s *impl.GainRampScheduler, blockID uint64, events []impl.GainEvent) {
	t.Helper()
	if err := s.Schedule(blockID, events); err != nil {
		t.Fatalf("Schedule(%d, %d events) failed: %v", blockID, len(events), err)
	}
}

func mustResolve(t *testing.T, s *impl.GainRampScheduler, blockID uint64) impl.BlockPlan {
	t.Helper()
	plan, err := s.Resolve(blockID)
	if err != nil {
		t.Fatalf("Resolve(%d) failed: %v", blockID, err)
	}
	return plan
}

func mustCommit(t *testing.T, s *impl.GainRampScheduler, blockID uint64) impl.BlockResult {
	t.Helper()
	result, err := s.Commit(blockID)
	if err != nil {
		t.Fatalf("Commit(%d) failed: %v", blockID, err)
	}
	return result
}

func TestBeginBlockValidatesAndOrdersBlocks(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	if err := s.BeginBlock(0, 8, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero block error = %v, want ErrInvalidRequest", err)
	}
	if err := s.BeginBlock(1, 0, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero samples error = %v, want ErrInvalidRequest", err)
	}
	if err := s.BeginBlock(1, 8, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero channels error = %v, want ErrInvalidRequest", err)
	}
	if err := s.BeginBlock(1, 8, 1); err != nil {
		t.Fatalf("first BeginBlock failed: %v", err)
	}
	if err := s.BeginBlock(1, 8, 1); !errors.Is(err, impl.ErrBlockOrder) {
		t.Fatalf("repeated block error = %v, want ErrBlockOrder", err)
	}
	if err := s.BeginBlock(2, 8, 1); err != nil {
		t.Fatalf("second BeginBlock failed: %v", err)
	}
	if got := s.Stats().Begun; got != 2 {
		t.Fatalf("begun blocks = %d, want 2", got)
	}
	bad := impl.NewGainRampScheduler(impl.RampConfig{MaxEvents: 0, MaxActiveRamps: 2, MaxRampLength: 8})
	if err := bad.BeginBlock(1, 8, 1); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("bad config error = %v, want ErrInvalidConfig", err)
	}
}

func TestScheduleRejectsInvalidEvents(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 10, 2)
	cases := [][]impl.GainEvent{
		{{EventID: 0, Channel: 0, Start: 0, Length: 2, Target: 1000, Priority: 0}},
		{{EventID: 1, Channel: 2, Start: 0, Length: 2, Target: 1000, Priority: 0}},
		{{EventID: 1, Channel: 0, Start: -1, Length: 2, Target: 1000, Priority: 0}},
		{{EventID: 1, Channel: 0, Start: 0, Length: 2, Target: 2001, Priority: 0}},
		{{EventID: 1, Channel: 0, Start: 9, Length: 2, Target: 1000, Priority: 0}},
		{
			{EventID: 1, Channel: 0, Start: 0, Length: 2, Target: 1000, Priority: 0},
			{EventID: 1, Channel: 1, Start: 2, Length: 2, Target: 1000, Priority: 0},
		},
	}
	for i, events := range cases {
		if err := s.Schedule(1, events); !errors.Is(err, impl.ErrInvalidEvent) {
			t.Fatalf("case %d error = %v, want ErrInvalidEvent", i, err)
		}
	}
}

func TestScheduleEnforcesEventBudgetAndRampLength(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 20, 1)
	tooLong := []impl.GainEvent{{EventID: 1, Channel: 0, Start: 0, Length: 9, Target: 1200, Priority: 0}}
	if err := s.Schedule(1, tooLong); !errors.Is(err, impl.ErrRampLength) {
		t.Fatalf("long ramp error = %v, want ErrRampLength", err)
	}
	zeroLength := []impl.GainEvent{{EventID: 1, Channel: 0, Start: 0, Length: 0, Target: 1200, Priority: 0}}
	if err := s.Schedule(1, zeroLength); !errors.Is(err, impl.ErrRampLength) {
		t.Fatalf("zero length error = %v, want ErrRampLength", err)
	}
	five := make([]impl.GainEvent, 5)
	for i := range five {
		five[i] = impl.GainEvent{EventID: i + 1, Channel: 0, Start: i * 2, Length: 1, Target: 1100, Priority: 0}
	}
	if err := s.Schedule(1, five); !errors.Is(err, impl.ErrEventBudget) {
		t.Fatalf("five events error = %v, want ErrEventBudget", err)
	}
	valid := []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 1, Target: 1100, Priority: 0},
		{EventID: 2, Channel: 0, Start: 1, Length: 1, Target: 1200, Priority: 0},
	}
	mustSchedule(t, s, 1, valid)
	if err := s.Schedule(1, five); !errors.Is(err, impl.ErrEventBudget) {
		t.Fatalf("second five events error = %v, want ErrEventBudget", err)
	}
	plan := mustResolve(t, s, 1)
	if plan.Events != 2 {
		t.Fatalf("events after rejected batch = %d, want 2", plan.Events)
	}
	point, ok := s.GainAt(1, 0, 0)
	if !ok || point.Gain != 1100 {
		t.Fatalf("gain at sample 0 = %+v/%v, want 1100", point, ok)
	}
}

func TestScheduleRejectsRampBudgetAtomically(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 10, 1)
	kept := []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 4, Target: 1200, Priority: 1},
		{EventID: 2, Channel: 0, Start: 2, Length: 2, Target: 900, Priority: 5},
	}
	mustSchedule(t, s, 1, kept)
	three := []impl.GainEvent{
		{EventID: 11, Channel: 0, Start: 0, Length: 8, Target: 1000, Priority: 0},
		{EventID: 12, Channel: 0, Start: 0, Length: 8, Target: 1000, Priority: 0},
		{EventID: 13, Channel: 0, Start: 0, Length: 8, Target: 1000, Priority: 0},
	}
	if err := s.Schedule(1, three); !errors.Is(err, impl.ErrRampBudget) {
		t.Fatalf("overlapping batch error = %v, want ErrRampBudget", err)
	}
	plan := mustResolve(t, s, 1)
	if plan.Events != 2 || plan.MaxOverlap != 2 {
		t.Fatalf("plan = %+v, want two events with overlap 2", plan)
	}
	point, ok := s.GainAt(1, 0, 0)
	if !ok || point.Gain != 1050 {
		t.Fatalf("gain at sample 0 = %+v/%v, want 1050", point, ok)
	}
	point, ok = s.GainAt(1, 0, 4)
	if !ok || point.Gain != 900 || !point.Held {
		t.Fatalf("gain at sample 4 = %+v/%v, want held 900", point, ok)
	}
}

func TestScheduleReplacesEventSetIdempotently(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 8, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 8, Target: 1600, Priority: 0},
	})
	set := []impl.GainEvent{
		{EventID: 10, Channel: 0, Start: 0, Length: 2, Target: 1100, Priority: 0},
		{EventID: 11, Channel: 0, Start: 2, Length: 2, Target: 1200, Priority: 0},
	}
	mustSchedule(t, s, 1, set)
	first := mustResolve(t, s, 1)
	mustSchedule(t, s, 1, set)
	second := mustResolve(t, s, 1)
	if first != second {
		t.Fatalf("repeated schedule plans differ: %+v vs %+v", first, second)
	}
	reversed := []impl.GainEvent{set[1], set[0]}
	mustSchedule(t, s, 1, reversed)
	third := mustResolve(t, s, 1)
	if third != first {
		t.Fatalf("reordered schedule plan = %+v, want %+v", third, first)
	}
	if first.Events != 2 {
		t.Fatalf("events = %d, want 2", first.Events)
	}
	point, ok := s.GainAt(1, 0, 1)
	if !ok || point.Gain != 1100 {
		t.Fatalf("gain at sample 1 = %+v/%v, want 1100", point, ok)
	}
}

func TestResolveRampsAndHitsTargetAtLastSample(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 8, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 1, Length: 4, Target: 1400, Priority: 1},
	})
	plan := mustResolve(t, s, 1)
	if plan.BlockID != 1 || plan.Samples != 8 || plan.Channels != 1 || plan.Events != 1 || plan.Terminated != 0 {
		t.Fatalf("plan = %+v, want block 1 with one event and no termination", plan)
	}
	want := []int{1000, 1100, 1200, 1300, 1400, 1400}
	for sample, gain := range want {
		point, ok := s.GainAt(1, 0, sample)
		if !ok || point.Gain != gain {
			t.Fatalf("gain at sample %d = %+v/%v, want %d", sample, point, ok, gain)
		}
	}
	point, ok := s.GainAt(1, 0, 4)
	if !ok || point.EventID != 1 || point.Held {
		t.Fatalf("last ramp sample = %+v/%v, want event 1 not held", point, ok)
	}
	point, ok = s.GainAt(1, 0, 5)
	if !ok || point.Gain != 1400 || !point.Held {
		t.Fatalf("post-ramp sample = %+v/%v, want held 1400", point, ok)
	}
	channel, ok := s.ChannelPlan(1, 0)
	if !ok || channel.Samples != 8 || channel.FirstGain != 1000 || channel.LastGain != 1400 || channel.ActiveRamps != 1 {
		t.Fatalf("channel plan = %+v/%v, want eight samples 1000 to 1400", channel, ok)
	}
	if len(channel.Terminated) != 0 {
		t.Fatalf("terminated ramps = %v, want none", channel.Terminated)
	}
}

func TestResolveHigherPriorityTerminatesLowerRamp(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 8, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 8, Target: 1600, Priority: 1},
		{EventID: 2, Channel: 0, Start: 2, Length: 3, Target: 800, Priority: 5},
	})
	plan := mustResolve(t, s, 1)
	if plan.Terminated != 1 || plan.MaxOverlap != 2 {
		t.Fatalf("plan = %+v, want one terminated ramp and overlap 2", plan)
	}
	want := []int{1075, 1150, 1033, 917, 800, 800}
	for sample, gain := range want {
		point, ok := s.GainAt(1, 0, sample)
		if !ok || point.Gain != gain {
			t.Fatalf("gain at sample %d = %+v/%v, want %d", sample, point, ok, gain)
		}
	}
	point, ok := s.GainAt(1, 0, 2)
	if !ok || point.EventID != 2 {
		t.Fatalf("preemption sample = %+v/%v, want event 2", point, ok)
	}
	point, ok = s.GainAt(1, 0, 5)
	if !ok || point.Gain != 800 || !point.Held {
		t.Fatalf("sample after both ramps = %+v/%v, want held 800", point, ok)
	}
	channel, ok := s.ChannelPlan(1, 0)
	if !ok || len(channel.Terminated) != 1 || channel.Terminated[0] != 1 {
		t.Fatalf("channel terminated = %+v/%v, want event 1", channel.Terminated, ok)
	}
}

func TestResolveHoldsWhenNoRampCoversSample(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 6, 2)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 1, Start: 2, Length: 2, Target: 1200, Priority: 0},
	})
	mustResolve(t, s, 1)
	want := []int{1000, 1000, 1100, 1200, 1200, 1200}
	held := []bool{true, true, false, false, true, true}
	for sample := 0; sample < len(want); sample++ {
		point, ok := s.GainAt(1, 1, sample)
		if !ok || point.Gain != want[sample] || point.Held != held[sample] {
			t.Fatalf("channel 1 sample %d = %+v/%v, want gain %d held %v", sample, point, ok, want[sample], held[sample])
		}
	}
	point, ok := s.GainAt(1, 0, 2)
	if !ok || point.Gain != 1000 || !point.Held {
		t.Fatalf("untouched channel sample = %+v/%v, want held 1000", point, ok)
	}
}

func TestResolveIsDeterministicAndIdempotent(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 8, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 1, Length: 3, Target: 1300, Priority: 0},
	})
	before := s.Stats()
	first := mustResolve(t, s, 1)
	firstStats := s.Stats()
	second := mustResolve(t, s, 1)
	secondStats := s.Stats()
	if first != second {
		t.Fatalf("repeated resolve plans differ: %+v vs %+v", first, second)
	}
	if before != firstStats || firstStats != secondStats {
		t.Fatalf("stats changed across resolves: before %+v after first %+v after second %+v", before, firstStats, secondStats)
	}
	point, ok := s.GainAt(1, 0, 2)
	if !ok || point.Gain != 1200 {
		t.Fatalf("gain at sample 2 = %+v/%v, want 1200", point, ok)
	}
}

func TestGainAtRejectsUnresolvedAndOutOfRange(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 6, 2)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 1, Length: 2, Target: 1200, Priority: 0},
	})
	if _, ok := s.GainAt(1, 0, 1); ok {
		t.Fatal("GainAt returned a point before Resolve")
	}
	mustResolve(t, s, 1)
	point, ok := s.GainAt(1, 0, 1)
	if !ok || point.Gain != 1100 {
		t.Fatalf("gain at sample 1 = %+v/%v, want 1100", point, ok)
	}
	if _, ok := s.GainAt(1, 2, 0); ok {
		t.Fatal("GainAt accepted an out-of-range channel")
	}
	if _, ok := s.GainAt(1, 0, -1); ok {
		t.Fatal("GainAt accepted a negative sample")
	}
	if _, ok := s.GainAt(1, 0, 6); ok {
		t.Fatal("GainAt accepted a sample past the block")
	}
	if _, ok := s.GainAt(2, 0, 0); ok {
		t.Fatal("GainAt accepted an unknown block")
	}
}

func TestChannelPlanSummarizesChannels(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 6, 2)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 3, Target: 1300, Priority: 0},
		{EventID: 2, Channel: 1, Start: 2, Length: 2, Target: 900, Priority: 0},
	})
	mustResolve(t, s, 1)
	left, ok := s.ChannelPlan(1, 0)
	if !ok || left.Samples != 6 || left.FirstGain != 1100 || left.LastGain != 1300 || left.ActiveRamps != 1 {
		t.Fatalf("channel 0 plan = %+v/%v, want 1100 to 1300", left, ok)
	}
	right, ok := s.ChannelPlan(1, 1)
	if !ok || right.Samples != 6 || right.FirstGain != 1000 || right.LastGain != 900 || right.ActiveRamps != 1 {
		t.Fatalf("channel 1 plan = %+v/%v, want 1000 to 900", right, ok)
	}
	if _, ok := s.ChannelPlan(1, 2); ok {
		t.Fatal("ChannelPlan accepted an out-of-range channel")
	}
	if _, ok := s.ChannelPlan(2, 0); ok {
		t.Fatal("ChannelPlan accepted an unknown block")
	}
}

func TestCommitIsIdempotentAndAdvancesOrder(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 6, 2)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 3, Target: 1300, Priority: 0},
	})
	mustResolve(t, s, 1)
	result := mustCommit(t, s, 1)
	want := impl.BlockResult{BlockID: 1, Samples: 6, Channels: 2, Events: 1, Points: 12, Terminated: 0}
	if result != want {
		t.Fatalf("result = %+v, want %+v", result, want)
	}
	last, ok := s.LastCommitted()
	if !ok || last != result {
		t.Fatalf("last committed = %+v/%v, want %+v", last, ok, result)
	}
	again := mustCommit(t, s, 1)
	if again != result {
		t.Fatalf("second commit = %+v, want %+v", again, result)
	}
	stats := s.Stats()
	if stats.Committed != 1 || stats.LastCommittedBlock != 1 || stats.LastBlockID != 1 {
		t.Fatalf("stats = %+v, want one committed block 1", stats)
	}
	if err := s.Schedule(1, []impl.GainEvent{{EventID: 2, Channel: 0, Start: 0, Length: 1, Target: 1000, Priority: 0}}); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("schedule after commit error = %v, want ErrBlockNotFound", err)
	}
	if err := s.Cancel(1); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("cancel after commit error = %v, want ErrBlockNotFound", err)
	}
	if err := s.BeginBlock(1, 6, 2); !errors.Is(err, impl.ErrBlockOrder) {
		t.Fatalf("reopen block 1 error = %v, want ErrBlockOrder", err)
	}
	if err := s.BeginBlock(2, 6, 2); err != nil {
		t.Fatalf("BeginBlock(2) failed: %v", err)
	}
	if got := s.Stats().Begun; got != 2 {
		t.Fatalf("begun blocks = %d, want 2", got)
	}
}

func TestCancelClosesBlockAndKeepsLastCommitted(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 4, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 2, Target: 1200, Priority: 0},
	})
	mustResolve(t, s, 1)
	first := mustCommit(t, s, 1)
	mustBeginBlock(t, s, 2, 4, 1)
	mustSchedule(t, s, 2, []impl.GainEvent{
		{EventID: 2, Channel: 0, Start: 1, Length: 2, Target: 800, Priority: 0},
	})
	mustResolve(t, s, 2)
	if err := s.Cancel(2); err != nil {
		t.Fatalf("Cancel(2) failed: %v", err)
	}
	if _, err := s.Commit(2); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("commit after cancel error = %v, want ErrBlockNotFound", err)
	}
	if err := s.Cancel(2); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("second cancel error = %v, want ErrBlockNotFound", err)
	}
	last, ok := s.LastCommitted()
	if !ok || last != first {
		t.Fatalf("last committed = %+v/%v, want the first block", last, ok)
	}
	stats := s.Stats()
	if stats.Committed != 1 || stats.Cancelled != 1 || stats.LastBlockID != 2 {
		t.Fatalf("stats = %+v, want one commit, one cancel, last block 2", stats)
	}
	if err := s.BeginBlock(2, 4, 1); !errors.Is(err, impl.ErrBlockOrder) {
		t.Fatalf("reopen cancelled block error = %v, want ErrBlockOrder", err)
	}
	if err := s.BeginBlock(3, 4, 1); err != nil {
		t.Fatalf("BeginBlock(3) failed: %v", err)
	}
}

func TestSnapshotRestorePreservesPendingPlanAndResults(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 4, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 2, Target: 1200, Priority: 0},
	})
	mustResolve(t, s, 1)
	first := mustCommit(t, s, 1)
	mustBeginBlock(t, s, 2, 4, 1)
	mustSchedule(t, s, 2, []impl.GainEvent{
		{EventID: 2, Channel: 0, Start: 1, Length: 2, Target: 800, Priority: 0},
	})
	mustResolve(t, s, 2)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRampScheduler(4, 2, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	last, ok := restored.LastCommitted()
	if !ok || last != first {
		t.Fatalf("restored last committed = %+v/%v, want %+v", last, ok, first)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	point, ok := restored.GainAt(2, 0, 1)
	if !ok || point.Gain != 900 {
		t.Fatalf("restored pending gain = %+v/%v, want 900", point, ok)
	}
	originalResult := mustCommit(t, s, 2)
	restoredResult := mustCommit(t, restored, 2)
	if originalResult != restoredResult {
		t.Fatalf("restored commit = %+v, want %+v", restoredResult, originalResult)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("stats after restore commit = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if err := restored.BeginBlock(2, 4, 1); !errors.Is(err, impl.ErrBlockOrder) {
		t.Fatalf("reopen block after restore error = %v, want ErrBlockOrder", err)
	}
	if err := restored.BeginBlock(3, 4, 1); err != nil {
		t.Fatalf("BeginBlock(3) after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedPayloadAndKeepsState(t *testing.T) {
	s := newRampScheduler(4, 2, 8)
	mustBeginBlock(t, s, 1, 4, 1)
	mustSchedule(t, s, 1, []impl.GainEvent{
		{EventID: 1, Channel: 0, Start: 0, Length: 2, Target: 1200, Priority: 0},
	})
	mustResolve(t, s, 1)
	first := mustCommit(t, s, 1)
	mustBeginBlock(t, s, 2, 4, 1)
	mustSchedule(t, s, 2, []impl.GainEvent{
		{EventID: 2, Channel: 0, Start: 0, Length: 1, Target: 1100, Priority: 0},
	})
	mustResolve(t, s, 2)
	before := s.Stats()
	if err := s.Restore([]byte("not-a-ramp-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", s.Stats(), before)
	}
	last, ok := s.LastCommitted()
	if !ok || last != first {
		t.Fatalf("last committed after bad restore = %+v/%v, want %+v", last, ok, first)
	}
	point, ok := s.GainAt(2, 0, 0)
	if !ok || point.Gain != 1100 {
		t.Fatalf("pending block after bad restore = %+v/%v, want 1100", point, ok)
	}
	result := mustCommit(t, s, 2)
	if result.BlockID != 2 || result.Points != 4 {
		t.Fatalf("commit after bad restore = %+v, want block 2 with four points", result)
	}
}
