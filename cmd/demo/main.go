// Command demo runs a fixed-input scenario against AuthFailureBudget and prints
// the three-layer comparison tables requested by the task. It only uses the
// standard library and the module itself.
package main

import (
	"errors"
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	budget "gsb/batch61-go-safety-auth-16"
)

const (
	tenantAlpha  = "tenant-alpha"
	accountMain  = "acct-1001"
	credWeb      = "cred-web"
	credCLI      = "cred-cli"
	credFresh    = "cred-fresh"
	accountOther = "acct-1002"
	credMobile   = "cred-mobile"
)

func stageName(stage budget.LockStage) string {
	switch stage {
	case budget.StageWarn:
		return "warn"
	case budget.StageAccountLocked:
		return "locked"
	default:
		return "clear"
	}
}

func reasonName(d budget.Decision) string {
	if d.Allowed {
		return "allowed"
	}
	return d.Reason
}

func must(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "unexpected error: %v\n", err)
		os.Exit(1)
	}
}

func main() {
	clock := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)

	// Scenario 1: default thresholds AccountWarn=2 AccountLock=4
	// CredentialLock=2 TenantLock=6.
	cfg := budget.BudgetConfig{AccountWarn: 2, AccountLock: 4, CredentialLock: 2, TenantLock: 6}
	b := budget.NewAuthFailureBudget(cfg)
	b.SetNow(clock)

	type step struct {
		n        int
		entry    string
		decision budget.Decision
	}
	var steps []step

	fail := func(tenantID, accountID, credentialID, entry string) {
		clock = clock.Add(time.Minute)
		b.SetNow(clock)
		d, err := b.RecordFailure(tenantID, accountID, credentialID)
		must(err)
		steps = append(steps, step{n: len(steps) + 1, entry: entry, decision: d})
	}

	// The same account fails through two login entries; a second account then
	// pushes the shared tenant counter to its threshold.
	fail(tenantAlpha, accountMain, credWeb, "acct-1001/cred-web (Web 入口)") // 1
	fail(tenantAlpha, accountMain, credWeb, "acct-1001/cred-web (Web 入口)") // 2: cred-web locks, account warns
	fail(tenantAlpha, accountMain, credCLI, "acct-1001/cred-cli (CLI 入口)") // 3
	fail(tenantAlpha, accountMain, credCLI, "acct-1001/cred-cli (CLI 入口)") // 4: cred-cli locks, account locks
	fail(tenantAlpha, accountMain, credWeb, "acct-1001/cred-web (Web 入口)") // 5: repeated failure after lock keeps counting

	// Bug-2 regression check: the account is locked while the tenant is not yet
	// throttled. A correct password on a never-failed fresh entry must still be
	// rejected and must not create any new tracked credential.
	clock = clock.Add(time.Minute)
	b.SetNow(clock)
	accountSuccess, accountSuccessErr := b.RecordSuccess(tenantAlpha, accountMain, credFresh)
	credentialsDuringBlock := b.Stats().Credentials

	fail(tenantAlpha, accountOther, credMobile, "acct-1002/cred-mobile (移动端)") // 6: tenant reaches 6

	// Tenant-layer bypass check after the tenant is throttled.
	tenantSuccess, tenantSuccessErr := b.RecordSuccess(tenantAlpha, accountOther, credMobile)

	fmt.Println("== 1. 连续失败后三层计数对照 (cfg: AccountWarn=2 AccountLock=4 CredentialLock=2 TenantLock=6) ==")
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "步骤\t失败入口\t本凭据计数\t账号计数\t租户计数\t账号阶段\t判定原因")
	for _, s := range steps {
		fmt.Fprintf(w, "%d\t%s\t%d\t%d\t%d\t%s\t%s\n",
			s.n, s.entry,
			s.decision.CredentialFailures, s.decision.AccountFailures, s.decision.TenantFailures,
			stageName(s.decision.Stage), reasonName(s.decision))
	}
	w.Flush()

	fmt.Println()
	fmt.Println("== 2. 锁定/限速后用正确口令尝试成功认证 (必须失败且状态不变) ==")
	fmt.Printf("账号锁定后新入口成功: decision={allowed=%v reason=%s} err=%v (errors.Is ErrAccountLocked=%v); 已跟踪凭据数=%d (仍为 2, 未新建)\n",
		accountSuccess.Allowed, accountSuccess.Reason, accountSuccessErr,
		errors.Is(accountSuccessErr, budget.ErrAccountLocked), credentialsDuringBlock)
	stWeb, _ := b.State(tenantAlpha, accountMain, credWeb)
	fmt.Printf("拒绝后 acct-1001/cred-web 状态: credFailures=%d accountFailures=%d tenantFailures=%d stage=%s accountLocked=%v credLocked=%v\n",
		stWeb.CredentialFailures, stWeb.AccountFailures, stWeb.TenantFailures,
		stageName(stWeb.Stage), stWeb.AccountLocked, stWeb.CredentialLocked)
	fmt.Printf("租户限速后成功尝试: decision={allowed=%v reason=%s} err=%v (errors.Is ErrTenantThrottled=%v)\n",
		tenantSuccess.Allowed, tenantSuccess.Reason, tenantSuccessErr,
		errors.Is(tenantSuccessErr, budget.ErrTenantThrottled))

	fmt.Println()
	fmt.Println("== 3. 账号恢复前后租户计数差异 (RecoverAccount 只清账号与名下凭据) ==")
	beforeWeb, _ := b.State(tenantAlpha, accountMain, credWeb)
	beforeCLI, _ := b.State(tenantAlpha, accountMain, credCLI)
	beforeStats := b.Stats()
	fmt.Printf("恢复前: account=%s stage=%s accountFailures=%d locked=%v | cred-web=%d(locked=%v) cred-cli=%d(locked=%v) | tenantFailures=%d throttled=%v\n",
		accountMain, stageName(beforeWeb.Stage), beforeWeb.AccountFailures, beforeWeb.AccountLocked,
		beforeWeb.CredentialFailures, beforeWeb.CredentialLocked,
		beforeCLI.CredentialFailures, beforeCLI.CredentialLocked,
		beforeWeb.TenantFailures, beforeStats.ThrottledTenants == 1)
	must(b.RecoverAccount(tenantAlpha, accountMain))
	afterWeb, _ := b.State(tenantAlpha, accountMain, credWeb)
	afterCLI, _ := b.State(tenantAlpha, accountMain, credCLI)
	afterStats := b.Stats()
	fmt.Printf("恢复后: account=%s stage=%s accountFailures=%d locked=%v | cred-web=%d(locked=%v) cred-cli=%d(locked=%v) | tenantFailures=%d throttled=%v\n",
		accountMain, stageName(afterWeb.Stage), afterWeb.AccountFailures, afterWeb.AccountLocked,
		afterWeb.CredentialFailures, afterWeb.CredentialLocked,
		afterCLI.CredentialFailures, afterCLI.CredentialLocked,
		afterWeb.TenantFailures, afterStats.ThrottledTenants == 1)
	fmt.Printf("差异对照: 账号计数 %d -> %d (Δ=%d); 名下凭据计数 web %d->%d / cli %d->%d; 租户计数 %d -> %d (Δ=%d); RecoveredAccounts %d -> %d; LockedAccounts %d -> %d\n",
		beforeWeb.AccountFailures, afterWeb.AccountFailures, afterWeb.AccountFailures-beforeWeb.AccountFailures,
		beforeWeb.CredentialFailures, afterWeb.CredentialFailures,
		beforeCLI.CredentialFailures, afterCLI.CredentialFailures,
		beforeWeb.TenantFailures, afterWeb.TenantFailures, afterWeb.TenantFailures-beforeWeb.TenantFailures,
		beforeStats.RecoveredAccounts, afterStats.RecoveredAccounts,
		beforeStats.LockedAccounts, afterStats.LockedAccounts)
	if err := b.RecoverAccount(tenantAlpha, accountMain); !errors.Is(err, budget.ErrRecoveryNotNeeded) {
		fmt.Fprintf(os.Stderr, "second recovery error = %v, want ErrRecoveryNotNeeded\n", err)
		os.Exit(1)
	}
	fmt.Println("再次 RecoverAccount -> ErrRecoveryNotNeeded (未锁定账号不重复恢复)")

	// Post-recovery failure keeps accumulating on the untouched tenant budget.
	clock = clock.Add(time.Minute)
	b.SetNow(clock)
	dPost, err := b.RecordFailure(tenantAlpha, accountMain, credWeb)
	must(err)
	fmt.Printf("恢复后继续失败 1 次: cred-web=%d account=%d tenant=%d stage=%s reason=%s (租户在原 %d 上继续累加, 未归零)\n",
		dPost.CredentialFailures, dPost.AccountFailures, dPost.TenantFailures,
		stageName(dPost.Stage), dPost.Reason, beforeWeb.TenantFailures)

	fmt.Println()
	fmt.Println("== 4. 成功认证只清当前凭据: 同账号其他凭据计数快照 ==")
	cfg2 := budget.BudgetConfig{AccountWarn: 10, AccountLock: 20, CredentialLock: 10, TenantLock: 20}
	b2 := budget.NewAuthFailureBudget(cfg2)
	base := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	b2.SetNow(base)
	const (
		tenantBeta  = "tenant-beta"
		accountSolo = "acct-2002"
		credMain    = "cred-main"
		credBackup  = "cred-backup"
	)
	for i := 0; i < 2; i++ {
		base = base.Add(time.Minute)
		b2.SetNow(base)
		_, err := b2.RecordFailure(tenantBeta, accountSolo, credMain)
		must(err)
	}
	for i := 0; i < 2; i++ {
		base = base.Add(time.Minute)
		b2.SetNow(base)
		_, err := b2.RecordFailure(tenantBeta, accountSolo, credBackup)
		must(err)
	}
	succ, err := b2.RecordSuccess(tenantBeta, accountSolo, credMain)
	must(err)
	fmt.Printf("RecordSuccess(%s/%s/%s) -> allowed=%v reason=%s\n",
		tenantBeta, accountSolo, credMain, succ.Allowed, succ.Reason)
	sm, _ := b2.State(tenantBeta, accountSolo, credMain)
	sb, _ := b2.State(tenantBeta, accountSolo, credBackup)
	st2 := b2.Stats()
	w2 := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w2, "凭据快照\t凭据失败数\t凭据锁定\t账号失败数\t账号阶段\t账号锁定\t租户失败数")
	fmt.Fprintf(w2, "%s (认证成功入口)\t%d\t%v\t%d\t%s\t%v\t%d\n",
		credMain, sm.CredentialFailures, sm.CredentialLocked, sm.AccountFailures,
		stageName(sm.Stage), sm.AccountLocked, sm.TenantFailures)
	fmt.Fprintf(w2, "%s (同账号其他凭据)\t%d\t%v\t%d\t%s\t%v\t%d\n",
		credBackup, sb.CredentialFailures, sb.CredentialLocked, sb.AccountFailures,
		stageName(sb.Stage), sb.AccountLocked, sb.TenantFailures)
	w2.Flush()
	fmt.Printf("Stats: tenants=%d accounts=%d credentials=%d lockedAccounts=%d lockedCredentials=%d throttledTenants=%d recovered=%d totalFailures=%d totalSuccesses=%d\n",
		st2.Tenants, st2.Accounts, st2.Credentials, st2.LockedAccounts, st2.LockedCredentials,
		st2.ThrottledTenants, st2.RecoveredAccounts, st2.TotalFailures, st2.TotalSuccesses)

	fmt.Println()
	fmt.Println("== 5. 快照往返一致性抽查 ==")
	data, err := b.Snapshot()
	must(err)
	restored := budget.NewAuthFailureBudget(cfg)
	restored.SetNow(clock.Add(time.Hour))
	must(restored.Restore(data))
	fmt.Printf("snapshot bytes=%d; Stats equal after restore=%v; Config preserved=%+v\n",
		len(data), restored.Stats() == b.Stats(), restored.Config())
}
