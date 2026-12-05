package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-04"
)

func newNegotiationTable(requireSigning, requireEncryption bool, maxSessions int) *impl.SmbSigningNegotiation {
	return impl.NewSmbSigningNegotiation(impl.SmbConfig{
		ServerDialects:    []string{"SMB3.1.1", "SMB3.0.2"},
		RequireSigning:    requireSigning,
		RequireEncryption: requireEncryption,
		MaxSessions:       maxSessions,
	})
}

func peerCaps(sessionID string, signing, encryption bool) impl.PeerCapabilities {
	return impl.PeerCapabilities{
		SessionID:          sessionID,
		Dialects:           []string{"SMB3.0.2", "SMB3.1.1"},
		SupportsSigning:    signing,
		SupportsEncryption: encryption,
	}
}

func mustNegotiate(t *testing.T, n *impl.SmbSigningNegotiation, caps impl.PeerCapabilities) impl.SessionNegotiation {
	t.Helper()
	session, err := n.Negotiate(caps)
	if err != nil {
		t.Fatalf("Negotiate(%q) failed: %v", caps.SessionID, err)
	}
	return session
}

func TestNegotiateValidatesInput(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	if _, err := n.Negotiate(impl.PeerCapabilities{SessionID: " ", Dialects: []string{"SMB3.1.1"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := n.Negotiate(impl.PeerCapabilities{SessionID: "session-1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty dialects error = %v, want ErrInvalidRequest", err)
	}
	caps := peerCaps("session-1", false, false)
	caps.Dialects = []string{"SMB2.1"}
	if _, err := n.Negotiate(caps); !errors.Is(err, impl.ErrNoCommonDialect) {
		t.Fatalf("no common dialect error = %v, want ErrNoCommonDialect", err)
	}
	if stats := n.Stats(); stats.Sessions != 0 {
		t.Fatalf("sessions after rejected negotiations = %d, want 0", stats.Sessions)
	}
}

func TestNegotiateSelectsServerPreferredDialect(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	session := mustNegotiate(t, n, peerCaps("session-1", false, false))
	if session.Dialect != "SMB3.1.1" || session.KeyGeneration != 1 || !session.Active {
		t.Fatalf("session = %+v, want SMB3.1.1 generation 1", session)
	}
	if session.SigningPolicy != "disabled" || session.SigningRequired || session.EncryptionRequired {
		t.Fatalf("security state = %+v, want signing disabled and no encryption requirement", session)
	}
	if stats := n.Stats(); stats.Sessions != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one active session", stats)
	}
}

func TestNegotiateRejectsDuplicateSession(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", false, false))
	if _, err := n.Negotiate(peerCaps("session-1", true, true)); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestNegotiateEnforcesSessionBudget(t *testing.T) {
	n := newNegotiationTable(false, false, 1)
	mustNegotiate(t, n, peerCaps("session-1", false, false))
	if _, err := n.Negotiate(peerCaps("session-2", false, false)); !errors.Is(err, impl.ErrSessionBudget) {
		t.Fatalf("over-budget session error = %v, want ErrSessionBudget", err)
	}
	if stats := n.Stats(); stats.Sessions != 1 {
		t.Fatalf("sessions = %d, want 1", stats.Sessions)
	}
}

func TestNegotiateRequiresEncryptionCapability(t *testing.T) {
	n := newNegotiationTable(false, true, 4)
	if _, err := n.Negotiate(peerCaps("session-1", false, false)); !errors.Is(err, impl.ErrEncryptionRequired) {
		t.Fatalf("missing encryption error = %v, want ErrEncryptionRequired", err)
	}
	session := mustNegotiate(t, n, peerCaps("session-1", false, true))
	if !session.EncryptionRequired {
		t.Fatalf("session = %+v, want encryption required", session)
	}
	stats := n.Stats()
	if stats.Sessions != 1 || stats.EncryptionRequired != 1 {
		t.Fatalf("stats = %+v, want one encryption-required session", stats)
	}
}

func TestNegotiateSigningRequired(t *testing.T) {
	n := newNegotiationTable(true, false, 4)
	session := mustNegotiate(t, n, peerCaps("session-1", true, false))
	if !session.SigningRequired || session.SigningPolicy != "required" || !session.SigningSupported {
		t.Fatalf("session = %+v, want required signing", session)
	}
	if stats := n.Stats(); stats.SigningRequired != 1 {
		t.Fatalf("signing required sessions = %d, want 1", stats.SigningRequired)
	}
}

func TestNegotiateSigningAllowed(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	session := mustNegotiate(t, n, peerCaps("session-1", true, false))
	if session.SigningPolicy != "allowed" || session.SigningRequired || !session.SigningSupported {
		t.Fatalf("session = %+v, want allowed but not required signing", session)
	}
}

func TestUnsignedPacketRejectedWhenSigningRequired(t *testing.T) {
	n := newNegotiationTable(true, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", true, false))
	verdict, err := n.AcceptPacket("session-1", 1, false, true)
	if !errors.Is(err, impl.ErrSigningRequired) {
		t.Fatalf("unsigned packet error = %v, want ErrSigningRequired", err)
	}
	if verdict.Accepted {
		t.Fatalf("verdict = %+v, want a rejected packet", verdict)
	}
	state, ok := n.LookupSession("session-1")
	if !ok || state.Active {
		t.Fatalf("session after unsigned packet = %+v/%v, want closed", state, ok)
	}
	if _, err := n.AcceptPacket("session-1", 1, true, true); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("packet after closed session error = %v, want ErrSessionClosed", err)
	}
}

func TestEncryptionRequirementRejectsUnencryptedPacket(t *testing.T) {
	n := newNegotiationTable(false, true, 4)
	mustNegotiate(t, n, peerCaps("session-1", false, true))
	verdict, err := n.AcceptPacket("session-1", 1, false, false)
	if !errors.Is(err, impl.ErrEncryptionRequired) {
		t.Fatalf("unencrypted packet error = %v, want ErrEncryptionRequired", err)
	}
	if verdict.Accepted {
		t.Fatalf("verdict = %+v, want a rejected packet", verdict)
	}
	state, ok := n.LookupSession("session-1")
	if !ok || !state.Active {
		t.Fatalf("session after rejected packet = %+v/%v, want active", state, ok)
	}
}

func TestAllowedUnsignedPacketAccepted(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", true, false))
	verdict, err := n.AcceptPacket("session-1", 1, false, false)
	if err != nil {
		t.Fatalf("allowed unsigned packet failed: %v", err)
	}
	if !verdict.Accepted {
		t.Fatalf("verdict = %+v, want an accepted packet", verdict)
	}
}

func TestSessionErrorsAndClose(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	if _, err := n.AcceptPacket("session-ghost", 1, true, true); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown packet error = %v, want ErrSessionNotFound", err)
	}
	if err := n.CloseSession("session-ghost"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown close error = %v, want ErrSessionNotFound", err)
	}
	mustNegotiate(t, n, peerCaps("session-1", false, false))
	if err := n.CloseSession("session-1"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	if err := n.CloseSession("session-1"); err != nil {
		t.Fatalf("second CloseSession failed: %v", err)
	}
	if _, err := n.AcceptPacket("session-1", 1, true, true); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("packet after close error = %v, want ErrSessionClosed", err)
	}
}

func TestStaleKeyGenerationRejected(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", false, false))
	generation, err := n.RotateSessionKey("session-1")
	if err != nil || generation != 2 {
		t.Fatalf("RotateSessionKey = %d/%v, want generation 2", generation, err)
	}
	if _, err := n.AcceptPacket("session-1", 1, true, true); !errors.Is(err, impl.ErrStaleKey) {
		t.Fatalf("stale key error = %v, want ErrStaleKey", err)
	}
	if _, err := n.AcceptPacket("session-1", 2, true, true); err != nil {
		t.Fatalf("current key packet failed: %v", err)
	}
	if stats := n.Stats(); stats.KeyRotations != 1 {
		t.Fatalf("key rotations = %d, want 1", stats.KeyRotations)
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	n := newNegotiationTable(true, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", true, false))
	mustNegotiate(t, n, peerCaps("session-2", true, false))
	if _, err := n.RotateSessionKey("session-1"); err != nil {
		t.Fatalf("RotateSessionKey failed: %v", err)
	}
	if _, err := n.AcceptPacket("session-1", 2, true, false); err != nil {
		t.Fatalf("packet before snapshot failed: %v", err)
	}
	if err := n.CloseSession("session-2"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	before := n.Stats()
	data, err := n.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newNegotiationTable(true, false, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().RequireSigning != n.Config().RequireSigning || restored.Config().RequireEncryption != n.Config().RequireEncryption || restored.Config().MaxSessions != n.Config().MaxSessions || len(restored.Config().ServerDialects) != len(n.Config().ServerDialects) {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), n.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	state, ok := restored.LookupSession("session-1")
	if !ok || state.KeyGeneration != 2 || !state.Active || !state.SigningRequired {
		t.Fatalf("restored session-1 = %+v/%v, want active generation 2", state, ok)
	}
	closed, ok := restored.LookupSession("session-2")
	if !ok || closed.Active {
		t.Fatalf("restored session-2 = %+v/%v, want closed", closed, ok)
	}
	if _, err := restored.AcceptPacket("session-1", 2, true, false); err != nil {
		t.Fatalf("packet after restore failed: %v", err)
	}
	if _, err := restored.AcceptPacket("session-2", 1, true, false); !errors.Is(err, impl.ErrSessionClosed) {
		t.Fatalf("closed session packet error = %v, want ErrSessionClosed", err)
	}
}

func TestRestoreRejectsMalformedKeepingState(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	mustNegotiate(t, n, peerCaps("session-1", false, false))
	if err := n.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := n.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := n.LookupSession("session-1")
	if !ok || !state.Active || state.KeyGeneration != 1 {
		t.Fatalf("session after bad restore = %+v/%v, want the active session", state, ok)
	}
	if _, err := n.AcceptPacket("session-1", 1, true, true); err != nil {
		t.Fatalf("packet after bad restore failed: %v", err)
	}
}

func TestConcurrentNegotiateCreatesOneSession(t *testing.T) {
	n := newNegotiationTable(false, false, 4)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := n.Negotiate(peerCaps("session-1", false, false))
			errs <- err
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
			t.Fatalf("concurrent negotiation error = %v, want nil or ErrSessionExists", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes/duplicates = %d/%d, want 1/%d", successes, duplicates, workers-1)
	}
	if stats := n.Stats(); stats.Sessions != 1 {
		t.Fatalf("sessions = %d, want 1", stats.Sessions)
	}
}
