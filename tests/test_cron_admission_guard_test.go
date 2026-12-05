package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-11"
)

var cronNow = time.Date(2026, 11, 3, 14, 30, 0, 0, time.UTC)

func newCronGuard(maxEntries, maxRunning int) *impl.CronAdmissionGuard {
	g := impl.NewCronAdmissionGuard(impl.CronConfig{
		MaxEntriesPerUser: maxEntries,
		MaxRunningPerUser: maxRunning,
		EnvAllowlist:      []string{"path", "lang"},
	})
	g.SetNow(cronNow)
	return g
}

func mustCronAllow(t *testing.T, g *impl.CronAdmissionGuard, user string) {
	t.Helper()
	if err := g.AllowUser(user); err != nil {
		t.Fatalf("AllowUser(%q) failed: %v", user, err)
	}
}

func mustCronDeny(t *testing.T, g *impl.CronAdmissionGuard, user string) {
	t.Helper()
	if err := g.DenyUser(user); err != nil {
		t.Fatalf("DenyUser(%q) failed: %v", user, err)
	}
}

func mustCronLoad(t *testing.T, g *impl.CronAdmissionGuard, entryID, owner string) impl.EntryInfo {
	t.Helper()
	info, err := g.LoadEntry(impl.JobEntry{EntryID: entryID, Owner: owner, Command: "run " + entryID})
	if err != nil {
		t.Fatalf("LoadEntry(%q, %q) failed: %v", entryID, owner, err)
	}
	return info
}

func mustCronTrigger(t *testing.T, g *impl.CronAdmissionGuard, entryID, instanceID string, env map[string]string) impl.RunInstance {
	t.Helper()
	instance, err := g.Trigger(entryID, instanceID, env)
	if err != nil {
		t.Fatalf("Trigger(%q, %q) failed: %v", entryID, instanceID, err)
	}
	return instance
}

func TestUserListsValidateAndAllowDuplicates(t *testing.T) {
	g := newCronGuard(8, 2)
	if err := g.AllowUser(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank allow user error = %v, want ErrInvalidRequest", err)
	}
	if err := g.DenyUser(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank deny user error = %v, want ErrInvalidRequest", err)
	}
	mustCronAllow(t, g, "alice")
	if err := g.AllowUser("alice"); err != nil {
		t.Fatalf("duplicate allow failed: %v", err)
	}
	mustCronDeny(t, g, "bob")
	if err := g.DenyUser("bob"); err != nil {
		t.Fatalf("duplicate deny failed: %v", err)
	}
}

func TestLoadEntryValidatesFields(t *testing.T) {
	g := newCronGuard(8, 2)
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: " ", Owner: "alice", Command: "run"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e1", Owner: " ", Command: "run"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e1", Owner: "alice", Command: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank command error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e1", Owner: "alice", Command: "run", Env: map[string]string{" ": "x"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank env name error = %v, want ErrInvalidRequest", err)
	}
	info := mustCronLoad(t, g, "e1", "alice")
	if info.Owner != "alice" || info.Disabled || !info.LoadedAt.Equal(cronNow) {
		t.Fatalf("entry info = %+v, want alice enabled at the module clock", info)
	}
}

func TestDeniedUserCannotLoadEntry(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronDeny(t, g, "bob")
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e1", Owner: "bob", Command: "run"}); !errors.Is(err, impl.ErrUserDenied) {
		t.Fatalf("denied load error = %v, want ErrUserDenied", err)
	}
	if stats := g.Stats(); stats.Entries != 0 {
		t.Fatalf("entries after denied load = %d, want 0", stats.Entries)
	}
}

func TestAllowListRequiresMembership(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronAllow(t, g, "alice")
	mustCronLoad(t, g, "e1", "alice")
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e2", Owner: "carol", Command: "run"}); !errors.Is(err, impl.ErrUserNotAllowed) {
		t.Fatalf("non-member load error = %v, want ErrUserNotAllowed", err)
	}
	if stats := g.Stats(); stats.Entries != 1 {
		t.Fatalf("entries = %d, want 1", stats.Entries)
	}
}

func TestDuplicateEntryAndEntryBudget(t *testing.T) {
	g := newCronGuard(1, 2)
	mustCronLoad(t, g, "e1", "alice")
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e1", Owner: "alice", Command: "run"}); !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate entry error = %v, want ErrEntryExists", err)
	}
	if _, err := g.LoadEntry(impl.JobEntry{EntryID: "e2", Owner: "alice", Command: "run"}); !errors.Is(err, impl.ErrEntryBudget) {
		t.Fatalf("entry budget error = %v, want ErrEntryBudget", err)
	}
	if stats := g.Stats(); stats.Entries != 1 {
		t.Fatalf("entries = %d, want 1", stats.Entries)
	}
}

func TestDisableAndEnableControlTriggers(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	if err := g.DisableEntry("e1"); err != nil {
		t.Fatalf("DisableEntry failed: %v", err)
	}
	if _, err := g.Trigger("e1", "i1", nil); !errors.Is(err, impl.ErrEntryDisabled) {
		t.Fatalf("disabled trigger error = %v, want ErrEntryDisabled", err)
	}
	if err := g.DisableEntry("e1"); err != nil {
		t.Fatalf("idempotent disable failed: %v", err)
	}
	if err := g.EnableEntry("e1"); err != nil {
		t.Fatalf("EnableEntry failed: %v", err)
	}
	if instance := mustCronTrigger(t, g, "e1", "i1", nil); instance.Status != impl.InstanceRunning {
		t.Fatalf("instance after enable = %+v, want running", instance)
	}
	if err := g.DisableEntry("ghost"); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown disable error = %v, want ErrEntryNotFound", err)
	}
	if err := g.EnableEntry("ghost"); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown enable error = %v, want ErrEntryNotFound", err)
	}
}

func TestTriggerSanitizesEnvironment(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	instance := mustCronTrigger(t, g, "e1", "i1", map[string]string{
		"path":   "/usr/local/bin",
		"lang":   "go",
		"secret": "leak",
		"empty":  "",
	})
	if instance.Status != impl.InstanceRunning {
		t.Fatalf("instance = %+v, want running", instance)
	}
	if len(instance.Env) != 2 || instance.Env["path"] != "/usr/local/bin" || instance.Env["lang"] != "go" {
		t.Fatalf("sanitized env = %+v, want only path and lang", instance.Env)
	}
	if _, ok := instance.Env["secret"]; ok {
		t.Fatal("non-whitelisted environment variable survived")
	}
	if !instance.StartedAt.Equal(cronNow) {
		t.Fatalf("started at = %v, want %v", instance.StartedAt, cronNow)
	}
}

func TestDuplicateInstanceTriggerIsIdempotent(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	first := mustCronTrigger(t, g, "e1", "i1", nil)
	second := mustCronTrigger(t, g, "e1", "i1", nil)
	if first.InstanceID != second.InstanceID || !first.StartedAt.Equal(second.StartedAt) || second.Status != impl.InstanceRunning {
		t.Fatalf("duplicate trigger = %+v/%+v, want the same running instance", first, second)
	}
	if stats := g.Stats(); stats.Running != 1 || stats.Skipped != 0 {
		t.Fatalf("stats after duplicate trigger = %+v, want one running instance", stats)
	}
	if events := g.AuditLog(); len(events) != 2 {
		t.Fatalf("audit events = %d, want load plus one trigger", len(events))
	}
}

func TestOverlappingTriggerIsSkipped(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	mustCronTrigger(t, g, "e1", "i1", nil)
	skipped := mustCronTrigger(t, g, "e1", "i2", nil)
	if skipped.Status != impl.InstanceSkipped || skipped.Reason == "" || !skipped.FinishedAt.IsZero() {
		t.Fatalf("skipped instance = %+v, want a skipped status with a reason", skipped)
	}
	stats := g.Stats()
	if stats.Running != 1 || stats.Skipped != 1 {
		t.Fatalf("stats after overlap = %+v, want one running and one skipped", stats)
	}
	if err := g.Finish("e1", "i1"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if instance := mustCronTrigger(t, g, "e1", "i3", nil); instance.Status != impl.InstanceRunning {
		t.Fatalf("instance after finish = %+v, want running", instance)
	}
	stats = g.Stats()
	if stats.Running != 1 || stats.Skipped != 1 || stats.Finished != 1 {
		t.Fatalf("final stats = %+v, want one running, one skipped and one finished", stats)
	}
}

func TestFinishRequiresRunningInstance(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	mustCronTrigger(t, g, "e1", "i1", nil)
	if err := g.Finish("e1", "ghost"); !errors.Is(err, impl.ErrInstanceNotFound) {
		t.Fatalf("unknown instance finish error = %v, want ErrInstanceNotFound", err)
	}
	if err := g.Finish("e1", "i1"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	instance, ok := g.Instance("e1", "i1")
	if !ok || instance.Status != impl.InstanceFinished || !instance.FinishedAt.Equal(cronNow) {
		t.Fatalf("finished instance = %+v/%v, want finished at the module clock", instance, ok)
	}
	if err := g.Finish("e1", "i1"); err != nil {
		t.Fatalf("idempotent finish failed: %v", err)
	}
	again, _ := g.Instance("e1", "i1")
	if !again.FinishedAt.Equal(instance.FinishedAt) {
		t.Fatalf("finish time changed from %v to %v", instance.FinishedAt, again.FinishedAt)
	}
	if next := mustCronTrigger(t, g, "e1", "i2", nil); next.Status != impl.InstanceRunning {
		t.Fatalf("next instance = %+v, want running", next)
	}
}

func TestRunningBudgetRejectsNewInstance(t *testing.T) {
	g := newCronGuard(8, 1)
	mustCronLoad(t, g, "e1", "alice")
	mustCronLoad(t, g, "e2", "alice")
	mustCronTrigger(t, g, "e1", "i1", nil)
	if _, err := g.Trigger("e2", "i1", nil); !errors.Is(err, impl.ErrRunBudget) {
		t.Fatalf("running budget error = %v, want ErrRunBudget", err)
	}
	if _, ok := g.Instance("e2", "i1"); ok {
		t.Fatal("run budget rejection still created an instance")
	}
	if err := g.Finish("e1", "i1"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	if instance := mustCronTrigger(t, g, "e2", "i1", nil); instance.Status != impl.InstanceRunning {
		t.Fatalf("instance after budget release = %+v, want running", instance)
	}
}

func TestConcurrentTriggersAllowOneRunningInstance(t *testing.T) {
	g := newCronGuard(8, 4)
	mustCronLoad(t, g, "e1", "alice")
	const workers = 32
	var wg sync.WaitGroup
	instances := make(chan impl.RunInstance, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			instance, err := g.Trigger("e1", "i-"+string(rune('a'+i)), nil)
			if err != nil {
				errs <- err
				return
			}
			instances <- instance
		}(i)
	}
	wg.Wait()
	close(instances)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent trigger error = %v, want nil", err)
	}
	running, skipped := 0, 0
	for instance := range instances {
		switch instance.Status {
		case impl.InstanceRunning:
			running++
		case impl.InstanceSkipped:
			skipped++
		default:
			t.Fatalf("unexpected status %q", instance.Status)
		}
	}
	if running != 1 || skipped != workers-1 {
		t.Fatalf("statuses = %d running/%d skipped, want 1/%d", running, skipped, workers-1)
	}
	stats := g.Stats()
	if stats.Running != 1 || stats.Skipped != workers-1 {
		t.Fatalf("stats = %+v, want one running and %d skipped", stats, workers-1)
	}
}

func TestSnapshotRestorePreservesEntriesAndInstances(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	mustCronLoad(t, g, "e2", "alice")
	mustCronTrigger(t, g, "e1", "i1", map[string]string{"path": "/usr/bin", "secret": "x"})
	if err := g.DisableEntry("e2"); err != nil {
		t.Fatalf("DisableEntry failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCronGuard(8, 2)
	restored.SetNow(cronNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	instance, ok := restored.Instance("e1", "i1")
	if !ok || instance.Status != impl.InstanceRunning || instance.Env["path"] != "/usr/bin" {
		t.Fatalf("restored instance = %+v/%v, want a running instance with the sanitized env", instance, ok)
	}
	if _, err := restored.Trigger("e2", "i1", nil); !errors.Is(err, impl.ErrEntryDisabled) {
		t.Fatalf("restored disabled trigger error = %v, want ErrEntryDisabled", err)
	}
	if skipped := mustCronTrigger(t, restored, "e1", "i2", nil); skipped.Status != impl.InstanceSkipped {
		t.Fatalf("restored overlap = %+v, want skipped", skipped)
	}
	if err := restored.Finish("e1", "i1"); err != nil {
		t.Fatalf("Finish after restore failed: %v", err)
	}
	if instance := mustCronTrigger(t, restored, "e1", "i3", nil); instance.Status != impl.InstanceRunning {
		t.Fatalf("instance after restored finish = %+v, want running", instance)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	mustCronTrigger(t, g, "e1", "i1", nil)
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	instance, ok := g.Instance("e1", "i1")
	if !ok || instance.Status != impl.InstanceRunning {
		t.Fatalf("instance after bad restore = %+v/%v, want running", instance, ok)
	}
	if skipped := mustCronTrigger(t, g, "e1", "i2", nil); skipped.Status != impl.InstanceSkipped {
		t.Fatalf("overlap after bad restore = %+v, want skipped", skipped)
	}
	if stats := g.Stats(); stats.Running != 1 {
		t.Fatalf("running count after bad restore = %d, want 1", stats.Running)
	}
}

func TestStatsAndAuditReportLifecycle(t *testing.T) {
	g := newCronGuard(8, 2)
	mustCronLoad(t, g, "e1", "alice")
	mustCronTrigger(t, g, "e1", "i1", nil)
	if err := g.Finish("e1", "i1"); err != nil {
		t.Fatalf("Finish failed: %v", err)
	}
	stats := g.Stats()
	if stats.Entries != 1 || stats.Finished != 1 || stats.Running != 0 || stats.AuditEvents != 3 {
		t.Fatalf("stats = %+v, want one entry, one finished instance and three audit events", stats)
	}
	events := g.AuditLog()
	if len(events) != 3 {
		t.Fatalf("audit events = %d, want 3", len(events))
	}
	for i, event := range events {
		if event.Seq != i+1 || !event.At.Equal(cronNow) {
			t.Fatalf("audit event %d = %+v, want sequence %d at %v", i, event, i+1, cronNow)
		}
	}
}
