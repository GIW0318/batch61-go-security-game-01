package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-19"
)

var exchangeNow = time.Date(2026, 7, 3, 11, 0, 0, 0, time.UTC)

func newBroker(max int) *impl.CredentialExchangeBroker {
	b := impl.NewCredentialExchangeBroker(impl.ExchangeConfig{MaxCredentialsPerManager: max})
	b.SetNow(exchangeNow)
	return b
}

func mustManager(t *testing.T, b *impl.CredentialExchangeBroker, managerID string) {
	t.Helper()
	if err := b.RegisterManager(managerID); err != nil {
		t.Fatalf("RegisterManager(%q) failed: %v", managerID, err)
	}
}

func addCredential(t *testing.T, b *impl.CredentialExchangeBroker, managerID, relyingParty, credentialID, material string, backup, protected bool) {
	t.Helper()
	err := b.AddCredential(managerID, impl.CredentialRecord{
		CredentialID:   credentialID,
		RelyingParty:   relyingParty,
		Material:       material,
		BackupEligible: backup,
		Protected:      protected,
	})
	if err != nil {
		t.Fatalf("AddCredential(%q, %q, %q) failed: %v", managerID, relyingParty, credentialID, err)
	}
}

func mustExport(t *testing.T, b *impl.CredentialExchangeBroker, sourceID, targetID string) impl.ExchangePackage {
	t.Helper()
	pkg, err := b.BeginExport(sourceID, targetID)
	if err != nil {
		t.Fatalf("BeginExport(%q, %q) failed: %v", sourceID, targetID, err)
	}
	return pkg
}

func confirmAll(t *testing.T, b *impl.CredentialExchangeBroker, pkg impl.ExchangePackage) {
	t.Helper()
	for _, item := range pkg.Items {
		if err := b.ConfirmExport(pkg.ID, item.CredentialID, item.RelyingParty); err != nil {
			t.Fatalf("ConfirmExport(%q, %q, %q) failed: %v", pkg.ID, item.CredentialID, item.RelyingParty, err)
		}
	}
}

func TestRegisterManagerValidatesAndRejectsDuplicates(t *testing.T) {
	b := newBroker(4)
	if err := b.RegisterManager(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank manager error = %v, want ErrInvalidRequest", err)
	}
	mustManager(t, b, "manager-a")
	if err := b.RegisterManager("manager-a"); !errors.Is(err, impl.ErrManagerExists) {
		t.Fatalf("duplicate manager error = %v, want ErrManagerExists", err)
	}
}

func TestAddCredentialRequiresKnownManagerAndFields(t *testing.T) {
	b := newBroker(4)
	err := b.AddCredential("manager-missing", impl.CredentialRecord{CredentialID: "cred-1", RelyingParty: "rp-a", Material: "m"})
	if !errors.Is(err, impl.ErrManagerUnknown) {
		t.Fatalf("unknown manager error = %v, want ErrManagerUnknown", err)
	}
	mustManager(t, b, "manager-a")
	if err := b.AddCredential("manager-a", impl.CredentialRecord{CredentialID: "cred-1", RelyingParty: " ", Material: "m"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank relying party error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AddCredential("manager-a", impl.CredentialRecord{CredentialID: " ", RelyingParty: "rp-a", Material: "m"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AddCredential("manager-a", impl.CredentialRecord{CredentialID: "cred-1", RelyingParty: "rp-a", Material: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank material error = %v, want ErrInvalidRequest", err)
	}
}

func TestAddCredentialRejectsDuplicateAndBudget(t *testing.T) {
	b := newBroker(3)
	mustManager(t, b, "manager-a")
	addCredential(t, b, "manager-a", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "manager-a", "rp-b", "cred-2", "m2", true, false)
	if err := b.AddCredential("manager-a", impl.CredentialRecord{CredentialID: "cred-1", RelyingParty: "rp-a", Material: "m1", BackupEligible: true}); !errors.Is(err, impl.ErrCredentialExists) {
		t.Fatalf("duplicate credential error = %v, want ErrCredentialExists", err)
	}
	addCredential(t, b, "manager-a", "rp-c", "cred-3", "m3", true, false)
	if err := b.AddCredential("manager-a", impl.CredentialRecord{CredentialID: "cred-4", RelyingParty: "rp-d", Material: "m4", BackupEligible: true}); !errors.Is(err, impl.ErrCredentialBudget) {
		t.Fatalf("credential over budget error = %v, want ErrCredentialBudget", err)
	}
}

func TestBeginExportRequiresKnownDistinctManagers(t *testing.T) {
	b := newBroker(4)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	if _, err := b.BeginExport("source-missing", "target"); !errors.Is(err, impl.ErrManagerUnknown) {
		t.Fatalf("unknown source error = %v, want ErrManagerUnknown", err)
	}
	if _, err := b.BeginExport("source", "target-missing"); !errors.Is(err, impl.ErrManagerUnknown) {
		t.Fatalf("unknown target error = %v, want ErrManagerUnknown", err)
	}
	if _, err := b.BeginExport("source", "source"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("same manager error = %v, want ErrInvalidRequest", err)
	}
	mustManager(t, b, "empty")
	if _, err := b.BeginExport("empty", "target"); !errors.Is(err, impl.ErrNothingToExport) {
		t.Fatalf("empty source error = %v, want ErrNothingToExport", err)
	}
}

func TestBeginExportCollectsEligibleCredentialsSorted(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-b", "cred-2", "m2", true, false)
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "source", "rp-c", "cred-3", "m3", false, false)
	addCredential(t, b, "source", "rp-d", "cred-4", "m4", true, false)
	if err := b.AddCredential("source", impl.CredentialRecord{CredentialID: "cred-5", RelyingParty: "rp-e", Material: "m5", BackupEligible: true, Revoked: true}); err != nil {
		t.Fatalf("AddCredential revoked record failed: %v", err)
	}
	pkg := mustExport(t, b, "source", "target")
	if pkg.ID == "" || pkg.SourceID != "source" || pkg.TargetID != "target" || pkg.Sealed || pkg.Imported {
		t.Fatalf("package = %+v, want an open package bound to source and target", pkg)
	}
	if len(pkg.Items) != 2 {
		t.Fatalf("export items = %+v, want only the two eligible records", pkg.Items)
	}
	if pkg.Items[0].RelyingParty != "rp-a" || pkg.Items[0].CredentialID != "cred-1" || pkg.Items[1].RelyingParty != "rp-b" || pkg.Items[1].CredentialID != "cred-2" {
		t.Fatalf("export item order = %+v, want rp-a/cred-1 before rp-b/cred-2", pkg.Items)
	}
	if pkg.Items[0].Confirmed || pkg.Items[1].Confirmed {
		t.Fatalf("fresh items = %+v, want unconfirmed", pkg.Items)
	}
	if !pkg.CreatedAt.Equal(exchangeNow) {
		t.Fatalf("package created at = %v, want %v", pkg.CreatedAt, exchangeNow)
	}
	stored, ok := b.InspectPackage(pkg.ID)
	if !ok || len(stored.Items) != 2 || stored.SourceID != "source" {
		t.Fatalf("InspectPackage = %+v/%v, want the stored package", stored, ok)
	}
}

func TestConfirmExportIsIdempotentAndValidates(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	if err := b.ConfirmExport("exchange-missing", "cred-1", "rp-a"); !errors.Is(err, impl.ErrExchangeUnknown) {
		t.Fatalf("unknown exchange error = %v, want ErrExchangeUnknown", err)
	}
	if err := b.ConfirmExport(pkg.ID, "cred-missing", "rp-a"); !errors.Is(err, impl.ErrExportItemUnknown) {
		t.Fatalf("unknown item error = %v, want ErrExportItemUnknown", err)
	}
	if err := b.ConfirmExport(pkg.ID, "cred-1", "rp-a"); err != nil {
		t.Fatalf("first confirmation failed: %v", err)
	}
	if err := b.ConfirmExport(pkg.ID, "cred-1", "rp-a"); err != nil {
		t.Fatalf("repeated confirmation failed: %v", err)
	}
	stored, ok := b.InspectPackage(pkg.ID)
	if !ok || len(stored.Items) != 1 || !stored.Items[0].Confirmed || stored.Sealed {
		t.Fatalf("package after confirmation = %+v/%v, want one confirmed unsealed item", stored, ok)
	}
}

func TestSealExchangeRequiresAllConfirmed(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "source", "rp-b", "cred-2", "m2", true, false)
	pkg := mustExport(t, b, "source", "target")
	if err := b.SealExchange(pkg.ID); !errors.Is(err, impl.ErrExportIncomplete) {
		t.Fatalf("seal before confirmations error = %v, want ErrExportIncomplete", err)
	}
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	stored, ok := b.InspectPackage(pkg.ID)
	if !ok || !stored.Sealed || stored.Imported {
		t.Fatalf("sealed package = %+v/%v, want sealed and not imported", stored, ok)
	}
	if err := b.SealExchange(pkg.ID); !errors.Is(err, impl.ErrExchangeUsed) {
		t.Fatalf("second seal error = %v, want ErrExchangeUsed", err)
	}
}

func TestImportRequiresSealedAndBoundTarget(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	mustManager(t, b, "other")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	if _, err := b.Import(pkg.ID, "target"); !errors.Is(err, impl.ErrExchangeNotSealed) {
		t.Fatalf("import before seal error = %v, want ErrExchangeNotSealed", err)
	}
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	if _, err := b.Import(pkg.ID, "other"); !errors.Is(err, impl.ErrIdentityMismatch) {
		t.Fatalf("foreign target error = %v, want ErrIdentityMismatch", err)
	}
	result, err := b.Import(pkg.ID, "target")
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if result.Added != 1 || result.Skipped != 0 || result.SourceRevoked {
		t.Fatalf("import result = %+v, want one added record and no source revoke", result)
	}
}

func TestImportDedupesIdenticalCredentials(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "target", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	result, err := b.Import(pkg.ID, "target")
	if err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if result.Added != 0 || result.Skipped != 1 {
		t.Fatalf("dedupe result = %+v, want one skipped and none added", result)
	}
	stats := b.Stats()
	if stats.Credentials != 2 {
		t.Fatalf("credentials after dedupe = %d, want the source and target copies only", stats.Credentials)
	}
	if stored, ok := b.InspectPackage(pkg.ID); !ok || !stored.Imported {
		t.Fatalf("package after dedupe import = %+v/%v, want imported", stored, ok)
	}
}

func TestImportConflictRollsBackWholePackage(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "source", "rp-b", "cred-1", "m2", true, false)
	addCredential(t, b, "target", "rp-b", "cred-1", "m-different", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	if _, err := b.Import(pkg.ID, "target"); !errors.Is(err, impl.ErrCredentialConflict) {
		t.Fatalf("conflicting import error = %v, want ErrCredentialConflict", err)
	}
	stats := b.Stats()
	if stats.Credentials != 3 {
		t.Fatalf("credentials after rollback = %d, want the two source and one target records", stats.Credentials)
	}
	if _, ok := b.LookupCredential("target", "rp-a", "cred-1"); ok {
		t.Fatal("rollback left a newly added target record behind")
	}
	if stored, ok := b.InspectPackage(pkg.ID); !ok || stored.Imported {
		t.Fatalf("package after conflict = %+v/%v, want it unimported", stored, ok)
	}
	source, ok := b.LookupCredential("source", "rp-a", "cred-1")
	if !ok || source.Revoked {
		t.Fatalf("source after conflict = %+v/%v, want it available", source, ok)
	}
}

func TestConcurrentImportAppliesOnce(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	const workers = 12
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.Import(pkg.ID, "target")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	used := 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrExchangeUsed):
			used++
		default:
			t.Fatalf("concurrent import error = %v, want nil or ErrExchangeUsed", err)
		}
	}
	if success != 1 || used != workers-1 {
		t.Fatalf("concurrent import outcomes = %d success/%d used, want 1/%d", success, used, workers-1)
	}
	if _, ok := b.LookupCredential("target", "rp-a", "cred-1"); !ok {
		t.Fatal("the single successful import did not add the target record")
	}
	if stats := b.Stats(); stats.Imported != 1 || stats.Exchanges != 1 {
		t.Fatalf("stats after concurrent import = %+v, want one imported exchange", stats)
	}
}

func TestRevokeSourceMarksSourceCredentials(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	if _, err := b.Import(pkg.ID, "target"); err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	if err := b.RevokeSource(pkg.ID); err != nil {
		t.Fatalf("RevokeSource failed: %v", err)
	}
	source, ok := b.LookupCredential("source", "rp-a", "cred-1")
	if !ok || !source.Revoked {
		t.Fatalf("source after revoke = %+v/%v, want it revoked", source, ok)
	}
	if stats := b.Stats(); stats.Revoked != 1 {
		t.Fatalf("revoked count = %d, want 1", stats.Revoked)
	}
}

func TestStatsSummarizesExchange(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	addCredential(t, b, "source", "rp-b", "cred-2", "m2", true, false)
	addCredential(t, b, "target", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	if _, err := b.Import(pkg.ID, "target"); err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	stats := b.Stats()
	if stats.Managers != 2 || stats.Credentials != 4 || stats.Exchanges != 1 {
		t.Fatalf("stats = %+v, want two managers, four credentials and one exchange", stats)
	}
	if stats.Sealed != 1 || stats.Imported != 1 || stats.TotalAdded != 1 || stats.TotalSkipped != 1 {
		t.Fatalf("import counters = %+v, want one sealed, one imported, one added and one skipped", stats)
	}
}

func TestSnapshotRestorePreservesPackages(t *testing.T) {
	cfg := impl.ExchangeConfig{MaxCredentialsPerManager: 8}
	b := impl.NewCredentialExchangeBroker(cfg)
	b.SetNow(exchangeNow)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	confirmAll(t, b, pkg)
	if err := b.SealExchange(pkg.ID); err != nil {
		t.Fatalf("SealExchange failed: %v", err)
	}
	if _, err := b.Import(pkg.ID, "target"); err != nil {
		t.Fatalf("Import failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCredentialExchangeBroker(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	stored, ok := restored.InspectPackage(pkg.ID)
	if !ok || !stored.Sealed || !stored.Imported {
		t.Fatalf("restored package = %+v/%v, want sealed and imported", stored, ok)
	}
	if _, ok := restored.LookupCredential("target", "rp-a", "cred-1"); !ok {
		t.Fatal("restored broker lost the imported target credential")
	}
	if _, err := restored.Import(pkg.ID, "target"); !errors.Is(err, impl.ErrExchangeUsed) {
		t.Fatalf("re-import after restore error = %v, want ErrExchangeUsed", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newBroker(8)
	mustManager(t, b, "source")
	mustManager(t, b, "target")
	addCredential(t, b, "source", "rp-a", "cred-1", "m1", true, false)
	pkg := mustExport(t, b, "source", "target")
	if err := b.Restore([]byte("not-an-exchange-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := b.LookupCredential("source", "rp-a", "cred-1"); !ok {
		t.Fatal("source credential disappeared after rejected restore")
	}
	if stored, ok := b.InspectPackage(pkg.ID); !ok || stored.Sealed {
		t.Fatalf("package after rejected restore = %+v/%v, want the original open package", stored, ok)
	}
}
