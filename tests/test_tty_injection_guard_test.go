package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-07"
)

var ttyNow = time.Date(2026, 11, 3, 9, 15, 0, 0, time.UTC)

func newTtyGuard(max int) *impl.TtyInjectionGuard {
	g := impl.NewTtyInjectionGuard(impl.TtyConfig{MaxBudget: max})
	g.SetNow(ttyNow)
	return g
}

func mustTtySession(t *testing.T, g *impl.TtyInjectionGuard, sessionID, leaderPID string) {
	t.Helper()
	if err := g.CreateSession(sessionID, leaderPID); err != nil {
		t.Fatalf("CreateSession(%q, %q) failed: %v", sessionID, leaderPID, err)
	}
}

func mustTtyTerminal(t *testing.T, g *impl.TtyInjectionGuard, terminalID string, budget int) {
	t.Helper()
	if err := g.CreateTerminal(terminalID, budget); err != nil {
		t.Fatalf("CreateTerminal(%q, %d) failed: %v", terminalID, budget, err)
	}
}

func mustTtyAttach(t *testing.T, g *impl.TtyInjectionGuard, sessionID, terminalID string) {
	t.Helper()
	if err := g.AttachTerminal(sessionID, terminalID); err != nil {
		t.Fatalf("AttachTerminal(%q, %q) failed: %v", sessionID, terminalID, err)
	}
}

func mustTtyForeground(t *testing.T, g *impl.TtyInjectionGuard, terminalID, sessionID, groupID string) {
	t.Helper()
	if err := g.SetForegroundGroup(terminalID, sessionID, groupID); err != nil {
		t.Fatalf("SetForegroundGroup(%q, %q, %q) failed: %v", terminalID, sessionID, groupID, err)
	}
}

func mustTtyInject(t *testing.T, g *impl.TtyInjectionGuard, terminalID, sessionID, groupID string) impl.InjectionReceipt {
	t.Helper()
	receipt, err := g.Inject(terminalID, sessionID, groupID, "payload")
	if err != nil {
		t.Fatalf("Inject(%q, %q, %q) failed: %v", terminalID, sessionID, groupID, err)
	}
	return receipt
}

func TestCreateSessionValidatesAndRejectsDuplicates(t *testing.T) {
	g := newTtyGuard(4)
	if err := g.CreateSession(" ", "pid-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateSession("sess-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank leader error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateSession("sess-a", "pid-1"); err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if err := g.CreateSession("sess-a", "pid-2"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if err := g.EndSession("sess-ghost"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown end session error = %v, want ErrSessionNotFound", err)
	}
}

func TestCreateTerminalValidatesBudgetAndDuplicates(t *testing.T) {
	g := newTtyGuard(4)
	if err := g.CreateTerminal(" ", 2); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank terminal error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateTerminal("tty-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero budget error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateTerminal("tty-1", -3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative budget error = %v, want ErrInvalidRequest", err)
	}
	mustTtyTerminal(t, g, "tty-1", 2)
	if err := g.CreateTerminal("tty-1", 3); !errors.Is(err, impl.ErrTerminalExists) {
		t.Fatalf("duplicate terminal error = %v, want ErrTerminalExists", err)
	}
	info, ok := g.TerminalState("tty-1")
	if !ok || info.Budget != 2 || info.Remaining != 2 || info.OwnerSession != "" {
		t.Fatalf("terminal state = %+v/%v, want an unowned terminal with budget 2", info, ok)
	}
}

func TestAttachTerminalRequiresUnownedTerminalAndOnePerSession(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 5)
	mustTtyTerminal(t, g, "tty-2", 5)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	info, ok := g.TerminalState("tty-1")
	if !ok || info.OwnerSession != "sess-a" || info.Generation != 1 || info.ForegroundGroup != "" {
		t.Fatalf("attached terminal = %+v/%v, want sess-a generation 1 without foreground", info, ok)
	}
	if err := g.AttachTerminal("sess-a", "tty-1"); err != nil {
		t.Fatalf("idempotent attach failed: %v", err)
	}
	if err := g.AttachTerminal("sess-a", "tty-2"); !errors.Is(err, impl.ErrSessionHasTerminal) {
		t.Fatalf("second terminal attach error = %v, want ErrSessionHasTerminal", err)
	}
	if err := g.AttachTerminal("sess-b", "tty-1"); !errors.Is(err, impl.ErrTerminalOwned) {
		t.Fatalf("attach owned terminal error = %v, want ErrTerminalOwned", err)
	}
	if err := g.AttachTerminal("sess-ghost", "tty-2"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("unknown attach session error = %v, want ErrSessionNotFound", err)
	}
	if err := g.AttachTerminal("sess-b", "tty-ghost"); !errors.Is(err, impl.ErrTerminalNotFound) {
		t.Fatalf("unknown attach terminal error = %v, want ErrTerminalNotFound", err)
	}
}

func TestSetForegroundGroupRequiresOwnership(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 5)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	if err := g.SetForegroundGroup("tty-ghost", "sess-a", "grp-1"); !errors.Is(err, impl.ErrTerminalNotFound) {
		t.Fatalf("unknown terminal foreground error = %v, want ErrTerminalNotFound", err)
	}
	if err := g.SetForegroundGroup("tty-1", "sess-b", "grp-1"); !errors.Is(err, impl.ErrNotOwner) {
		t.Fatalf("non-owner foreground error = %v, want ErrNotOwner", err)
	}
	if err := g.SetForegroundGroup("tty-1", "sess-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank group error = %v, want ErrInvalidRequest", err)
	}
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	info, ok := g.TerminalState("tty-1")
	if !ok || info.ForegroundGroup != "grp-1" {
		t.Fatalf("terminal after foreground switch = %+v/%v, want grp-1", info, ok)
	}
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-2")
	info, _ = g.TerminalState("tty-1")
	if info.ForegroundGroup != "grp-2" {
		t.Fatalf("foreground group = %q, want grp-2", info.ForegroundGroup)
	}
}

func TestInjectRequiresOwnershipSessionAndPayload(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 4)
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", "x"); !errors.Is(err, impl.ErrTerminalUnowned) {
		t.Fatalf("unowned inject error = %v, want ErrTerminalUnowned", err)
	}
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	if _, err := g.Inject("tty-1", "sess-b", "grp-1", "x"); !errors.Is(err, impl.ErrNotOwner) {
		t.Fatalf("wrong session inject error = %v, want ErrNotOwner", err)
	}
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank payload inject error = %v, want ErrInvalidRequest", err)
	}
	receipt := mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	if receipt.Seq != 1 || receipt.Remaining != 3 || !receipt.At.Equal(ttyNow) {
		t.Fatalf("receipt = %+v, want seq 1 and remaining 3", receipt)
	}
}

func TestInjectConsumesBudgetUntilExhausted(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtyTerminal(t, g, "tty-1", 2)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	first := mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	second := mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	if first.Seq != 1 || first.Remaining != 1 || second.Seq != 2 || second.Remaining != 0 {
		t.Fatalf("receipts = %+v/%+v, want (1,1) then (2,0)", first, second)
	}
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", "x"); !errors.Is(err, impl.ErrBudgetExhausted) {
		t.Fatalf("exhausted inject error = %v, want ErrBudgetExhausted", err)
	}
	remaining, ok := g.RemainingBudget("tty-1")
	if !ok || remaining != 0 {
		t.Fatalf("remaining budget = %d/%v, want 0", remaining, ok)
	}
	stats := g.Stats()
	if stats.Injections != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two injections and one rejection", stats)
	}
}

func TestForegroundSwitchDrivesNextInjection(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtyTerminal(t, g, "tty-1", 3)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-2")
	if err := g.SetForegroundGroup("tty-1", "sess-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank switch error = %v, want ErrInvalidRequest", err)
	}
	info, _ := g.TerminalState("tty-1")
	if info.ForegroundGroup != "grp-2" {
		t.Fatalf("foreground after rejected switch = %q, want grp-2", info.ForegroundGroup)
	}
	receipt := mustTtyInject(t, g, "tty-1", "sess-a", "grp-2")
	if receipt.Seq != 2 || receipt.Remaining != 1 {
		t.Fatalf("receipt after switch = %+v, want seq 2 and remaining 1", receipt)
	}
}

func TestDetachTerminalMakesItUnowned(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 3)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	if err := g.DetachTerminal("sess-a"); err != nil {
		t.Fatalf("DetachTerminal failed: %v", err)
	}
	info, ok := g.TerminalState("tty-1")
	if !ok || info.OwnerSession != "" || info.ForegroundGroup != "" || info.Remaining != 2 || info.Generation != 2 {
		t.Fatalf("detached terminal = %+v/%v, want unowned generation 2 with remaining 2", info, ok)
	}
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", "x"); !errors.Is(err, impl.ErrTerminalUnowned) {
		t.Fatalf("inject after detach error = %v, want ErrTerminalUnowned", err)
	}
	if err := g.DetachTerminal("sess-a"); !errors.Is(err, impl.ErrNoTerminal) {
		t.Fatalf("second detach error = %v, want ErrNoTerminal", err)
	}
	mustTtyAttach(t, g, "sess-b", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-b", "grp-2")
	receipt := mustTtyInject(t, g, "tty-1", "sess-b", "grp-2")
	if receipt.Seq != 2 || receipt.Remaining != 1 {
		t.Fatalf("receipt after reattach = %+v, want seq 2 and remaining 1", receipt)
	}
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", "x"); !errors.Is(err, impl.ErrNotOwner) {
		t.Fatalf("old owner inject error = %v, want ErrNotOwner", err)
	}
}

func TestStatsCountSessionsTerminalsAndOwnership(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 4)
	mustTtyTerminal(t, g, "tty-2", 4)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	stats := g.Stats()
	if stats.Sessions != 2 || stats.Terminals != 2 || stats.Owned != 1 || stats.Injections != 1 {
		t.Fatalf("stats = %+v, want two sessions, two terminals, one owned and one injection", stats)
	}
}

func TestBudgetSurvivesDetachAndReattach(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 5)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	if err := g.DetachTerminal("sess-a"); err != nil {
		t.Fatalf("DetachTerminal failed: %v", err)
	}
	mustTtyAttach(t, g, "sess-b", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-b", "grp-2")
	remaining, ok := g.RemainingBudget("tty-1")
	if !ok || remaining != 3 {
		t.Fatalf("remaining after reattach = %d/%v, want 3", remaining, ok)
	}
	receipt := mustTtyInject(t, g, "tty-1", "sess-b", "grp-2")
	if receipt.Seq != 3 || receipt.Remaining != 2 {
		t.Fatalf("receipt after reattach = %+v, want seq 3 and remaining 2", receipt)
	}
}

func TestConfigBudgetClampsTerminalBudget(t *testing.T) {
	g := newTtyGuard(3)
	mustTtyTerminal(t, g, "tty-1", 10)
	info, ok := g.TerminalState("tty-1")
	if !ok || info.Budget != 3 || info.Remaining != 3 {
		t.Fatalf("clamped terminal = %+v/%v, want budget 3", info, ok)
	}
	mustTtyTerminal(t, g, "tty-2", 1)
	info, _ = g.TerminalState("tty-2")
	if info.Budget != 1 || info.Remaining != 1 {
		t.Fatalf("small terminal = %+v, want budget 1", info)
	}
	unbounded := newTtyGuard(0)
	mustTtyTerminal(t, unbounded, "tty-3", 10)
	info, _ = unbounded.TerminalState("tty-3")
	if info.Budget != 10 || info.Remaining != 10 {
		t.Fatalf("unbounded terminal = %+v, want budget 10", info)
	}
}

func TestConcurrentAttachAllowsOneOwner(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtySession(t, g, "sess-b", "pid-b")
	mustTtyTerminal(t, g, "tty-1", 4)
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, session := range []string{"sess-a", "sess-b"} {
		wg.Add(1)
		go func(session string) {
			defer wg.Done()
			errs <- g.AttachTerminal(session, "tty-1")
		}(session)
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrTerminalOwned) {
			t.Fatalf("losing attach error = %v, want ErrTerminalOwned", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful attaches = %d, want exactly 1", successes)
	}
	info, ok := g.TerminalState("tty-1")
	if !ok || info.OwnerSession == "" {
		t.Fatalf("terminal after concurrent attach = %+v/%v, want an owner", info, ok)
	}
}

func TestSnapshotRestorePreservesTerminalState(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtyTerminal(t, g, "tty-1", 4)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newTtyGuard(4)
	restored.SetNow(ttyNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	info, ok := restored.TerminalState("tty-1")
	if !ok || info.OwnerSession != "sess-a" || info.ForegroundGroup != "grp-1" || info.Remaining != 3 || info.Generation != 1 {
		t.Fatalf("restored terminal = %+v/%v, want sess-a grp-1 remaining 3", info, ok)
	}
	receipt := mustTtyInject(t, restored, "tty-1", "sess-a", "grp-1")
	if receipt.Seq != 2 || receipt.Remaining != 2 {
		t.Fatalf("receipt after restore = %+v, want seq 2 and remaining 2", receipt)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtyTerminal(t, g, "tty-1", 4)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := g.TerminalState("tty-1")
	if !ok || info.OwnerSession != "sess-a" || info.ForegroundGroup != "grp-1" {
		t.Fatalf("terminal after bad restore = %+v/%v, want sess-a grp-1", info, ok)
	}
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
}

func TestAuditLogRecordsAcceptedAndRejectedOperations(t *testing.T) {
	g := newTtyGuard(4)
	mustTtySession(t, g, "sess-a", "pid-a")
	mustTtyTerminal(t, g, "tty-1", 4)
	mustTtyAttach(t, g, "sess-a", "tty-1")
	mustTtyForeground(t, g, "tty-1", "sess-a", "grp-1")
	mustTtyInject(t, g, "tty-1", "sess-a", "grp-1")
	if _, err := g.Inject("tty-1", "sess-a", "grp-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank payload error = %v, want ErrInvalidRequest", err)
	}
	events := g.AuditLog()
	if len(events) < 2 {
		t.Fatalf("audit events = %d, want at least 2", len(events))
	}
	for i, event := range events {
		if event.Seq != i+1 {
			t.Fatalf("audit sequence at %d = %d, want %d", i, event.Seq, i+1)
		}
		if !event.At.Equal(ttyNow) {
			t.Fatalf("audit time at %d = %v, want %v", i, event.At, ttyNow)
		}
	}
	stats := g.Stats()
	if stats.Injections != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one injection and one rejection", stats)
	}
}
