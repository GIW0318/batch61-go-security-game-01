package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-02"
)

var arbiterNow = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

func newArbiter(maxAge time.Duration, maxDecisions int) *impl.AuthnRequestFlagArbiter {
	a := impl.NewAuthnRequestFlagArbiter(impl.ArbiterConfig{SessionMaxAge: maxAge, MaxDecisions: maxDecisions})
	a.SetNow(arbiterNow)
	return a
}

func mustSession(t *testing.T, a *impl.AuthnRequestFlagArbiter, sessionID string, authenticatedAt time.Time) {
	t.Helper()
	if err := a.RegisterSession(sessionID, authenticatedAt); err != nil {
		t.Fatalf("RegisterSession(%q, %v) failed: %v", sessionID, authenticatedAt, err)
	}
}

func mustSubmit(t *testing.T, a *impl.AuthnRequestFlagArbiter, req impl.AuthnRequest) impl.ArbiterResult {
	t.Helper()
	result, err := a.Submit(req)
	if err != nil {
		t.Fatalf("Submit(%+v) failed: %v", req, err)
	}
	return result
}

func TestConfigClockAndSessionRegistration(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	cfg := a.Config()
	if cfg.SessionMaxAge != 10*time.Minute || cfg.MaxDecisions != 4 {
		t.Fatalf("Config = %+v, want ten minutes and four decisions", cfg)
	}
	if !a.Now().Equal(arbiterNow) {
		t.Fatalf("Now = %v, want %v", a.Now(), arbiterNow)
	}
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	if stats := a.Stats(); stats.Sessions != 1 || stats.Decisions != 0 {
		t.Fatalf("stats = %+v, want one session and no decisions", stats)
	}
	if err := a.RegisterSession("session-1", arbiterNow.Add(-2*time.Minute)); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if err := a.EndSession("session-1"); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}
	if stats := a.Stats(); stats.Sessions != 0 {
		t.Fatalf("stats after EndSession = %+v, want no sessions", stats)
	}
	if err := a.EndSession("session-1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("second EndSession error = %v, want ErrSessionNotFound", err)
	}
}

func TestRegisterSessionValidation(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	if err := a.RegisterSession(" ", arbiterNow); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterSession("session-1", time.Time{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero authentication time error = %v, want ErrInvalidRequest", err)
	}
	if err := a.EndSession(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank end session error = %v, want ErrInvalidRequest", err)
	}
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	if stats := a.Stats(); stats.Sessions != 1 {
		t.Fatalf("stats = %+v, want one session", stats)
	}
}

func TestFreshSessionWithoutFlagsSucceeds(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	mustSession(t, a, "session-1", arbiterNow.Add(-2*time.Minute))
	result := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		SessionID:      "session-1",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if result.RequestID != "request-1" || result.Outcome != impl.OutcomeSuccess || result.Replayed {
		t.Fatalf("result = %+v, want a first-time success", result)
	}
	if !result.DecidedAt.Equal(arbiterNow) {
		t.Fatalf("DecidedAt = %v, want %v", result.DecidedAt, arbiterNow)
	}
	stored, ok := a.Result("request-1")
	if !ok || stored.RequestID != "request-1" || stored.Outcome != impl.OutcomeSuccess || stored.Replayed {
		t.Fatalf("Result = %+v/%v, want the stored success", stored, ok)
	}
	stats := a.Stats()
	if stats.Sessions != 1 || stats.Decisions != 1 || stats.Successes != 1 || stats.Replays != 0 {
		t.Fatalf("stats = %+v, want one session and one success", stats)
	}
}

func TestForceReauthAlwaysRequiresInteraction(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	withSession := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		Flags:          impl.FlagForceReauth,
		SessionID:      "session-1",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if withSession.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("forced request with a fresh session = %+v, want reauth", withSession)
	}
	withoutSession := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-2",
		Flags:          impl.FlagForceReauth,
		SessionID:      "session-missing",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if withoutSession.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("forced request without a session = %+v, want reauth", withoutSession)
	}
	if stats := a.Stats(); stats.ReauthRequired != 2 || stats.Successes != 0 {
		t.Fatalf("stats = %+v, want two reauth verdicts", stats)
	}
}

func TestPassiveWithoutSessionYieldsNoPassive(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	missing := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		Flags:          impl.FlagPassive,
		SessionID:      "session-missing",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if missing.Outcome != impl.OutcomeNoPassive {
		t.Fatalf("passive request with unknown session = %+v, want no-passive", missing)
	}
	blank := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-2",
		Flags:          impl.FlagPassive,
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if blank.Outcome != impl.OutcomeNoPassive {
		t.Fatalf("passive request with blank session = %+v, want no-passive", blank)
	}
	if stats := a.Stats(); stats.NoPassive != 2 || stats.Successes != 0 {
		t.Fatalf("stats = %+v, want two no-passive verdicts", stats)
	}
}

func TestPassiveWithFreshSessionSucceeds(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	mustSession(t, a, "session-1", arbiterNow.Add(-3*time.Minute))
	result := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		Flags:          impl.FlagPassive,
		SessionID:      "session-1",
		RequestedIndex: 0,
		IndexCount:     2,
	})
	if result.Outcome != impl.OutcomeSuccess {
		t.Fatalf("passive request with a fresh session = %+v, want success", result)
	}
	if stats := a.Stats(); stats.Successes != 1 || stats.NoPassive != 0 {
		t.Fatalf("stats = %+v, want one success", stats)
	}
}

func TestStaleSessionNeedsInteraction(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	mustSession(t, a, "stale", arbiterNow.Add(-11*time.Minute))
	stale := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		SessionID:      "stale",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if stale.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("stale session verdict = %+v, want reauth", stale)
	}
	passive := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-2",
		Flags:          impl.FlagPassive,
		SessionID:      "stale",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if passive.Outcome != impl.OutcomeNoPassive {
		t.Fatalf("passive stale verdict = %+v, want no-passive", passive)
	}
	mustSession(t, a, "fresh", arbiterNow.Add(-9*time.Minute))
	fresh := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-3",
		SessionID:      "fresh",
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if fresh.Outcome != impl.OutcomeSuccess {
		t.Fatalf("fresh session verdict = %+v, want success", fresh)
	}
	stats := a.Stats()
	if stats.ReauthRequired != 1 || stats.NoPassive != 1 || stats.Successes != 1 {
		t.Fatalf("stats = %+v, want one of each verdict", stats)
	}
}

func TestUnknownFlagBitsAreRequestError(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	result := mustSubmit(t, a, impl.AuthnRequest{
		RequestID:      "request-1",
		Flags:          impl.RequestFlags(0x80),
		RequestedIndex: 0,
		IndexCount:     1,
	})
	if result.Outcome != impl.OutcomeRequestError {
		t.Fatalf("unknown flag verdict = %+v, want request error", result)
	}
	stored, ok := a.Result("request-1")
	if !ok || stored.Outcome != impl.OutcomeRequestError {
		t.Fatalf("stored result = %+v/%v, want request error", stored, ok)
	}
	if stats := a.Stats(); stats.RequestErrors != 1 || stats.Decisions != 1 {
		t.Fatalf("stats = %+v, want one request error", stats)
	}
}

func TestBlankRequestIDRejected(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	if _, err := a.Submit(impl.AuthnRequest{RequestID: " ", RequestedIndex: 0, IndexCount: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request identifier error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Submit(impl.AuthnRequest{RequestID: "request-1", RequestedIndex: -1, IndexCount: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative index error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Submit(impl.AuthnRequest{RequestID: "request-2", RequestedIndex: 0, IndexCount: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative index count error = %v, want ErrInvalidRequest", err)
	}
	if _, ok := a.Result("request-1"); ok {
		t.Fatal("malformed request was recorded")
	}
	if stats := a.Stats(); stats.Decisions != 0 {
		t.Fatalf("stats after malformed requests = %+v, want no decisions", stats)
	}
}

func TestDuplicateSubmitReturnsStoredDecision(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	req := impl.AuthnRequest{
		RequestID:      "request-1",
		SessionID:      "session-1",
		RequestedIndex: 0,
		IndexCount:     1,
	}
	first := mustSubmit(t, a, req)
	if first.Outcome != impl.OutcomeSuccess || first.Replayed {
		t.Fatalf("first verdict = %+v, want a fresh success", first)
	}
	if err := a.EndSession("session-1"); err != nil {
		t.Fatalf("EndSession failed: %v", err)
	}
	second := mustSubmit(t, a, req)
	if second.Outcome != impl.OutcomeSuccess || !second.Replayed {
		t.Fatalf("second verdict = %+v, want the stored success marked replayed", second)
	}
	stored, ok := a.Result("request-1")
	if !ok || stored.Outcome != impl.OutcomeSuccess || stored.Replayed {
		t.Fatalf("stored verdict = %+v/%v, want the original success", stored, ok)
	}
	stats := a.Stats()
	if stats.Decisions != 1 || stats.Successes != 1 || stats.Replays != 1 {
		t.Fatalf("stats = %+v, want one decision, one success and one replay", stats)
	}
}

func TestDecisionBudgetOnlyCapsNewRequests(t *testing.T) {
	a := newArbiter(10*time.Minute, 2)
	first := impl.AuthnRequest{RequestID: "request-1", RequestedIndex: 0, IndexCount: 1}
	second := impl.AuthnRequest{RequestID: "request-2", RequestedIndex: 0, IndexCount: 1}
	third := impl.AuthnRequest{RequestID: "request-3", RequestedIndex: 0, IndexCount: 1}
	if result := mustSubmit(t, a, first); result.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("first verdict = %+v, want reauth", result)
	}
	if result := mustSubmit(t, a, second); result.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("second verdict = %+v, want reauth", result)
	}
	if _, err := a.Submit(third); !errors.Is(err, impl.ErrDecisionBudget) {
		t.Fatalf("over-budget error = %v, want ErrDecisionBudget", err)
	}
	if _, ok := a.Result("request-3"); ok {
		t.Fatal("rejected request was still recorded")
	}
	replayed := mustSubmit(t, a, first)
	if !replayed.Replayed || replayed.Outcome != impl.OutcomeReauthRequired {
		t.Fatalf("replayed verdict = %+v, want the stored reauth verdict", replayed)
	}
	stats := a.Stats()
	if stats.Decisions != 2 || stats.ReauthRequired != 2 || stats.Replays != 1 {
		t.Fatalf("stats = %+v, want two decisions and one replay", stats)
	}
}

func TestForgetRequestRemovesDecision(t *testing.T) {
	a := newArbiter(10*time.Minute, 4)
	req := impl.AuthnRequest{RequestID: "request-1", RequestedIndex: 0, IndexCount: 1}
	mustSubmit(t, a, req)
	if err := a.ForgetRequest("request-1"); err != nil {
		t.Fatalf("ForgetRequest failed: %v", err)
	}
	if _, ok := a.Result("request-1"); ok {
		t.Fatal("forgotten request still has a verdict")
	}
	again := mustSubmit(t, a, req)
	if again.Replayed {
		t.Fatalf("verdict after forget = %+v, want a fresh decision", again)
	}
	if stats := a.Stats(); stats.Decisions != 1 || stats.Replays != 0 {
		t.Fatalf("stats after forget = %+v, want one fresh decision", stats)
	}
	if err := a.ForgetRequest("request-missing"); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("unknown forget error = %v, want ErrRequestNotFound", err)
	}
}

func TestStatsCounters(t *testing.T) {
	a := newArbiter(10*time.Minute, 10)
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-1", SessionID: "session-1", RequestedIndex: 0, IndexCount: 1})
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-2", Flags: impl.FlagPassive, SessionID: "session-missing", RequestedIndex: 0, IndexCount: 1})
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-3", Flags: impl.FlagForceReauth, SessionID: "session-1", RequestedIndex: 0, IndexCount: 1})
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-4", Flags: impl.RequestFlags(0x40), RequestedIndex: 0, IndexCount: 1})
	stats := a.Stats()
	if stats.Sessions != 1 || stats.Decisions != 4 || stats.Successes != 1 || stats.NoPassive != 1 || stats.ReauthRequired != 1 || stats.RequestErrors != 1 || stats.Replays != 0 {
		t.Fatalf("stats = %+v, want one session and one verdict of each kind", stats)
	}
}

func TestSnapshotRestorePreservesSessionsAndDecisions(t *testing.T) {
	a := newArbiter(10*time.Minute, 10)
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-1", SessionID: "session-1", RequestedIndex: 0, IndexCount: 1})
	mustSubmit(t, a, impl.AuthnRequest{RequestID: "request-2", Flags: impl.FlagPassive, SessionID: "session-missing", RequestedIndex: 0, IndexCount: 1})
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewAuthnRequestFlagArbiter(impl.ArbiterConfig{SessionMaxAge: time.Hour, MaxDecisions: 99})
	restored.SetNow(arbiterNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cfg := restored.Config()
	if cfg.SessionMaxAge != 10*time.Minute || cfg.MaxDecisions != 10 {
		t.Fatalf("restored config = %+v, want ten minutes and ten decisions", cfg)
	}
	if !restored.Now().Equal(arbiterNow) {
		t.Fatalf("restored clock = %v, want %v", restored.Now(), arbiterNow)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	replayed := mustSubmit(t, restored, impl.AuthnRequest{RequestID: "request-1", SessionID: "session-1", RequestedIndex: 0, IndexCount: 1})
	if replayed.Outcome != impl.OutcomeSuccess || !replayed.Replayed {
		t.Fatalf("restored duplicate verdict = %+v, want a replayed success", replayed)
	}
	if stored, ok := restored.Result("request-2"); !ok || stored.Outcome != impl.OutcomeNoPassive {
		t.Fatalf("restored passive verdict = %+v/%v, want no-passive", stored, ok)
	}
	after := restored.Stats()
	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != after || !restored.Now().Equal(arbiterNow) {
		t.Fatalf("state after malformed restore = stats %+v clock %v, want %+v and %v", restored.Stats(), restored.Now(), after, arbiterNow)
	}
}

func TestConcurrentSubmitSameRequestDecidesOnce(t *testing.T) {
	a := newArbiter(10*time.Minute, 10)
	mustSession(t, a, "session-1", arbiterNow.Add(-time.Minute))
	req := impl.AuthnRequest{RequestID: "request-1", SessionID: "session-1", RequestedIndex: 0, IndexCount: 1}

	const workers = 24
	var wg sync.WaitGroup
	results := make(chan impl.ArbiterResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := a.Submit(req)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent submit error = %v, want nil", err)
		}
	}
	firstTime := 0
	for result := range results {
		if result.Outcome != impl.OutcomeSuccess {
			t.Fatalf("concurrent verdict = %+v, want success", result)
		}
		if !result.Replayed {
			firstTime++
		}
	}
	if firstTime != 1 {
		t.Fatalf("first-time verdicts = %d, want exactly 1", firstTime)
	}
	stats := a.Stats()
	if stats.Decisions != 1 || stats.Successes != 1 || stats.Replays != workers-1 {
		t.Fatalf("stats = %+v, want one decision and %d replays", stats, workers-1)
	}
}
