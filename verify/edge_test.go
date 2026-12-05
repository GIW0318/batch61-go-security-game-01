package verify

import (
	"bytes"
	"errors"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-16"
)

func edgeConfig() impl.BudgetConfig {
	return impl.BudgetConfig{AccountWarn: 2, AccountLock: 4, CredentialLock: 2, TenantLock: 6}
}

func TestEdgeSnapshotRoundTripWithAllLocksAndRecovery(t *testing.T) {
	b := impl.NewAuthFailureBudget(edgeConfig())
	b.SetNow(time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC))

	// Drive tenant, account and the first credential into locked states.
	for i := 0; i < 6; i++ {
		cred := "cred-a"
		if i >= 4 {
			cred = "cred-b"
		}
		if _, err := b.RecordFailure("t1", "a1", cred); err != nil {
			t.Fatalf("failure %d: %v", i, err)
		}
	}
	// Recover the account once, then re-lock it so the snapshot contains a
	// recovery count together with active locks.
	if err := b.RecoverAccount("t1", "a1"); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	for i := 0; i < 4; i++ {
		if _, err := b.RecordFailure("t1", "a1", "cred-a"); err != nil {
			t.Fatalf("relock failure %d: %v", i, err)
		}
	}
	fresh := impl.NewAuthFailureBudget(edgeConfig())
	if d, err := fresh.RecordSuccess("t-fresh", "a-fresh", "c-fresh"); err != nil || !d.Allowed {
		t.Fatalf("unknown-credential success on empty budget = %+v, %v", d, err)
	}
	if stats := fresh.Stats(); stats.TotalSuccesses != 1 || stats.Credentials != 0 {
		t.Fatalf("success on unknown triple must not create tracked subjects: %+v", stats)
	}

	wantStats := b.Stats()
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	data2, err := b.Snapshot()
	if err != nil || !bytes.Equal(data, data2) {
		t.Fatalf("snapshots not deterministic: err=%v equal=%v", err, bytes.Equal(data, data2))
	}

	restoredCfg := impl.BudgetConfig{AccountWarn: 99, AccountLock: 99, CredentialLock: 99, TenantLock: 99}
	r := impl.NewAuthFailureBudget(restoredCfg)
	r.SetNow(time.Now())
	if err := r.Restore(data); err != nil {
		t.Fatalf("restore: %v", err)
	}
	if r.Config() != restoredCfg {
		t.Fatalf("Config must stay construction-time, got %+v", r.Config())
	}
	if got := r.Stats(); got != wantStats {
		t.Fatalf("restored stats %+v != source %+v", got, wantStats)
	}
	wantState, ok := b.State("t1", "a1", "cred-a")
	if !ok {
		t.Fatal("source state missing")
	}
	gotState, ok := r.State("t1", "a1", "cred-a")
	if !ok || gotState != wantState {
		t.Fatalf("restored state %+v/%v != %+v", gotState, ok, wantState)
	}
	// Continued failure after restore accumulates on preserved counters.
	d, err := r.RecordFailure("t1", "a1", "cred-a")
	if err != nil {
		t.Fatalf("post-restore failure: %v", err)
	}
	if d.AccountFailures != wantState.AccountFailures+1 ||
		d.CredentialFailures != wantState.CredentialFailures+1 ||
		d.TenantFailures != wantState.TenantFailures+1 {
		t.Fatalf("post-restore counts = %+v, want continuation from %+v", d, wantState)
	}
}

func TestEdgeRestoreUnrecognizedKeepsState(t *testing.T) {
	b := impl.NewAuthFailureBudget(edgeConfig())
	if _, err := b.RecordFailure("t1", "a1", "c1"); err != nil {
		t.Fatal(err)
	}
	for _, payload := range [][]byte{
		nil,
		[]byte{},
		[]byte(`{}`),
		[]byte(`{"kind":"something-else","version":1}`),
		[]byte(`{"kind":"gsb/batch61-go-safety-auth-16/auth-failure-budget","version":42}`),
		[]byte(`{"kind":"gsb/batch61-go-safety-auth-16/auth-failure-budget","version":1,"tenants":[{"id":""}]}`),
		[]byte(`not json at all`),
	} {
		if err := b.Restore(payload); !errors.Is(err, impl.ErrBadSnapshot) {
			t.Fatalf("Restore(%q) err = %v, want ErrBadSnapshot", payload, err)
		}
	}
	state, ok := b.State("t1", "a1", "c1")
	if !ok || state.CredentialFailures != 1 {
		t.Fatalf("state changed after rejected restores: %+v/%v", state, ok)
	}
}

func TestEdgeSuccessRejectedAtAccountAndTenantLayers(t *testing.T) {
	// Account lock via sibling credential; the presented credential itself is clean.
	b := impl.NewAuthFailureBudget(impl.BudgetConfig{AccountWarn: 10, AccountLock: 4, CredentialLock: 10, TenantLock: 100})
	for i := 0; i < 4; i++ {
		if _, err := b.RecordFailure("t1", "a1", "c-bad"); err != nil {
			t.Fatal(err)
		}
	}
	before, _ := b.State("t1", "a1", "c-clean")
	if _, err := b.RecordSuccess("t1", "a1", "c-clean"); !errors.Is(err, impl.ErrAccountLocked) {
		t.Fatalf("clean credential success under locked account err = %v, want ErrAccountLocked", err)
	}
	after, _ := b.State("t1", "a1", "c-bad")
	if after.AccountFailures != 4 || after.CredentialFailures != 4 {
		t.Fatalf("state mutated by rejected success: %+v", after)
	}
	if before.CredentialFailures != 0 {
		t.Fatalf("clean credential should stay untracked-zero, got %+v", before)
	}

	// Tenant throttle blocks success even for a brand-new credential.
	b2 := impl.NewAuthFailureBudget(impl.BudgetConfig{AccountWarn: 100, AccountLock: 100, CredentialLock: 100, TenantLock: 2})
	if _, err := b2.RecordFailure("t9", "a9", "c9"); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.RecordFailure("t9", "a8", "c8"); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.RecordSuccess("t9", "a7", "c7"); !errors.Is(err, impl.ErrTenantThrottled) {
		t.Fatalf("success under throttled tenant err = %v, want ErrTenantThrottled", err)
	}
	if stats := b2.Stats(); stats.ThrottledTenants != 1 || stats.TotalSuccesses != 0 {
		t.Fatalf("unexpected stats after rejected tenant success: %+v", stats)
	}
}

func TestEdgeRecoverIsolationAndValidation(t *testing.T) {
	b := impl.NewAuthFailureBudget(edgeConfig())
	for _, cred := range []string{"c1", "c2"} {
		for i := 0; i < 2; i++ {
			if _, err := b.RecordFailure("t1", "a1", cred); err != nil {
				t.Fatal(err)
			}
		}
	}
	tenantBefore := b.Stats()
	_ = tenantBefore
	st, _ := b.State("t1", "a1", "c1")
	tenantFailuresBefore := st.TenantFailures
	if tenantFailuresBefore != 4 {
		t.Fatalf("tenant failures before recovery = %d, want 4", tenantFailuresBefore)
	}
	if err := b.RecoverAccount("", "a1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank tenant recovery err = %v, want ErrInvalidRequest", err)
	}
	if err := b.RecoverAccount("t1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank account recovery err = %v, want ErrInvalidRequest", err)
	}
	if err := b.RecoverAccount("t1", "a1"); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	if err := b.RecoverAccount("t1", "a1"); !errors.Is(err, impl.ErrRecoveryNotNeeded) {
		t.Fatalf("second recovery err = %v, want ErrRecoveryNotNeeded", err)
	}
	for _, cred := range []string{"c1", "c2"} {
		got, ok := b.State("t1", "a1", cred)
		if !ok || got.AccountFailures != 0 || got.CredentialFailures != 0 || got.AccountLocked || got.CredentialLocked || got.Stage != impl.StageClear {
			t.Fatalf("credential %s after recovery = %+v/%v", cred, got, ok)
		}
		if got.TenantFailures != tenantFailuresBefore {
			t.Fatalf("tenant count changed by recovery: %d -> %d", tenantFailuresBefore, got.TenantFailures)
		}
	}
	stats := b.Stats()
	if stats.RecoveredAccounts != 1 || stats.LockedAccounts != 0 || stats.Tenants != 1 || stats.Accounts != 1 || stats.Credentials != 2 {
		t.Fatalf("stats after isolation recovery = %+v", stats)
	}
}

func TestEdgeEvaluateUnknownDoesNotTrack(t *testing.T) {
	b := impl.NewAuthFailureBudget(edgeConfig())
	d, err := b.Evaluate("t-unknown", "a-unknown", "c-unknown")
	if err != nil || !d.Allowed || d.Reason != impl.ReasonAllowed {
		t.Fatalf("unknown evaluate = %+v, %v", d, err)
	}
	if _, ok := b.State("t-unknown", "a-unknown", "c-unknown"); ok {
		t.Fatal("State must not report an unknown credential")
	}
	if stats := b.Stats(); stats.Tenants != 0 || stats.Accounts != 0 || stats.Credentials != 0 {
		t.Fatalf("unknown subjects leaked into stats: %+v", stats)
	}
}

func TestEdgeRepeatedFailuresAfterLockKeepCountsAndStage(t *testing.T) {
	b := impl.NewAuthFailureBudget(edgeConfig())
	for i := 0; i < 4; i++ {
		if _, err := b.RecordFailure("t1", "a1", "c1"); err != nil {
			t.Fatalf("failure %d: %v", i+1, err)
		}
	}
	for i := 0; i < 5; i++ {
		d, err := b.RecordFailure("t1", "a1", "c1")
		if err != nil {
			t.Fatalf("post-lock failure %d returned error: %v", i, err)
		}
		if d.Stage != impl.StageAccountLocked || d.Allowed {
			t.Fatalf("post-lock decision %+v not locked", d)
		}
	}
	st, ok := b.State("t1", "a1", "c1")
	if !ok || st.AccountFailures != 9 || st.CredentialFailures != 9 || st.TenantFailures != 9 {
		t.Fatalf("counts after repeated locked failures = %+v/%v, want 9/9/9", st, ok)
	}
}
