package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-04"
)

func newPropagator(maxHandles int) *impl.SessionStatePropagator {
	return impl.NewSessionStatePropagator(impl.PropagatorConfig{MaxHandles: maxHandles})
}

func mustRelyingParty(t *testing.T, s *impl.SessionStatePropagator, rpID string) {
	t.Helper()
	if err := s.RegisterRelyingParty(rpID); err != nil {
		t.Fatalf("RegisterRelyingParty(%q) failed: %v", rpID, err)
	}
}

func mustLogin(t *testing.T, s *impl.SessionStatePropagator, browserID string) int {
	t.Helper()
	generation, err := s.Login(browserID)
	if err != nil {
		t.Fatalf("Login(%q) failed: %v", browserID, err)
	}
	return generation
}

func mustHandle(t *testing.T, s *impl.SessionStatePropagator, browserID, rpID string) impl.SessionHandle {
	t.Helper()
	handle, err := s.IssueHandle(browserID, rpID)
	if err != nil {
		t.Fatalf("IssueHandle(%q, %q) failed: %v", browserID, rpID, err)
	}
	return handle
}

func TestRegisterRelyingPartyValidates(t *testing.T) {
	s := newPropagator(5)
	if got := s.Config(); got.MaxHandles != 5 {
		t.Fatalf("Config = %+v, want five handles", got)
	}
	if err := s.RegisterRelyingParty(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank relying party error = %v, want ErrInvalidRequest", err)
	}
	mustRelyingParty(t, s, "rp-a")
	if err := s.RegisterRelyingParty("rp-a"); !errors.Is(err, impl.ErrRelyingPartyExists) {
		t.Fatalf("duplicate relying party error = %v, want ErrRelyingPartyExists", err)
	}
	if stats := s.Stats(); stats.RelyingParties != 1 || stats.Sessions != 0 {
		t.Fatalf("stats = %+v, want one relying party and no sessions", stats)
	}
}

func TestLoginCreatesFreshGeneration(t *testing.T) {
	s := newPropagator(5)
	if generation := mustLogin(t, s, "browser-1"); generation != 1 {
		t.Fatalf("first generation = %d, want 1", generation)
	}
	if stats := s.Stats(); stats.Sessions != 1 {
		t.Fatalf("stats = %+v, want one session", stats)
	}
	if _, err := s.Login("browser-1"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("second login error = %v, want ErrSessionExists", err)
	}
}

func TestLoginRejectsBlankBrowser(t *testing.T) {
	s := newPropagator(5)
	if _, err := s.Login(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank browser error = %v, want ErrInvalidRequest", err)
	}
	if stats := s.Stats(); stats.Sessions != 0 {
		t.Fatalf("stats = %+v, want no sessions", stats)
	}
}

func TestIssueHandleBindsRelyingPartyAndGeneration(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustRelyingParty(t, s, "rp-b")
	mustLogin(t, s, "browser-1")
	first := mustHandle(t, s, "browser-1", "rp-a")
	if first.HandleID == "" || first.BrowserID != "browser-1" || first.RelyingPartyID != "rp-a" {
		t.Fatalf("first handle = %+v, want a browser-1/rp-a handle", first)
	}
	if first.Generation != 1 || first.State != impl.HandleValid {
		t.Fatalf("first handle generation/state = %+v, want generation 1 and valid", first)
	}
	second := mustHandle(t, s, "browser-1", "rp-b")
	if second.HandleID == first.HandleID || second.RelyingPartyID != "rp-b" {
		t.Fatalf("second handle = %+v, want a distinct rp-b handle", second)
	}
	again := mustHandle(t, s, "browser-1", "rp-a")
	if again.HandleID != first.HandleID || again.Generation != 1 {
		t.Fatalf("reissued handle = %+v, want the original %q", again, first.HandleID)
	}
	if stats := s.Stats(); stats.ValidHandles != 2 || stats.Sessions != 1 {
		t.Fatalf("stats = %+v, want two valid handles and one session", stats)
	}
}

func TestIssueHandleRequiresSessionAndKnownRelyingParty(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	if _, err := s.IssueHandle("browser-1", "rp-ghost"); !errors.Is(err, impl.ErrRelyingPartyUnknown) {
		t.Fatalf("unknown relying party error = %v, want ErrRelyingPartyUnknown", err)
	}
	if _, err := s.IssueHandle("", "rp-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank browser error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Logout("browser-1"); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, err := s.IssueHandle("browser-1", "rp-a"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("issue without session error = %v, want ErrNoSession", err)
	}
}

func TestCrossRelyingPartyLookupRejected(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustRelyingParty(t, s, "rp-b")
	mustLogin(t, s, "browser-1")
	handle := mustHandle(t, s, "browser-1", "rp-a")
	if _, err := s.LookupHandle("rp-b", handle.HandleID); !errors.Is(err, impl.ErrHandleNotForRelyingParty) {
		t.Fatalf("cross-party lookup error = %v, want ErrHandleNotForRelyingParty", err)
	}
	found, err := s.LookupHandle("rp-a", handle.HandleID)
	if err != nil {
		t.Fatalf("own lookup failed: %v", err)
	}
	if found.HandleID != handle.HandleID || found.State != impl.HandleValid {
		t.Fatalf("own lookup = %+v, want the valid original handle", found)
	}
	if _, err := s.LookupHandle("rp-a", "handle-missing"); !errors.Is(err, impl.ErrHandleUnknown) {
		t.Fatalf("unknown handle error = %v, want ErrHandleUnknown", err)
	}
}

func TestAdvanceMovesGenerationForward(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	first := mustHandle(t, s, "browser-1", "rp-a")
	generation, err := s.Advance("browser-1", 1)
	if err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	if generation != 2 {
		t.Fatalf("advanced generation = %d, want 2", generation)
	}
	second := mustHandle(t, s, "browser-1", "rp-a")
	if second.Generation != 2 {
		t.Fatalf("handle after advance = %+v, want generation 2", second)
	}
	if second.HandleID == first.HandleID {
		t.Fatalf("handle after advance reused identifier %q", second.HandleID)
	}
	if found, err := s.LookupHandle("rp-a", second.HandleID); err != nil || found.State != impl.HandleValid {
		t.Fatalf("advanced handle lookup = %+v/%v, want valid", found, err)
	}
	if stats := s.Stats(); stats.Sessions != 1 {
		t.Fatalf("stats = %+v, want one session", stats)
	}
}

func TestAdvanceRejectsStaleExpectedGeneration(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	if _, err := s.Advance("browser-1", 0); !errors.Is(err, impl.ErrGenerationConflict) {
		t.Fatalf("stale expected generation error = %v, want ErrGenerationConflict", err)
	}
	if _, err := s.Advance("browser-1", 2); !errors.Is(err, impl.ErrGenerationConflict) {
		t.Fatalf("future expected generation error = %v, want ErrGenerationConflict", err)
	}
	if generation, err := s.Advance("browser-1", 1); err != nil || generation != 2 {
		t.Fatalf("valid advance = %d/%v, want generation 2", generation, err)
	}
	if _, err := s.Advance("browser-1", 1); !errors.Is(err, impl.ErrGenerationConflict) {
		t.Fatalf("reused expected generation error = %v, want ErrGenerationConflict", err)
	}
	handle := mustHandle(t, s, "browser-1", "rp-a")
	if handle.Generation != 2 {
		t.Fatalf("handle generation = %d, want 2", handle.Generation)
	}
}

func TestLogoutEndsSessionAndInvalidatesHandles(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	mustHandle(t, s, "browser-1", "rp-a")
	if err := s.Logout("browser-1"); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if stats := s.Stats(); stats.Sessions != 0 {
		t.Fatalf("stats after logout = %+v, want no sessions", stats)
	}
	if _, err := s.IssueHandle("browser-1", "rp-a"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("issue after logout error = %v, want ErrNoSession", err)
	}
}

func TestLogoutUnknownSessionFails(t *testing.T) {
	s := newPropagator(5)
	if err := s.Logout("browser-1"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("unknown logout error = %v, want ErrNoSession", err)
	}
	if err := s.Logout(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank logout error = %v, want ErrInvalidRequest", err)
	}
	mustLogin(t, s, "browser-1")
	if err := s.Logout("browser-1"); err != nil {
		t.Fatalf("first logout failed: %v", err)
	}
	if err := s.Logout("browser-1"); !errors.Is(err, impl.ErrNoSession) {
		t.Fatalf("second logout error = %v, want ErrNoSession", err)
	}
}

func TestHandleBudgetEvictsOldest(t *testing.T) {
	s := newPropagator(2)
	mustRelyingParty(t, s, "rp-a")
	mustRelyingParty(t, s, "rp-b")
	mustRelyingParty(t, s, "rp-c")
	mustLogin(t, s, "browser-1")
	first := mustHandle(t, s, "browser-1", "rp-a")
	second := mustHandle(t, s, "browser-1", "rp-b")
	third := mustHandle(t, s, "browser-1", "rp-c")
	if _, err := s.LookupHandle("rp-a", first.HandleID); !errors.Is(err, impl.ErrHandleUnknown) {
		t.Fatalf("evicted handle lookup error = %v, want ErrHandleUnknown", err)
	}
	if found, err := s.LookupHandle("rp-b", second.HandleID); err != nil || found.State != impl.HandleValid {
		t.Fatalf("second handle = %+v/%v, want valid", found, err)
	}
	if found, err := s.LookupHandle("rp-c", third.HandleID); err != nil || found.State != impl.HandleValid {
		t.Fatalf("third handle = %+v/%v, want valid", found, err)
	}
	stats := s.Stats()
	if stats.ValidHandles != 2 || stats.Evicted != 1 {
		t.Fatalf("stats = %+v, want two valid handles and one eviction", stats)
	}
}

func TestRemovedRelyingPartyCannotIssue(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	mustHandle(t, s, "browser-1", "rp-a")
	if err := s.RemoveRelyingParty("rp-a"); err != nil {
		t.Fatalf("RemoveRelyingParty failed: %v", err)
	}
	if _, err := s.IssueHandle("browser-1", "rp-a"); !errors.Is(err, impl.ErrRelyingPartyUnknown) {
		t.Fatalf("issue for removed party error = %v, want ErrRelyingPartyUnknown", err)
	}
	if err := s.RemoveRelyingParty("rp-a"); !errors.Is(err, impl.ErrRelyingPartyNotFound) {
		t.Fatalf("second removal error = %v, want ErrRelyingPartyNotFound", err)
	}
	if err := s.RemoveRelyingParty(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank removal error = %v, want ErrInvalidRequest", err)
	}
	if stats := s.Stats(); stats.RelyingParties != 0 {
		t.Fatalf("stats after removal = %+v, want no relying parties", stats)
	}
}

func TestStatsReportSessionAndHandleCounts(t *testing.T) {
	s := newPropagator(8)
	mustRelyingParty(t, s, "rp-a")
	mustRelyingParty(t, s, "rp-b")
	mustLogin(t, s, "browser-1")
	mustLogin(t, s, "browser-2")
	mustHandle(t, s, "browser-1", "rp-a")
	mustHandle(t, s, "browser-2", "rp-b")
	stats := s.Stats()
	if stats.Sessions != 2 || stats.RelyingParties != 2 {
		t.Fatalf("stats = %+v, want two sessions and two relying parties", stats)
	}
	if stats.ValidHandles != 2 || stats.ChangedHandles != 0 || stats.InvalidHandles != 0 || stats.Evicted != 0 {
		t.Fatalf("handle stats = %+v, want two valid handles and no terminal states", stats)
	}
}

func TestSnapshotRestorePreservesGenerations(t *testing.T) {
	s := newPropagator(5)
	mustRelyingParty(t, s, "rp-a")
	mustLogin(t, s, "browser-1")
	if _, err := s.Advance("browser-1", 1); err != nil {
		t.Fatalf("Advance failed: %v", err)
	}
	handle := mustHandle(t, s, "browser-1", "rp-a")
	mustLogin(t, s, "browser-2")
	before := s.Stats()
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewSessionStatePropagator(impl.PropagatorConfig{MaxHandles: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if got := restored.Config(); got.MaxHandles != 5 {
		t.Fatalf("restored config = %+v, want five handles", got)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if found, err := restored.LookupHandle("rp-a", handle.HandleID); err != nil || found.State != impl.HandleValid || found.Generation != 2 {
		t.Fatalf("restored handle = %+v/%v, want the valid generation 2 handle", found, err)
	}
	if _, err := restored.Login("browser-2"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("restored active session login error = %v, want ErrSessionExists", err)
	}
	generation, err := restored.Advance("browser-1", 2)
	if err != nil || generation != 3 {
		t.Fatalf("advance after restore = %d/%v, want generation 3", generation, err)
	}
	after := restored.Stats()
	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != after {
		t.Fatalf("stats after malformed restore = %+v, want %+v", restored.Stats(), after)
	}
}

func TestConcurrentAdvanceHasSingleWinner(t *testing.T) {
	s := newPropagator(5)
	mustLogin(t, s, "browser-1")

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.Advance("browser-1", 1)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	conflicts := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrGenerationConflict):
			conflicts++
		default:
			t.Fatalf("concurrent advance error = %v, want nil or ErrGenerationConflict", err)
		}
	}
	if successes != 1 || conflicts != workers-1 {
		t.Fatalf("advance outcomes = %d successes and %d conflicts, want 1 and %d", successes, conflicts, workers-1)
	}
	generation, err := s.Advance("browser-1", 2)
	if err != nil || generation != 3 {
		t.Fatalf("advance after contention = %d/%v, want generation 3", generation, err)
	}
	if stats := s.Stats(); stats.Sessions != 1 {
		t.Fatalf("stats = %+v, want one session", stats)
	}
}
