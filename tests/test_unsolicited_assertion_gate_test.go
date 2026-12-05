package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-08"
)

var gateNow = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

const (
	gateIdP      = "idp.example"
	gateTarget   = "https://sp.example.com/acs"
	gateAudience = "urn:audience:games"
)

func newGate(t *testing.T, budget int) *impl.UnsolicitedAssertionGate {
	t.Helper()
	g, err := impl.NewUnsolicitedAssertionGate(impl.GateConfig{ReplayBudget: budget})
	if err != nil {
		t.Fatalf("NewUnsolicitedAssertionGate(%d) failed: %v", budget, err)
	}
	g.SetNow(gateNow)
	return g
}

func enableGatePolicy(t *testing.T, g *impl.UnsolicitedAssertionGate) {
	t.Helper()
	policy := impl.AdmissionPolicy{
		Enabled:        true,
		AllowedTargets: []string{gateTarget},
		Freshness:      5 * time.Minute,
	}
	if err := g.SetPolicy(gateIdP, policy); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	if err := g.RegisterAudience(gateAudience); err != nil {
		t.Fatalf("RegisterAudience failed: %v", err)
	}
}

func gateAssertion(id string) impl.UnsolicitedAssertion {
	return impl.UnsolicitedAssertion{
		AssertionID:      id,
		IdentityProvider: gateIdP,
		SignatureValid:   true,
		Recipient:        gateTarget,
		Audience:         gateAudience,
		IssuedAt:         gateNow.Add(-time.Minute),
	}
}

func gateAssertionAt(id string, issuedAt time.Time) impl.UnsolicitedAssertion {
	assertion := gateAssertion(id)
	assertion.IssuedAt = issuedAt
	return assertion
}

func TestNewValidatesReplayBudgetAndRegistersAudience(t *testing.T) {
	if _, err := impl.NewUnsolicitedAssertionGate(impl.GateConfig{ReplayBudget: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero replay budget error = %v, want ErrInvalidRequest", err)
	}
	if _, err := impl.NewUnsolicitedAssertionGate(impl.GateConfig{ReplayBudget: -1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative replay budget error = %v, want ErrInvalidRequest", err)
	}
	g := newGate(t, 3)
	if g.Config().ReplayBudget != 3 {
		t.Fatalf("Config = %+v, want replay budget 3", g.Config())
	}
	if err := g.RegisterAudience(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank audience error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterAudience(gateAudience); err != nil {
		t.Fatalf("RegisterAudience failed: %v", err)
	}
	if err := g.RegisterAudience(gateAudience); err != nil {
		t.Fatalf("repeated RegisterAudience failed: %v", err)
	}
	if stats := g.Stats(); stats.Audiences != 1 {
		t.Fatalf("audiences = %d, want 1", stats.Audiences)
	}
}

func TestSetPolicyValidationAndRemoval(t *testing.T) {
	g := newGate(t, 3)
	if err := g.SetPolicy(" ", impl.AdmissionPolicy{Enabled: true, AllowedTargets: []string{gateTarget}, Freshness: time.Minute}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank identity provider error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetPolicy(gateIdP, impl.AdmissionPolicy{Enabled: true, Freshness: time.Minute}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("policy without targets error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetPolicy(gateIdP, impl.AdmissionPolicy{Enabled: true, AllowedTargets: []string{gateTarget}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("policy without freshness error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetPolicy(gateIdP, impl.AdmissionPolicy{Enabled: true, AllowedTargets: []string{gateTarget}, Freshness: 5 * time.Minute}); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	if stats := g.Stats(); stats.Policies != 1 {
		t.Fatalf("policies = %d, want 1", stats.Policies)
	}
	if err := g.RemovePolicy("other.example"); !errors.Is(err, impl.ErrPolicyNotFound) {
		t.Fatalf("remove unknown policy error = %v, want ErrPolicyNotFound", err)
	}
	if err := g.RemovePolicy(gateIdP); err != nil {
		t.Fatalf("RemovePolicy failed: %v", err)
	}
	if stats := g.Stats(); stats.Policies != 0 {
		t.Fatalf("policies after removal = %d, want 0", stats.Policies)
	}
}

func TestUnknownIdentityProviderIsRejected(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	assertion := gateAssertion("assertion-1")
	assertion.IdentityProvider = "other.example"
	decision, err := g.Admit(assertion)
	if err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if decision.Admitted || decision.Reason != impl.ReasonUnknownPolicy {
		t.Fatalf("decision = %+v, want rejection with %q", decision, impl.ReasonUnknownPolicy)
	}
	if stats := g.Stats(); stats.Admitted != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want zero admitted and one rejected", stats)
	}
}

func TestAdmitRequiresValidSignature(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	assertion := gateAssertion("assertion-2")
	assertion.SignatureValid = false
	decision, err := g.Admit(assertion)
	if err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if decision.Admitted || decision.Reason != impl.ReasonBadSignature {
		t.Fatalf("decision = %+v, want rejection with %q", decision, impl.ReasonBadSignature)
	}
	if g.IsSeen("assertion-2") {
		t.Fatal("rejected assertion was recorded in the replay record")
	}
}

func TestAdmitChecksTargetAgainstPolicy(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	mismatch := gateAssertion("assertion-3")
	mismatch.Recipient = "https://other.example.com/acs"
	decision, err := g.Admit(mismatch)
	if err != nil {
		t.Fatalf("Admit mismatch failed: %v", err)
	}
	if decision.Admitted || decision.Reason != impl.ReasonTargetMismatch {
		t.Fatalf("mismatch decision = %+v, want rejection with %q", decision, impl.ReasonTargetMismatch)
	}
	accepted, err := g.Admit(gateAssertion("assertion-4"))
	if err != nil {
		t.Fatalf("Admit accepted failed: %v", err)
	}
	if !accepted.Admitted || accepted.Target != gateTarget {
		t.Fatalf("accepted decision = %+v, want an admission targeting %q", accepted, gateTarget)
	}
}

func TestAdmitRequiresRegisteredAudience(t *testing.T) {
	g := newGate(t, 4)
	policy := impl.AdmissionPolicy{Enabled: true, AllowedTargets: []string{gateTarget}, Freshness: 5 * time.Minute}
	if err := g.SetPolicy(gateIdP, policy); err != nil {
		t.Fatalf("SetPolicy failed: %v", err)
	}
	decision, err := g.Admit(gateAssertion("assertion-5"))
	if err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if decision.Admitted || decision.Reason != impl.ReasonAudienceMismatch {
		t.Fatalf("decision = %+v, want rejection with %q", decision, impl.ReasonAudienceMismatch)
	}
	if err := g.RegisterAudience(gateAudience); err != nil {
		t.Fatalf("RegisterAudience failed: %v", err)
	}
	accepted, err := g.Admit(gateAssertion("assertion-6"))
	if err != nil {
		t.Fatalf("Admit after registration failed: %v", err)
	}
	if !accepted.Admitted {
		t.Fatalf("decision after registration = %+v, want admission", accepted)
	}
}

func TestAdmitEnforcesFreshnessWindow(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	old, err := g.Admit(gateAssertionAt("assertion-7", gateNow.Add(-10*time.Minute)))
	if err != nil {
		t.Fatalf("Admit old assertion failed: %v", err)
	}
	if old.Admitted || old.Reason != impl.ReasonStaleAssertion {
		t.Fatalf("old decision = %+v, want rejection with %q", old, impl.ReasonStaleAssertion)
	}
	future, err := g.Admit(gateAssertionAt("assertion-8", gateNow.Add(2*time.Second)))
	if err != nil {
		t.Fatalf("Admit future assertion failed: %v", err)
	}
	if future.Admitted || future.Reason != impl.ReasonStaleAssertion {
		t.Fatalf("future decision = %+v, want rejection with %q", future, impl.ReasonStaleAssertion)
	}
	fresh, err := g.Admit(gateAssertionAt("assertion-9", gateNow.Add(-4*time.Minute)))
	if err != nil {
		t.Fatalf("Admit fresh assertion failed: %v", err)
	}
	if !fresh.Admitted {
		t.Fatalf("fresh decision = %+v, want admission", fresh)
	}
}

func TestAdmitRejectsExpiredAssertion(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	expired := gateAssertion("assertion-10")
	expired.ExpiresAt = gateNow
	decision, err := g.Admit(expired)
	if err != nil {
		t.Fatalf("Admit expired failed: %v", err)
	}
	if decision.Admitted || decision.Reason != impl.ReasonExpiredAssertion {
		t.Fatalf("expired decision = %+v, want rejection with %q", decision, impl.ReasonExpiredAssertion)
	}
	live := gateAssertion("assertion-11")
	live.ExpiresAt = gateNow.Add(time.Minute)
	accepted, err := g.Admit(live)
	if err != nil {
		t.Fatalf("Admit live failed: %v", err)
	}
	if !accepted.Admitted {
		t.Fatalf("live decision = %+v, want admission", accepted)
	}
	noExpiry, err := g.Admit(gateAssertion("assertion-12"))
	if err != nil {
		t.Fatalf("Admit without expiry failed: %v", err)
	}
	if !noExpiry.Admitted {
		t.Fatalf("no-expiry decision = %+v, want admission", noExpiry)
	}
}

func TestAdmitRejectsReplayWithinWindow(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	first, err := g.Admit(gateAssertion("assertion-13"))
	if err != nil {
		t.Fatalf("first Admit failed: %v", err)
	}
	if !first.Admitted || first.ReplayEntries != 1 {
		t.Fatalf("first decision = %+v, want admission with one replay record", first)
	}
	second, err := g.Admit(gateAssertion("assertion-13"))
	if err != nil {
		t.Fatalf("second Admit failed: %v", err)
	}
	if second.Admitted || second.Reason != impl.ReasonReplayDetected {
		t.Fatalf("second decision = %+v, want rejection with %q", second, impl.ReasonReplayDetected)
	}
	if !g.IsSeen("assertion-13") {
		t.Fatal("replay record disappeared after a duplicate admission")
	}
}

func TestReplayRecordsExpireAfterWindow(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	if _, err := g.Admit(gateAssertion("assertion-14")); err != nil {
		t.Fatalf("first Admit failed: %v", err)
	}
	later := gateNow.Add(6 * time.Minute)
	g.SetNow(later)
	again, err := g.Admit(gateAssertionAt("assertion-14", later.Add(-time.Minute)))
	if err != nil {
		t.Fatalf("second Admit failed: %v", err)
	}
	if !again.Admitted {
		t.Fatalf("decision after window = %+v, want admission", again)
	}
	if stats := g.Stats(); stats.ReplayEntries != 1 {
		t.Fatalf("replay entries = %d, want 1", stats.ReplayEntries)
	}
}

func TestIsSeenTracksReplayWindow(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	if g.IsSeen("assertion-15") {
		t.Fatal("unknown assertion reported as seen")
	}
	if _, err := g.Admit(gateAssertion("assertion-15")); err != nil {
		t.Fatalf("Admit failed: %v", err)
	}
	if !g.IsSeen("assertion-15") {
		t.Fatal("admitted assertion not reported as seen")
	}
	g.SetNow(gateNow.Add(6 * time.Minute))
	if g.IsSeen("assertion-15") {
		t.Fatal("expired replay record still reported as seen")
	}
	if g.IsSeen("assertion-never") {
		t.Fatal("unknown assertion reported as seen after clock move")
	}
}

func TestStatsCountAdmissions(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	if _, err := g.Admit(gateAssertion("assertion-16")); err != nil {
		t.Fatalf("first Admit failed: %v", err)
	}
	if _, err := g.Admit(gateAssertion("assertion-17")); err != nil {
		t.Fatalf("second Admit failed: %v", err)
	}
	unknown := gateAssertion("assertion-18")
	unknown.IdentityProvider = "other.example"
	if _, err := g.Admit(unknown); err != nil {
		t.Fatalf("unknown IdP Admit failed: %v", err)
	}
	badSignature := gateAssertion("assertion-19")
	badSignature.SignatureValid = false
	if _, err := g.Admit(badSignature); err != nil {
		t.Fatalf("bad signature Admit failed: %v", err)
	}
	stats := g.Stats()
	if stats.Policies != 1 || stats.Audiences != 1 {
		t.Fatalf("configuration stats = %+v, want one policy and one audience", stats)
	}
	if stats.Admitted != 2 || stats.Rejected != 2 || stats.ReplayEntries != 2 || stats.ReplayBudget != 4 {
		t.Fatalf("admission stats = %+v, want 2 admitted, 2 rejected, 2 replay entries", stats)
	}
}

func TestConcurrentAdmitSameAssertionOnlyOnce(t *testing.T) {
	g := newGate(t, 8)
	enableGatePolicy(t, g)
	assertion := gateAssertion("assertion-20")
	const workers = 16
	var wg sync.WaitGroup
	failures := make(chan error, workers)
	admitted := make(chan bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := g.Admit(assertion)
			if err != nil {
				failures <- err
				return
			}
			if !decision.Admitted && decision.Reason != impl.ReasonReplayDetected {
				failures <- impl.ErrInvalidRequest
				return
			}
			admitted <- decision.Admitted
		}()
	}
	wg.Wait()
	close(failures)
	close(admitted)
	for err := range failures {
		t.Fatalf("concurrent admission failed: %v", err)
	}
	accepted := 0
	for decision := range admitted {
		if decision {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("admitted decisions = %d, want exactly 1", accepted)
	}
	stats := g.Stats()
	if stats.Admitted != 1 || stats.Rejected != workers-1 || stats.ReplayEntries != 1 {
		t.Fatalf("stats = %+v, want one admitted and %d replay rejections", stats, workers-1)
	}
}

func TestSnapshotRestorePreservesReplayProtection(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	if _, err := g.Admit(gateAssertion("assertion-21")); err != nil {
		t.Fatalf("Admit before snapshot failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGate(t, 1)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().ReplayBudget != 4 {
		t.Fatalf("restored replay budget = %d, want 4", restored.Config().ReplayBudget)
	}
	restoredStats := restored.Stats()
	if restoredStats.Policies != before.Policies || restoredStats.Audiences != before.Audiences ||
		restoredStats.Admitted != before.Admitted || restoredStats.ReplayEntries != before.ReplayEntries {
		t.Fatalf("restored stats = %+v, want %+v", restoredStats, before)
	}
	replay, err := restored.Admit(gateAssertion("assertion-21"))
	if err != nil {
		t.Fatalf("Admit after restore failed: %v", err)
	}
	if replay.Admitted || replay.Reason != impl.ReasonReplayDetected {
		t.Fatalf("replay decision = %+v, want rejection with %q", replay, impl.ReasonReplayDetected)
	}
	fresh, err := restored.Admit(gateAssertion("assertion-22"))
	if err != nil {
		t.Fatalf("fresh Admit after restore failed: %v", err)
	}
	if !fresh.Admitted {
		t.Fatalf("fresh decision = %+v, want admission", fresh)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGate(t, 4)
	enableGatePolicy(t, g)
	if _, err := g.Admit(gateAssertion("assertion-23")); err != nil {
		t.Fatalf("Admit before bad restore failed: %v", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("not-a-gate-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	replay, err := g.Admit(gateAssertion("assertion-23"))
	if err != nil {
		t.Fatalf("Admit after bad restore failed: %v", err)
	}
	if replay.Admitted || replay.Reason != impl.ReasonReplayDetected {
		t.Fatalf("decision after bad restore = %+v, want replay rejection", replay)
	}
	fresh, err := g.Admit(gateAssertion("assertion-24"))
	if err != nil {
		t.Fatalf("fresh Admit after bad restore failed: %v", err)
	}
	if !fresh.Admitted {
		t.Fatalf("fresh decision after bad restore = %+v, want admission", fresh)
	}
}
