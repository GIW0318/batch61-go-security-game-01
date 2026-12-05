package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-04"
)

var ledgerNow = time.Date(2026, 9, 14, 8, 30, 0, 0, time.UTC)

func newLedger(max int, ttl time.Duration) *impl.CsrfTokenLedger {
	l := impl.NewCsrfTokenLedger(impl.LedgerConfig{MaxTokensPerSession: max, TokenTTL: ttl})
	l.SetNow(ledgerNow)
	return l
}

func mustLedgerSession(t *testing.T, l *impl.CsrfTokenLedger, id string) {
	t.Helper()
	if err := l.CreateSession(id); err != nil {
		t.Fatalf("CreateSession(%q) failed: %v", id, err)
	}
}

func mustLedgerSource(t *testing.T, l *impl.CsrfTokenLedger, sessionID, origin string) {
	t.Helper()
	if err := l.RegisterSource(sessionID, origin); err != nil {
		t.Fatalf("RegisterSource(%q, %q) failed: %v", sessionID, origin, err)
	}
}

func mustLedgerToken(t *testing.T, l *impl.CsrfTokenLedger, sessionID, action string) impl.Token {
	t.Helper()
	token, err := l.IssueToken(sessionID, action)
	if err != nil {
		t.Fatalf("IssueToken(%q, %q) failed: %v", sessionID, action, err)
	}
	return token
}

func TestCreateSessionValidatesAndRejectsDuplicates(t *testing.T) {
	l := newLedger(4, time.Hour)
	if err := l.CreateSession(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	mustLedgerSession(t, l, "session-a")
	if err := l.CreateSession("session-a"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if _, err := l.RotateSession("session-missing"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("rotate unknown session error = %v, want ErrSessionNotFound", err)
	}
	generation, ok := l.SessionGeneration("session-a")
	if !ok || generation != 1 {
		t.Fatalf("SessionGeneration = %d/%v, want generation 1", generation, ok)
	}
	if _, ok := l.SessionGeneration("session-missing"); ok {
		t.Fatal("SessionGeneration reported an unknown session")
	}
}

func TestRegisterAndRevokeSource(t *testing.T) {
	l := newLedger(4, time.Hour)
	if err := l.RegisterSource("session-missing", "https://app.example.com"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown session source error = %v, want ErrSessionNotFound", err)
	}
	mustLedgerSession(t, l, "session-a")
	if err := l.RegisterSource("session-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank origin error = %v, want ErrInvalidRequest", err)
	}
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	if err := l.RegisterSource("session-a", "https://app.example.com"); err != nil {
		t.Fatalf("duplicate source registration failed: %v", err)
	}
	if stats := l.Stats(); stats.Sessions != 1 || stats.Sources != 1 {
		t.Fatalf("stats after registration = %+v, want one session and one source", stats)
	}
	if err := l.RevokeSource("session-a", "https://other.example.com"); !errors.Is(err, impl.ErrSourceNotFound) {
		t.Fatalf("unknown source revoke error = %v, want ErrSourceNotFound", err)
	}
	if err := l.RevokeSource("session-a", "https://app.example.com"); err != nil {
		t.Fatalf("RevokeSource failed: %v", err)
	}
	if stats := l.Stats(); stats.Sources != 0 {
		t.Fatalf("sources after revoke = %d, want 0", stats.Sources)
	}
}

func TestIssueTokenBindsSessionActionAndGeneration(t *testing.T) {
	l := newLedger(4, 30*time.Minute)
	mustLedgerSession(t, l, "session-a")
	first := mustLedgerToken(t, l, "session-a", "transfer")
	if first.ID == "" {
		t.Fatal("issued token has an empty identifier")
	}
	if first.SessionID != "session-a" || first.Action != "transfer" || first.Generation != 1 {
		t.Fatalf("token = %+v, want session-a/transfer/generation 1", first)
	}
	if !first.IssuedAt.Equal(ledgerNow) || !first.ExpiresAt.Equal(ledgerNow.Add(30*time.Minute)) {
		t.Fatalf("token times = %v/%v, want issuance and a thirty minute lifetime", first.IssuedAt, first.ExpiresAt)
	}
	second := mustLedgerToken(t, l, "session-a", "transfer")
	if second.ID == first.ID {
		t.Fatalf("two issuances reused identifier %q", first.ID)
	}
	other := mustLedgerToken(t, l, "session-a", "delete")
	if other.ID == first.ID || other.ID == second.ID {
		t.Fatal("tokens for different actions reused an identifier")
	}
	looked, ok := l.LookupToken("session-a", first.ID)
	if !ok || looked.Action != "transfer" || looked.Consumed {
		t.Fatalf("LookupToken = %+v/%v, want an active transfer token", looked, ok)
	}
	if stats := l.Stats(); stats.ActiveTokens != 3 || stats.ConsumedTokens != 0 {
		t.Fatalf("stats after issuance = %+v, want three active tokens", stats)
	}
}

func TestVerifyConsumesTokenOnce(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}
	used, err := l.VerifyToken(req)
	if err != nil {
		t.Fatalf("first VerifyToken failed: %v", err)
	}
	if !used.Consumed || used.ID != token.ID {
		t.Fatalf("verified token = %+v, want the consumed token %q", used, token.ID)
	}
	if _, err := l.VerifyToken(req); !errors.Is(err, impl.ErrTokenConsumed) {
		t.Fatalf("second VerifyToken error = %v, want ErrTokenConsumed", err)
	}
	stats := l.Stats()
	if stats.Accepted != 1 || stats.ConsumedTokens != 1 || stats.Rejected != 1 {
		t.Fatalf("stats after consume = %+v, want one acceptance and one rejection", stats)
	}
}

func TestVerifyRejectsWrongActionWithoutConsuming(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	wrong := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "delete",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}
	if _, err := l.VerifyToken(wrong); !errors.Is(err, impl.ErrActionMismatch) {
		t.Fatalf("wrong action error = %v, want ErrActionMismatch", err)
	}
	looked, ok := l.LookupToken("session-a", token.ID)
	if !ok || looked.Consumed {
		t.Fatalf("token after action mismatch = %+v/%v, want it still active", looked, ok)
	}
	wrong.Action = "transfer"
	if _, err := l.VerifyToken(wrong); err != nil {
		t.Fatalf("VerifyToken after action mismatch failed: %v", err)
	}
}

func TestVerifyRequiresRegisteredSource(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}
	if _, err := l.VerifyToken(req); !errors.Is(err, impl.ErrSourceNotRegistered) {
		t.Fatalf("unregistered source error = %v, want ErrSourceNotRegistered", err)
	}
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	if _, err := l.VerifyToken(req); err != nil {
		t.Fatalf("VerifyToken after source registration failed: %v", err)
	}
}

func TestVerifyRejectsExpiredToken(t *testing.T) {
	l := newLedger(4, 10*time.Minute)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}
	l.SetNow(ledgerNow.Add(10 * time.Minute))
	if _, err := l.VerifyToken(req); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("expired token error = %v, want ErrTokenExpired", err)
	}
	l.SetNow(ledgerNow.Add(9 * time.Minute))
	if _, err := l.VerifyToken(req); err != nil {
		t.Fatalf("VerifyToken before expiry failed: %v", err)
	}
}

func TestRotateSessionInvalidatesTokens(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	old := mustLedgerToken(t, l, "session-a", "transfer")
	generation, err := l.RotateSession("session-a")
	if err != nil || generation != 2 {
		t.Fatalf("RotateSession = %d/%v, want generation 2", generation, err)
	}
	oldReq := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: old.ID,
	}
	if _, err := l.VerifyToken(oldReq); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("old generation error = %v, want ErrStaleGeneration", err)
	}
	fresh := mustLedgerToken(t, l, "session-a", "transfer")
	if fresh.Generation != 2 || fresh.ID == old.ID {
		t.Fatalf("fresh token = %+v, want generation 2 with a new identifier", fresh)
	}
	if _, err := l.VerifyToken(oldReq); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("old token after reissue error = %v, want ErrStaleGeneration", err)
	}
	freshReq := oldReq
	freshReq.FormToken = fresh.ID
	if _, err := l.VerifyToken(freshReq); err != nil {
		t.Fatalf("fresh token verification failed: %v", err)
	}
}

func TestTokenLimitPerSession(t *testing.T) {
	l := newLedger(2, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSession(t, l, "session-b")
	mustLedgerToken(t, l, "session-a", "transfer")
	mustLedgerToken(t, l, "session-a", "delete")
	if _, err := l.IssueToken("session-a", "export"); !errors.Is(err, impl.ErrTokenLimit) {
		t.Fatalf("third issuance error = %v, want ErrTokenLimit", err)
	}
	if stats := l.Stats(); stats.ActiveTokens != 2 {
		t.Fatalf("active tokens at limit = %d, want 2", stats.ActiveTokens)
	}
	if _, err := l.IssueToken("session-b", "export"); err != nil {
		t.Fatalf("issuance on another session failed: %v", err)
	}
}

func TestPurgeExpiredFreesLimit(t *testing.T) {
	l := newLedger(1, time.Minute)
	mustLedgerSession(t, l, "session-a")
	mustLedgerToken(t, l, "session-a", "transfer")
	if _, err := l.IssueToken("session-a", "delete"); !errors.Is(err, impl.ErrTokenLimit) {
		t.Fatalf("issuance at limit error = %v, want ErrTokenLimit", err)
	}
	l.SetNow(ledgerNow.Add(time.Minute))
	if purged := l.PurgeExpired(); purged != 1 {
		t.Fatalf("PurgeExpired = %d, want 1", purged)
	}
	if stats := l.Stats(); stats.ExpiredTokens != 1 || stats.ActiveTokens != 0 {
		t.Fatalf("stats after purge = %+v, want one expired token", stats)
	}
	if _, err := l.IssueToken("session-a", "delete"); err != nil {
		t.Fatalf("issuance after purge failed: %v", err)
	}
}

func TestConcurrentVerifyConsumesOnce(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := l.VerifyToken(req)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrTokenConsumed) {
			t.Fatalf("concurrent verify error = %v, want nil or ErrTokenConsumed", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent successful verifications = %d, want 1", successes)
	}
	if stats := l.Stats(); stats.Accepted != 1 || stats.ConsumedTokens != 1 {
		t.Fatalf("stats after concurrent verify = %+v, want one acceptance", stats)
	}
}

func TestSnapshotRestorePreservesLedger(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	consumed := mustLedgerToken(t, l, "session-a", "transfer")
	active := mustLedgerToken(t, l, "session-a", "delete")
	consumedReq := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: consumed.ID,
	}
	if _, err := l.VerifyToken(consumedReq); err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}
	data, err := l.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLedger(4, time.Hour)
	restored.SetNow(ledgerNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != l.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), l.Config())
	}
	if got, ok := restored.LookupToken("session-a", consumed.ID); !ok || !got.Consumed {
		t.Fatalf("restored consumed token = %+v/%v, want consumed", got, ok)
	}
	if got, ok := restored.LookupToken("session-a", active.ID); !ok || got.Consumed {
		t.Fatalf("restored active token = %+v/%v, want active", got, ok)
	}
	if restored.Stats() != l.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), l.Stats())
	}
	activeReq := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "delete",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: active.ID,
	}
	if _, err := restored.VerifyToken(activeReq); err != nil {
		t.Fatalf("verification after restore failed: %v", err)
	}
	if generation, ok := restored.SessionGeneration("session-a"); !ok || generation != 1 {
		t.Fatalf("restored generation = %d/%v, want 1", generation, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	if err := l.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := l.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	looked, ok := l.LookupToken("session-a", token.ID)
	if !ok || looked.Consumed {
		t.Fatalf("token after bad restore = %+v/%v, want active", looked, ok)
	}
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: token.ID,
	}
	if _, err := l.VerifyToken(req); err != nil {
		t.Fatalf("verification after bad restore failed: %v", err)
	}
}

func TestLookupAndStats(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	first := mustLedgerToken(t, l, "session-a", "transfer")
	mustLedgerToken(t, l, "session-a", "delete")
	if _, ok := l.LookupToken("session-a", "token-missing"); ok {
		t.Fatal("LookupToken reported an unknown token")
	}
	if _, ok := l.LookupToken("session-missing", first.ID); ok {
		t.Fatal("LookupToken reported a token under an unknown session")
	}
	stats := l.Stats()
	if stats.Sessions != 1 || stats.Sources != 1 || stats.ActiveTokens != 2 || stats.ConsumedTokens != 0 || stats.ExpiredTokens != 0 {
		t.Fatalf("stats = %+v, want one session, one source and two active tokens", stats)
	}
	req := impl.VerifyRequest{
		SessionID: "session-a",
		Action:    "transfer",
		Origin:    "https://app.example.com",
		Method:    "POST",
		FormToken: first.ID,
	}
	if _, err := l.VerifyToken(req); err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}
	stats = l.Stats()
	if stats.ActiveTokens != 1 || stats.ConsumedTokens != 1 || stats.Accepted != 1 {
		t.Fatalf("stats after verification = %+v, want one consumed token", stats)
	}
}

func TestConfigAndSessionGeneration(t *testing.T) {
	l := newLedger(3, 2*time.Hour)
	if cfg := l.Config(); cfg.MaxTokensPerSession != 3 || cfg.TokenTTL != 2*time.Hour {
		t.Fatalf("Config = %+v, want bound 3 and a two hour lifetime", cfg)
	}
	mustLedgerSession(t, l, "session-a")
	first, err := l.RotateSession("session-a")
	if err != nil || first != 2 {
		t.Fatalf("first rotation = %d/%v, want 2", first, err)
	}
	second, err := l.RotateSession("session-a")
	if err != nil || second != 3 {
		t.Fatalf("second rotation = %d/%v, want 3", second, err)
	}
	if generation, ok := l.SessionGeneration("session-a"); !ok || generation != 3 {
		t.Fatalf("generation = %d/%v, want 3", generation, ok)
	}
}
