package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-net-01"
)

var cookieNow = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

func newCookieExchange(pool int, ttl, grace time.Duration) *impl.NtsCookieExchange {
	e := impl.NewNtsCookieExchange(impl.CookieConfig{
		PoolSize:        pool,
		CookieTTL:       ttl,
		GenerationGrace: grace,
	})
	e.SetNow(cookieNow)
	return e
}

func mustCookieAssociation(t *testing.T, e *impl.NtsCookieExchange, associationID, serverKeyID string) {
	t.Helper()
	if err := e.Associate(associationID, serverKeyID); err != nil {
		t.Fatalf("Associate(%q, %q) failed: %v", associationID, serverKeyID, err)
	}
}

func mustIssueCookies(t *testing.T, e *impl.NtsCookieExchange, associationID string, count int) []impl.Cookie {
	t.Helper()
	cookies, err := e.IssueCookies(associationID, count)
	if err != nil {
		t.Fatalf("IssueCookies(%q, %d) failed: %v", associationID, count, err)
	}
	return cookies
}

func mustRedeemCookie(t *testing.T, e *impl.NtsCookieExchange, associationID, cookieID string) impl.RedeemResult {
	t.Helper()
	result, err := e.Redeem(associationID, cookieID)
	if err != nil {
		t.Fatalf("Redeem(%q, %q) failed: %v", associationID, cookieID, err)
	}
	return result
}

func TestAssociateValidatesAndBindsKey(t *testing.T) {
	e := newCookieExchange(4, time.Minute, 10*time.Second)
	if err := e.Associate(" ", "key-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank association error = %v, want ErrInvalidRequest", err)
	}
	if err := e.Associate("assoc-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank server key error = %v, want ErrInvalidRequest", err)
	}
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	if err := e.Associate("assoc-a", "key-1"); err != nil {
		t.Fatalf("idempotent association failed: %v", err)
	}
	if err := e.Associate("assoc-a", "key-2"); !errors.Is(err, impl.ErrKeyMismatch) {
		t.Fatalf("changed key error = %v, want ErrKeyMismatch", err)
	}
	if stats := e.Stats(); stats.Associations != 1 {
		t.Fatalf("associations = %d, want 1", stats.Associations)
	}
}

func TestIssueRequiresAssociationAndPositiveCount(t *testing.T) {
	e := newCookieExchange(4, time.Minute, 10*time.Second)
	if _, err := e.IssueCookies("assoc-missing", 1); !errors.Is(err, impl.ErrAssociationNotFound) {
		t.Fatalf("unknown association error = %v, want ErrAssociationNotFound", err)
	}
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	if _, err := e.IssueCookies("assoc-a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero count error = %v, want ErrInvalidRequest", err)
	}
	if _, err := e.IssueCookies("assoc-a", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative count error = %v, want ErrInvalidRequest", err)
	}
	if stats := e.Stats(); stats.Issued != 0 || stats.Active != 0 {
		t.Fatalf("stats after rejected issuance = %+v, want no cookies", stats)
	}
}

func TestIssueCookiesAreUniqueAndBound(t *testing.T) {
	e := newCookieExchange(4, 30*time.Second, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookies := mustIssueCookies(t, e, "assoc-a", 3)
	if len(cookies) != 3 {
		t.Fatalf("issued cookies = %d, want 3", len(cookies))
	}
	seen := make(map[string]bool, len(cookies))
	for _, cookie := range cookies {
		if cookie.CookieID == "" {
			t.Fatal("issued cookie has an empty identifier")
		}
		if seen[cookie.CookieID] {
			t.Fatalf("duplicate cookie identifier %q", cookie.CookieID)
		}
		seen[cookie.CookieID] = true
		if cookie.AssociationID != "assoc-a" || cookie.Generation != 1 {
			t.Fatalf("cookie = %+v, want association assoc-a and generation 1", cookie)
		}
		if cookie.Used {
			t.Fatalf("fresh cookie %q is already marked used", cookie.CookieID)
		}
		if !cookie.IssuedAt.Equal(cookieNow) {
			t.Fatalf("issued at = %v, want %v", cookie.IssuedAt, cookieNow)
		}
		if !cookie.ExpiresAt.Equal(cookieNow.Add(30 * time.Second)) {
			t.Fatalf("expires at = %v, want %v", cookie.ExpiresAt, cookieNow.Add(30*time.Second))
		}
		got, ok := e.Lookup(cookie.CookieID)
		if !ok || got.CookieID != cookie.CookieID || got.Generation != 1 {
			t.Fatalf("Lookup(%q) = %+v/%v, want the issued cookie", cookie.CookieID, got, ok)
		}
	}
	stats := e.Stats()
	if stats.Associations != 1 || stats.Issued != 3 || stats.Active != 3 || stats.Redeemed != 0 {
		t.Fatalf("stats = %+v, want one association and three active cookies", stats)
	}
}

func TestIssueBudgetCapsGeneration(t *testing.T) {
	e := newCookieExchange(3, time.Minute, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	mustIssueCookies(t, e, "assoc-a", 2)
	if _, err := e.IssueCookies("assoc-a", 2); !errors.Is(err, impl.ErrCookieBudget) {
		t.Fatalf("over-budget issuance error = %v, want ErrCookieBudget", err)
	}
	if stats := e.Stats(); stats.Issued != 2 || stats.Active != 2 {
		t.Fatalf("stats after over-budget issuance = %+v, want two cookies", stats)
	}
	cookies := mustIssueCookies(t, e, "assoc-a", 1)
	if len(cookies) != 1 || cookies[0].Generation != 1 {
		t.Fatalf("final cookie = %+v, want one generation 1 cookie", cookies)
	}
	if stats := e.Stats(); stats.Issued != 3 {
		t.Fatalf("issued = %d, want 3", stats.Issued)
	}
}

func TestRedeemConsumesCookieOnce(t *testing.T) {
	e := newCookieExchange(4, time.Minute, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookie := mustIssueCookies(t, e, "assoc-a", 1)[0]
	result := mustRedeemCookie(t, e, "assoc-a", cookie.CookieID)
	if result.CookieID != cookie.CookieID || result.AssociationID != "assoc-a" || result.Generation != 1 {
		t.Fatalf("redeem result = %+v, want the issued cookie", result)
	}
	if !result.RedeemedAt.Equal(cookieNow) {
		t.Fatalf("redeemed at = %v, want %v", result.RedeemedAt, cookieNow)
	}
	if got, ok := e.Lookup(cookie.CookieID); !ok || !got.Used {
		t.Fatalf("cookie after redeem = %+v/%v, want used", got, ok)
	}
	if _, err := e.Redeem("assoc-a", cookie.CookieID); !errors.Is(err, impl.ErrCookieUsed) {
		t.Fatalf("second redeem error = %v, want ErrCookieUsed", err)
	}
	stats := e.Stats()
	if stats.Issued != 1 || stats.Redeemed != 1 || stats.Active != 0 {
		t.Fatalf("stats after redeem = %+v, want one redeemed cookie", stats)
	}
}

func TestRedeemRejectsUnknownAndCrossAssociation(t *testing.T) {
	e := newCookieExchange(4, time.Minute, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	mustCookieAssociation(t, e, "assoc-b", "key-2")
	cookie := mustIssueCookies(t, e, "assoc-a", 1)[0]
	if _, err := e.Redeem(" ", cookie.CookieID); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank association error = %v, want ErrInvalidRequest", err)
	}
	if _, err := e.Redeem("assoc-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank cookie error = %v, want ErrInvalidRequest", err)
	}
	if _, err := e.Redeem("assoc-b", cookie.CookieID); !errors.Is(err, impl.ErrCookieNotFound) {
		t.Fatalf("cross-association redeem error = %v, want ErrCookieNotFound", err)
	}
	if _, err := e.Redeem("assoc-a", "cookie-ghost"); !errors.Is(err, impl.ErrCookieNotFound) {
		t.Fatalf("unknown cookie error = %v, want ErrCookieNotFound", err)
	}
	stats := e.Stats()
	if stats.Issued != 1 || stats.Redeemed != 0 || stats.Active != 1 {
		t.Fatalf("stats after rejected redeems = %+v, want one active cookie", stats)
	}
}

func TestRedeemRejectsExpiredCookie(t *testing.T) {
	e := newCookieExchange(4, 30*time.Second, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookies := mustIssueCookies(t, e, "assoc-a", 2)
	e.SetNow(cookieNow.Add(30 * time.Second))
	if _, err := e.Redeem("assoc-a", cookies[0].CookieID); !errors.Is(err, impl.ErrCookieExpired) {
		t.Fatalf("expired redeem error = %v, want ErrCookieExpired", err)
	}
	e.SetNow(cookieNow.Add(29 * time.Second))
	mustRedeemCookie(t, e, "assoc-a", cookies[1].CookieID)
	if stats := e.Stats(); stats.Redeemed != 1 || stats.Active != 1 {
		t.Fatalf("stats after expiry checks = %+v, want one redeemed and one active", stats)
	}
}

func TestRotateGenerationStartsFreshBudget(t *testing.T) {
	e := newCookieExchange(2, time.Hour, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	first := mustIssueCookies(t, e, "assoc-a", 2)
	generation, err := e.RotateGeneration("assoc-a")
	if err != nil || generation != 2 {
		t.Fatalf("RotateGeneration = %d/%v, want generation 2", generation, err)
	}
	second := mustIssueCookies(t, e, "assoc-a", 2)
	for _, cookie := range second {
		if cookie.Generation != 2 {
			t.Fatalf("cookie generation = %d, want 2", cookie.Generation)
		}
		for _, old := range first {
			if cookie.CookieID == old.CookieID {
				t.Fatalf("generation 2 reused the cookie identifier %q", cookie.CookieID)
			}
		}
	}
	mustRedeemCookie(t, e, "assoc-a", first[0].CookieID)
	if _, err := e.IssueCookies("assoc-a", 1); !errors.Is(err, impl.ErrCookieBudget) {
		t.Fatalf("post-rotation over-budget error = %v, want ErrCookieBudget", err)
	}
	if stats := e.Stats(); stats.Rotations != 1 {
		t.Fatalf("rotations = %d, want 1", stats.Rotations)
	}
}

func TestOldGenerationRejectedAfterGrace(t *testing.T) {
	e := newCookieExchange(2, time.Hour, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookie := mustIssueCookies(t, e, "assoc-a", 1)[0]
	if _, err := e.RotateGeneration("assoc-a"); err != nil {
		t.Fatalf("RotateGeneration failed: %v", err)
	}
	e.SetNow(cookieNow.Add(10 * time.Second))
	if _, err := e.Redeem("assoc-a", cookie.CookieID); !errors.Is(err, impl.ErrCookieExpired) {
		t.Fatalf("post-grace redeem error = %v, want ErrCookieExpired", err)
	}
}

func TestStatsAcrossAssociations(t *testing.T) {
	e := newCookieExchange(2, time.Hour, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	mustCookieAssociation(t, e, "assoc-b", "key-2")
	first := mustIssueCookies(t, e, "assoc-a", 2)
	mustIssueCookies(t, e, "assoc-b", 1)
	mustRedeemCookie(t, e, "assoc-a", first[0].CookieID)
	if _, err := e.RotateGeneration("assoc-a"); err != nil {
		t.Fatalf("RotateGeneration failed: %v", err)
	}
	if _, ok := e.Lookup("cookie-ghost"); ok {
		t.Fatal("Lookup reported an unknown cookie")
	}
	stats := e.Stats()
	if stats.Associations != 2 || stats.Issued != 3 || stats.Redeemed != 1 || stats.Active != 2 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v, want 2 associations, 3 issued, 1 redeemed, 2 active and 1 rotation", stats)
	}
}

func TestSnapshotRestorePreservesCookies(t *testing.T) {
	e := newCookieExchange(4, time.Hour, 30*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookies := mustIssueCookies(t, e, "assoc-a", 2)
	mustRedeemCookie(t, e, "assoc-a", cookies[0].CookieID)
	if _, err := e.RotateGeneration("assoc-a"); err != nil {
		t.Fatalf("RotateGeneration failed: %v", err)
	}
	before := e.Stats()
	data, err := e.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCookieExchange(4, time.Hour, 30*time.Second)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != e.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), e.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	used, ok := restored.Lookup(cookies[0].CookieID)
	if !ok || !used.Used || used.Generation != 1 {
		t.Fatalf("restored used cookie = %+v/%v, want generation 1 used", used, ok)
	}
	if _, err := restored.Redeem("assoc-a", cookies[0].CookieID); !errors.Is(err, impl.ErrCookieUsed) {
		t.Fatalf("restored used cookie redeem error = %v, want ErrCookieUsed", err)
	}
	mustRedeemCookie(t, restored, "assoc-a", cookies[1].CookieID)
	fresh := mustIssueCookies(t, restored, "assoc-a", 1)
	if fresh[0].Generation != 2 {
		t.Fatalf("fresh cookie generation = %d, want 2", fresh[0].Generation)
	}
	generation, err := restored.RotateGeneration("assoc-a")
	if err != nil || generation != 3 {
		t.Fatalf("rotation after restore = %d/%v, want generation 3", generation, err)
	}
}

func TestRestoreRejectsMalformedKeepingState(t *testing.T) {
	e := newCookieExchange(4, time.Minute, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	cookie := mustIssueCookies(t, e, "assoc-a", 1)[0]
	if err := e.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := e.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got, ok := e.Lookup(cookie.CookieID); !ok || got.Used {
		t.Fatalf("cookie after bad restore = %+v/%v, want an unused cookie", got, ok)
	}
	mustRedeemCookie(t, e, "assoc-a", cookie.CookieID)
}

func TestConcurrentIssueKeepsIdentifiersUnique(t *testing.T) {
	e := newCookieExchange(64, time.Minute, 10*time.Second)
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	const workers = 32
	var wg sync.WaitGroup
	ids := make(chan string, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cookies, err := e.IssueCookies("assoc-a", 1)
			if err != nil {
				errs <- err
				return
			}
			if len(cookies) != 1 {
				errs <- errors.New("unexpected cookie count")
				return
			}
			ids <- cookies[0].CookieID
		}()
	}
	wg.Wait()
	close(errs)
	close(ids)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent issuance error = %v, want nil", err)
		}
	}
	seen := make(map[string]bool, workers)
	for id := range ids {
		if id == "" {
			t.Fatal("concurrent issuance returned an empty identifier")
		}
		if seen[id] {
			t.Fatalf("duplicate concurrent cookie identifier %q", id)
		}
		seen[id] = true
	}
	if len(seen) != workers {
		t.Fatalf("unique identifiers = %d, want %d", len(seen), workers)
	}
	if stats := e.Stats(); stats.Issued != workers || stats.Active != workers {
		t.Fatalf("stats after concurrent issuance = %+v, want %d cookies", stats, workers)
	}
}

func TestRotateUnknownAndPerAssociationBudget(t *testing.T) {
	e := newCookieExchange(1, time.Minute, 10*time.Second)
	if _, err := e.RotateGeneration("assoc-missing"); !errors.Is(err, impl.ErrAssociationNotFound) {
		t.Fatalf("unknown rotation error = %v, want ErrAssociationNotFound", err)
	}
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	mustCookieAssociation(t, e, "assoc-b", "key-2")
	mustIssueCookies(t, e, "assoc-a", 1)
	mustIssueCookies(t, e, "assoc-b", 1)
	if stats := e.Stats(); stats.Issued != 2 || stats.Active != 2 {
		t.Fatalf("stats = %+v, want two independent cookies", stats)
	}
	if _, err := e.RotateGeneration("assoc-a"); err != nil {
		t.Fatalf("RotateGeneration failed: %v", err)
	}
	cookies := mustIssueCookies(t, e, "assoc-a", 1)
	if cookies[0].Generation != 2 {
		t.Fatalf("cookie generation = %d, want 2", cookies[0].Generation)
	}
}

func TestConfigAndClockControlIssuance(t *testing.T) {
	e := newCookieExchange(2, 30*time.Second, 5*time.Second)
	cfg := e.Config()
	if cfg.PoolSize != 2 || cfg.CookieTTL != 30*time.Second || cfg.GenerationGrace != 5*time.Second {
		t.Fatalf("Config = %+v, want pool 2, ttl 30s and grace 5s", cfg)
	}
	mustCookieAssociation(t, e, "assoc-a", "key-1")
	first := mustIssueCookies(t, e, "assoc-a", 1)[0]
	later := cookieNow.Add(10 * time.Second)
	e.SetNow(later)
	second := mustIssueCookies(t, e, "assoc-a", 1)[0]
	if !first.IssuedAt.Equal(cookieNow) || !second.IssuedAt.Equal(later) {
		t.Fatalf("issuance times = %v/%v, want %v/%v", first.IssuedAt, second.IssuedAt, cookieNow, later)
	}
	if !second.ExpiresAt.Equal(later.Add(30 * time.Second)) {
		t.Fatalf("second expiry = %v, want %v", second.ExpiresAt, later.Add(30*time.Second))
	}
	mustRedeemCookie(t, e, "assoc-a", first.CookieID)
	stats := e.Stats()
	if stats.Issued != 2 || stats.Redeemed != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want two issued, one redeemed and one active", stats)
	}
}
