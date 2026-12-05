package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-20"
)

func newSignal(max int) *impl.CredentialAcceptanceSignal {
	return impl.NewCredentialAcceptanceSignal(impl.AcceptanceConfig{MaxCredentialsPerParty: max})
}

func mustHandle(t *testing.T, s *impl.CredentialAcceptanceSignal, handle string) {
	t.Helper()
	if err := s.RegisterHandle(handle); err != nil {
		t.Fatalf("RegisterHandle(%q) failed: %v", handle, err)
	}
}

func mustCredential(t *testing.T, s *impl.CredentialAcceptanceSignal, relyingParty, credentialID string) {
	t.Helper()
	if err := s.AddCredential(relyingParty, credentialID); err != nil {
		t.Fatalf("AddCredential(%q, %q) failed: %v", relyingParty, credentialID, err)
	}
}

func acceptanceSignal(handle, relyingParty string, generation int, ids ...string) impl.AcceptanceSignal {
	return impl.AcceptanceSignal{
		UserHandle:    handle,
		RelyingParty:  relyingParty,
		Generation:    generation,
		CredentialIDs: ids,
	}
}

func credentialIDs(creds []impl.AuthenticatorCredential) []string {
	ids := make([]string, 0, len(creds))
	for _, cred := range creds {
		ids = append(ids, cred.CredentialID)
	}
	return ids
}

func TestRegisterHandleValidatesAndRejectsDifferentHandle(t *testing.T) {
	s := newSignal(4)
	if err := s.RegisterHandle(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank handle error = %v, want ErrInvalidRequest", err)
	}
	mustHandle(t, s, "user-1")
	if err := s.RegisterHandle("user-1"); err != nil {
		t.Fatalf("repeated same handle failed: %v", err)
	}
	if err := s.RegisterHandle("user-2"); !errors.Is(err, impl.ErrHandleExists) {
		t.Fatalf("different handle error = %v, want ErrHandleExists", err)
	}
}

func TestAddCredentialRequiresHandleAndFields(t *testing.T) {
	s := newSignal(4)
	if err := s.AddCredential("rp-a", "cred-1"); !errors.Is(err, impl.ErrHandleMissing) {
		t.Fatalf("add before handle error = %v, want ErrHandleMissing", err)
	}
	mustHandle(t, s, "user-1")
	if err := s.AddCredential(" ", "cred-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank relying party error = %v, want ErrInvalidRequest", err)
	}
	if err := s.AddCredential("rp-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
}

func TestAddCredentialRejectsDuplicateAndBudget(t *testing.T) {
	s := newSignal(2)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	if err := s.AddCredential("rp-a", "cred-1"); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	mustCredential(t, s, "rp-b", "cred-1")
	if err := s.AddCredential("rp-a", "cred-3"); !errors.Is(err, impl.ErrCredentialBudget) {
		t.Fatalf("party over budget error = %v, want ErrCredentialBudget", err)
	}
	stats := s.Stats()
	if stats.Credentials != 3 || stats.RelyingParties != 2 {
		t.Fatalf("stats = %+v, want three credentials in two parties", stats)
	}
}

func TestApplySignalValidatesAndRejectsDuplicateIDsAtomically(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	if _, err := s.ApplySignal(acceptanceSignal(" ", "rp-a", 1, "cred-1")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank handle error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ApplySignal(acceptanceSignal("user-1", " ", 1, "cred-1")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank relying party error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 0, "cred-1")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero generation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1", "cred-1")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate ids error = %v, want ErrInvalidRequest", err)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup after rejected signals failed: %v", err)
	}
	if len(kept) != 2 || s.Generation("rp-a") != 0 {
		t.Fatalf("state after rejected signals = %v generation %d, want both credentials and generation 0", credentialIDs(kept), s.Generation("rp-a"))
	}
}

func TestApplySignalRemovesStaleCredentials(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	mustCredential(t, s, "rp-a", "cred-3")
	result, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1", "cred-3"))
	if err != nil {
		t.Fatalf("ApplySignal failed: %v", err)
	}
	if !result.Applied || result.Reason != impl.ReasonApplied || result.Generation != 1 || result.Removed != 1 || result.Kept != 2 {
		t.Fatalf("apply result = %+v, want one removal and two kept", result)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	ids := credentialIDs(kept)
	if len(ids) != 2 || ids[0] != "cred-1" || ids[1] != "cred-3" {
		t.Fatalf("credentials after apply = %v, want [cred-1 cred-3]", ids)
	}
}

func TestApplySignalKeepsOtherRelyingParties(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	mustCredential(t, s, "rp-b", "cred-1")
	mustCredential(t, s, "rp-b", "cred-2")
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1")); err != nil {
		t.Fatalf("ApplySignal failed: %v", err)
	}
	other, err := s.Lookup("rp-b")
	if err != nil {
		t.Fatalf("Lookup other party failed: %v", err)
	}
	if ids := credentialIDs(other); len(ids) != 2 || ids[0] != "cred-1" || ids[1] != "cred-2" {
		t.Fatalf("other party credentials = %v, want both retained", ids)
	}
	stats := s.Stats()
	if stats.Credentials != 3 || stats.RemovedTotal != 1 || stats.AppliedSignals != 1 {
		t.Fatalf("stats = %+v, want three credentials, one removal and one applied signal", stats)
	}
}

func TestApplySignalKeepsListedAndIgnoresUnknownIDs(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	result, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1", "cred-9"))
	if err != nil {
		t.Fatalf("ApplySignal failed: %v", err)
	}
	if !result.Applied || result.Removed != 1 || result.Kept != 1 {
		t.Fatalf("apply result = %+v, want one removal and one kept", result)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if ids := credentialIDs(kept); len(ids) != 1 || ids[0] != "cred-1" {
		t.Fatalf("credentials after apply = %v, want only cred-1", ids)
	}
}

func TestApplySignalRejectsStaleGeneration(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 2, "cred-1")); err != nil {
		t.Fatalf("first ApplySignal failed: %v", err)
	}
	stale, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-2"))
	if err != nil {
		t.Fatalf("stale ApplySignal failed: %v", err)
	}
	if stale.Applied || stale.Reason != impl.ReasonStale || stale.Generation != 2 {
		t.Fatalf("stale result = %+v, want a rejected generation 1 signal", stale)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if ids := credentialIDs(kept); len(ids) != 1 || ids[0] != "cred-1" {
		t.Fatalf("credentials after stale signal = %v, want cred-1 only", ids)
	}
	if generation := s.Generation("rp-a"); generation != 2 {
		t.Fatalf("generation = %d, want 2", generation)
	}
}

func TestApplySignalAdvancesGeneration(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	mustCredential(t, s, "rp-a", "cred-3")
	steps := []struct {
		generation int
		list       []string
	}{
		{1, []string{"cred-1", "cred-2", "cred-3"}},
		{2, []string{"cred-1", "cred-2"}},
		{3, []string{"cred-1"}},
	}
	for _, step := range steps {
		result, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", step.generation, step.list...))
		if err != nil {
			t.Fatalf("ApplySignal generation %d failed: %v", step.generation, err)
		}
		if !result.Applied || result.Generation != step.generation {
			t.Fatalf("generation %d result = %+v, want it applied", step.generation, result)
		}
	}
	if generation := s.Generation("rp-a"); generation != 3 {
		t.Fatalf("generation = %d, want 3", generation)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup failed: %v", err)
	}
	if ids := credentialIDs(kept); len(ids) != 1 || ids[0] != "cred-1" {
		t.Fatalf("credentials after generation 3 = %v, want cred-1", ids)
	}
}

func TestLookupAndGenerationReportLocalState(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	empty, err := s.Lookup("rp-missing")
	if err != nil {
		t.Fatalf("Lookup unknown party failed: %v", err)
	}
	if len(empty) != 0 || s.Generation("rp-missing") != 0 {
		t.Fatalf("unknown party = %v generation %d, want empty and 0", credentialIDs(empty), s.Generation("rp-missing"))
	}
	mustCredential(t, s, "rp-a", "cred-2")
	mustCredential(t, s, "rp-a", "cred-1")
	creds, err := s.Lookup("rp-a")
	if err != nil {
		t.Fatalf("Lookup rp-a failed: %v", err)
	}
	if ids := credentialIDs(creds); len(ids) != 2 || ids[0] != "cred-1" || ids[1] != "cred-2" {
		t.Fatalf("rp-a credentials = %v, want lexical order", ids)
	}
	for _, cred := range creds {
		if cred.UserHandle != "user-1" || cred.RelyingParty != "rp-a" || cred.Protected {
			t.Fatalf("credential record = %+v, want the local unprotected handle", cred)
		}
	}
}

func TestSetProtectionTogglesFlag(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	if err := s.SetProtection("rp-a", "cred-9", true); !errors.Is(err, impl.ErrCredentialUnknown) {
		t.Fatalf("unknown credential protection error = %v, want ErrCredentialUnknown", err)
	}
	if err := s.SetProtection("rp-a", "cred-1", true); err != nil {
		t.Fatalf("SetProtection(true) failed: %v", err)
	}
	creds, err := s.Lookup("rp-a")
	if err != nil || len(creds) != 1 || !creds[0].Protected {
		t.Fatalf("protected credential = %+v/%v, want the flag set", creds, err)
	}
	if stats := s.Stats(); stats.Protected != 1 {
		t.Fatalf("protected count = %d, want 1", stats.Protected)
	}
	if err := s.SetProtection("rp-a", "cred-1", false); err != nil {
		t.Fatalf("SetProtection(false) failed: %v", err)
	}
	creds, err = s.Lookup("rp-a")
	if err != nil || len(creds) != 1 || creds[0].Protected {
		t.Fatalf("unprotected credential = %+v/%v, want the flag cleared", creds, err)
	}
}

func TestStatsSummarizesSignals(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	mustCredential(t, s, "rp-b", "cred-1")
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1")); err != nil {
		t.Fatalf("first ApplySignal failed: %v", err)
	}
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-2")); err != nil {
		t.Fatalf("stale ApplySignal failed: %v", err)
	}
	stats := s.Stats()
	if stats.RelyingParties != 2 || stats.Credentials != 2 || stats.Protected != 0 {
		t.Fatalf("stats = %+v, want two parties and two credentials", stats)
	}
	if stats.AppliedSignals != 1 || stats.StaleSignals != 1 || stats.IgnoredSignals != 0 || stats.RemovedTotal != 1 {
		t.Fatalf("signal stats = %+v, want one applied, one stale and one removal", stats)
	}
}

func TestSnapshotRestorePreservesGenerationAndCredentials(t *testing.T) {
	cfg := impl.AcceptanceConfig{MaxCredentialsPerParty: 4}
	s := impl.NewCredentialAcceptanceSignal(cfg)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	if _, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 2, "cred-1")); err != nil {
		t.Fatalf("ApplySignal failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCredentialAcceptanceSignal(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if generation := restored.Generation("rp-a"); generation != 2 {
		t.Fatalf("restored generation = %d, want 2", generation)
	}
	kept, err := restored.Lookup("rp-a")
	if err != nil || len(kept) != 1 || kept[0].CredentialID != "cred-1" {
		t.Fatalf("restored credentials = %+v/%v, want cred-1 only", kept, err)
	}
	stale, err := restored.ApplySignal(acceptanceSignal("user-1", "rp-a", 2, "cred-2"))
	if err != nil {
		t.Fatalf("restored stale signal failed: %v", err)
	}
	if stale.Applied || stale.Reason != impl.ReasonStale {
		t.Fatalf("restored stale result = %+v, want a stale rejection", stale)
	}
	fresh, err := restored.ApplySignal(acceptanceSignal("user-1", "rp-a", 3, "cred-1"))
	if err != nil {
		t.Fatalf("restored fresh signal failed: %v", err)
	}
	if !fresh.Applied || restored.Generation("rp-a") != 3 {
		t.Fatalf("restored fresh result = %+v generation %d, want generation 3 applied", fresh, restored.Generation("rp-a"))
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	if err := s.Restore([]byte("not-an-acceptance-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil || len(kept) != 1 || kept[0].CredentialID != "cred-1" {
		t.Fatalf("credentials after rejected restore = %+v/%v, want cred-1", kept, err)
	}
	if generation := s.Generation("rp-a"); generation != 0 {
		t.Fatalf("generation after rejected restore = %d, want 0", generation)
	}
}

func TestConcurrentSignalsApplyOnce(t *testing.T) {
	s := newSignal(4)
	mustHandle(t, s, "user-1")
	mustCredential(t, s, "rp-a", "cred-1")
	mustCredential(t, s, "rp-a", "cred-2")
	const workers = 12
	var wg sync.WaitGroup
	results := make(chan impl.SignalResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := s.ApplySignal(acceptanceSignal("user-1", "rp-a", 1, "cred-1"))
			if err != nil {
				errs <- err
				return
			}
			results <- result
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent signal error = %v, want nil", err)
	}
	applied := 0
	stale := 0
	for result := range results {
		switch {
		case result.Applied:
			applied++
		case result.Reason == impl.ReasonStale:
			stale++
		default:
			t.Fatalf("unexpected concurrent result = %+v", result)
		}
	}
	if applied != 1 || stale != workers-1 {
		t.Fatalf("concurrent outcomes = %d applied/%d stale, want 1/%d", applied, stale, workers-1)
	}
	kept, err := s.Lookup("rp-a")
	if err != nil || len(kept) != 1 || kept[0].CredentialID != "cred-1" {
		t.Fatalf("credentials after concurrent signals = %+v/%v, want cred-1", kept, err)
	}
	stats := s.Stats()
	if stats.AppliedSignals != 1 || stats.StaleSignals != workers-1 || stats.RemovedTotal != 1 {
		t.Fatalf("stats after concurrent signals = %+v, want one applied and one removal", stats)
	}
}
