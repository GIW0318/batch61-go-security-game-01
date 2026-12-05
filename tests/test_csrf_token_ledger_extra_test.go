package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-04"
)

func extraPostRequest(sessionID, action, origin, token string) impl.VerifyRequest {
	return impl.VerifyRequest{
		SessionID:   sessionID,
		Action:      action,
		Origin:      origin,
		Method:      "POST",
		FormToken:   token,
		HeaderToken: "",
	}
}

// TestExtraFormAndHeaderTokenConsistency covers the dual-submit / sync-token
// blind spot: matching copies are accepted, conflicting copies are rejected
// without touching the token, and a single copy is used as-is.
func TestExtraFormAndHeaderTokenConsistency(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")

	headerOnly := mustLedgerToken(t, l, "session-a", "transfer")
	headerReq := extraPostRequest("session-a", "transfer", "https://app.example.com", "")
	headerReq.HeaderToken = headerOnly.ID
	if _, err := l.VerifyToken(headerReq); err != nil {
		t.Fatalf("header-only verification failed: %v", err)
	}

	both := mustLedgerToken(t, l, "session-a", "transfer")
	bothReq := extraPostRequest("session-a", "transfer", "https://app.example.com", both.ID)
	bothReq.HeaderToken = both.ID
	if _, err := l.VerifyToken(bothReq); err != nil {
		t.Fatalf("matching form/header copies failed: %v", err)
	}

	conflictToken := mustLedgerToken(t, l, "session-a", "transfer")
	conflictReq := extraPostRequest("session-a", "transfer", "https://app.example.com", conflictToken.ID)
	conflictReq.HeaderToken = "attacker-supplied-token"
	if _, err := l.VerifyToken(conflictReq); !errors.Is(err, impl.ErrTokenMismatch) {
		t.Fatalf("conflicting copies error = %v, want ErrTokenMismatch", err)
	}
	if looked, ok := l.LookupToken("session-a", conflictToken.ID); !ok || looked.Consumed {
		t.Fatalf("conflicting copies changed token state: %+v ok=%v", looked, ok)
	}

	formOnly := mustLedgerToken(t, l, "session-a", "delete")
	formReq := extraPostRequest("session-a", "delete", "https://app.example.com", formOnly.ID)
	if _, err := l.VerifyToken(formReq); err != nil {
		t.Fatalf("form-only verification failed: %v", err)
	}
}

// TestExtraSafeMethodsDoNotConsume verifies requirement 11 for every safe
// method, including lowercase variants; a later POST still redeems the token.
func TestExtraSafeMethodsDoNotConsume(t *testing.T) {
	for _, method := range []string{"GET", "get", "HEAD", "OPTIONS", "TRACE"} {
		l := newLedger(4, time.Hour)
		mustLedgerSession(t, l, "session-a")
		mustLedgerSource(t, l, "session-a", "https://app.example.com")
		token := mustLedgerToken(t, l, "session-a", "transfer")
		req := impl.VerifyRequest{
			SessionID: "session-a", Action: "transfer", Origin: "https://app.example.com",
			Method: method, FormToken: token.ID,
		}
		for attempt := 0; attempt < 3; attempt++ {
			got, err := l.VerifyToken(req)
			if err != nil {
				t.Fatalf("method %q attempt %d: %v", method, attempt, err)
			}
			if got.Consumed {
				t.Fatalf("safe method %q consumed the token", method)
			}
		}
		if looked, ok := l.LookupToken("session-a", token.ID); !ok || looked.Consumed {
			t.Fatalf("token consumed after safe requests: %+v ok=%v", looked, ok)
		}
		req.Method = "POST"
		if _, err := l.VerifyToken(req); err != nil {
			t.Fatalf("POST after safe requests failed for %q: %v", method, err)
		}
	}
}

// TestExtraOriginNormalization verifies protocol/host/default-port canonical
// comparison and idempotent duplicate registration.
func TestExtraOriginNormalization(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	if err := l.RegisterSource("session-a", "https://APP.Example.COM:443/"); err != nil {
		t.Fatalf("register canonical origin failed: %v", err)
	}
	if err := l.RegisterSource("session-a", "https://app.example.com"); err != nil {
		t.Fatalf("equivalent origin re-registration failed: %v", err)
	}
	if stats := l.Stats(); stats.Sources != 1 {
		t.Fatalf("Sources = %d, want 1 after normalized duplicate", stats.Sources)
	}

	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := impl.VerifyRequest{
		SessionID: "session-a", Action: "transfer", Origin: "https://app.example.com",
		Method: "GET", FormToken: token.ID,
	}
	if _, err := l.VerifyToken(req); err != nil {
		t.Fatalf("normalized origin verification failed: %v", err)
	}

	req.Origin = "http://app.example.com"
	if _, err := l.VerifyToken(req); !errors.Is(err, impl.ErrSourceNotRegistered) {
		t.Fatalf("scheme-changed origin error = %v, want ErrSourceNotRegistered", err)
	}
	req.Origin = "https://app.example.com:8443"
	if _, err := l.VerifyToken(req); !errors.Is(err, impl.ErrSourceNotRegistered) {
		t.Fatalf("non-default-port origin error = %v, want ErrSourceNotRegistered", err)
	}
	if err := l.RevokeSource("session-a", "https://app.example.com:443"); err != nil {
		t.Fatalf("revoke via normalized origin failed: %v", err)
	}
	if stats := l.Stats(); stats.Sources != 0 {
		t.Fatalf("Sources after normalized revoke = %d, want 0", stats.Sources)
	}
}

// TestExtraExpiryBoundaryAndZeroTTL checks the inclusive expiry boundary,
// cumulative purge counting and that a non-positive TTL means never expire.
func TestExtraExpiryBoundaryAndZeroTTL(t *testing.T) {
	immortal := impl.NewCsrfTokenLedger(impl.LedgerConfig{MaxTokensPerSession: 10, TokenTTL: 0})
	immortal.SetNow(ledgerNow)
	mustLedgerSession(t, immortal, "s")
	immortalToken := mustLedgerToken(t, immortal, "s", "a")
	if !immortalToken.ExpiresAt.IsZero() {
		t.Fatalf("zero TTL token ExpiresAt = %v, want zero time", immortalToken.ExpiresAt)
	}
	immortal.SetNow(ledgerNow.Add(1000 * time.Hour))
	if removed := immortal.PurgeExpired(); removed != 0 {
		t.Fatalf("PurgeExpired on non-expiring token = %d, want 0", removed)
	}

	l := newLedger(10, time.Minute)
	mustLedgerSession(t, l, "s")
	mustLedgerToken(t, l, "s", "a")
	l.SetNow(ledgerNow.Add(time.Minute))
	if removed := l.PurgeExpired(); removed != 1 {
		t.Fatalf("boundary PurgeExpired = %d, want 1", removed)
	}
	if stats := l.Stats(); stats.ExpiredTokens != 1 {
		t.Fatalf("cumulative ExpiredTokens = %d, want 1", stats.ExpiredTokens)
	}
	if removed := l.PurgeExpired(); removed != 0 {
		t.Fatalf("second PurgeExpired = %d, want 0", removed)
	}
	if stats := l.Stats(); stats.ExpiredTokens != 1 {
		t.Fatalf("ExpiredTokens after second purge = %d, want still 1", stats.ExpiredTokens)
	}
}

// TestExtraSnapshotRoundTripWithRotationAndCounters preserves generations,
// normalized sources, consumed/stale token state and decision counters.
func TestExtraSnapshotRoundTripWithRotationAndCounters(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	oldToken := mustLedgerToken(t, l, "session-a", "transfer")
	if _, err := l.RotateSession("session-a"); err != nil {
		t.Fatalf("RotateSession failed: %v", err)
	}
	fresh := mustLedgerToken(t, l, "session-a", "delete")
	consumeReq := extraPostRequest("session-a", "delete", "https://app.example.com", fresh.ID)
	if _, err := l.VerifyToken(consumeReq); err != nil {
		t.Fatalf("fresh token verify failed: %v", err)
	}
	staleReq := extraPostRequest("session-a", "transfer", "https://app.example.com", oldToken.ID)
	if _, err := l.VerifyToken(staleReq); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("old token after rotation error = %v, want ErrStaleGeneration", err)
	}

	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(99, time.Hour)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if generation, ok := restored.SessionGeneration("session-a"); !ok || generation != 2 {
		t.Fatalf("restored generation = %d/%v, want 2", generation, ok)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	if looked, ok := restored.LookupToken("session-a", oldToken.ID); !ok || looked.Generation != 1 {
		t.Fatalf("restored old token = %+v/%v, want generation 1", looked, ok)
	}
	if _, err := restored.VerifyToken(staleReq); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("post-restore stale verify error = %v, want ErrStaleGeneration", err)
	}
	if _, err := restored.VerifyToken(consumeReq); !errors.Is(err, impl.ErrTokenConsumed) {
		t.Fatalf("post-restore replay error = %v, want ErrTokenConsumed", err)
	}
	if err := restored.RegisterSource("session-a", "https://app.example.com:443"); err != nil {
		t.Fatalf("normalized duplicate source after restore failed: %v", err)
	}
}

// TestExtraRestoreRejectsUnrecognizedPayloads ensures non-snapshot JSON and
// wrong-magic payloads are rejected with ErrBadSnapshot and state is retained.
func TestExtraRestoreRejectsUnrecognizedPayloads(t *testing.T) {
	l := newLedger(2, time.Hour)
	mustLedgerSession(t, l, "session-a")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	for _, payload := range [][]byte{
		nil,
		{},
		[]byte("not-a-snapshot"),
		[]byte(`{"magic":"some-other-ledger","version":1}`),
		[]byte(`{"magic":"gsb/batch61-go-safety-vuln-04:csrf-token-ledger","version":99}`),
		[]byte(`[1,2,3]`),
	} {
		if err := l.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) error = %v, want ErrBadSnapshot", payload, err)
		}
	}
	if generation, ok := l.SessionGeneration("session-a"); !ok || generation != 1 {
		t.Fatalf("session after bad restores = %d/%v, want generation 1", generation, ok)
	}
	if looked, ok := l.LookupToken("session-a", token.ID); !ok || looked.Consumed {
		t.Fatalf("token after bad restores = %+v/%v, want active", looked, ok)
	}
}

// TestReportHardConstraintMetrics exercises the three deliverable measurements
// from the task prompt and prints stable RESULT lines for the record.
func TestReportHardConstraintMetrics(t *testing.T) {
	const workers = 64
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	concurrentToken := mustLedgerToken(t, l, "session-a", "transfer")
	concurrentReq := extraPostRequest("session-a", "transfer", "https://app.example.com", concurrentToken.ID)

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := l.VerifyToken(concurrentReq)
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	successes, consumedRejections, otherErrors := 0, 0, 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrTokenConsumed):
			consumedRejections++
		default:
			otherErrors++
		}
	}
	fmt.Printf("RESULT metric=concurrent_consume workers=%d successes=%d consumed_rejections=%d other_errors=%d\n",
		workers, successes, consumedRejections, otherErrors)
	if successes != 1 || consumedRejections != workers-1 || otherErrors != 0 {
		t.Fatalf("concurrent metric: successes=%d consumed=%d other=%d", successes, consumedRejections, otherErrors)
	}
	if stats := l.Stats(); stats.Accepted != 1 || stats.ConsumedTokens != 1 {
		t.Fatalf("concurrent stats = %+v, want accepted=1 consumed=1", stats)
	}

	rotation := newLedger(4, time.Hour)
	mustLedgerSession(t, rotation, "session-a")
	mustLedgerSource(t, rotation, "session-a", "https://app.example.com")
	oldToken := mustLedgerToken(t, rotation, "session-a", "transfer")
	beforeReq := impl.VerifyRequest{
		SessionID: "session-a", Action: "transfer", Origin: "https://app.example.com",
		Method: "GET", FormToken: oldToken.ID,
	}
	beforeToken, beforeErr := rotation.VerifyToken(beforeReq)
	fmt.Printf("RESULT metric=rotation_before_verify token_generation=%d err=%v returned_consumed=%v\n",
		oldToken.Generation, beforeErr, beforeToken.Consumed)
	if beforeErr != nil || beforeToken.Consumed {
		t.Fatalf("pre-rotation safe verify: err=%v consumed=%v", beforeErr, beforeToken.Consumed)
	}

	newGeneration, rotateErr := rotation.RotateSession("session-a")
	fmt.Printf("RESULT metric=rotate_session returned_generation=%d err=%v\n", newGeneration, rotateErr)
	if rotateErr != nil || newGeneration != 2 {
		t.Fatalf("RotateSession = %d/%v, want 2/nil", newGeneration, rotateErr)
	}

	afterReq := beforeReq
	afterReq.Method = "POST"
	_, afterOldErr := rotation.VerifyToken(afterReq)
	fmt.Printf("RESULT metric=rotation_after_old_token err=%v (expect ErrStaleGeneration)\n", afterOldErr)
	if !errors.Is(afterOldErr, impl.ErrStaleGeneration) {
		t.Fatalf("post-rotation old token error = %v, want ErrStaleGeneration", afterOldErr)
	}

	freshToken := mustLedgerToken(t, rotation, "session-a", "transfer")
	freshReq := afterReq
	freshReq.FormToken = freshToken.ID
	if _, freshErr := rotation.VerifyToken(freshReq); freshErr != nil {
		t.Fatalf("new-generation token after rotation failed: %v", freshErr)
	}
	fmt.Printf("RESULT metric=rotation_after_fresh_token generation=%d verify_err=<nil>\n", freshToken.Generation)

	capped := newLedger(2, time.Hour)
	mustLedgerSession(t, capped, "session-a")
	canonicalIssued, canonicalFailures := 0, 0
	for attempt := 1; attempt <= 3; attempt++ {
		_, err := capped.IssueToken("session-a", "transfer")
		if err == nil {
			canonicalIssued++
		} else if errors.Is(err, impl.ErrTokenLimit) {
			canonicalFailures++
		} else {
			t.Fatalf("canonical cap attempt %d unexpected error: %v", attempt, err)
		}
	}
	fmt.Printf("RESULT metric=token_limit_canonical max=2 attempts=3 issued=%d limit_failures=%d\n",
		canonicalIssued, canonicalFailures)
	if canonicalIssued != 2 || canonicalFailures != 1 {
		t.Fatalf("canonical cap metric issued=%d failures=%d, want 2/1", canonicalIssued, canonicalFailures)
	}

	burst := newLedger(2, time.Hour)
	mustLedgerSession(t, burst, "session-a")
	burstIssued, burstFailures := 0, 0
	for attempt := 0; attempt < 5; attempt++ {
		_, err := burst.IssueToken("session-a", "transfer")
		switch {
		case err == nil:
			burstIssued++
		case errors.Is(err, impl.ErrTokenLimit):
			burstFailures++
		default:
			t.Fatalf("burst cap attempt %d unexpected error: %v", attempt, err)
		}
	}
	burstStats := burst.Stats()
	fmt.Printf("RESULT metric=token_limit_burst max=2 attempts=5 issued=%d limit_failures=%d active=%d\n",
		burstIssued, burstFailures, burstStats.ActiveTokens)
	if burstIssued != 2 || burstFailures != 3 || burstStats.ActiveTokens != 2 {
		t.Fatalf("burst cap metric issued=%d failures=%d active=%d", burstIssued, burstFailures, burstStats.ActiveTokens)
	}
}
