package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-16"
)

var budgetNow = time.Date(2026, 11, 2, 9, 15, 0, 0, time.UTC)

func newBudget(cfg impl.BudgetConfig) *impl.AuthFailureBudget {
	b := impl.NewAuthFailureBudget(cfg)
	b.SetNow(budgetNow)
	return b
}

func defaultBudgetConfig() impl.BudgetConfig {
	return impl.BudgetConfig{AccountWarn: 2, AccountLock: 4, CredentialLock: 2, TenantLock: 6}
}

func mustFailure(t *testing.T, b *impl.AuthFailureBudget, tenantID, accountID, credentialID string) impl.Decision {
	t.Helper()
	decision, err := b.RecordFailure(tenantID, accountID, credentialID)
	if err != nil {
		t.Fatalf("RecordFailure(%q, %q, %q) failed: %v", tenantID, accountID, credentialID, err)
	}
	return decision
}

func TestRecordFailureRejectsBlankIdentifiers(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	if _, err := b.RecordFailure("", "account-1", "credential-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank tenant error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.RecordFailure("tenant-1", " ", "credential-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank account error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.RecordFailure("tenant-1", "account-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.RecordSuccess("tenant-1", "account-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank success credential error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Evaluate("", "account-1", "credential-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank evaluate tenant error = %v, want ErrInvalidRequest", err)
	}
	stats := b.Stats()
	if stats.TotalFailures != 0 || stats.Tenants != 0 || stats.Accounts != 0 {
		t.Fatalf("stats after rejected input = %+v, want empty budget", stats)
	}
}

func TestRecordFailureCountsAllThreeLayers(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok {
		t.Fatal("State missed the credential after one failure")
	}
	if state.AccountFailures != 1 || state.CredentialFailures != 1 || state.TenantFailures != 1 {
		t.Fatalf("state counts = %+v, want one failure in every layer", state)
	}
	if !state.LastFailureAt.Equal(budgetNow) {
		t.Fatalf("last failure at = %v, want %v", state.LastFailureAt, budgetNow)
	}
	stats := b.Stats()
	if stats.TotalFailures != 1 || stats.Tenants != 1 || stats.Accounts != 1 || stats.Credentials != 1 {
		t.Fatalf("stats = %+v, want one tracked tenant, account and credential", stats)
	}
}

func TestAccountStageWarnsThenLocks(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || state.Stage != impl.StageWarn || state.AccountLocked {
		t.Fatalf("state after warn threshold = %+v/%v, want warning stage", state, ok)
	}
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	state, ok = b.State("tenant-1", "account-1", "credential-1")
	if !ok || state.Stage != impl.StageAccountLocked || !state.AccountLocked {
		t.Fatalf("state after lock threshold = %+v/%v, want account locked", state, ok)
	}
	if stats := b.Stats(); stats.LockedAccounts != 1 {
		t.Fatalf("locked accounts = %d, want 1", stats.LockedAccounts)
	}
}

func TestCredentialLockDoesNotLockOtherCredentials(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 10, CredentialLock: 2, TenantLock: 10})
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	locked, err := b.Evaluate("tenant-1", "account-1", "credential-1")
	if err != nil {
		t.Fatalf("Evaluate locked credential failed: %v", err)
	}
	if locked.Allowed || locked.Reason != impl.ReasonCredentialLocked {
		t.Fatalf("locked decision = %+v, want credential lock reason", locked)
	}
	other, err := b.Evaluate("tenant-1", "account-1", "credential-2")
	if err != nil {
		t.Fatalf("Evaluate other credential failed: %v", err)
	}
	if !other.Allowed || other.Reason != impl.ReasonAllowed {
		t.Fatalf("other credential decision = %+v, want allowed", other)
	}
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || !state.CredentialLocked || state.AccountLocked {
		t.Fatalf("state of locked credential = %+v/%v, want only credential lock", state, ok)
	}
}

func TestTenantThrottleCoversAllAccounts(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 50, CredentialLock: 50, TenantLock: 3})
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-2", "credential-2")
	decision := mustFailure(t, b, "tenant-1", "account-3", "credential-3")
	if decision.Allowed || decision.Reason != impl.ReasonTenantThrottled {
		t.Fatalf("decision at tenant threshold = %+v, want tenant throttle", decision)
	}
	blocked, err := b.Evaluate("tenant-1", "account-4", "credential-4")
	if err != nil {
		t.Fatalf("Evaluate throttled tenant failed: %v", err)
	}
	if blocked.Allowed || blocked.Reason != impl.ReasonTenantThrottled {
		t.Fatalf("throttled decision = %+v, want tenant throttle", blocked)
	}
	if stats := b.Stats(); stats.ThrottledTenants != 1 {
		t.Fatalf("throttled tenants = %d, want 1", stats.ThrottledTenants)
	}
}

func TestSuccessClearsOnlyCurrentCredential(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 20, CredentialLock: 10, TenantLock: 20})
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	decision, err := b.RecordSuccess("tenant-1", "account-1", "credential-1")
	if err != nil {
		t.Fatalf("RecordSuccess failed: %v", err)
	}
	if !decision.Allowed || decision.Reason != impl.ReasonAllowed {
		t.Fatalf("success decision = %+v, want allowed", decision)
	}
	cleared, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || cleared.CredentialFailures != 0 {
		t.Fatalf("current credential = %+v/%v, want a cleared count", cleared, ok)
	}
	if cleared.AccountFailures != 4 || cleared.TenantFailures != 4 {
		t.Fatalf("outer layers after success = %+v, want account and tenant counts preserved", cleared)
	}
	other, ok := b.State("tenant-1", "account-1", "credential-2")
	if !ok || other.CredentialFailures != 2 {
		t.Fatalf("other credential = %+v/%v, want its two failures retained", other, ok)
	}
}

func TestSuccessRejectedForLockedCredential(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 20, CredentialLock: 2, TenantLock: 20})
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	if _, err := b.RecordSuccess("tenant-1", "account-1", "credential-1"); !errors.Is(err, impl.ErrCredentialLocked) {
		t.Fatalf("success on locked credential error = %v, want ErrCredentialLocked", err)
	}
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || state.CredentialFailures != 2 {
		t.Fatalf("state after rejected success = %+v/%v, want two failures retained", state, ok)
	}
}

func TestRecoverAccountReleasesAccountLock(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	if err := b.RecoverAccount("tenant-1", "account-1"); err != nil {
		t.Fatalf("RecoverAccount failed: %v", err)
	}
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok {
		t.Fatal("State missed the recovered credential")
	}
	if state.Stage != impl.StageClear || state.AccountLocked || state.AccountFailures != 0 || state.CredentialFailures != 0 {
		t.Fatalf("recovered state = %+v, want cleared account and credential counters", state)
	}
	stats := b.Stats()
	if stats.LockedAccounts != 0 || stats.RecoveredAccounts != 1 {
		t.Fatalf("stats after recovery = %+v, want no locked account and one recovery", stats)
	}
}

func TestRecoverAccountRequiresLockedAccount(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	if err := b.RecoverAccount("tenant-1", "account-1"); !errors.Is(err, impl.ErrRecoveryNotNeeded) {
		t.Fatalf("recovery of unknown account error = %v, want ErrRecoveryNotNeeded", err)
	}
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	if err := b.RecoverAccount("tenant-1", "account-1"); !errors.Is(err, impl.ErrRecoveryNotNeeded) {
		t.Fatalf("recovery of unlocked account error = %v, want ErrRecoveryNotNeeded", err)
	}
}

func TestEvaluateReportsLockReasons(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 20, CredentialLock: 2, TenantLock: 20})
	clear, err := b.Evaluate("tenant-1", "account-1", "credential-1")
	if err != nil {
		t.Fatalf("Evaluate clear subject failed: %v", err)
	}
	if !clear.Allowed || clear.Reason != impl.ReasonAllowed {
		t.Fatalf("clear decision = %+v, want allowed", clear)
	}
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	locked, err := b.Evaluate("tenant-1", "account-1", "credential-1")
	if err != nil {
		t.Fatalf("Evaluate locked subject failed: %v", err)
	}
	if locked.Allowed || locked.Reason != impl.ReasonCredentialLocked {
		t.Fatalf("locked decision = %+v, want credential lock", locked)
	}
	other, err := b.Evaluate("tenant-1", "account-1", "credential-2")
	if err != nil {
		t.Fatalf("Evaluate sibling credential failed: %v", err)
	}
	if !other.Allowed || other.Reason != impl.ReasonAllowed {
		t.Fatalf("sibling decision = %+v, want allowed", other)
	}
}

func TestStatsSummarizesBudgetState(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 20, CredentialLock: 10, TenantLock: 20})
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	mustFailure(t, b, "tenant-1", "account-2", "credential-3")
	mustFailure(t, b, "tenant-2", "account-3", "credential-4")
	stats := b.Stats()
	if stats.Tenants != 2 || stats.Accounts != 3 || stats.Credentials != 4 || stats.TotalFailures != 4 {
		t.Fatalf("stats = %+v, want two tenants, three accounts, four credentials and four failures", stats)
	}
	if stats.LockedAccounts != 0 || stats.LockedCredentials != 0 || stats.ThrottledTenants != 0 {
		t.Fatalf("unexpected locks in stats = %+v", stats)
	}
}

func TestSnapshotRestorePreservesCounters(t *testing.T) {
	cfg := defaultBudgetConfig()
	b := newBudget(cfg)
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("Snapshot returned an empty payload")
	}
	restored := impl.NewAuthFailureBudget(cfg)
	restored.SetNow(budgetNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	before, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok {
		t.Fatal("State missed the source credential")
	}
	after, ok := restored.State("tenant-1", "account-1", "credential-1")
	if !ok || after.AccountFailures != 3 || after.CredentialFailures != 3 || after.TenantFailures != 3 {
		t.Fatalf("restored state = %+v/%v, want the three stored failures", after, ok)
	}
	if !after.LastFailureAt.Equal(before.LastFailureAt) {
		t.Fatalf("restored last failure at = %v, want %v", after.LastFailureAt, before.LastFailureAt)
	}
	mustFailure(t, restored, "tenant-1", "account-1", "credential-1")
	locked, ok := restored.State("tenant-1", "account-1", "credential-1")
	if !ok || !locked.AccountLocked || locked.AccountFailures != 4 {
		t.Fatalf("state after post-restore failure = %+v/%v, want the fourth failure to lock", locked, ok)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newBudget(defaultBudgetConfig())
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	if err := b.Restore([]byte("not-a-budget-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || state.CredentialFailures != 1 {
		t.Fatalf("state after rejected restore = %+v/%v, want the original failure", state, ok)
	}
}

func TestConcurrentFailuresCountEveryFailure(t *testing.T) {
	b := newBudget(impl.BudgetConfig{AccountWarn: 1000, AccountLock: 1000, CredentialLock: 1000, TenantLock: 1000})
	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.RecordFailure("tenant-1", "account-1", "credential-1")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent failure error = %v, want nil", err)
		}
	}
	state, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok {
		t.Fatal("State missed the concurrently failed credential")
	}
	if state.AccountFailures != workers || state.CredentialFailures != workers || state.TenantFailures != workers {
		t.Fatalf("concurrent counts = %+v, want %d in every layer", state, workers)
	}
}

func TestConfigAndClockRecordObservationTime(t *testing.T) {
	cfg := impl.BudgetConfig{AccountWarn: 3, AccountLock: 7, CredentialLock: 5, TenantLock: 9}
	b := impl.NewAuthFailureBudget(cfg)
	if b.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", b.Config(), cfg)
	}
	b.SetNow(budgetNow)
	mustFailure(t, b, "tenant-1", "account-1", "credential-1")
	first, ok := b.State("tenant-1", "account-1", "credential-1")
	if !ok || !first.LastFailureAt.Equal(budgetNow) {
		t.Fatalf("first observation = %+v/%v, want %v", first, ok, budgetNow)
	}
	later := budgetNow.Add(30 * time.Minute)
	b.SetNow(later)
	mustFailure(t, b, "tenant-1", "account-1", "credential-2")
	second, ok := b.State("tenant-1", "account-1", "credential-2")
	if !ok || !second.LastFailureAt.Equal(later) {
		t.Fatalf("second observation = %+v/%v, want %v", second, ok, later)
	}
}
