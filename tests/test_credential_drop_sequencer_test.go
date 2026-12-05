package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-08"
)

var dropNow = time.Date(2026, 11, 3, 10, 45, 0, 0, time.UTC)

func newDropSequencer(maxGroups int) *impl.CredentialDropSequencer {
	s := impl.NewCredentialDropSequencer(impl.DropConfig{MaxGroups: maxGroups})
	s.SetNow(dropNow)
	return s
}

func mustDropStart(t *testing.T, s *impl.CredentialDropSequencer) {
	t.Helper()
	if err := s.Start(0, 1000, nil); err != nil {
		t.Fatalf("Start failed: %v", err)
	}
}

func mustDropClear(t *testing.T, s *impl.CredentialDropSequencer, groups []int) impl.DropProgress {
	t.Helper()
	progress, err := s.ClearSupplementary(groups)
	if err != nil {
		t.Fatalf("ClearSupplementary(%v) failed: %v", groups, err)
	}
	return progress
}

func mustDropGroup(t *testing.T, s *impl.CredentialDropSequencer, gid int) impl.DropProgress {
	t.Helper()
	progress, err := s.SwitchGroup(gid)
	if err != nil {
		t.Fatalf("SwitchGroup(%d) failed: %v", gid, err)
	}
	return progress
}

func mustDropUser(t *testing.T, s *impl.CredentialDropSequencer, uid int) impl.DropProgress {
	t.Helper()
	progress, err := s.SwitchUser(uid)
	if err != nil {
		t.Fatalf("SwitchUser(%d) failed: %v", uid, err)
	}
	return progress
}

func TestStartValidatesPrivilegeAndGroups(t *testing.T) {
	s := newDropSequencer(3)
	if s.Config().MaxGroups != 3 {
		t.Fatalf("config = %+v, want MaxGroups 3", s.Config())
	}
	if err := s.Start(1000, 1000, nil); !errors.Is(err, impl.ErrPrivilegeMissing) {
		t.Fatalf("non-privileged start error = %v, want ErrPrivilegeMissing", err)
	}
	if err := s.Start(0, -1, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative gid start error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Start(0, 1000, []int{10, 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate group start error = %v, want ErrInvalidRequest", err)
	}
	mustDropStart(t, s)
	if err := s.Start(0, 1000, nil); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("duplicate start error = %v, want ErrInvalidState", err)
	}
}

func TestClearRequiresInitialStep(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	if _, err := s.SwitchGroup(2000); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("group switch before clear error = %v, want ErrOutOfOrder", err)
	}
	progress := mustDropClear(t, s, []int{10, 20})
	if progress.Step != impl.StepGroupsCleared || progress.Truncated != 0 {
		t.Fatalf("clear progress = %+v, want groups-cleared without truncation", progress)
	}
	state := s.State()
	if state.Step != impl.StepGroupsCleared || state.Supplementary != 2 || state.UID != 0 || state.GID != 1000 || state.Irreversible {
		t.Fatalf("state after clear = %+v, want groups-cleared with two supplementary groups", state)
	}
	if _, err := s.ClearSupplementary([]int{30}); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("second clear error = %v, want ErrOutOfOrder", err)
	}
}

func TestClearRejectsDuplicatesAndKeepsState(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	if _, err := s.ClearSupplementary([]int{10, 10}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate group error = %v, want ErrInvalidRequest", err)
	}
	state := s.State()
	if state.Step != impl.StepInitial || state.Supplementary != 0 || state.Irreversible {
		t.Fatalf("state after rejected clear = %+v, want the initial state", state)
	}
	mustDropClear(t, s, []int{10, 20, 30})
	if state := s.State(); state.Supplementary != 3 {
		t.Fatalf("supplementary count = %d, want 3", state.Supplementary)
	}
}

func TestClearAdvancesOnlyOnce(t *testing.T) {
	s := newDropSequencer(4)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10, 20})
	if _, err := s.ClearSupplementary([]int{30, 40}); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("repeated clear error = %v, want ErrOutOfOrder", err)
	}
	state := s.State()
	if state.Step != impl.StepGroupsCleared || state.Supplementary != 2 {
		t.Fatalf("state after repeated clear = %+v, want groups-cleared with two groups", state)
	}
}

func TestSwitchGroupValidatesPrimaryGroup(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	if _, err := s.SwitchGroup(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero gid error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.SwitchGroup(-5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative gid error = %v, want ErrInvalidRequest", err)
	}
	progress := mustDropGroup(t, s, 2000)
	if progress.Step != impl.StepGroupDropped || progress.GID != 2000 || progress.UID != 0 || progress.Irreversible {
		t.Fatalf("group progress = %+v, want group-dropped with gid 2000", progress)
	}
	state := s.State()
	if state.Step != impl.StepGroupDropped || state.GID != 2000 || state.UID != 0 || state.Irreversible {
		t.Fatalf("state after group drop = %+v, want group-dropped with gid 2000", state)
	}
}

func TestSwitchGroupOnlySucceedsOnce(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	mustDropGroup(t, s, 2000)
	if _, err := s.SwitchGroup(3000); !errors.Is(err, impl.ErrAlreadyDropped) {
		t.Fatalf("second group switch error = %v, want ErrAlreadyDropped", err)
	}
	if state := s.State(); state.GID != 2000 || state.Step != impl.StepGroupDropped {
		t.Fatalf("state after rejected group switch = %+v, want gid 2000", state)
	}
	if _, err := s.ClearSupplementary([]int{20}); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("late clear error = %v, want ErrOutOfOrder", err)
	}
}

func TestSwitchUserRequiresGroupDrop(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	if _, err := s.SwitchUser(2000); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("user switch before group drop error = %v, want ErrOutOfOrder", err)
	}
	state := s.State()
	if state.Step != impl.StepGroupsCleared || state.UID != 0 || state.SavedUID != 0 || state.Irreversible {
		t.Fatalf("state after rejected user switch = %+v, want groups-cleared and uid 0", state)
	}
}

func TestSwitchUserMarksIrreversible(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	mustDropGroup(t, s, 2000)
	progress := mustDropUser(t, s, 2000)
	if progress.Step != impl.StepUserDropped || progress.UID != 2000 || !progress.Irreversible {
		t.Fatalf("user progress = %+v, want user-dropped with uid 2000", progress)
	}
	state := s.State()
	if state.Step != impl.StepUserDropped || state.UID != 2000 || state.SavedUID != 2000 || !state.Irreversible {
		t.Fatalf("state after user drop = %+v, want uid 2000 and irreversible", state)
	}
	if stats := s.Stats(); stats.Steps != 3 || !stats.Irreversible {
		t.Fatalf("stats after user drop = %+v, want three steps and irreversible", stats)
	}
}

func TestFurtherDropsRejectedAfterIrreversible(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	mustDropGroup(t, s, 2000)
	mustDropUser(t, s, 2000)
	if _, err := s.SwitchUser(3000); !errors.Is(err, impl.ErrIrreversible) {
		t.Fatalf("second user switch error = %v, want ErrIrreversible", err)
	}
	if _, err := s.SwitchGroup(3000); !errors.Is(err, impl.ErrIrreversible) {
		t.Fatalf("group switch after user drop error = %v, want ErrIrreversible", err)
	}
	if _, err := s.ClearSupplementary([]int{40}); !errors.Is(err, impl.ErrIrreversible) {
		t.Fatalf("clear after user drop error = %v, want ErrIrreversible", err)
	}
	state := s.State()
	if state.UID != 2000 || state.GID != 2000 || state.Step != impl.StepUserDropped || !state.Irreversible {
		t.Fatalf("state after rejected drops = %+v, want the irreversible uid 2000 state", state)
	}
}

func TestAuditRecordsSuccessfulSteps(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	mustDropGroup(t, s, 2000)
	mustDropUser(t, s, 2000)
	events := s.AuditLog()
	if len(events) != 3 {
		t.Fatalf("audit events = %d, want 3", len(events))
	}
	for i, event := range events {
		if event.Seq != i+1 || !event.Accepted {
			t.Fatalf("audit event %d = %+v, want accepted sequence %d", i, event, i+1)
		}
		if !event.At.Equal(dropNow) {
			t.Fatalf("audit event %d time = %v, want %v", i, event.At, dropNow)
		}
	}
}

func TestAuditRecordsRejectedStep(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	before := len(s.AuditLog())
	if _, err := s.SwitchUser(2000); !errors.Is(err, impl.ErrOutOfOrder) {
		t.Fatalf("out of order user switch error = %v, want ErrOutOfOrder", err)
	}
	events := s.AuditLog()
	if len(events) != before+1 {
		t.Fatalf("audit events = %d, want %d", len(events), before+1)
	}
	last := events[len(events)-1]
	if last.Accepted {
		t.Fatalf("rejected step audit = %+v, want an unaccepted record", last)
	}
	if stats := s.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected count = %d, want 1", stats.Rejected)
	}
}

func TestStatsReportProgress(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	if stats := s.Stats(); stats.Steps != 0 || stats.Rejected != 0 || stats.AuditEvents != 0 {
		t.Fatalf("initial stats = %+v, want an empty sequence", stats)
	}
	mustDropClear(t, s, []int{10})
	if stats := s.Stats(); stats.Steps != 1 || stats.AuditEvents != 1 {
		t.Fatalf("stats after clear = %+v, want one step and one audit event", stats)
	}
	mustDropGroup(t, s, 2000)
	mustDropUser(t, s, 2000)
	stats := s.Stats()
	if stats.Steps != 3 || stats.AuditEvents != 3 || !stats.Irreversible {
		t.Fatalf("final stats = %+v, want three steps, three audit events and irreversible", stats)
	}
}

func TestSnapshotRestoreMidSequence(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10, 20})
	mustDropGroup(t, s, 2000)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDropSequencer(3)
	restored.SetNow(dropNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := restored.State()
	if state.Step != impl.StepGroupDropped || state.UID != 0 || state.GID != 2000 || state.Supplementary != 2 || state.Irreversible {
		t.Fatalf("restored state = %+v, want group-dropped with uid 0 and gid 2000", state)
	}
	if len(restored.AuditLog()) != 2 {
		t.Fatalf("restored audit events = %d, want 2", len(restored.AuditLog()))
	}
	mustDropUser(t, restored, 2000)
	if state := restored.State(); state.Step != impl.StepUserDropped || state.UID != 2000 || !state.Irreversible {
		t.Fatalf("state after restored user drop = %+v, want user-dropped uid 2000", state)
	}
}

func TestSnapshotRestoreIrreversible(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	mustDropGroup(t, s, 2000)
	mustDropUser(t, s, 2000)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDropSequencer(3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state := restored.State()
	if state.Step != impl.StepUserDropped || state.UID != 2000 || state.SavedUID != 2000 || !state.Irreversible {
		t.Fatalf("restored irreversible state = %+v, want uid 2000 and saved uid 2000", state)
	}
	if _, err := restored.SwitchUser(3000); !errors.Is(err, impl.ErrIrreversible) {
		t.Fatalf("user switch after restore error = %v, want ErrIrreversible", err)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	s := newDropSequencer(3)
	mustDropStart(t, s)
	mustDropClear(t, s, []int{10})
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state := s.State()
	if state.Step != impl.StepGroupsCleared || state.Supplementary != 1 || state.UID != 0 {
		t.Fatalf("state after bad restore = %+v, want groups-cleared with uid 0", state)
	}
	mustDropGroup(t, s, 2000)
}
