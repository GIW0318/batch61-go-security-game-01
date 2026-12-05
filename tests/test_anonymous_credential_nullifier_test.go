package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-other-01"
)

func newNullifier(cfg impl.NullifierConfig) *impl.AnonymousCredentialNullifier {
	return impl.NewAnonymousCredentialNullifier(cfg)
}

func mustScope(t *testing.T, g *impl.AnonymousCredentialNullifier, scopeID string) {
	t.Helper()
	if err := g.CreateScope(scopeID); err != nil {
		t.Fatalf("CreateScope(%q) failed: %v", scopeID, err)
	}
}

func mustCredential(t *testing.T, g *impl.AnonymousCredentialNullifier, credentialID, holder string) impl.Credential {
	t.Helper()
	cred, err := g.IssueCredential(credentialID, holder)
	if err != nil {
		t.Fatalf("IssueCredential(%q) failed: %v", credentialID, err)
	}
	return cred
}

func mustPresent(t *testing.T, g *impl.AnonymousCredentialNullifier, credentialID, scopeID string) impl.Nullifier {
	t.Helper()
	nullifier, err := g.Present(credentialID, scopeID)
	if err != nil {
		t.Fatalf("Present(%q, %q) failed: %v", credentialID, scopeID, err)
	}
	return nullifier
}

func TestConfigAndScopeLifecycle(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{MaxScopes: 2})
	if g.Config().MaxScopes != 2 {
		t.Fatalf("Config().MaxScopes = %d, want 2", g.Config().MaxScopes)
	}
	if err := g.CreateScope(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope error = %v, want ErrInvalidRequest", err)
	}
	mustScope(t, g, "scope-a")
	if err := g.CreateScope("scope-a"); !errors.Is(err, impl.ErrScopeExists) {
		t.Fatalf("duplicate scope error = %v, want ErrScopeExists", err)
	}
	mustScope(t, g, "scope-b")
	if err := g.CreateScope("scope-c"); !errors.Is(err, impl.ErrScopeLimit) {
		t.Fatalf("scope budget error = %v, want ErrScopeLimit", err)
	}
	scope, ok := g.ScopeState("scope-a")
	if !ok || scope.Status != impl.ScopeActive || scope.CreatedRound != 1 {
		t.Fatalf("ScopeState = %+v/%v, want an active scope created in round 1", scope, ok)
	}
	if err := g.RetireScope("scope-a"); err != nil {
		t.Fatalf("RetireScope failed: %v", err)
	}
	if err := g.RetireScope("scope-a"); err != nil {
		t.Fatalf("repeated retirement failed: %v", err)
	}
	if err := g.RetireScope("scope-missing"); !errors.Is(err, impl.ErrScopeNotFound) {
		t.Fatalf("unknown retirement error = %v, want ErrScopeNotFound", err)
	}
	if scope, ok := g.ScopeState("scope-a"); !ok || scope.Status != impl.ScopeRetired {
		t.Fatalf("ScopeState after retirement = %+v/%v, want retired", scope, ok)
	}
}

func TestIssueCredentialValidation(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	if _, err := g.IssueCredential(" ", "holder-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.IssueCredential("cred-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank holder error = %v, want ErrInvalidRequest", err)
	}
	cred := mustCredential(t, g, "cred-1", "holder-1")
	if cred.KeyGeneration != 1 || cred.IssuedRound != 1 || cred.Status != impl.CredentialPresentable || cred.PresentedScopes != 0 {
		t.Fatalf("credential = %+v, want generation 1, round 1 and presentable", cred)
	}
	if _, err := g.IssueCredential("cred-1", "holder-2"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	if stored, ok := g.CredentialState("cred-1"); !ok || stored.ID != "cred-1" {
		t.Fatalf("CredentialState = %+v/%v, want cred-1", stored, ok)
	}
}

func TestPresentCreatesNullifier(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	nullifier := mustPresent(t, g, "cred-1", "scope-a")
	if nullifier.Value == "" || nullifier.Round != 1 {
		t.Fatalf("nullifier = %+v, want a value registered in round 1", nullifier)
	}
	if nullifier.CredentialID != "cred-1" || nullifier.ScopeID != "scope-a" {
		t.Fatalf("nullifier identity = %+v, want cred-1 in scope-a", nullifier)
	}
	if cred, ok := g.CredentialState("cred-1"); !ok || cred.PresentedScopes != 1 {
		t.Fatalf("credential after presentation = %+v/%v, want one presented scope", cred, ok)
	}
	if stored, ok := g.Presentation("cred-1", "scope-a"); !ok || stored != nullifier {
		t.Fatalf("Presentation = %+v/%v, want %+v", stored, ok, nullifier)
	}
	if stats := g.Stats(); stats.Nullifiers != 1 || stats.Attempts != 1 || stats.Round != 1 {
		t.Fatalf("stats = %+v, want one nullifier, one attempt and round 1", stats)
	}
}

func TestPresentReplayRejected(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	mustPresent(t, g, "cred-1", "scope-a")
	if _, err := g.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrAlreadyPresented) {
		t.Fatalf("replay error = %v, want ErrAlreadyPresented", err)
	}
	if stats := g.Stats(); stats.Nullifiers != 1 || stats.Attempts != 2 {
		t.Fatalf("stats after replay = %+v, want one nullifier and two attempts", stats)
	}
	if cred, ok := g.CredentialState("cred-1"); !ok || cred.PresentedScopes != 1 {
		t.Fatalf("credential after replay = %+v/%v, want one presented scope", cred, ok)
	}
}

func TestPresentUnknownCredentialAndScope(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	if _, err := g.Present("cred-missing", "scope-a"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown credential error = %v, want ErrCredentialNotFound", err)
	}
	mustCredential(t, g, "cred-1", "holder-1")
	if _, err := g.Present("cred-1", "scope-missing"); !errors.Is(err, impl.ErrScopeNotFound) {
		t.Fatalf("unknown scope error = %v, want ErrScopeNotFound", err)
	}
	if stats := g.Stats(); stats.Nullifiers != 0 {
		t.Fatalf("nullifiers after rejected presentations = %d, want 0", stats.Nullifiers)
	}
}

func TestRevokeBlocksPresentation(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	if err := g.RevokeCredential("cred-1"); err != nil {
		t.Fatalf("RevokeCredential failed: %v", err)
	}
	if err := g.RevokeCredential("cred-1"); err != nil {
		t.Fatalf("repeated revocation failed: %v", err)
	}
	if _, err := g.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("revoked presentation error = %v, want ErrCredentialRevoked", err)
	}
	if err := g.RevokeCredential("cred-missing"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown revocation error = %v, want ErrCredentialNotFound", err)
	}
	if cred, ok := g.CredentialState("cred-1"); !ok || cred.Status != impl.CredentialRevoked {
		t.Fatalf("credential = %+v/%v, want revoked", cred, ok)
	}
	if stats := g.Stats(); stats.Revoked != 1 {
		t.Fatalf("revoked count = %d, want 1", stats.Revoked)
	}
}

func TestRotateIssuerKeyAdvancesGeneration(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	generation, err := g.RotateIssuerKey()
	if err != nil || generation != 2 {
		t.Fatalf("RotateIssuerKey = %d/%v, want generation 2", generation, err)
	}
	cred := mustCredential(t, g, "cred-2", "holder-2")
	if cred.KeyGeneration != 2 || cred.IssuedRound != 1 {
		t.Fatalf("credential after rotation = %+v, want key generation 2 in round 1", cred)
	}
	if stats := g.Stats(); stats.KeyGeneration != 2 {
		t.Fatalf("key generation = %d, want 2", stats.KeyGeneration)
	}
}

func TestAdvanceRoundRecordsPresentationRound(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	if round := g.AdvanceRound(); round != 2 {
		t.Fatalf("first advance = %d, want 2", round)
	}
	if round := g.AdvanceRound(); round != 3 {
		t.Fatalf("second advance = %d, want 3", round)
	}
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	nullifier := mustPresent(t, g, "cred-1", "scope-a")
	if nullifier.Round != 3 {
		t.Fatalf("nullifier round = %d, want 3", nullifier.Round)
	}
}

func TestAttemptBudgetPerScope(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{MaxAttemptsPerScope: 2})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	mustCredential(t, g, "cred-2", "holder-2")
	mustPresent(t, g, "cred-1", "scope-a")
	if _, err := g.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrAlreadyPresented) {
		t.Fatalf("second attempt error = %v, want ErrAlreadyPresented", err)
	}
	if _, err := g.Present("cred-2", "scope-a"); !errors.Is(err, impl.ErrAttemptBudget) {
		t.Fatalf("exhausted attempt error = %v, want ErrAttemptBudget", err)
	}
	scope, ok := g.ScopeState("scope-a")
	if !ok || scope.Attempts != 2 {
		t.Fatalf("scope = %+v/%v, want two attempts", scope, ok)
	}
}

func TestNullifierCapPerScope(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{MaxNullifiersPerScope: 1})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	mustCredential(t, g, "cred-2", "holder-2")
	mustPresent(t, g, "cred-1", "scope-a")
	if _, err := g.Present("cred-2", "scope-a"); !errors.Is(err, impl.ErrScopeNullifierLimit) {
		t.Fatalf("nullifier cap error = %v, want ErrScopeNullifierLimit", err)
	}
	if _, err := g.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrAlreadyPresented) {
		t.Fatalf("replay at nullifier cap error = %v, want ErrAlreadyPresented", err)
	}
	scope, ok := g.ScopeState("scope-a")
	if !ok || scope.Nullifiers != 1 {
		t.Fatalf("scope = %+v/%v, want one nullifier", scope, ok)
	}
}

func TestConcurrentPresentationOnlyOnce(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	values := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			nullifier, err := g.Present("cred-1", "scope-a")
			errs <- err
			values <- nullifier.Value
		}()
	}
	wg.Wait()
	close(errs)
	close(values)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrAlreadyPresented) {
			t.Fatalf("concurrent presentation error = %v, want ErrAlreadyPresented", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful presentations = %d, want 1", successes)
	}
	value := ""
	for candidate := range values {
		if candidate == "" {
			continue
		}
		if value == "" {
			value = candidate
		}
		if candidate != value {
			t.Fatalf("nullifier values diverged: %q vs %q", candidate, value)
		}
	}
	if stats := g.Stats(); stats.Nullifiers != 1 {
		t.Fatalf("nullifiers = %d, want 1", stats.Nullifiers)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{MaxAttemptsPerScope: 8, WindowRounds: 5})
	mustScope(t, g, "scope-a")
	mustScope(t, g, "scope-b")
	mustCredential(t, g, "cred-1", "holder-1")
	mustCredential(t, g, "cred-2", "holder-2")
	nullifier := mustPresent(t, g, "cred-1", "scope-a")
	if err := g.RevokeCredential("cred-2"); err != nil {
		t.Fatalf("RevokeCredential failed: %v", err)
	}
	if err := g.RetireScope("scope-b"); err != nil {
		t.Fatalf("RetireScope failed: %v", err)
	}
	g.AdvanceRound()
	g.AdvanceRound()
	if generation, err := g.RotateIssuerKey(); err != nil || generation != 2 {
		t.Fatalf("RotateIssuerKey = %d/%v, want generation 2", generation, err)
	}
	late := mustCredential(t, g, "cred-3", "holder-3")
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newNullifier(impl.NullifierConfig{MaxAttemptsPerScope: 8, WindowRounds: 5})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if stored, ok := restored.Presentation("cred-1", "scope-a"); !ok || stored != nullifier {
		t.Fatalf("restored presentation = %+v/%v, want %+v", stored, ok, nullifier)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if _, err := restored.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrAlreadyPresented) {
		t.Fatalf("replay after restore error = %v, want ErrAlreadyPresented", err)
	}
	if _, err := restored.Present("cred-2", "scope-a"); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("revoked after restore error = %v, want ErrCredentialRevoked", err)
	}
	if cred, ok := restored.CredentialState("cred-3"); !ok || cred.KeyGeneration != late.KeyGeneration || cred.IssuedRound != late.IssuedRound {
		t.Fatalf("restored late credential = %+v/%v, want %+v", cred, ok, late)
	}
	if scope, ok := restored.ScopeState("scope-b"); !ok || scope.Status != impl.ScopeRetired {
		t.Fatalf("restored scope = %+v/%v, want retired", scope, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if cred, ok := g.CredentialState("cred-1"); !ok || cred.PresentedScopes != 0 {
		t.Fatalf("credential after rejected restore = %+v/%v, want unchanged", cred, ok)
	}
	if nullifier := mustPresent(t, g, "cred-1", "scope-a"); nullifier.Value == "" {
		t.Fatal("presentation after rejected restore returned an empty nullifier")
	}
}

func TestStatsCounts(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustScope(t, g, "scope-b")
	mustCredential(t, g, "cred-1", "holder-1")
	mustCredential(t, g, "cred-2", "holder-2")
	mustPresent(t, g, "cred-1", "scope-a")
	if err := g.RevokeCredential("cred-2"); err != nil {
		t.Fatalf("RevokeCredential failed: %v", err)
	}
	if err := g.RetireScope("scope-b"); err != nil {
		t.Fatalf("RetireScope failed: %v", err)
	}
	stats := g.Stats()
	if stats.Scopes != 2 || stats.ActiveScopes != 1 {
		t.Fatalf("scope stats = %+v, want two scopes and one active", stats)
	}
	if stats.Credentials != 2 || stats.Revoked != 1 {
		t.Fatalf("credential stats = %+v, want two credentials and one revoked", stats)
	}
	if stats.Nullifiers != 1 || stats.Attempts != 1 {
		t.Fatalf("presentation stats = %+v, want one nullifier and one attempt", stats)
	}
	if stats.Round != 1 || stats.KeyGeneration != 1 {
		t.Fatalf("round stats = %+v, want round 1 and key generation 1", stats)
	}
	if _, ok := g.ScopeState("scope-missing"); ok {
		t.Fatal("unknown scope unexpectedly found")
	}
}

func TestScopeRetirementPreservesNullifiers(t *testing.T) {
	g := newNullifier(impl.NullifierConfig{})
	mustScope(t, g, "scope-a")
	mustCredential(t, g, "cred-1", "holder-1")
	nullifier := mustPresent(t, g, "cred-1", "scope-a")
	if err := g.RetireScope("scope-a"); err != nil {
		t.Fatalf("RetireScope failed: %v", err)
	}
	if stored, ok := g.Presentation("cred-1", "scope-a"); !ok || stored != nullifier {
		t.Fatalf("presentation after retirement = %+v/%v, want %+v", stored, ok, nullifier)
	}
	if _, err := g.Present("cred-1", "scope-a"); !errors.Is(err, impl.ErrScopeRetired) {
		t.Fatalf("presentation to retired scope error = %v, want ErrScopeRetired", err)
	}
	if stats := g.Stats(); stats.Nullifiers != 1 || stats.ActiveScopes != 0 {
		t.Fatalf("stats = %+v, want one retained nullifier and no active scope", stats)
	}
	if scope, ok := g.ScopeState("scope-a"); !ok || scope.Nullifiers != 1 {
		t.Fatalf("scope = %+v/%v, want one retained nullifier", scope, ok)
	}
}
