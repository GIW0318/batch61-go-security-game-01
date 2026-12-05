package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-08"
)

func newSpectatorCoordinator(maxSeats, delay, maxSwitch int) *impl.SpectatorSeatCoordinator {
	return impl.NewSpectatorSeatCoordinator(impl.SpectatorConfig{
		MaxSeats:          maxSeats,
		DelayFrames:       delay,
		MaxSwitchPerFrame: maxSwitch,
	})
}

func mustApplySpectator(t *testing.T, c *impl.SpectatorSeatCoordinator, spectatorID, targetID string) impl.SpectatorSeat {
	t.Helper()
	seat, err := c.Apply(spectatorID, targetID)
	if err != nil {
		t.Fatalf("Apply(%q, %q) failed: %v", spectatorID, targetID, err)
	}
	return seat
}

func mustSwitchSpectator(t *testing.T, c *impl.SpectatorSeatCoordinator, seatID, targetID string) impl.SpectatorSeat {
	t.Helper()
	seat, err := c.SwitchView(seatID, targetID)
	if err != nil {
		t.Fatalf("SwitchView(%q, %q) failed: %v", seatID, targetID, err)
	}
	return seat
}

func TestApplyValidatesAndCreatesHoldingSeat(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if _, err := c.Apply(" ", "target-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank spectator error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Apply("spectator-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if seat.SeatID == "" || seat.State != impl.SpectatorHolding {
		t.Fatalf("seat = %+v, want a non-empty holding seat", seat)
	}
	if seat.TargetID != "target-1" || seat.AppliedFrame != 0 || seat.BoundFrame != 0 {
		t.Fatalf("seat binding = %+v, want target-1 bound at frame 0", seat)
	}
	if _, err := c.Apply("spectator-1", "target-2"); !errors.Is(err, impl.ErrApplicationExists) {
		t.Fatalf("duplicate application error = %v, want ErrApplicationExists", err)
	}
	stats := c.Stats()
	if stats.Seats != 1 || stats.Holding != 1 || stats.Watching != 0 {
		t.Fatalf("stats = %+v, want one holding seat", stats)
	}
}

func TestApplyEnforcesSeatCapWithoutDisplacing(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	first := mustApplySpectator(t, c, "spectator-1", "target-1")
	second := mustApplySpectator(t, c, "spectator-2", "target-2")
	if _, err := c.Apply("spectator-3", "target-3"); !errors.Is(err, impl.ErrNoSeat) {
		t.Fatalf("third application error = %v, want ErrNoSeat", err)
	}
	stats := c.Stats()
	if stats.Seats != 2 || stats.Holding != 2 {
		t.Fatalf("stats after rejected application = %+v, want exactly two holding seats", stats)
	}
	firstRecord, ok := c.Seat(first.SeatID)
	if !ok || firstRecord.TargetID != "target-1" || firstRecord.State != impl.SpectatorHolding {
		t.Fatalf("first seat after rejection = %+v/%v, want target-1 untouched", firstRecord, ok)
	}
	secondRecord, ok := c.Seat(second.SeatID)
	if !ok || secondRecord.TargetID != "target-2" {
		t.Fatalf("second seat after rejection = %+v/%v, want target-2 untouched", secondRecord, ok)
	}
}

func TestHoldingBecomesWatchingAtDelayedFrame(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame(10) failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if seat.BoundFrame != 10 {
		t.Fatalf("bound frame = %d, want 10", seat.BoundFrame)
	}
	if err := c.SetFrame(12); err != nil {
		t.Fatalf("SetFrame(12) failed: %v", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SpectatorHolding {
		t.Fatalf("seat before delay = %+v/%v, want holding", record, ok)
	}
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame(13) failed: %v", err)
	}
	record, ok = c.Seat(seat.SeatID)
	if !ok || record.State != impl.SpectatorWatching || record.WatchingFrame != 13 {
		t.Fatalf("seat at delay = %+v/%v, want watching at frame 13", record, ok)
	}
}

func TestSwitchAppliesOnlyAtNextBoundary(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame(10) failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame(13) failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame(14) failed: %v", err)
	}
	switched := mustSwitchSpectator(t, c, seat.SeatID, "target-2")
	if switched.TargetID != "target-1" {
		t.Fatalf("visible target right after request = %q, want target-1", switched.TargetID)
	}
	if switched.PendingTarget != "target-2" || switched.EffectiveFrame != 16 {
		t.Fatalf("pending switch = %+v, want target-2 at frame 16", switched)
	}
	if err := c.SetFrame(15); err != nil {
		t.Fatalf("SetFrame(15) failed: %v", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.TargetID != "target-1" || record.PendingTarget != "target-2" {
		t.Fatalf("seat before boundary = %+v/%v, want the old visible target", record, ok)
	}
	if err := c.SetFrame(16); err != nil {
		t.Fatalf("SetFrame(16) failed: %v", err)
	}
	record, ok = c.Seat(seat.SeatID)
	if !ok || record.TargetID != "target-2" || record.PendingTarget != "" {
		t.Fatalf("seat at boundary = %+v/%v, want target-2 applied", record, ok)
	}
	stats := c.Stats()
	if stats.SwitchRequests != 1 || stats.SwitchesApplied != 1 {
		t.Fatalf("switch stats = %+v, want one request and one applied switch", stats)
	}
}

func TestSwitchRejectsInvalidStates(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if _, err := c.SwitchView("seat-ghost", "target-2"); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown seat switch error = %v, want ErrSeatNotFound", err)
	}
	if _, err := c.SwitchView(seat.SeatID, "target-2"); !errors.Is(err, impl.ErrSeatHolding) {
		t.Fatalf("holding switch error = %v, want ErrSeatHolding", err)
	}
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := c.SwitchView(seat.SeatID, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target switch error = %v, want ErrInvalidRequest", err)
	}
	if err := c.Disconnect(seat.SeatID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if _, err := c.SwitchView(seat.SeatID, "target-2"); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("released switch error = %v, want ErrSeatReleased", err)
	}
}

func TestSwitchBudgetIsPerFrame(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 1)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustApplySpectator(t, c, "spectator-1", "target-1")
	second := mustApplySpectator(t, c, "spectator-2", "target-2")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := c.SwitchView(first.SeatID, "target-a"); err != nil {
		t.Fatalf("first switch failed: %v", err)
	}
	if _, err := c.SwitchView(second.SeatID, "target-b"); !errors.Is(err, impl.ErrSwitchBudget) {
		t.Fatalf("second switch error = %v, want ErrSwitchBudget", err)
	}
	if _, err := c.SwitchView(first.SeatID, "target-c"); !errors.Is(err, impl.ErrSwitchBudget) {
		t.Fatalf("third switch error = %v, want ErrSwitchBudget", err)
	}
	if err := c.SetFrame(15); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := c.SwitchView(second.SeatID, "target-b"); err != nil {
		t.Fatalf("switch after frame advance failed: %v", err)
	}
	if stats := c.Stats(); stats.SwitchRequests != 2 {
		t.Fatalf("switch requests = %d, want 2", stats.SwitchRequests)
	}
}

func TestDisconnectReleasesSeatAndFreesCapacity(t *testing.T) {
	c := newSpectatorCoordinator(1, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.Disconnect(seat.SeatID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SpectatorReleased || record.ReleasedFrame != 13 {
		t.Fatalf("released seat = %+v/%v, want released at frame 13", record, ok)
	}
	if err := c.Disconnect(seat.SeatID); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("second disconnect error = %v, want ErrSeatReleased", err)
	}
	if err := c.Disconnect("seat-ghost"); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown disconnect error = %v, want ErrSeatNotFound", err)
	}
	if _, err := c.Apply("spectator-2", "target-2"); err != nil {
		t.Fatalf("apply after release failed: %v", err)
	}
}

func TestSetFrameCannotMoveBackwards(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(5); err != nil {
		t.Fatalf("SetFrame(5) failed: %v", err)
	}
	if c.Frame() != 5 {
		t.Fatalf("Frame() = %d, want 5", c.Frame())
	}
	if err := c.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward SetFrame error = %v, want ErrFrameOrder", err)
	}
	if c.Frame() != 5 {
		t.Fatalf("Frame() after rejection = %d, want 5", c.Frame())
	}
}

func TestSeatLookupAndStatsReflectOccupancy(t *testing.T) {
	c := newSpectatorCoordinator(3, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustApplySpectator(t, c, "spectator-1", "target-1")
	second := mustApplySpectator(t, c, "spectator-2", "target-2")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.Disconnect(second.SeatID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	stats := c.Stats()
	if stats.Seats != 2 || stats.Watching != 1 || stats.Released != 1 || stats.Holding != 0 {
		t.Fatalf("stats = %+v, want one watching and one released seat", stats)
	}
	record, ok := c.Seat(first.SeatID)
	if !ok || record.SpectatorID != "spectator-1" || record.TargetID != "target-1" {
		t.Fatalf("lookup = %+v/%v, want the watching spectator-1 seat", record, ok)
	}
	if _, ok := c.Seat("seat-ghost"); ok {
		t.Fatal("lookup returned a record for an unknown seat")
	}
}

func TestConcurrentApplyCreatesOneSeat(t *testing.T) {
	c := newSpectatorCoordinator(4, 3, 2)
	const workers = 32
	var wg sync.WaitGroup
	successes := make(chan impl.SpectatorSeat, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seat, err := c.Apply("spectator-1", "target-1")
			if err != nil {
				failures <- err
				return
			}
			successes <- seat
		}()
	}
	wg.Wait()
	close(successes)
	close(failures)
	for err := range failures {
		if !errors.Is(err, impl.ErrApplicationExists) {
			t.Fatalf("concurrent apply error = %v, want ErrApplicationExists", err)
		}
	}
	count := 0
	for seat := range successes {
		count++
		if seat.SeatID == "" || seat.State != impl.SpectatorHolding {
			t.Fatalf("concurrent seat = %+v, want one holding seat", seat)
		}
	}
	if count != 1 {
		t.Fatalf("successful applications = %d, want exactly 1", count)
	}
	stats := c.Stats()
	if stats.Seats != 1 || stats.Holding != 1 || stats.Watching != 0 {
		t.Fatalf("stats after concurrent apply = %+v, want exactly one holding seat", stats)
	}
}

func TestSnapshotRestoreKeepsPendingView(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustSwitchSpectator(t, c, seat.SeatID, "target-2")
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSpectatorSeatCoordinator(impl.SpectatorConfig{DelayFrames: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != c.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	record, ok := restored.Seat(seat.SeatID)
	if !ok || record.TargetID != "target-1" || record.PendingTarget != "target-2" || record.EffectiveFrame != 16 {
		t.Fatalf("restored seat = %+v/%v, want target-1 with a pending switch at 16", record, ok)
	}
	if err := restored.SetFrame(15); err != nil {
		t.Fatalf("restored SetFrame(15) failed: %v", err)
	}
	record, _ = restored.Seat(seat.SeatID)
	if record.TargetID != "target-1" {
		t.Fatalf("restored target before boundary = %q, want target-1", record.TargetID)
	}
	if err := restored.SetFrame(16); err != nil {
		t.Fatalf("restored SetFrame(16) failed: %v", err)
	}
	record, _ = restored.Seat(seat.SeatID)
	if record.TargetID != "target-2" || record.PendingTarget != "" {
		t.Fatalf("restored target at boundary = %+v, want target-2", record)
	}
	if stats := restored.Stats(); stats.SwitchesApplied != 1 {
		t.Fatalf("restored applied switches = %d, want 1", stats.SwitchesApplied)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SpectatorHolding || record.TargetID != "target-1" {
		t.Fatalf("seat after rejected restore = %+v/%v, want the original holding seat", record, ok)
	}
}

func TestSwitchReplacesPendingTargetInSameFrame(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustSwitchSpectator(t, c, seat.SeatID, "target-2")
	replaced := mustSwitchSpectator(t, c, seat.SeatID, "target-3")
	if replaced.PendingTarget != "target-3" || replaced.EffectiveFrame != 16 {
		t.Fatalf("replaced switch = %+v, want target-3 at frame 16", replaced)
	}
	if err := c.SetFrame(16); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.TargetID != "target-3" || record.PendingTarget != "" {
		t.Fatalf("seat after replacement = %+v/%v, want target-3", record, ok)
	}
	stats := c.Stats()
	if stats.SwitchRequests != 2 || stats.SwitchesApplied != 1 {
		t.Fatalf("switch stats = %+v, want two requests and one applied switch", stats)
	}
}

func TestTwoSeatsSwitchIndependently(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	first := mustApplySpectator(t, c, "spectator-1", "target-1")
	second := mustApplySpectator(t, c, "spectator-2", "target-2")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustSwitchSpectator(t, c, first.SeatID, "target-a")
	mustSwitchSpectator(t, c, second.SeatID, "target-b")
	if err := c.SetFrame(16); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	firstRecord, ok := c.Seat(first.SeatID)
	if !ok || firstRecord.TargetID != "target-a" {
		t.Fatalf("first seat = %+v/%v, want target-a", firstRecord, ok)
	}
	secondRecord, ok := c.Seat(second.SeatID)
	if !ok || secondRecord.TargetID != "target-b" {
		t.Fatalf("second seat = %+v/%v, want target-b", secondRecord, ok)
	}
	if stats := c.Stats(); stats.SwitchesApplied != 2 {
		t.Fatalf("applied switches = %d, want 2", stats.SwitchesApplied)
	}
}

func TestConcurrentSwitchObeysFrameBudget(t *testing.T) {
	c := newSpectatorCoordinator(2, 3, 2)
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustApplySpectator(t, c, "spectator-1", "target-1")
	if err := c.SetFrame(13); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.SetFrame(14); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	const workers = 8
	var wg sync.WaitGroup
	successes := make(chan impl.SpectatorSeat, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, err := c.SwitchView(seat.SeatID, fmt.Sprintf("target-%d", index))
			if err != nil {
				failures <- err
				return
			}
			successes <- result
		}(i)
	}
	wg.Wait()
	close(successes)
	close(failures)
	for err := range failures {
		if !errors.Is(err, impl.ErrSwitchBudget) {
			t.Fatalf("concurrent switch error = %v, want ErrSwitchBudget", err)
		}
	}
	count := 0
	for result := range successes {
		count++
		if result.PendingTarget == "" || result.EffectiveFrame != 16 {
			t.Fatalf("concurrent switch result = %+v, want a pending target at frame 16", result)
		}
	}
	if count != 2 {
		t.Fatalf("successful switches = %d, want exactly 2", count)
	}
	stats := c.Stats()
	if stats.SwitchRequests != 2 || stats.SwitchesApplied != 0 {
		t.Fatalf("switch stats after concurrency = %+v, want two requests and no applied switch", stats)
	}
}
