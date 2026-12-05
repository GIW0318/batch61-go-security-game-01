package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-03"
)

func newRenegotiationPolicy(max int, allowPeer bool) *impl.TlsRenegotiationPolicy {
	return impl.NewTlsRenegotiationPolicy(impl.RenegotiationConfig{
		MaxRenegotiations:  max,
		AllowPeerInitiated: allowPeer,
	})
}

func mustEstablishSession(t *testing.T, p *impl.TlsRenegotiationPolicy, sessionID, subject, issuer, binding string) {
	t.Helper()
	if err := p.Establish(sessionID, subject, issuer, binding); err != nil {
		t.Fatalf("Establish(%q) failed: %v", sessionID, err)
	}
}

func TestEstablishValidatesFields(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	if err := p.Establish(" ", "subject-1", "issuer-1", "bind-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if err := p.Establish("session-1", " ", "issuer-1", "bind-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if err := p.Establish("session-1", "subject-1", " ", "bind-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if err := p.Establish("session-1", "subject-1", "issuer-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank binding error = %v, want ErrInvalidRequest", err)
	}
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	state, ok := p.Lookup("session-1")
	if !ok || state.Subject != "subject-1" || state.Issuer != "issuer-1" || state.Binding != "bind-1" || state.Generation != 1 || !state.Active {
		t.Fatalf("session = %+v/%v, want an active generation 1 session", state, ok)
	}
}

func TestEstablishRejectsDuplicate(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if err := p.Establish("session-1", "subject-2", "issuer-2", "bind-2"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate establish error = %v, want ErrSessionExists", err)
	}
	state, _ := p.Lookup("session-1")
	if state.Subject != "subject-1" || state.Binding != "bind-1" {
		t.Fatalf("duplicate establish changed the session: %+v", state)
	}
}

func TestLookupAndSessionsAreOrdered(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-b", "subject-1", "issuer-1", "bind-1")
	mustEstablishSession(t, p, "session-a", "subject-2", "issuer-1", "bind-2")
	sessions := p.Sessions()
	if len(sessions) != 2 || sessions[0].SessionID != "session-a" || sessions[1].SessionID != "session-b" {
		t.Fatalf("Sessions = %+v, want session-a then session-b", sessions)
	}
	if _, ok := p.Lookup("session-ghost"); ok {
		t.Fatal("Lookup reported an unknown session")
	}
}

func TestServerRenegotiationAdvancesGeneration(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	result, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1")
	if err != nil {
		t.Fatalf("RequestRenegotiation failed: %v", err)
	}
	if result.Generation != 2 || result.ReauthRequired {
		t.Fatalf("result = %+v, want generation 2 without reauthentication", result)
	}
	state, ok := p.Lookup("session-1")
	if !ok || state.Generation != 2 || state.Renegotiations != 1 || !state.Active || state.AuthRequired {
		t.Fatalf("session after renegotiation = %+v/%v, want generation 2 and one renegotiation", state, ok)
	}
}

func TestPeerRenegotiationAllowedWhenConfigured(t *testing.T) {
	p := newRenegotiationPolicy(3, true)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	result, err := p.RequestRenegotiation("session-1", "peer", "bind-1", "subject-1", "issuer-1")
	if err != nil {
		t.Fatalf("allowed peer renegotiation failed: %v", err)
	}
	if result.Generation != 2 || result.ReauthRequired {
		t.Fatalf("result = %+v, want generation 2 without reauthentication", result)
	}
}

func TestPeerRenegotiationDeniedReturnsError(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if _, err := p.RequestRenegotiation("session-1", "peer", "bind-1", "subject-1", "issuer-1"); !errors.Is(err, impl.ErrPeerRenegotiationDenied) {
		t.Fatalf("peer renegotiation error = %v, want ErrPeerRenegotiationDenied", err)
	}
}

func TestBindingMismatchTerminatesSession(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-2", "subject-1", "issuer-1"); !errors.Is(err, impl.ErrBindingMismatch) {
		t.Fatalf("binding mismatch error = %v, want ErrBindingMismatch", err)
	}
	state, ok := p.Lookup("session-1")
	if !ok || state.Active || !state.Terminated {
		t.Fatalf("session after binding mismatch = %+v/%v, want terminated", state, ok)
	}
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); !errors.Is(err, impl.ErrSessionTerminated) {
		t.Fatalf("request after termination error = %v, want ErrSessionTerminated", err)
	}
}

func TestSubjectChangeRequiresReauthentication(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	result, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-2", "issuer-1")
	if err != nil {
		t.Fatalf("subject change request failed: %v", err)
	}
	if !result.ReauthRequired || result.Generation != 1 {
		t.Fatalf("result = %+v, want reauthentication at generation 1", result)
	}
	state, ok := p.Lookup("session-1")
	if !ok || state.Active || !state.AuthRequired || state.Generation != 1 {
		t.Fatalf("session after subject change = %+v/%v, want pending reauthentication", state, ok)
	}
	if err := p.Reauthenticate("session-1", "credential-1"); err != nil {
		t.Fatalf("Reauthenticate failed: %v", err)
	}
	state, _ = p.Lookup("session-1")
	if !state.Active || state.AuthRequired || state.Generation != 2 || state.Renegotiations != 1 {
		t.Fatalf("session after reauthentication = %+v, want active generation 2", state)
	}
}

func TestReauthenticateRequiresPendingState(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if err := p.Reauthenticate("session-1", "credential-1"); !errors.Is(err, impl.ErrNoReauthPending) {
		t.Fatalf("reauthenticate without pending error = %v, want ErrNoReauthPending", err)
	}
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-2", "issuer-1"); err != nil {
		t.Fatalf("subject change request failed: %v", err)
	}
	if err := p.Reauthenticate("session-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if err := p.Reauthenticate("session-1", "credential-1"); err != nil {
		t.Fatalf("valid reauthentication failed: %v", err)
	}
}

func TestRenegotiationLimitTerminates(t *testing.T) {
	p := newRenegotiationPolicy(2, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); err != nil {
		t.Fatalf("first renegotiation failed: %v", err)
	}
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); err != nil {
		t.Fatalf("second renegotiation failed: %v", err)
	}
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); !errors.Is(err, impl.ErrRenegotiationLimit) {
		t.Fatalf("over-limit renegotiation error = %v, want ErrRenegotiationLimit", err)
	}
	state, ok := p.Lookup("session-1")
	if !ok || state.Active || !state.Terminated || state.Generation != 3 {
		t.Fatalf("session at limit = %+v/%v, want terminated at generation 3", state, ok)
	}
}

func TestTerminateIsIdempotent(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	if err := p.Terminate("session-ghost"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown terminate error = %v, want ErrSessionNotFound", err)
	}
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if err := p.Terminate("session-1"); err != nil {
		t.Fatalf("Terminate failed: %v", err)
	}
	if err := p.Terminate("session-1"); err != nil {
		t.Fatalf("second Terminate failed: %v", err)
	}
	state, ok := p.Lookup("session-1")
	if !ok || state.Active || !state.Terminated {
		t.Fatalf("session after termination = %+v/%v, want terminated", state, ok)
	}
}

func TestUnknownSessionOperations(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	if _, err := p.RequestRenegotiation("session-ghost", "server", "bind-1", "subject-1", "issuer-1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown renegotiation error = %v, want ErrSessionNotFound", err)
	}
	if err := p.Reauthenticate("session-ghost", "credential-1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown reauthentication error = %v, want ErrSessionNotFound", err)
	}
	if err := p.Terminate("session-ghost"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown termination error = %v, want ErrSessionNotFound", err)
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	mustEstablishSession(t, p, "session-2", "subject-2", "issuer-2", "bind-2")
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); err != nil {
		t.Fatalf("renegotiation failed: %v", err)
	}
	if _, err := p.RequestRenegotiation("session-2", "server", "bind-2", "subject-3", "issuer-2"); err != nil {
		t.Fatalf("subject change failed: %v", err)
	}
	before := p.Stats()
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRenegotiationPolicy(3, false)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != p.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), p.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	state, ok := restored.Lookup("session-1")
	if !ok || state.Generation != 2 || state.Renegotiations != 1 || !state.Active {
		t.Fatalf("restored session-1 = %+v/%v, want active generation 2", state, ok)
	}
	pending, ok := restored.Lookup("session-2")
	if !ok || !pending.AuthRequired || pending.Active || pending.Generation != 1 {
		t.Fatalf("restored session-2 = %+v/%v, want pending reauthentication", pending, ok)
	}
	result, err := restored.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1")
	if err != nil || result.Generation != 3 {
		t.Fatalf("renegotiation after restore = %+v/%v, want generation 3", result, err)
	}
	if err := restored.Reauthenticate("session-2", "credential-2"); err != nil {
		t.Fatalf("reauthentication after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedKeepingState(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	mustEstablishSession(t, p, "session-1", "subject-1", "issuer-1", "bind-1")
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := p.Lookup("session-1")
	if !ok || !state.Active || state.Generation != 1 {
		t.Fatalf("session after bad restore = %+v/%v, want the active session", state, ok)
	}
	if _, err := p.RequestRenegotiation("session-1", "server", "bind-1", "subject-1", "issuer-1"); err != nil {
		t.Fatalf("renegotiation after bad restore failed: %v", err)
	}
}

func TestConcurrentEstablishCreatesOneSession(t *testing.T) {
	p := newRenegotiationPolicy(3, false)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- p.Establish("session-1", "subject-1", "issuer-1", "bind-1")
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	duplicates := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrSessionExists):
			duplicates++
		default:
			t.Fatalf("concurrent establish error = %v, want nil or ErrSessionExists", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes/duplicates = %d/%d, want 1/%d", successes, duplicates, workers-1)
	}
	if stats := p.Stats(); stats.Sessions != 1 {
		t.Fatalf("sessions = %d, want 1", stats.Sessions)
	}
}
