package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-06"
)

func newResumeCoordinator(maxSeats, retention int) *impl.SessionResumeCoordinator {
	return impl.NewSessionResumeCoordinator(impl.ResumeConfig{MaxSeats: maxSeats, RetentionFrames: retention})
}

func mustJoinResume(t *testing.T, c *impl.SessionResumeCoordinator, matchID, playerID string) impl.Seat {
	t.Helper()
	seat, err := c.Join(matchID, playerID)
	if err != nil {
		t.Fatalf("Join(%q, %q) failed: %v", matchID, playerID, err)
	}
	return seat
}

func mustDisconnectResume(t *testing.T, c *impl.SessionResumeCoordinator, seatID string) impl.ResumeTicket {
	t.Helper()
	ticket, err := c.Disconnect(seatID)
	if err != nil {
		t.Fatalf("Disconnect(%q) failed: %v", seatID, err)
	}
	return ticket
}

func TestJoinValidatesAndReservesSeat(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	if _, err := c.Join(" ", "player-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank match error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Join("match-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if seat.SeatID == "" || seat.State != impl.SeatOnlineState {
		t.Fatalf("seat = %+v, want a non-empty online seat", seat)
	}
	if seat.JoinedFrame != 0 || seat.ConfirmedFrame != 0 {
		t.Fatalf("frames = %d/%d, want zero joined and confirmed frames", seat.JoinedFrame, seat.ConfirmedFrame)
	}
	if _, err := c.Join("match-1", "player-1"); !errors.Is(err, impl.ErrSeatExists) {
		t.Fatalf("duplicate player error = %v, want ErrSeatExists", err)
	}
	if _, err := c.Join("match-2", "player-1"); err != nil {
		t.Fatalf("same player in another match failed: %v", err)
	}
	stats := c.Stats()
	if stats.Seats != 2 || stats.Online != 2 || stats.Suspended != 0 {
		t.Fatalf("stats = %+v, want two online seats", stats)
	}
}

func TestJoinEnforcesSeatBudget(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	first := mustJoinResume(t, c, "match-1", "player-1")
	mustJoinResume(t, c, "match-1", "player-2")
	if _, err := c.Join("match-1", "player-3"); !errors.Is(err, impl.ErrSeatBudget) {
		t.Fatalf("third seat error = %v, want ErrSeatBudget", err)
	}
	if _, err := c.Join("match-2", "player-3"); err != nil {
		t.Fatalf("seat budget leaked across matches: %v", err)
	}
	if err := c.Release(first.SeatID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, err := c.Join("match-1", "player-3"); err != nil {
		t.Fatalf("join after release failed: %v", err)
	}
}

func TestDisconnectSuspendsSeatAndIssuesCredential(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	if err := c.SetFrame(7); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	seat := mustJoinResume(t, c, "match-1", "player-1")
	ticket := mustDisconnectResume(t, c, seat.SeatID)
	if ticket.Credential == "" {
		t.Fatal("disconnect issued an empty credential")
	}
	if ticket.ConfirmedFrame != 7 || ticket.DeadlineFrame != 10 {
		t.Fatalf("ticket = %+v, want confirmed 7 and deadline 10", ticket)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatSuspendedState {
		t.Fatalf("seat after disconnect = %+v/%v, want suspended", record, ok)
	}
	if record.SuspendedFrame != 7 || record.DeadlineFrame != 10 {
		t.Fatalf("suspended/deadline = %d/%d, want 7/10", record.SuspendedFrame, record.DeadlineFrame)
	}
	if record.ResumeCredential != ticket.Credential {
		t.Fatalf("stored credential = %q, want %q", record.ResumeCredential, ticket.Credential)
	}
}

func TestDisconnectRejectsInvalidSeatStates(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	if _, err := c.Disconnect("seat-ghost"); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown disconnect error = %v, want ErrSeatNotFound", err)
	}
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if _, err := c.Disconnect(seat.SeatID); err != nil {
		t.Fatalf("first disconnect failed: %v", err)
	}
	if _, err := c.Disconnect(seat.SeatID); !errors.Is(err, impl.ErrSeatSuspended) {
		t.Fatalf("second disconnect error = %v, want ErrSeatSuspended", err)
	}
	if err := c.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := c.Disconnect(seat.SeatID); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("disconnect after window error = %v, want ErrSeatReleased", err)
	}
	second := mustJoinResume(t, c, "match-1", "player-2")
	if err := c.Release(second.SeatID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, err := c.Disconnect(second.SeatID); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("disconnect released seat error = %v, want ErrSeatReleased", err)
	}
}

func TestConfirmAdvancesOnlyForwardFrames(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.Confirm(seat.SeatID, 8); err != nil {
		t.Fatalf("Confirm(8) failed: %v", err)
	}
	if err := c.Confirm(seat.SeatID, 8); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("repeated confirm error = %v, want ErrFrameOrder", err)
	}
	if err := c.Confirm(seat.SeatID, 7); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward confirm error = %v, want ErrFrameOrder", err)
	}
	if err := c.Confirm(seat.SeatID, 11); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("future confirm error = %v, want ErrFrameOrder", err)
	}
	if err := c.Confirm("seat-ghost", 1); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown confirm error = %v, want ErrSeatNotFound", err)
	}
	if _, err := c.Disconnect(seat.SeatID); err != nil {
		t.Fatalf("Disconnect failed: %v", err)
	}
	if err := c.Confirm(seat.SeatID, 9); !errors.Is(err, impl.ErrSeatSuspended) {
		t.Fatalf("suspended confirm error = %v, want ErrSeatSuspended", err)
	}
}

func TestResumeRestoresSeatAndReturnsIncrements(t *testing.T) {
	c := newResumeCoordinator(2, 5)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(12); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.Confirm(seat.SeatID, 5); err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	ticket := mustDisconnectResume(t, c, seat.SeatID)
	if err := c.SetFrame(15); err != nil {
		t.Fatalf("second SetFrame failed: %v", err)
	}
	result, err := c.Resume(seat.SeatID, ticket.Credential)
	if err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if result.FromFrame != 6 || result.ToFrame != 15 {
		t.Fatalf("resume range = %d..%d, want 6..15", result.FromFrame, result.ToFrame)
	}
	if len(result.Increments) != 10 {
		t.Fatalf("increment count = %d, want 10", len(result.Increments))
	}
	for i, frame := range result.Increments {
		if frame != uint64(6+i) {
			t.Fatalf("increment[%d] = %d, want %d", i, frame, 6+i)
		}
	}
	if result.Baseline {
		t.Fatal("resume reported a baseline without a keyframe")
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatOnlineState || record.ConfirmedFrame != 15 {
		t.Fatalf("seat after resume = %+v/%v, want online at frame 15", record, ok)
	}
	if _, err := c.Resume(seat.SeatID, ticket.Credential); !errors.Is(err, impl.ErrCredentialConsumed) {
		t.Fatalf("replayed credential error = %v, want ErrCredentialConsumed", err)
	}
	if stats := c.Stats(); stats.Resumes != 1 || stats.Online != 1 {
		t.Fatalf("stats after resume = %+v, want one resume and one online seat", stats)
	}
}

func TestResumeRejectsWrongCredential(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustDisconnectResume(t, c, seat.SeatID)
	if _, err := c.Resume(seat.SeatID, "bogus"); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("bogus credential error = %v, want ErrCredentialMismatch", err)
	}
	if _, err := c.Resume(seat.SeatID, ""); !errors.Is(err, impl.ErrCredentialMismatch) {
		t.Fatalf("empty credential error = %v, want ErrCredentialMismatch", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatSuspendedState || record.CredentialUsed {
		t.Fatalf("seat after rejected resume = %+v/%v, want suspended with an unused credential", record, ok)
	}
}

func TestResumeRejectsOnlineAndReleasedSeats(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := c.Resume(seat.SeatID, "anything"); !errors.Is(err, impl.ErrSeatOnline) {
		t.Fatalf("online resume error = %v, want ErrSeatOnline", err)
	}
	if _, err := c.Resume("seat-ghost", "anything"); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown resume error = %v, want ErrSeatNotFound", err)
	}
	if err := c.Release(seat.SeatID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, err := c.Resume(seat.SeatID, "anything"); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("released resume error = %v, want ErrSeatReleased", err)
	}
}

func TestResumeAfterRetentionWindowReleasesSeat(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	ticket := mustDisconnectResume(t, c, seat.SeatID)
	if err := c.SetFrame(9); err != nil {
		t.Fatalf("second SetFrame failed: %v", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatReleasedState {
		t.Fatalf("seat after window = %+v/%v, want released", record, ok)
	}
	stats := c.Stats()
	if stats.RetentionExpired != 1 || stats.Suspended != 0 || stats.Released != 1 {
		t.Fatalf("stats after window = %+v, want one retention release", stats)
	}
	if _, err := c.Resume(seat.SeatID, ticket.Credential); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("resume after window error = %v, want ErrSeatReleased", err)
	}
}

func TestReleaseFreesSeatCapacity(t *testing.T) {
	c := newResumeCoordinator(1, 3)
	first := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.Release(first.SeatID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	record, ok := c.Seat(first.SeatID)
	if !ok || record.State != impl.SeatReleasedState {
		t.Fatalf("released seat = %+v/%v, want released", record, ok)
	}
	if _, err := c.Join("match-1", "player-2"); err != nil {
		t.Fatalf("join after release failed: %v", err)
	}
	if err := c.Release(first.SeatID); !errors.Is(err, impl.ErrSeatReleased) {
		t.Fatalf("repeated release error = %v, want ErrSeatReleased", err)
	}
	if err := c.Release("seat-ghost"); !errors.Is(err, impl.ErrSeatNotFound) {
		t.Fatalf("unknown release error = %v, want ErrSeatNotFound", err)
	}
}

func TestSeatLookupAndStatsReflectStates(t *testing.T) {
	c := newResumeCoordinator(3, 3)
	first := mustJoinResume(t, c, "match-1", "player-1")
	second := mustJoinResume(t, c, "match-1", "player-2")
	if err := c.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustDisconnectResume(t, c, second.SeatID)
	stats := c.Stats()
	if stats.Seats != 2 || stats.Online != 1 || stats.Suspended != 1 || stats.Released != 0 {
		t.Fatalf("stats = %+v, want one online and one suspended seat", stats)
	}
	record, ok := c.Seat(first.SeatID)
	if !ok || record.PlayerID != "player-1" || record.State != impl.SeatOnlineState {
		t.Fatalf("lookup = %+v/%v, want the online player-1 seat", record, ok)
	}
	if _, ok := c.Seat("seat-ghost"); ok {
		t.Fatal("lookup returned a record for an unknown seat")
	}
	if err := c.Release(first.SeatID); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	stats = c.Stats()
	if stats.Seats != 2 || stats.Online != 0 || stats.Suspended != 1 || stats.Released != 1 {
		t.Fatalf("stats after release = %+v, want one suspended and one released", stats)
	}
}

func TestSetFrameCannotMoveBackwards(t *testing.T) {
	c := newResumeCoordinator(2, 3)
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
	if err := c.SetFrame(5); err != nil {
		t.Fatalf("same-frame SetFrame failed: %v", err)
	}
}

func TestSnapshotRestoreKeepsSuspendedSeatResumable(t *testing.T) {
	c := newResumeCoordinator(2, 4)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.SetFrame(4); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := c.Confirm(seat.SeatID, 2); err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	ticket := mustDisconnectResume(t, c, seat.SeatID)
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSessionResumeCoordinator(impl.ResumeConfig{MaxSeats: 0, RetentionFrames: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != c.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	record, ok := restored.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatSuspendedState || record.ConfirmedFrame != 2 {
		t.Fatalf("restored seat = %+v/%v, want suspended at confirmed frame 2", record, ok)
	}
	if err := restored.SetFrame(6); err != nil {
		t.Fatalf("restored SetFrame failed: %v", err)
	}
	result, err := restored.Resume(seat.SeatID, ticket.Credential)
	if err != nil {
		t.Fatalf("resume after restore failed: %v", err)
	}
	if result.FromFrame != 3 || result.ToFrame != 6 || len(result.Increments) != 4 {
		t.Fatalf("restored resume = %+v, want frames 3..6", result)
	}
	if stats := restored.Stats(); stats.Resumes != 1 || stats.Released != 0 {
		t.Fatalf("restored stats = %+v, want one resume and no release", stats)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	c := newResumeCoordinator(2, 3)
	seat := mustJoinResume(t, c, "match-1", "player-1")
	if err := c.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := c.Seat(seat.SeatID)
	if !ok || record.State != impl.SeatOnlineState {
		t.Fatalf("seat after rejected restore = %+v/%v, want the original online seat", record, ok)
	}
}

func TestConcurrentJoinCreatesOneSeatPerPlayer(t *testing.T) {
	c := newResumeCoordinator(4, 3)
	const workers = 32
	var wg sync.WaitGroup
	successes := make(chan impl.Seat, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seat, err := c.Join("match-1", "player-1")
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
		if !errors.Is(err, impl.ErrSeatExists) {
			t.Fatalf("concurrent join error = %v, want ErrSeatExists", err)
		}
	}
	count := 0
	for seat := range successes {
		count++
		if seat.SeatID == "" || seat.State != impl.SeatOnlineState {
			t.Fatalf("concurrent join seat = %+v, want one online seat", seat)
		}
	}
	if count != 1 {
		t.Fatalf("successful joins = %d, want exactly 1", count)
	}
	if stats := c.Stats(); stats.Seats != 1 || stats.Online != 1 {
		t.Fatalf("stats after concurrent join = %+v, want exactly one online seat", stats)
	}
}
