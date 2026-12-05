package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-17"
)

var relayNow = time.Date(2026, 10, 20, 14, 5, 0, 0, time.UTC)

func newGuard(maxTargets int) *impl.NtlmRelayGuard {
	g := impl.NewNtlmRelayGuard(impl.RelayConfig{MaxTargets: maxTargets})
	g.SetNow(relayNow)
	return g
}

func mustTarget(t *testing.T, g *impl.NtlmRelayGuard, name string) {
	t.Helper()
	if err := g.RegisterTarget(name); err != nil {
		t.Fatalf("RegisterTarget(%q) failed: %v", name, err)
	}
}

func mustNegotiation(t *testing.T, g *impl.NtlmRelayGuard, peerID string) impl.Negotiation {
	t.Helper()
	neg, err := g.StartNegotiation(peerID)
	if err != nil {
		t.Fatalf("StartNegotiation(%q) failed: %v", peerID, err)
	}
	return neg
}

func mustChallenge(t *testing.T, g *impl.NtlmRelayGuard, negotiationID, targetName string) impl.Challenge {
	t.Helper()
	challenge, err := g.IssueChallenge(negotiationID, targetName)
	if err != nil {
		t.Fatalf("IssueChallenge(%q, %q) failed: %v", negotiationID, targetName, err)
	}
	return challenge
}

func completeMessage(challenge impl.Challenge) impl.AuthMessage {
	return impl.AuthMessage{
		ChallengeID:      challenge.ID,
		PeerID:           challenge.PeerID,
		TargetName:       challenge.TargetName,
		Integrity:        []byte("integrity-value"),
		ChannelDigest:    []byte("channel-digest"),
		TransportBinding: []byte("transport-binding"),
	}
}

func TestRegisterTargetValidatesAndRejectsDuplicates(t *testing.T) {
	g := newGuard(2)
	if err := g.RegisterTarget(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	mustTarget(t, g, "svc-a")
	if err := g.RegisterTarget("svc-a"); !errors.Is(err, impl.ErrTargetExists) {
		t.Fatalf("duplicate target error = %v, want ErrTargetExists", err)
	}
	mustTarget(t, g, "svc-b")
	if err := g.RegisterTarget("svc-c"); !errors.Is(err, impl.ErrTargetBudget) {
		t.Fatalf("target over budget error = %v, want ErrTargetBudget", err)
	}
}

func TestRegisteredTargetsReturnsLexicalNames(t *testing.T) {
	g := newGuard(4)
	mustTarget(t, g, "svc-b")
	mustTarget(t, g, "svc-a")
	targets := g.RegisteredTargets()
	if len(targets) != 2 || targets[0] != "svc-a" || targets[1] != "svc-b" {
		t.Fatalf("RegisteredTargets = %v, want [svc-a svc-b]", targets)
	}
}

func TestStartNegotiationRequiresPeer(t *testing.T) {
	g := newGuard(2)
	if _, err := g.StartNegotiation(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank peer error = %v, want ErrInvalidRequest", err)
	}
	first := mustNegotiation(t, g, "peer-1")
	if first.ID == "" || first.PeerID != "peer-1" || first.ChallengeID != "" {
		t.Fatalf("first negotiation = %+v, want an open negotiation for peer-1", first)
	}
	if !first.CreatedAt.Equal(relayNow) {
		t.Fatalf("negotiation created at = %v, want %v", first.CreatedAt, relayNow)
	}
	second := mustNegotiation(t, g, "peer-1")
	if second.ID == first.ID {
		t.Fatalf("negotiation identifiers reused: %q", second.ID)
	}
}

func TestIssueChallengeRequiresRegisteredTarget(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	if _, err := g.IssueChallenge("neg-missing", "svc-a"); !errors.Is(err, impl.ErrNegotiationUnknown) {
		t.Fatalf("unknown negotiation error = %v, want ErrNegotiationUnknown", err)
	}
	if _, err := g.IssueChallenge(neg.ID, "svc-missing"); !errors.Is(err, impl.ErrTargetUnknown) {
		t.Fatalf("unknown target error = %v, want ErrTargetUnknown", err)
	}
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	if challenge.ID == "" || challenge.NegotiationID != neg.ID || challenge.PeerID != "peer-1" || challenge.TargetName != "svc-a" {
		t.Fatalf("challenge = %+v, want it bound to the negotiation and target", challenge)
	}
	if !challenge.IssuedAt.Equal(relayNow) {
		t.Fatalf("challenge issued at = %v, want %v", challenge.IssuedAt, relayNow)
	}
	if _, err := g.IssueChallenge(neg.ID, "svc-a"); !errors.Is(err, impl.ErrChallengeIssued) {
		t.Fatalf("second challenge error = %v, want ErrChallengeIssued", err)
	}
}

func TestAuthenticateRequiresKnownChallenge(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	msg := impl.AuthMessage{ChallengeID: "ch-ghost", PeerID: "peer-1", TargetName: "svc-a", Integrity: []byte("i"), ChannelDigest: []byte("d"), TransportBinding: []byte("b")}
	if _, err := g.Authenticate(impl.AuthMessage{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty message error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Authenticate(msg); !errors.Is(err, impl.ErrChallengeUnknown) {
		t.Fatalf("unknown challenge error = %v, want ErrChallengeUnknown", err)
	}
}

func TestAuthenticateRejectsPeerMismatch(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	msg := completeMessage(challenge)
	msg.PeerID = "peer-2"
	verdict, err := g.Authenticate(msg)
	if err != nil {
		t.Fatalf("Authenticate peer mismatch failed: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonPeerMismatch {
		t.Fatalf("peer mismatch verdict = %+v, want rejection", verdict)
	}
}

func TestAuthenticateRejectsTargetMismatch(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	mustTarget(t, g, "svc-b")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	msg := completeMessage(challenge)
	msg.TargetName = "svc-b"
	verdict, err := g.Authenticate(msg)
	if err != nil {
		t.Fatalf("Authenticate target mismatch failed: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonTargetMismatch {
		t.Fatalf("target mismatch verdict = %+v, want rejection", verdict)
	}
}

func TestAuthenticateRejectsMissingIntegrity(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	msg := completeMessage(challenge)
	msg.Integrity = nil
	verdict, err := g.Authenticate(msg)
	if err != nil {
		t.Fatalf("Authenticate without integrity failed: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonIntegrityMissing {
		t.Fatalf("missing integrity verdict = %+v, want rejection", verdict)
	}
}

func TestAuthenticateRejectsMissingChannelDigest(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	msg := completeMessage(challenge)
	msg.ChannelDigest = nil
	verdict, err := g.Authenticate(msg)
	if err != nil {
		t.Fatalf("Authenticate without channel digest failed: %v", err)
	}
	if verdict.Accepted || verdict.Reason != impl.ReasonChannelDigestMissing {
		t.Fatalf("missing digest verdict = %+v, want rejection", verdict)
	}
}

func TestAuthenticateAcceptsCompleteMessage(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	verdict, err := g.Authenticate(completeMessage(challenge))
	if err != nil {
		t.Fatalf("Authenticate complete message failed: %v", err)
	}
	if !verdict.Accepted || verdict.Reason != impl.ReasonAccepted {
		t.Fatalf("complete verdict = %+v, want acceptance", verdict)
	}
	used, ok := g.LookupChallenge(challenge.ID)
	if !ok || !used.Used {
		t.Fatalf("challenge after acceptance = %+v/%v, want a used challenge", used, ok)
	}
}

func TestStatsCountsVerdicts(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	first := mustNegotiation(t, g, "peer-1")
	firstChallenge := mustChallenge(t, g, first.ID, "svc-a")
	if verdict, err := g.Authenticate(completeMessage(firstChallenge)); err != nil || !verdict.Accepted {
		t.Fatalf("first verdict = %+v/%v, want acceptance", verdict, err)
	}
	second := mustNegotiation(t, g, "peer-1")
	secondChallenge := mustChallenge(t, g, second.ID, "svc-a")
	msg := completeMessage(secondChallenge)
	msg.Integrity = nil
	if verdict, err := g.Authenticate(msg); err != nil || verdict.Accepted {
		t.Fatalf("second verdict = %+v/%v, want rejection", verdict, err)
	}
	stats := g.Stats()
	if stats.Targets != 1 || stats.Negotiations != 2 || stats.ChallengesIssued != 2 {
		t.Fatalf("stats = %+v, want one target, two negotiations and two challenges", stats)
	}
	if stats.Accepted != 1 || stats.Rejected != 1 || stats.Replays != 0 {
		t.Fatalf("verdict counts = %+v, want one accepted and one rejected", stats)
	}
}

func TestSnapshotRestoreKeepsTargetsAndChallenges(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	if verdict, err := g.Authenticate(completeMessage(challenge)); err != nil || !verdict.Accepted {
		t.Fatalf("setup authentication = %+v/%v, want acceptance", verdict, err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewNtlmRelayGuard(impl.RelayConfig{MaxTargets: 2})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	targets := restored.RegisteredTargets()
	if len(targets) != 1 || targets[0] != "svc-a" {
		t.Fatalf("restored targets = %v, want [svc-a]", targets)
	}
	restoredChallenge, ok := restored.LookupChallenge(challenge.ID)
	if !ok || !restoredChallenge.Used {
		t.Fatalf("restored challenge = %+v/%v, want it used", restoredChallenge, ok)
	}
	fresh := mustNegotiation(t, restored, "peer-2")
	if fresh.ID == "" || fresh.ID == neg.ID {
		t.Fatalf("new negotiation identifier = %q, want it to continue after restore", fresh.ID)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	neg := mustNegotiation(t, g, "peer-1")
	challenge := mustChallenge(t, g, neg.ID, "svc-a")
	if err := g.Restore([]byte("not-a-relay-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	targets := g.RegisteredTargets()
	if len(targets) != 1 || targets[0] != "svc-a" {
		t.Fatalf("targets after rejected restore = %v, want [svc-a]", targets)
	}
	if kept, ok := g.LookupChallenge(challenge.ID); !ok || kept.Used {
		t.Fatalf("challenge after rejected restore = %+v/%v, want the original unused challenge", kept, ok)
	}
}

func TestConfigAndClockRecordChallengeTime(t *testing.T) {
	cfg := impl.RelayConfig{MaxTargets: 3}
	g := impl.NewNtlmRelayGuard(cfg)
	if g.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", g.Config(), cfg)
	}
	g.SetNow(relayNow)
	mustTarget(t, g, "svc-a")
	first := mustNegotiation(t, g, "peer-1")
	firstChallenge := mustChallenge(t, g, first.ID, "svc-a")
	if !first.CreatedAt.Equal(relayNow) || !firstChallenge.IssuedAt.Equal(relayNow) {
		t.Fatalf("first times = %v/%v, want %v", first.CreatedAt, firstChallenge.IssuedAt, relayNow)
	}
	later := relayNow.Add(20 * time.Minute)
	g.SetNow(later)
	second := mustNegotiation(t, g, "peer-2")
	if !second.CreatedAt.Equal(later) {
		t.Fatalf("second negotiation time = %v, want %v", second.CreatedAt, later)
	}
	kept, ok := g.LookupChallenge(firstChallenge.ID)
	if !ok || !kept.IssuedAt.Equal(relayNow) {
		t.Fatalf("first challenge time = %+v/%v, want %v", kept, ok, relayNow)
	}
}

func TestConcurrentChallengesAcceptIndependently(t *testing.T) {
	g := newGuard(2)
	mustTarget(t, g, "svc-a")
	const workers = 16
	challenges := make([]impl.Challenge, 0, workers)
	for i := 0; i < workers; i++ {
		neg := mustNegotiation(t, g, "peer-1")
		challenges = append(challenges, mustChallenge(t, g, neg.ID, "svc-a"))
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for _, challenge := range challenges {
		challenge := challenge
		wg.Add(1)
		go func() {
			defer wg.Done()
			verdict, err := g.Authenticate(completeMessage(challenge))
			if err != nil {
				errs <- err
				return
			}
			if !verdict.Accepted {
				errs <- errors.New("challenge was rejected")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent authentication error = %v, want nil", err)
	}
	stats := g.Stats()
	if stats.Accepted != workers || stats.ChallengesUsed != workers || stats.Rejected != 0 {
		t.Fatalf("stats after concurrent authentication = %+v, want all accepted", stats)
	}
}
