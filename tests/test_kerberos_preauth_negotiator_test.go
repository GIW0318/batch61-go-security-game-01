package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-05"
)

var preauthNow = time.Unix(1800000000, 0).UTC()

func defaultPreauthConfig() impl.PreauthConfig {
	return impl.PreauthConfig{
		OfferedMethods:      []impl.PreauthMethod{impl.PreauthEncryptedTimestamp, impl.PreauthPasswordDerived},
		ClockSkewSeconds:    300,
		ReplayWindowSeconds: 60,
		MaxPendingContexts:  8,
	}
}

func newNegotiator(cfg impl.PreauthConfig) *impl.KerberosPreauthNegotiator {
	n := impl.NewKerberosPreauthNegotiator(cfg)
	n.SetNow(preauthNow)
	return n
}

func mustBegin(t *testing.T, n *impl.KerberosPreauthNegotiator, requestID, clientID string) impl.PreauthContext {
	t.Helper()
	ctx, err := n.Begin(requestID, clientID)
	if err != nil {
		t.Fatalf("Begin(%q, %q) failed: %v", requestID, clientID, err)
	}
	return ctx
}

func TestConfigClockAndBegin(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	cfg := n.Config()
	if len(cfg.OfferedMethods) != 2 || cfg.ClockSkewSeconds != 300 || cfg.ReplayWindowSeconds != 60 || cfg.MaxPendingContexts != 8 {
		t.Fatalf("Config = %+v, want two methods, 300 seconds skew, 60 seconds window and eight contexts", cfg)
	}
	if !n.Now().Equal(preauthNow) {
		t.Fatalf("Now = %v, want %v", n.Now(), preauthNow)
	}
	ctx := mustBegin(t, n, "request-1", "client-1")
	if ctx.RequestID != "request-1" || ctx.ClientID != "client-1" {
		t.Fatalf("context identity = %+v, want request-1 and client-1", ctx)
	}
	if ctx.State != impl.ContextPending || ctx.Strongest != impl.PreauthEncryptedTimestamp {
		t.Fatalf("context state = %+v, want pending with the encrypted timestamp method strongest", ctx)
	}
	if len(ctx.Offered) != 2 {
		t.Fatalf("offered methods = %v, want two methods", ctx.Offered)
	}
	stats := n.Stats()
	if stats.Pending != 1 || stats.Contexts != 1 || stats.Issued != 0 || stats.ReplayEntries != 0 {
		t.Fatalf("stats = %+v, want one pending context", stats)
	}
}

func TestBeginValidatesRequestAndConfig(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	if _, err := n.Begin(" ", "client-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := n.Begin("request-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank client error = %v, want ErrInvalidRequest", err)
	}
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Begin("request-1", "client-2"); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate request error = %v, want ErrRequestExists", err)
	}
	emptyOffers := impl.PreauthConfig{ClockSkewSeconds: 300, ReplayWindowSeconds: 60, MaxPendingContexts: 4}
	empty := newNegotiator(emptyOffers)
	if _, err := empty.Begin("request-1", "client-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty method list error = %v, want ErrInvalidRequest", err)
	}
	noSkew := defaultPreauthConfig()
	noSkew.ClockSkewSeconds = 0
	noSkewNegotiator := newNegotiator(noSkew)
	if _, err := noSkewNegotiator.Begin("request-1", "client-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero skew error = %v, want ErrInvalidRequest", err)
	}
}

func TestBeginOffersMethodsStrongestFirst(t *testing.T) {
	cfg := defaultPreauthConfig()
	cfg.OfferedMethods = []impl.PreauthMethod{impl.PreauthPasswordDerived, impl.PreauthEncryptedTimestamp}
	n := newNegotiator(cfg)
	ctx := mustBegin(t, n, "request-1", "client-1")
	if len(ctx.Offered) != 2 || ctx.Offered[0] != impl.PreauthEncryptedTimestamp || ctx.Offered[1] != impl.PreauthPasswordDerived {
		t.Fatalf("offered methods = %v, want encrypted timestamp first and password second", ctx.Offered)
	}
	if ctx.Strongest != impl.PreauthEncryptedTimestamp {
		t.Fatalf("strongest = %d, want the encrypted timestamp method", ctx.Strongest)
	}
}

func TestSubmitStrongestMethodSucceeds(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	result, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix())
	if err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	if result.RequestID != "request-1" || result.Method != impl.PreauthEncryptedTimestamp || result.Credential == "" {
		t.Fatalf("result = %+v, want a credential for the encrypted timestamp method", result)
	}
	ctx, ok := n.InspectContext("request-1")
	if !ok || ctx.State != impl.ContextVerified || ctx.Selected != impl.PreauthEncryptedTimestamp {
		t.Fatalf("context after submit = %+v/%v, want verified with the encrypted timestamp method", ctx, ok)
	}
	stats := n.Stats()
	if stats.Pending != 0 || stats.Verified != 1 || stats.Rejected != 0 || stats.Issued != 1 || stats.ReplayEntries != 1 {
		t.Fatalf("stats = %+v, want one verified context, one credential and one replay entry", stats)
	}
}

func TestSubmitRequiresKnownContext(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	if _, err := n.Submit("request-missing", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); !errors.Is(err, impl.ErrContextNotFound) {
		t.Fatalf("unknown context error = %v, want ErrContextNotFound", err)
	}
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit(" ", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := n.Submit("request-1", " ", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank client error = %v, want ErrInvalidRequest", err)
	}
	if ctx, ok := n.InspectContext("request-1"); !ok || ctx.State != impl.ContextPending {
		t.Fatalf("context after rejected submissions = %+v/%v, want pending", ctx, ok)
	}
}

func TestSubmitRejectsOwnerMismatch(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-2", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); !errors.Is(err, impl.ErrContextOwnerMismatch) {
		t.Fatalf("owner mismatch error = %v, want ErrContextOwnerMismatch", err)
	}
	if ctx, ok := n.InspectContext("request-1"); !ok || ctx.State != impl.ContextPending {
		t.Fatalf("context after owner mismatch = %+v/%v, want pending", ctx, ok)
	}
	result, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix())
	if err != nil || result.Credential == "" {
		t.Fatalf("owner submit = %+v/%v, want a credential", result, err)
	}
}

func TestSubmitRejectsWeakerOfferedMethod(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthPasswordDerived, preauthNow.Unix()); !errors.Is(err, impl.ErrWeakMethod) {
		t.Fatalf("weaker method error = %v, want ErrWeakMethod", err)
	}
	ctx, ok := n.InspectContext("request-1")
	if !ok || ctx.State != impl.ContextRejected {
		t.Fatalf("context after weaker method = %+v/%v, want rejected", ctx, ok)
	}
	stats := n.Stats()
	if stats.Rejected != 1 || stats.Issued != 0 || stats.ReplayEntries != 0 {
		t.Fatalf("stats = %+v, want one rejection and no credential", stats)
	}
}

func TestSubmitRejectsTimestampOutsideWindow(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Add(305*time.Second).Unix()); !errors.Is(err, impl.ErrTimestampOutOfWindow) {
		t.Fatalf("future timestamp error = %v, want ErrTimestampOutOfWindow", err)
	}
	if ctx, ok := n.InspectContext("request-1"); !ok || ctx.State != impl.ContextRejected {
		t.Fatalf("context after future timestamp = %+v/%v, want rejected", ctx, ok)
	}
	mustBegin(t, n, "request-2", "client-1")
	if _, err := n.Submit("request-2", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Add(-305*time.Second).Unix()); !errors.Is(err, impl.ErrTimestampOutOfWindow) {
		t.Fatalf("past timestamp error = %v, want ErrTimestampOutOfWindow", err)
	}
	if stats := n.Stats(); stats.Rejected != 2 || stats.ReplayEntries != 0 || stats.Issued != 0 {
		t.Fatalf("stats = %+v, want two rejections and no replay entries", stats)
	}
}

func TestSubmitRejectsReplayedTimestamp(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	timestamp := preauthNow.Unix()
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, timestamp); err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	mustBegin(t, n, "request-2", "client-1")
	if _, err := n.Submit("request-2", "client-1", impl.PreauthEncryptedTimestamp, timestamp); !errors.Is(err, impl.ErrReplayDetected) {
		t.Fatalf("replayed timestamp error = %v, want ErrReplayDetected", err)
	}
	if ctx, ok := n.InspectContext("request-2"); !ok || ctx.State != impl.ContextRejected {
		t.Fatalf("context after replay = %+v/%v, want rejected", ctx, ok)
	}
	stats := n.Stats()
	if stats.Issued != 1 || stats.Rejected != 1 || stats.ReplayEntries != 1 {
		t.Fatalf("stats = %+v, want one credential, one rejection and one replay entry", stats)
	}
}

func TestContextBudgetCapsPendingContexts(t *testing.T) {
	cfg := defaultPreauthConfig()
	cfg.MaxPendingContexts = 2
	n := newNegotiator(cfg)
	mustBegin(t, n, "request-1", "client-1")
	mustBegin(t, n, "request-2", "client-2")
	if _, err := n.Begin("request-3", "client-3"); !errors.Is(err, impl.ErrContextBudget) {
		t.Fatalf("over-budget begin error = %v, want ErrContextBudget", err)
	}
	if _, ok := n.InspectContext("request-3"); ok {
		t.Fatal("over-budget begin still created a context")
	}
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	mustBegin(t, n, "request-3", "client-3")
	stats := n.Stats()
	if stats.Pending != 2 || stats.Verified != 1 || stats.Contexts != 3 {
		t.Fatalf("stats = %+v, want two pending and one verified context", stats)
	}
}

func TestAbortClosesPendingContext(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	if err := n.Abort("request-1"); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	ctx, ok := n.InspectContext("request-1")
	if !ok || ctx.State != impl.ContextAborted {
		t.Fatalf("context after abort = %+v/%v, want aborted", ctx, ok)
	}
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); !errors.Is(err, impl.ErrContextClosed) {
		t.Fatalf("submit after abort error = %v, want ErrContextClosed", err)
	}
	if err := n.Abort("request-1"); !errors.Is(err, impl.ErrContextClosed) {
		t.Fatalf("second abort error = %v, want ErrContextClosed", err)
	}
	if err := n.Abort("request-missing"); !errors.Is(err, impl.ErrContextNotFound) {
		t.Fatalf("unknown abort error = %v, want ErrContextNotFound", err)
	}
	if err := n.Abort(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank abort error = %v, want ErrInvalidRequest", err)
	}
	if stats := n.Stats(); stats.Aborted != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one aborted context", stats)
	}
}

func TestPruneReplayReleasesTimestamp(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	timestamp := preauthNow.Unix()
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, timestamp); err != nil {
		t.Fatalf("first submit failed: %v", err)
	}
	n.SetNow(preauthNow.Add(61 * time.Second))
	if removed := n.PruneReplay(); removed != 1 {
		t.Fatalf("PruneReplay = %d, want 1", removed)
	}
	if stats := n.Stats(); stats.ReplayEntries != 0 {
		t.Fatalf("stats after prune = %+v, want no replay entries", stats)
	}
	mustBegin(t, n, "request-2", "client-1")
	result, err := n.Submit("request-2", "client-1", impl.PreauthEncryptedTimestamp, timestamp)
	if err != nil || result.Credential == "" {
		t.Fatalf("submit after prune = %+v/%v, want a credential", result, err)
	}
	if stats := n.Stats(); stats.Issued != 2 || stats.ReplayEntries != 1 {
		t.Fatalf("stats after reuse = %+v, want two credentials and one replay entry", stats)
	}
}

func TestStatsReportContextCounts(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	mustBegin(t, n, "request-1", "client-1")
	mustBegin(t, n, "request-2", "client-1")
	mustBegin(t, n, "request-3", "client-1")
	mustBegin(t, n, "request-4", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, preauthNow.Unix()); err != nil {
		t.Fatalf("successful submit failed: %v", err)
	}
	if _, err := n.Submit("request-2", "client-1", impl.PreauthPasswordDerived, preauthNow.Unix()+1); !errors.Is(err, impl.ErrWeakMethod) {
		t.Fatalf("weak submit error = %v, want ErrWeakMethod", err)
	}
	if err := n.Abort("request-3"); err != nil {
		t.Fatalf("Abort failed: %v", err)
	}
	stats := n.Stats()
	if stats.Pending != 1 || stats.Verified != 1 || stats.Rejected != 1 || stats.Aborted != 1 {
		t.Fatalf("stats phases = %+v, want one of each context state", stats)
	}
	if stats.Contexts != 4 || stats.Issued != 1 || stats.ReplayEntries != 1 {
		t.Fatalf("stats totals = %+v, want four contexts, one credential and one replay entry", stats)
	}
}

func TestSnapshotRestorePreservesContextsAndReplay(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())
	timestamp := preauthNow.Unix()
	mustBegin(t, n, "request-1", "client-1")
	if _, err := n.Submit("request-1", "client-1", impl.PreauthEncryptedTimestamp, timestamp); err != nil {
		t.Fatalf("Submit failed: %v", err)
	}
	mustBegin(t, n, "request-2", "client-1")
	before := n.Stats()
	data, err := n.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewKerberosPreauthNegotiator(impl.PreauthConfig{
		OfferedMethods:      []impl.PreauthMethod{impl.PreauthPasswordDerived},
		ClockSkewSeconds:    1,
		ReplayWindowSeconds: 1,
		MaxPendingContexts:  1,
	})
	restored.SetNow(preauthNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cfg := restored.Config()
	if len(cfg.OfferedMethods) != 2 || cfg.ClockSkewSeconds != 300 || cfg.ReplayWindowSeconds != 60 || cfg.MaxPendingContexts != 8 {
		t.Fatalf("restored config = %+v, want the original policy", cfg)
	}
	if !restored.Now().Equal(preauthNow) {
		t.Fatalf("restored clock = %v, want %v", restored.Now(), preauthNow)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if ctx, ok := restored.InspectContext("request-2"); !ok || ctx.State != impl.ContextPending {
		t.Fatalf("restored pending context = %+v/%v, want pending", ctx, ok)
	}
	if ctx, ok := restored.InspectContext("request-1"); !ok || ctx.State != impl.ContextVerified {
		t.Fatalf("restored verified context = %+v/%v, want verified", ctx, ok)
	}
	mustBegin(t, restored, "request-3", "client-1")
	if _, err := restored.Submit("request-3", "client-1", impl.PreauthEncryptedTimestamp, timestamp); !errors.Is(err, impl.ErrReplayDetected) {
		t.Fatalf("restored replay error = %v, want ErrReplayDetected", err)
	}
	after := restored.Stats()
	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != after || !restored.Now().Equal(preauthNow) {
		t.Fatalf("state after malformed restore = stats %+v clock %v, want %+v and %v", restored.Stats(), restored.Now(), after, preauthNow)
	}
}

func TestConcurrentBeginSameRequestCreatesOneContext(t *testing.T) {
	n := newNegotiator(defaultPreauthConfig())

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := n.Begin("request-1", "client-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	exists := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrRequestExists):
			exists++
		default:
			t.Fatalf("concurrent begin error = %v, want nil or ErrRequestExists", err)
		}
	}
	if successes != 1 || exists != workers-1 {
		t.Fatalf("begin outcomes = %d successes and %d duplicates, want 1 and %d", successes, exists, workers-1)
	}
	if stats := n.Stats(); stats.Contexts != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one pending context", stats)
	}
}
