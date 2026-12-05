package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-15"
)

var identifierNow = time.Date(2026, 11, 22, 9, 30, 0, 0, time.UTC)

func identifierConfig() impl.QuarantineConfig {
	return impl.QuarantineConfig{QuarantinePeriod: 24 * time.Hour, MaxHistory: 5}
}

func newIdentifierRegistry() *impl.IdentifierQuarantineRegistry {
	r := impl.NewIdentifierQuarantineRegistry(identifierConfig())
	r.SetNow(identifierNow)
	return r
}

func mustClaim(t *testing.T, r *impl.IdentifierQuarantineRegistry, identifier, holder string) impl.Ownership {
	t.Helper()
	own, err := r.Claim(identifier, holder)
	if err != nil {
		t.Fatalf("Claim(%q, %q) failed: %v", identifier, holder, err)
	}
	return own
}

func TestClaimValidatesInput(t *testing.T) {
	r := newIdentifierRegistry()
	if _, err := r.Claim("", "holder-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank identifier error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Claim("login-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank holder error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Claim("   ", "holder-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("spaces identifier error = %v, want ErrInvalidRequest", err)
	}
	if _, ok := r.State("login-1"); ok {
		t.Fatal("rejected claim created an identifier record")
	}
	if stats := r.Stats(); stats.Identifiers != 0 || stats.Owned != 0 {
		t.Fatalf("stats after rejected claims = %+v, want empty registry", stats)
	}
}

func TestFirstClaimStartsGenerationOne(t *testing.T) {
	r := newIdentifierRegistry()
	own := mustClaim(t, r, "login-1", "holder-a")
	if own.Identifier != "login-1" || own.Holder != "holder-a" || own.Generation != 1 {
		t.Fatalf("ownership = %+v, want login-1 as holder-a generation 1", own)
	}
	if !own.GrantedAt.Equal(identifierNow) {
		t.Fatalf("granted at = %v, want %v", own.GrantedAt, identifierNow)
	}
	state, ok := r.State("login-1")
	if !ok || state.State != "owned" || state.Generation != 1 || state.Holder != "holder-a" {
		t.Fatalf("state = %+v/%v, want owned generation 1", state, ok)
	}
	if len(state.History) != 1 || state.History[0] != "holder-a" {
		t.Fatalf("history = %v, want holder-a only", state.History)
	}
	if err := r.Authenticate("login-1", 1); err != nil {
		t.Fatalf("Authenticate generation 1 failed: %v", err)
	}
	stats := r.Stats()
	if stats.Identifiers != 1 || stats.Owned != 1 || stats.Quarantined != 0 || stats.Available != 0 {
		t.Fatalf("stats = %+v, want one owned identifier", stats)
	}
}

func TestClaimRejectsSecondHolder(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if _, err := r.Claim("login-1", "holder-b"); !errors.Is(err, impl.ErrIdentifierTaken) {
		t.Fatalf("second claim error = %v, want ErrIdentifierTaken", err)
	}
	state, ok := r.State("login-1")
	if !ok || state.Holder != "holder-a" || state.Generation != 1 {
		t.Fatalf("state after second claim = %+v/%v, want holder-a generation 1", state, ok)
	}
	if stats := r.Stats(); stats.Owned != 1 {
		t.Fatalf("owned count = %d, want 1", stats.Owned)
	}
}

func TestConcurrentClaimHasOneWinner(t *testing.T) {
	r := newIdentifierRegistry()

	const workers = 32
	var wg sync.WaitGroup
	type result struct {
		holder string
		err    error
	}
	results := make(chan result, workers)
	for i := 0; i < workers; i++ {
		holder := "holder-" + string(rune('a'+i%26)) + string(rune('0'+i/26))
		wg.Add(1)
		go func(h string) {
			defer wg.Done()
			_, err := r.Claim("login-1", h)
			results <- result{holder: h, err: err}
		}(holder)
	}
	wg.Wait()
	close(results)
	success := 0
	taken := 0
	winner := ""
	for res := range results {
		switch {
		case res.err == nil:
			success++
			winner = res.holder
		case errors.Is(res.err, impl.ErrIdentifierTaken):
			taken++
		default:
			t.Fatalf("unexpected concurrent claim error = %v", res.err)
		}
	}
	if success != 1 || taken != workers-1 {
		t.Fatalf("concurrent claims = %d success/%d taken, want 1/%d", success, taken, workers-1)
	}
	state, ok := r.State("login-1")
	if !ok || state.Generation != 1 || state.Holder != winner {
		t.Fatalf("state after concurrent claim = %+v/%v, want winner %q generation 1", state, ok, winner)
	}
	if stats := r.Stats(); stats.Owned != 1 {
		t.Fatalf("owned count = %d, want 1", stats.Owned)
	}
}

func TestDisableRequiresOwnershipAndQuarantines(t *testing.T) {
	r := newIdentifierRegistry()
	if err := r.Disable("login-1"); !errors.Is(err, impl.ErrNotOwned) {
		t.Fatalf("disable unknown error = %v, want ErrNotOwned", err)
	}
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	state, ok := r.State("login-1")
	if !ok || state.State != "quarantined" {
		t.Fatalf("state after disable = %+v/%v, want quarantined", state, ok)
	}
	if !state.QuarantineUntil.Equal(identifierNow.Add(24 * time.Hour)) {
		t.Fatalf("quarantine until = %v, want %v", state.QuarantineUntil, identifierNow.Add(24*time.Hour))
	}
	if state.Holder != "holder-a" || state.Generation != 1 {
		t.Fatalf("quarantined ownership = %+v, want holder-a generation 1", state)
	}
	if _, err := r.Claim("login-1", "holder-b"); !errors.Is(err, impl.ErrQuarantined) {
		t.Fatalf("claim during quarantine error = %v, want ErrQuarantined", err)
	}
	stats := r.Stats()
	if stats.Owned != 0 || stats.Quarantined != 1 {
		t.Fatalf("stats after disable = %+v, want one quarantined identifier", stats)
	}
}

func TestRecoverDuringQuarantineFindsNothing(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.BindRecovery("login-1", "holder-a", "mail-a"); err != nil {
		t.Fatalf("BindRecovery failed: %v", err)
	}
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if _, err := r.Recover("login-1"); !errors.Is(err, impl.ErrQuarantined) {
		t.Fatalf("recover during quarantine error = %v, want ErrQuarantined", err)
	}
	if stats := r.Stats(); stats.Recoveries != 0 {
		t.Fatalf("recovery count = %d, want 0", stats.Recoveries)
	}
}

func TestReleaseBeforeQuarantineEndRejected(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if _, err := r.Release("login-1"); !errors.Is(err, impl.ErrQuarantineActive) {
		t.Fatalf("early release error = %v, want ErrQuarantineActive", err)
	}
	state, ok := r.State("login-1")
	if !ok || state.State != "quarantined" || state.Generation != 1 {
		t.Fatalf("state after early release = %+v/%v, want quarantined generation 1", state, ok)
	}
}

func TestReleaseAfterQuarantineAdvancesGeneration(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	r.SetNow(identifierNow.Add(24*time.Hour + time.Second))
	own, err := r.Release("login-1")
	if err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if own.Generation != 2 || own.Holder != "" {
		t.Fatalf("release = %+v, want generation 2 with no holder", own)
	}
	state, ok := r.State("login-1")
	if !ok || state.State != "free" || state.Generation != 2 {
		t.Fatalf("state after release = %+v/%v, want free generation 2", state, ok)
	}
	next := mustClaim(t, r, "login-1", "holder-b")
	if next.Generation != 2 || next.Holder != "holder-b" {
		t.Fatalf("new claim = %+v, want holder-b generation 2", next)
	}
	if stats := r.Stats(); stats.Owned != 1 || stats.Available != 0 {
		t.Fatalf("stats after reuse = %+v, want one owned identifier", stats)
	}
}

func TestOldGenerationCredentialRejected(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	r.SetNow(identifierNow.Add(25 * time.Hour))
	if _, err := r.Release("login-1"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	mustClaim(t, r, "login-1", "holder-b")
	if err := r.Authenticate("login-1", 1); !errors.Is(err, impl.ErrGenerationStale) {
		t.Fatalf("old generation error = %v, want ErrGenerationStale", err)
	}
	if err := r.Authenticate("login-1", 2); err != nil {
		t.Fatalf("current generation failed: %v", err)
	}
}

func TestBindAndRecoverChannel(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.BindRecovery("login-1", "holder-b", "mail-a"); !errors.Is(err, impl.ErrNotOwned) {
		t.Fatalf("wrong holder bind error = %v, want ErrNotOwned", err)
	}
	if err := r.BindRecovery("login-1", "holder-a", "mail-a"); err != nil {
		t.Fatalf("BindRecovery failed: %v", err)
	}
	channel, err := r.Recover("login-1")
	if err != nil {
		t.Fatalf("Recover failed: %v", err)
	}
	if channel.Identifier != "login-1" || channel.Generation != 1 || channel.Channel != "mail-a" {
		t.Fatalf("recovery channel = %+v, want mail-a for generation 1", channel)
	}
	if stats := r.Stats(); stats.Recoveries != 1 {
		t.Fatalf("recovery count = %d, want 1", stats.Recoveries)
	}
}

func TestAuthenticateValidatesStateAndGeneration(t *testing.T) {
	r := newIdentifierRegistry()
	if err := r.Authenticate("login-missing", 1); !errors.Is(err, impl.ErrNotOwned) {
		t.Fatalf("unknown identifier error = %v, want ErrNotOwned", err)
	}
	mustClaim(t, r, "login-2", "holder-a")
	if err := r.Authenticate("login-2", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero generation error = %v, want ErrInvalidRequest", err)
	}
	if err := r.Authenticate("login-2", 2); !errors.Is(err, impl.ErrGenerationStale) {
		t.Fatalf("future generation error = %v, want ErrGenerationStale", err)
	}
	if err := r.Disable("login-2"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	if err := r.Authenticate("login-2", 1); !errors.Is(err, impl.ErrQuarantined) {
		t.Fatalf("quarantined authentication error = %v, want ErrQuarantined", err)
	}
	r.SetNow(identifierNow.Add(25 * time.Hour))
	if _, err := r.Release("login-2"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if err := r.Authenticate("login-2", 2); !errors.Is(err, impl.ErrNotOwned) {
		t.Fatalf("free identifier authentication error = %v, want ErrNotOwned", err)
	}
}

func TestStatsCountsIdentifierStates(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-a", "holder-a")
	mustClaim(t, r, "login-b", "holder-b")
	if err := r.Disable("login-b"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	mustClaim(t, r, "login-c", "holder-c")
	if err := r.Disable("login-c"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	r.SetNow(identifierNow.Add(25 * time.Hour))
	if _, err := r.Release("login-c"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	stats := r.Stats()
	if stats.Identifiers != 3 || stats.Owned != 1 || stats.Quarantined != 1 || stats.Available != 1 {
		t.Fatalf("stats = %+v, want 3 identifiers with 1 owned, 1 quarantined and 1 available", stats)
	}
}

func TestSnapshotRestorePreservesOwnership(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.BindRecovery("login-1", "holder-a", "mail-a"); err != nil {
		t.Fatalf("BindRecovery failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newIdentifierRegistry()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, ok := restored.State("login-1")
	if !ok || state.State != "owned" || state.Generation != 1 || state.Holder != "holder-a" {
		t.Fatalf("restored state = %+v/%v, want owned generation 1", state, ok)
	}
	if state.RecoveryChannel != "mail-a" {
		t.Fatalf("restored recovery channel = %q, want mail-a", state.RecoveryChannel)
	}
	if len(state.History) != 1 || state.History[0] != "holder-a" {
		t.Fatalf("restored history = %v, want holder-a", state.History)
	}
	if err := restored.Authenticate("login-1", 1); err != nil {
		t.Fatalf("authentication after restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	channel, err := restored.Recover("login-1")
	if err != nil || channel.Channel != "mail-a" {
		t.Fatalf("recovery after restore = %+v/%v, want mail-a", channel, err)
	}
}

func TestSnapshotRestorePreservesQuarantine(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Disable("login-1"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newIdentifierRegistry()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.Claim("login-1", "holder-b"); !errors.Is(err, impl.ErrQuarantined) {
		t.Fatalf("claim after restore error = %v, want ErrQuarantined", err)
	}
	if _, err := restored.Release("login-1"); !errors.Is(err, impl.ErrQuarantineActive) {
		t.Fatalf("early release after restore error = %v, want ErrQuarantineActive", err)
	}
	restored.SetNow(identifierNow.Add(25 * time.Hour))
	if _, err := restored.Release("login-1"); err != nil {
		t.Fatalf("Release after quarantine failed: %v", err)
	}
	next := mustClaim(t, restored, "login-1", "holder-b")
	if next.Generation != 2 {
		t.Fatalf("new generation after restore = %d, want 2", next.Generation)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	r := newIdentifierRegistry()
	mustClaim(t, r, "login-1", "holder-a")
	if err := r.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := r.State("login-1")
	if !ok || state.State != "owned" || state.Generation != 1 {
		t.Fatalf("state after bad restore = %+v/%v, want owned generation 1", state, ok)
	}
	if err := r.Authenticate("login-1", 1); err != nil {
		t.Fatalf("authentication after bad restore failed: %v", err)
	}
	if stats := r.Stats(); stats.Identifiers != 1 || stats.Owned != 1 {
		t.Fatalf("stats after bad restore = %+v, want one owned identifier", stats)
	}
}
