package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-13"
)

var proxyNow = time.Date(2026, 11, 20, 14, 30, 0, 0, time.UTC)

func newProxyArbiter() *impl.AuthzidProxyArbiter {
	a := impl.NewAuthzidProxyArbiter(impl.ProxyConfig{MaxSessions: 100, MaxGrantsPerGrantor: 8})
	a.SetNow(proxyNow)
	return a
}

func mustGrant(t *testing.T, a *impl.AuthzidProxyArbiter, grantor, grantee string, expiresAt time.Time) {
	t.Helper()
	if err := a.GrantProxy(grantor, grantee, expiresAt); err != nil {
		t.Fatalf("GrantProxy(%q, %q) failed: %v", grantor, grantee, err)
	}
}

func mustBind(t *testing.T, a *impl.AuthzidProxyArbiter, authnID, authzID, mechanism string, ttl time.Duration) impl.Session {
	t.Helper()
	session, err := a.Bind(authnID, authzID, mechanism, ttl)
	if err != nil {
		t.Fatalf("Bind(%q, %q) failed: %v", authnID, authzID, err)
	}
	return session
}

func TestGrantValidationAndRefresh(t *testing.T) {
	a := newProxyArbiter()
	if err := a.GrantProxy("", "bob", proxyNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank grantor error = %v, want ErrInvalidRequest", err)
	}
	if err := a.GrantProxy("alice", " ", proxyNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank grantee error = %v, want ErrInvalidRequest", err)
	}
	if err := a.GrantProxy("alice", "alice", proxyNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("same identity error = %v, want ErrInvalidRequest", err)
	}
	if err := a.GrantProxy("alice", "bob", proxyNow); !errors.Is(err, impl.ErrInvalidGrant) {
		t.Fatalf("expired grant error = %v, want ErrInvalidGrant", err)
	}
	mustGrant(t, a, "alice", "bob", proxyNow.Add(time.Hour))
	mustGrant(t, a, "alice", "bob", proxyNow.Add(2*time.Hour))
	session := mustBind(t, a, "alice", "bob", "mtls", time.Hour)
	if !session.Proxy || session.AuthorizedAs != "bob" {
		t.Fatalf("session = %+v, want proxy session as bob", session)
	}
	if stats := a.Stats(); stats.Grants != 1 {
		t.Fatalf("grant count = %d, want 1 after refresh", stats.Grants)
	}
}

func TestRevokeProxyBlocksNewBinding(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(time.Hour))
	if err := a.RevokeProxy("alice", "bob"); err != nil {
		t.Fatalf("RevokeProxy failed: %v", err)
	}
	if _, err := a.Bind("alice", "bob", "mtls", time.Hour); !errors.Is(err, impl.ErrProxyNotGranted) {
		t.Fatalf("bind after revoke error = %v, want ErrProxyNotGranted", err)
	}
	if err := a.RevokeProxy("alice", "bob"); !errors.Is(err, impl.ErrGrantUnknown) {
		t.Fatalf("second revoke error = %v, want ErrGrantUnknown", err)
	}
	if stats := a.Stats(); stats.Grants != 0 {
		t.Fatalf("grant count = %d, want 0", stats.Grants)
	}
}

func TestBindDirectSession(t *testing.T) {
	a := newProxyArbiter()
	session := mustBind(t, a, "alice", "alice", "mtls", 30*time.Minute)
	if session.SessionID == "" || session.Proxy {
		t.Fatalf("session = %+v, want a direct session with an identifier", session)
	}
	if session.AuthenticatedAs != "alice" || session.AuthorizedAs != "alice" {
		t.Fatalf("session identity = %+v, want alice for both", session)
	}
	if !session.IssuedAt.Equal(proxyNow) || !session.ExpiresAt.Equal(proxyNow.Add(30*time.Minute)) {
		t.Fatalf("session validity = %v..%v, want now..now+30m", session.IssuedAt, session.ExpiresAt)
	}
	lookup, ok := a.Session(session.SessionID)
	if !ok || lookup != session {
		t.Fatalf("Session lookup = %+v/%v, want %+v", lookup, ok, session)
	}
	stats := a.Stats()
	if stats.Sessions != 1 || stats.ProxySessions != 0 || stats.Grants != 0 {
		t.Fatalf("stats = %+v, want one direct session", stats)
	}
}

func TestBindProxyRequiresGrant(t *testing.T) {
	a := newProxyArbiter()
	if _, err := a.Bind("alice", "bob", "mtls", time.Hour); !errors.Is(err, impl.ErrProxyNotGranted) {
		t.Fatalf("bind without grant error = %v, want ErrProxyNotGranted", err)
	}
	mustGrant(t, a, "alice", "bob", proxyNow.Add(time.Hour))
	session := mustBind(t, a, "alice", "bob", "mtls", time.Hour)
	if !session.Proxy || session.AuthenticatedAs != "alice" || session.AuthorizedAs != "bob" {
		t.Fatalf("session = %+v, want proxy session alice as bob", session)
	}
	if stats := a.Stats(); stats.Sessions != 1 || stats.ProxySessions != 1 {
		t.Fatalf("stats = %+v, want one proxy session", stats)
	}
}

func TestBindValidatesInput(t *testing.T) {
	a := newProxyArbiter()
	if _, err := a.Bind("", "bob", "mtls", time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank authenticated identity error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Bind("alice", "bob", " ", time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank mechanism error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Bind("alice", "bob", "mtls", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidRequest", err)
	}
	if stats := a.Stats(); stats.Sessions != 0 {
		t.Fatalf("session count after rejected binds = %d, want 0", stats.Sessions)
	}
}

func TestBindRejectsExpiredGrant(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(10*time.Minute))
	a.SetNow(proxyNow.Add(11 * time.Minute))
	if _, err := a.Bind("alice", "bob", "mtls", time.Hour); !errors.Is(err, impl.ErrProxyNotGranted) {
		t.Fatalf("expired grant bind error = %v, want ErrProxyNotGranted", err)
	}
}

func TestWriteBeforeGrantExpiry(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(30*time.Minute))
	proxySession := mustBind(t, a, "alice", "bob", "mtls", 2*time.Hour)
	if err := a.Write(proxySession.SessionID, "record-1"); err != nil {
		t.Fatalf("proxy write failed: %v", err)
	}
	direct := mustBind(t, a, "carol", "carol", "mtls", 2*time.Hour)
	if err := a.Write(direct.SessionID, "record-2"); err != nil {
		t.Fatalf("direct write failed: %v", err)
	}
	if stats := a.Stats(); stats.Writes != 2 {
		t.Fatalf("write count = %d, want 2", stats.Writes)
	}
}

func TestWriteReadOnlyAfterGrantExpiry(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(30*time.Minute))
	proxySession := mustBind(t, a, "alice", "bob", "mtls", 2*time.Hour)
	direct := mustBind(t, a, "carol", "carol", "mtls", 2*time.Hour)
	a.SetNow(proxyNow.Add(31 * time.Minute))
	if err := a.Write(proxySession.SessionID, "record-1"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("expired proxy write error = %v, want ErrReadOnly", err)
	}
	if err := a.Write(direct.SessionID, "record-2"); err != nil {
		t.Fatalf("direct write after proxy expiry failed: %v", err)
	}
	stats := a.Stats()
	if stats.Writes != 1 {
		t.Fatalf("write count = %d, want 1 (rejected proxy write not counted)", stats.Writes)
	}
}

func TestRevokeSessionBlocksWrites(t *testing.T) {
	a := newProxyArbiter()
	session := mustBind(t, a, "alice", "alice", "mtls", time.Hour)
	if err := a.RevokeSession(session.SessionID); err != nil {
		t.Fatalf("RevokeSession failed: %v", err)
	}
	if err := a.Write(session.SessionID, "record-1"); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("write after revoke error = %v, want ErrSessionRevoked", err)
	}
	lookup, ok := a.Session(session.SessionID)
	if !ok || !lookup.Revoked {
		t.Fatalf("session after revoke = %+v/%v, want revoked record", lookup, ok)
	}
	if err := a.RevokeSession(session.SessionID); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("second revoke error = %v, want ErrSessionRevoked", err)
	}
	if err := a.RevokeSession("session-missing"); !errors.Is(err, impl.ErrSessionUnknown) {
		t.Fatalf("unknown revoke error = %v, want ErrSessionUnknown", err)
	}
	if stats := a.Stats(); stats.RevokedSessions != 1 {
		t.Fatalf("revoked count = %d, want 1", stats.RevokedSessions)
	}
}

func TestSessionExpiryBlocksWrites(t *testing.T) {
	a := newProxyArbiter()
	session := mustBind(t, a, "alice", "alice", "mtls", 10*time.Minute)
	a.SetNow(proxyNow.Add(11 * time.Minute))
	if err := a.Write(session.SessionID, "record-1"); !errors.Is(err, impl.ErrSessionExpired) {
		t.Fatalf("expired session write error = %v, want ErrSessionExpired", err)
	}
	if stats := a.Stats(); stats.Writes != 0 {
		t.Fatalf("write count = %d, want 0", stats.Writes)
	}
}

func TestImpersonateFromDirectSession(t *testing.T) {
	a := newProxyArbiter()
	direct := mustBind(t, a, "alice", "alice", "mtls", time.Hour)
	if _, err := a.Impersonate(direct.SessionID, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Impersonate(direct.SessionID, "carol"); !errors.Is(err, impl.ErrProxyNotGranted) {
		t.Fatalf("ungranted impersonation error = %v, want ErrProxyNotGranted", err)
	}
	mustGrant(t, a, "alice", "carol", proxyNow.Add(time.Hour))
	session, err := a.Impersonate(direct.SessionID, "carol")
	if err != nil {
		t.Fatalf("Impersonate failed: %v", err)
	}
	if !session.Proxy || session.AuthenticatedAs != "alice" || session.AuthorizedAs != "carol" {
		t.Fatalf("impersonated session = %+v, want alice as carol", session)
	}
}

func TestConcurrentRevokeAndWrite(t *testing.T) {
	a := newProxyArbiter()
	session := mustBind(t, a, "alice", "alice", "mtls", time.Hour)

	const workers = 16
	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, workers+1)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- a.Write(session.SessionID, "record")
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		<-start
		if err := a.RevokeSession(session.SessionID); err != nil {
			errs <- err
		}
	}()
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, impl.ErrSessionRevoked) {
			t.Fatalf("unexpected concurrent write error = %v", err)
		}
	}
	if err := a.Write(session.SessionID, "record"); !errors.Is(err, impl.ErrSessionRevoked) {
		t.Fatalf("write after revoke returned error = %v, want ErrSessionRevoked", err)
	}
}

func TestStatsCounts(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(time.Hour))
	proxySession := mustBind(t, a, "alice", "bob", "mtls", time.Hour)
	direct := mustBind(t, a, "carol", "carol", "mtls", time.Hour)
	if err := a.Write(proxySession.SessionID, "record-1"); err != nil {
		t.Fatalf("proxy write failed: %v", err)
	}
	if err := a.RevokeSession(direct.SessionID); err != nil {
		t.Fatalf("RevokeSession failed: %v", err)
	}
	stats := a.Stats()
	if stats.Sessions != 2 || stats.ProxySessions != 1 || stats.Grants != 1 || stats.RevokedSessions != 1 || stats.Writes != 1 {
		t.Fatalf("stats = %+v, want 2 sessions, 1 proxy, 1 grant, 1 revoked, 1 write", stats)
	}
}

func TestSnapshotRestorePreservesGrantsAndSessions(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(30*time.Minute))
	session := mustBind(t, a, "alice", "bob", "mtls", 2*time.Hour)
	if err := a.Write(session.SessionID, "record-1"); err != nil {
		t.Fatalf("write failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newProxyArbiter()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	lookup, ok := restored.Session(session.SessionID)
	if !ok || lookup != session {
		t.Fatalf("restored session = %+v/%v, want %+v", lookup, ok, session)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if err := restored.Write(session.SessionID, "record-2"); err != nil {
		t.Fatalf("write after restore failed: %v", err)
	}
	restored.SetNow(proxyNow.Add(31 * time.Minute))
	if err := restored.Write(session.SessionID, "record-3"); !errors.Is(err, impl.ErrReadOnly) {
		t.Fatalf("write after restored grant expiry error = %v, want ErrReadOnly", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	a := newProxyArbiter()
	mustGrant(t, a, "alice", "bob", proxyNow.Add(time.Hour))
	session := mustBind(t, a, "alice", "bob", "mtls", time.Hour)
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := a.Session(session.SessionID); !ok {
		t.Fatal("session disappeared after bad restore")
	}
	if err := a.Write(session.SessionID, "record-1"); err != nil {
		t.Fatalf("write after bad restore failed: %v", err)
	}
	if stats := a.Stats(); stats.Sessions != 1 || stats.Grants != 1 {
		t.Fatalf("stats after bad restore = %+v, want one session and one grant", stats)
	}
}
