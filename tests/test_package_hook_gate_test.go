package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-08"
)

var hookNow = time.Date(2026, 9, 14, 10, 0, 0, 0, time.UTC)

func newGate(maxDuration time.Duration, maxOutput int) *impl.PackageHookGate {
	g := impl.NewPackageHookGate(impl.HookGateConfig{
		TempRoot:       "/tmp/hook-temp",
		MaxDuration:    maxDuration,
		MaxOutputBytes: maxOutput,
	})
	g.SetNow(hookNow)
	return g
}

func testPackage(digest string) impl.PackageID {
	return impl.PackageID{
		Name:    "pkg-a",
		Version: "1.0.0",
		Digest:  digest,
		RootDir: "/srv/packages/pkg-a",
	}
}

func testScript() impl.HookScript {
	return impl.HookScript{
		Fingerprint: "fp-1",
		WorkDir:     "/tmp/hook-temp/work",
		DeclaredEnv: map[string]string{"MODE": "install"},
		Env:         map[string]string{"MODE": "install"},
		WritePaths:  []string{"/tmp/hook-temp/work/out.log"},
		Duration:    time.Second,
		Output:      "ok",
	}
}

func mustBeginInstall(t *testing.T, g *impl.PackageHookGate, pkg impl.PackageID, fingerprint string) impl.PackageState {
	t.Helper()
	state, err := g.BeginInstall(pkg, fingerprint)
	if err != nil {
		t.Fatalf("BeginInstall(%q) failed: %v", pkg.Name, err)
	}
	return state
}

func mustApproveHook(t *testing.T, g *impl.PackageHookGate, pkg impl.PackageID) impl.Approval {
	t.Helper()
	approval, err := g.ApproveHook(pkg, "secops", time.Hour)
	if err != nil {
		t.Fatalf("ApproveHook(%q) failed: %v", pkg.Name, err)
	}
	return approval
}

func mustRunHook(t *testing.T, g *impl.PackageHookGate, pkg impl.PackageID, script impl.HookScript) impl.HookRun {
	t.Helper()
	run, err := g.RunHook(pkg, script)
	if err != nil {
		t.Fatalf("RunHook(%q) failed: %v", pkg.Name, err)
	}
	return run
}

func TestBeginInstallValidatesAndRegisters(t *testing.T) {
	g := newGate(2*time.Second, 16)
	if _, err := g.BeginInstall(impl.PackageID{}, "fp-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank package error = %v, want ErrInvalidRequest", err)
	}
	pkg := testPackage("sha256:aaa")
	if _, err := g.BeginInstall(pkg, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank fingerprint error = %v, want ErrInvalidRequest", err)
	}
	state := mustBeginInstall(t, g, pkg, "fp-1")
	if state.State != "pending" || state.ScriptFingerprint != "fp-1" || state.HookRan {
		t.Fatalf("package state = %+v, want a pending hook with fingerprint fp-1", state)
	}
	if state.Package.Digest != pkg.Digest || state.Package.RootDir != pkg.RootDir {
		t.Fatalf("package identity = %+v, want the registered digest and root", state.Package)
	}
	if again := mustBeginInstall(t, g, pkg, "fp-1"); again.State != "pending" {
		t.Fatalf("idempotent begin state = %+v, want pending", again)
	}
	changed := pkg
	changed.Digest = "sha256:bbb"
	if _, err := g.BeginInstall(changed, "fp-1"); !errors.Is(err, impl.ErrPackageExists) {
		t.Fatalf("changed digest error = %v, want ErrPackageExists", err)
	}
	if _, ok := g.LookupPackage(changed); ok {
		t.Fatal("LookupPackage reported an unregistered digest")
	}
	stats := g.Stats()
	if stats.Packages != 1 || stats.Pending != 1 || stats.Approved != 0 {
		t.Fatalf("stats = %+v, want one pending package", stats)
	}
}

func TestApproveHookRequiresPackageAndBindsRecord(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	if _, err := g.ApproveHook(pkg, "secops", time.Hour); !errors.Is(err, impl.ErrPackageNotFound) {
		t.Fatalf("approval before registration error = %v, want ErrPackageNotFound", err)
	}
	mustBeginInstall(t, g, pkg, "fp-1")
	if _, err := g.ApproveHook(pkg, " ", time.Hour); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank approver error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.ApproveHook(pkg, "secops", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidRequest", err)
	}
	approval := mustApproveHook(t, g, pkg)
	if approval.PackageName != "pkg-a" || approval.PackageVersion != "1.0.0" {
		t.Fatalf("approval package = %+v, want pkg-a at 1.0.0", approval)
	}
	if approval.Digest != pkg.Digest || approval.Fingerprint != "fp-1" {
		t.Fatalf("approval binding = %+v, want digest sha256:aaa and fingerprint fp-1", approval)
	}
	if approval.Approver != "secops" || approval.Revoked {
		t.Fatalf("approval record = %+v, want secops and not revoked", approval)
	}
	if !approval.IssuedAt.Equal(hookNow) || !approval.ExpiresAt.Equal(hookNow.Add(time.Hour)) {
		t.Fatalf("approval times = %v/%v, want now and one hour later", approval.IssuedAt, approval.ExpiresAt)
	}
	if _, err := g.ApproveHook(pkg, "secops", time.Hour); !errors.Is(err, impl.ErrAlreadyApproved) {
		t.Fatalf("duplicate approval error = %v, want ErrAlreadyApproved", err)
	}
	if state, ok := g.LookupPackage(pkg); !ok || state.State != "approved" {
		t.Fatalf("package state after approval = %+v/%v, want approved", state, ok)
	}
	if got, ok := g.LookupApproval(pkg); !ok || got.Digest != pkg.Digest {
		t.Fatalf("LookupApproval = %+v/%v, want the recorded approval", got, ok)
	}
	if stats := g.Stats(); stats.Approved != 1 || stats.Pending != 0 {
		t.Fatalf("stats after approval = %+v, want one approved package", stats)
	}
}

func TestRunHookRequiresApproval(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	if _, err := g.RunHook(pkg, testScript()); !errors.Is(err, impl.ErrApprovalRequired) {
		t.Fatalf("run without approval error = %v, want ErrApprovalRequired", err)
	}
	if state, ok := g.LookupPackage(pkg); !ok || state.HookRan {
		t.Fatalf("package after rejected run = %+v/%v, want hook not run", state, ok)
	}
	if stats := g.Stats(); stats.HookRuns != 0 {
		t.Fatalf("hook runs = %d, want 0", stats.HookRuns)
	}
}

func TestRunHookSucceedsWithinSandbox(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	run := mustRunHook(t, g, pkg, testScript())
	if !run.Success || run.Output != "ok" || run.Duration != time.Second {
		t.Fatalf("hook run = %+v, want a successful one second run", run)
	}
	if run.PackageName != "pkg-a" || run.PackageVersion != "1.0.0" {
		t.Fatalf("hook run package = %+v, want pkg-a at 1.0.0", run)
	}
	state, ok := g.LookupPackage(pkg)
	if !ok || !state.HookRan || state.State != "approved" {
		t.Fatalf("package after successful run = %+v/%v, want approved with the hook run", state, ok)
	}
	if stats := g.Stats(); stats.HookRuns != 1 || stats.HookFailures != 0 {
		t.Fatalf("stats = %+v, want one run and no failure", stats)
	}
}

func TestRunHookRejectsExpiredApproval(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	g.SetNow(hookNow.Add(time.Hour))
	if _, err := g.RunHook(pkg, testScript()); !errors.Is(err, impl.ErrApprovalExpired) {
		t.Fatalf("expired approval error = %v, want ErrApprovalExpired", err)
	}
	if stats := g.Stats(); stats.ExpiredApprovals != 1 || stats.HookRuns != 0 {
		t.Fatalf("stats after expiry = %+v, want one expired approval and no run", stats)
	}
	g.SetNow(hookNow.Add(59 * time.Minute))
	if _, err := g.RunHook(pkg, testScript()); err != nil {
		t.Fatalf("run before expiry failed: %v", err)
	}
}

func TestRunHookRejectsDigestChange(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	changed := pkg
	changed.Digest = "sha256:bbb"
	if _, err := g.RunHook(changed, testScript()); !errors.Is(err, impl.ErrDigestMismatch) {
		t.Fatalf("digest change error = %v, want ErrDigestMismatch", err)
	}
	if state, ok := g.LookupPackage(pkg); !ok || state.HookRan {
		t.Fatalf("package after digest mismatch = %+v/%v, want hook not run", state, ok)
	}
}

func TestRunHookRejectsScriptFingerprintMismatch(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()
	script.Fingerprint = "fp-2"
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrScriptMismatch) {
		t.Fatalf("script fingerprint error = %v, want ErrScriptMismatch", err)
	}
	script.Fingerprint = "fp-1"
	if _, err := g.RunHook(pkg, script); err != nil {
		t.Fatalf("run with the registered fingerprint failed: %v", err)
	}
}

func TestRunHookRejectsNetwork(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()
	script.Network = true
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrSandboxViolation) {
		t.Fatalf("network request error = %v, want ErrSandboxViolation", err)
	}
	if stats := g.Stats(); stats.HookFailures != 1 || stats.HookRuns != 0 {
		t.Fatalf("stats after network rejection = %+v, want one failure", stats)
	}
}

func TestRunHookRejectsWriteOutsideTempRoot(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()
	script.WritePaths = []string{"/etc/passwd"}
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrSandboxViolation) {
		t.Fatalf("outside write error = %v, want ErrSandboxViolation", err)
	}
	if state, ok := g.LookupPackage(pkg); !ok || state.HookRan {
		t.Fatalf("package after outside write = %+v/%v, want hook not run", state, ok)
	}
}

func TestRunHookRejectsEnvMismatch(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()
	script.Env = map[string]string{"MODE": "production"}
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrEnvMismatch) {
		t.Fatalf("environment mismatch error = %v, want ErrEnvMismatch", err)
	}
	script.Env = map[string]string{"MODE": "install", "EXTRA": "1"}
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrEnvMismatch) {
		t.Fatalf("extra environment error = %v, want ErrEnvMismatch", err)
	}
}

func TestRunHookRejectsDurationAndOutputBudget(t *testing.T) {
	g := newGate(2*time.Second, 8)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()
	script.Duration = 3 * time.Second
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("duration budget error = %v, want ErrBudgetExceeded", err)
	}
	script.Duration = time.Second
	script.Output = "0123456789"
	if _, err := g.RunHook(pkg, script); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("output budget error = %v, want ErrBudgetExceeded", err)
	}
	script.Output = "ok"
	if _, err := g.RunHook(pkg, script); err != nil {
		t.Fatalf("run within budget failed: %v", err)
	}
	if stats := g.Stats(); stats.HookFailures != 2 || stats.HookRuns != 1 {
		t.Fatalf("stats = %+v, want two failures and one run", stats)
	}
}

func TestCompleteInstallRequiresSuccessfulHook(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	if err := g.CompleteInstall(pkg); !errors.Is(err, impl.ErrHookNotRun) {
		t.Fatalf("complete before hook error = %v, want ErrHookNotRun", err)
	}
	mustRunHook(t, g, pkg, testScript())
	if err := g.CompleteInstall(pkg); err != nil {
		t.Fatalf("CompleteInstall failed: %v", err)
	}
	state, ok := g.LookupPackage(pkg)
	if !ok || state.State != "installed" {
		t.Fatalf("installed package = %+v/%v, want installed", state, ok)
	}
	if err := g.CompleteInstall(pkg); !errors.Is(err, impl.ErrPackageInstalled) {
		t.Fatalf("second complete error = %v, want ErrPackageInstalled", err)
	}
	if _, err := g.RunHook(pkg, testScript()); !errors.Is(err, impl.ErrPackageInstalled) {
		t.Fatalf("run after install error = %v, want ErrPackageInstalled", err)
	}
}

func TestRevokeApprovalBlocksRun(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	if err := g.RevokeApproval(pkg); err != nil {
		t.Fatalf("RevokeApproval failed: %v", err)
	}
	if _, err := g.RunHook(pkg, testScript()); !errors.Is(err, impl.ErrApprovalRevoked) {
		t.Fatalf("run after revocation error = %v, want ErrApprovalRevoked", err)
	}
	if approval, ok := g.LookupApproval(pkg); !ok || !approval.Revoked {
		t.Fatalf("approval after revocation = %+v/%v, want revoked", approval, ok)
	}
	if err := g.RevokeApproval(pkg); !errors.Is(err, impl.ErrApprovalNotFound) {
		t.Fatalf("second revocation error = %v, want ErrApprovalNotFound", err)
	}
}

func TestConcurrentRunHookOnlyOneSucceeds(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	mustApproveHook(t, g, pkg)
	script := testScript()

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.RunHook(pkg, script)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrHookAlreadyRan) {
			t.Fatalf("concurrent run error = %v, want nil or ErrHookAlreadyRan", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful concurrent runs = %d, want 1", successes)
	}
	if stats := g.Stats(); stats.HookRuns != 1 {
		t.Fatalf("hook runs = %d, want 1", stats.HookRuns)
	}
	state, ok := g.LookupPackage(pkg)
	if !ok || !state.HookRan {
		t.Fatalf("package after concurrent runs = %+v/%v, want hook run", state, ok)
	}
}

func TestSnapshotRestorePreservesGate(t *testing.T) {
	g := newGate(2*time.Second, 16)
	pkg := testPackage("sha256:aaa")
	mustBeginInstall(t, g, pkg, "fp-1")
	approval := mustApproveHook(t, g, pkg)
	mustRunHook(t, g, pkg, testScript())
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGate(2*time.Second, 16)
	restored.SetNow(hookNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	state, ok := restored.LookupPackage(pkg)
	if !ok || state.State != "approved" || !state.HookRan {
		t.Fatalf("restored package = %+v/%v, want approved with the hook run", state, ok)
	}
	got, ok := restored.LookupApproval(pkg)
	if !ok || !got.ExpiresAt.Equal(approval.ExpiresAt) || got.Revoked {
		t.Fatalf("restored approval = %+v/%v, want the original expiry", got, ok)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if _, err := restored.RunHook(pkg, testScript()); !errors.Is(err, impl.ErrHookAlreadyRan) {
		t.Fatalf("run after restore error = %v, want ErrHookAlreadyRan", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.CompleteInstall(pkg); err != nil {
		t.Fatalf("CompleteInstall after restore failed: %v", err)
	}
}
