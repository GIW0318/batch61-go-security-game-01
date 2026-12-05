package task

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-04"
)

var keyslotNow = time.Date(2026, 12, 1, 10, 40, 0, 0, time.UTC)

func newVolumeTest(slots, attempts int) *impl.VolumeKeyslotRegistry {
	v := impl.NewVolumeKeyslotRegistry(impl.KeyslotConfig{SlotCount: slots, MaxAttemptsPerSlot: attempts})
	v.SetNow(keyslotNow)
	return v
}

func mustInitialize(t *testing.T, v *impl.VolumeKeyslotRegistry, digest string) {
	t.Helper()
	if err := v.Initialize(digest); err != nil {
		t.Fatalf("Initialize(%q) failed: %v", digest, err)
	}
}

func mustEnroll(t *testing.T, v *impl.VolumeKeyslotRegistry, pass string, purpose impl.SlotPurpose, digest string) impl.Keyslot {
	t.Helper()
	slot, err := v.Enroll(pass, purpose, digest)
	if err != nil {
		t.Fatalf("Enroll(%q, %v) failed: %v", pass, purpose, err)
	}
	return slot
}

func TestInitializeValidation(t *testing.T) {
	v := newVolumeTest(2, 3)
	if _, err := v.Enroll("pass", impl.PurposeUnlock, "digest-1"); !errors.Is(err, impl.ErrVolumeNotInitialized) {
		t.Fatalf("enroll before initialize error = %v, want ErrVolumeNotInitialized", err)
	}
	if err := v.Initialize(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank digest error = %v, want ErrInvalidRequest", err)
	}
	if err := v.Initialize("digest-1"); err != nil {
		t.Fatalf("Initialize failed: %v", err)
	}
	status := v.Status()
	if !status.Initialized || status.HeaderDigest != "digest-1" || status.Unlocked || status.Slots != 2 || status.Active != 0 || status.Usable != 0 || status.Generation != 1 {
		t.Fatalf("status = %+v, want initialized locked volume with two free slots", status)
	}
	if err := v.Initialize("digest-1"); !errors.Is(err, impl.ErrVolumeInitialized) {
		t.Fatalf("second initialize error = %v, want ErrVolumeInitialized", err)
	}
	if _, err := v.Enroll("", impl.PurposeUnlock, "digest-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank passphrase error = %v, want ErrInvalidRequest", err)
	}
	if _, err := v.Enroll("pass", impl.SlotPurpose(9), "digest-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid purpose error = %v, want ErrInvalidRequest", err)
	}
	slots := v.Slots()
	if len(slots) != 2 || slots[0].State != impl.SlotFree || slots[1].State != impl.SlotFree {
		t.Fatalf("slots = %+v, want two free slots", slots)
	}
}

func TestEnrollRequiresMatchingHeaderDigest(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	if _, err := v.Enroll("pass-a", impl.PurposeUnlock, "digest-2"); !errors.Is(err, impl.ErrHeaderMismatch) {
		t.Fatalf("wrong digest error = %v, want ErrHeaderMismatch", err)
	}
	slot := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if slot.State != impl.SlotActive || slot.Purpose != impl.PurposeUnlock || slot.Generation < 2 {
		t.Fatalf("enrolled slot = %+v, want an active unlock slot with a fresh generation", slot)
	}
	result, err := v.Unlock("pass-a")
	if err != nil || result.Purpose != impl.PurposeUnlock || result.Generation < 2 {
		t.Fatalf("unlock = %+v/%v, want a successful unlock", result, err)
	}
}

func TestEnrollFillsSlotsAndRejectsWhenFull(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	first := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	second := mustEnroll(t, v, "pass-b", impl.PurposeRecovery, "digest-1")
	if first.ID != 0 || second.ID != 1 {
		t.Fatalf("enrolled ids = %d/%d, want 0/1", first.ID, second.ID)
	}
	if second.Purpose != impl.PurposeRecovery {
		t.Fatalf("second purpose = %v, want recovery", second.Purpose)
	}
	if _, err := v.Enroll("pass-c", impl.PurposeUnlock, "digest-1"); !errors.Is(err, impl.ErrNoFreeSlot) {
		t.Fatalf("full enroll error = %v, want ErrNoFreeSlot", err)
	}
	stats := v.Stats()
	if stats.Slots != 2 || stats.Active != 2 || stats.Free != 0 || stats.Retired != 0 {
		t.Fatalf("stats = %+v, want two active slots", stats)
	}
}

func TestUnlockWithActivePassphrase(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if status := v.Status(); status.Unlocked {
		t.Fatalf("fresh volume reports unlocked: %+v", status)
	}
	if _, err := v.Unlock("wrong"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("wrong unlock error = %v, want ErrUnlockDenied", err)
	}
	if status := v.Status(); status.Unlocked {
		t.Fatalf("failed unlock changed the volume state: %+v", status)
	}
	result, err := v.Unlock("pass-a")
	if err != nil || result.SlotID != 0 {
		t.Fatalf("correct unlock = %+v/%v, want slot 0", result, err)
	}
	if status := v.Status(); !status.Unlocked {
		t.Fatalf("volume not unlocked after success: %+v", status)
	}
	stats := v.Stats()
	if stats.Unlocks != 1 || stats.Denials != 1 {
		t.Fatalf("stats = %+v, want one unlock and one denial", stats)
	}
}

func TestUnlockThrottlesSlotsAfterAttemptLimit(t *testing.T) {
	v := newVolumeTest(2, 2)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if _, err := v.Unlock("bad-1"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("first wrong unlock error = %v, want ErrUnlockDenied", err)
	}
	if _, err := v.Unlock("bad-2"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("second wrong unlock error = %v, want ErrUnlockDenied", err)
	}
	slots := v.Slots()
	if !slots[0].Throttled || slots[0].FailCount != 2 {
		t.Fatalf("slot after two failures = %+v, want throttled with count 2", slots[0])
	}
	if _, err := v.Unlock("pass-a"); !errors.Is(err, impl.ErrVolumeLocked) {
		t.Fatalf("unlock with throttled slot error = %v, want ErrVolumeLocked", err)
	}
	if status := v.Status(); status.Usable != 0 || status.Active != 1 {
		t.Fatalf("status = %+v, want one active but no usable slot", status)
	}
}

func TestRotateActivatesNewSlotBeforeRetiringOld(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	old := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	fresh, err := v.Rotate(old.ID, "pass-b", "digest-1")
	if err != nil {
		t.Fatalf("Rotate failed: %v", err)
	}
	if fresh.ID != 1 || fresh.State != impl.SlotActive || fresh.Purpose != impl.PurposeUnlock {
		t.Fatalf("rotated slot = %+v, want active slot 1", fresh)
	}
	slots := v.Slots()
	if slots[0].State != impl.SlotRetired || slots[1].State != impl.SlotActive {
		t.Fatalf("slots after rotation = %+v, want retired 0 and active 1", slots)
	}
	if _, err := v.Unlock("pass-a"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("old passphrase error = %v, want ErrUnlockDenied", err)
	}
	result, err := v.Unlock("pass-b")
	if err != nil || result.SlotID != 1 {
		t.Fatalf("new passphrase unlock = %+v/%v, want slot 1", result, err)
	}
	stats := v.Stats()
	if stats.Active != 1 || stats.Retired != 1 {
		t.Fatalf("stats = %+v, want one active and one retired", stats)
	}
}

func TestRotateRequiresFreeSlot(t *testing.T) {
	v := newVolumeTest(1, 3)
	mustInitialize(t, v, "digest-1")
	slot := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if _, err := v.Rotate(slot.ID, "pass-b", "digest-1"); !errors.Is(err, impl.ErrNoFreeSlot) {
		t.Fatalf("rotation without free slot error = %v, want ErrNoFreeSlot", err)
	}
	result, err := v.Unlock("pass-a")
	if err != nil || result.SlotID != 0 {
		t.Fatalf("unlock after rejected rotation = %+v/%v, want slot 0", result, err)
	}
}

func TestRetireLeavesUsableSlot(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	first := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	mustEnroll(t, v, "pass-b", impl.PurposeUnlock, "digest-1")
	if err := v.Retire(first.ID, "digest-1"); err != nil {
		t.Fatalf("Retire failed: %v", err)
	}
	slots := v.Slots()
	if slots[0].State != impl.SlotRetired {
		t.Fatalf("retired slot state = %+v, want retired", slots[0])
	}
	if _, err := v.Unlock("pass-a"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("retired passphrase error = %v, want ErrUnlockDenied", err)
	}
	result, err := v.Unlock("pass-b")
	if err != nil || result.SlotID != 1 {
		t.Fatalf("remaining passphrase unlock = %+v/%v, want slot 1", result, err)
	}
}

func TestWipeRequiresRetiredSlot(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	first := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	mustEnroll(t, v, "pass-b", impl.PurposeUnlock, "digest-1")
	if err := v.Retire(first.ID, "digest-1"); err != nil {
		t.Fatalf("Retire failed: %v", err)
	}
	if err := v.Wipe(first.ID); err != nil {
		t.Fatalf("Wipe retired slot failed: %v", err)
	}
	if slots := v.Slots(); slots[0].State != impl.SlotFree {
		t.Fatalf("wiped slot state = %+v, want free", slots[0])
	}
	if err := v.Wipe(1); !errors.Is(err, impl.ErrSlotNotRetired) {
		t.Fatalf("wipe active slot error = %v, want ErrSlotNotRetired", err)
	}
	if err := v.Wipe(first.ID); !errors.Is(err, impl.ErrSlotNotRetired) {
		t.Fatalf("wipe free slot error = %v, want ErrSlotNotRetired", err)
	}
	stats := v.Stats()
	if stats.Free != 1 || stats.Active != 1 || stats.Retired != 0 {
		t.Fatalf("stats = %+v, want one free one active", stats)
	}
}

func TestChangePassphrase(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	slot := mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if err := v.ChangePassphrase(slot.ID, "bad", "pass-c", "digest-1"); !errors.Is(err, impl.ErrPassphraseMismatch) {
		t.Fatalf("wrong old passphrase error = %v, want ErrPassphraseMismatch", err)
	}
	if result, err := v.Unlock("pass-a"); err != nil || result.SlotID != 0 {
		t.Fatalf("unlock before change = %+v/%v", result, err)
	}
	before := v.Slots()[0].Generation
	if err := v.ChangePassphrase(slot.ID, "pass-a", "pass-b", "digest-1"); err != nil {
		t.Fatalf("ChangePassphrase failed: %v", err)
	}
	after := v.Slots()[0].Generation
	if after <= before {
		t.Fatalf("generation after change = %d, want greater than %d", after, before)
	}
	if _, err := v.Unlock("pass-a"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("old passphrase after change error = %v, want ErrUnlockDenied", err)
	}
	result, err := v.Unlock("pass-b")
	if err != nil || result.SlotID != 0 {
		t.Fatalf("new passphrase unlock = %+v/%v, want slot 0", result, err)
	}
}

func TestConcurrentEnrollUsesFreeSlotsOnce(t *testing.T) {
	v := newVolumeTest(3, 3)
	mustInitialize(t, v, "digest-1")
	const workers = 16
	var wg sync.WaitGroup
	slots := make(chan impl.Keyslot, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slot, err := v.Enroll("pass", impl.PurposeUnlock, "digest-1")
			if err != nil {
				errs <- err
				return
			}
			slots <- slot
		}()
	}
	wg.Wait()
	close(slots)
	close(errs)
	failures := 0
	for err := range errs {
		failures++
		if !errors.Is(err, impl.ErrNoFreeSlot) {
			t.Fatalf("concurrent enroll error = %v, want ErrNoFreeSlot", err)
		}
	}
	if failures != workers-3 {
		t.Fatalf("failed enrollments = %d, want %d", failures, workers-3)
	}
	seen := make(map[int]bool)
	for slot := range slots {
		if seen[slot.ID] {
			t.Fatalf("duplicate keyslot id %d", slot.ID)
		}
		seen[slot.ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("enrolled slots = %d, want 3", len(seen))
	}
	if stats := v.Stats(); stats.Active != 3 || stats.Free != 0 {
		t.Fatalf("stats = %+v, want three active slots", stats)
	}
}

func TestUnlockDeterministicFirstMatch(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "same-pass", impl.PurposeUnlock, "digest-1")
	mustEnroll(t, v, "same-pass", impl.PurposeRecovery, "digest-1")
	first, err := v.Unlock("same-pass")
	if err != nil || first.SlotID != 0 || first.Purpose != impl.PurposeUnlock {
		t.Fatalf("first unlock = %+v/%v, want slot 0", first, err)
	}
	second, err := v.Unlock("same-pass")
	if err != nil || second.SlotID != 0 {
		t.Fatalf("second unlock = %+v/%v, want slot 0 again", second, err)
	}
	for _, slot := range v.Slots() {
		if slot.FailCount != 0 || slot.Throttled {
			t.Fatalf("slot after successful unlocks = %+v, want clean state", slot)
		}
	}
	if stats := v.Stats(); stats.Unlocks != 2 || stats.Denials != 0 {
		t.Fatalf("stats = %+v, want two unlocks", stats)
	}
}

func TestSnapshotRestoreSlotsAndStatus(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	mustEnroll(t, v, "pass-b", impl.PurposeRecovery, "digest-1")
	if _, err := v.Unlock("wrong"); !errors.Is(err, impl.ErrUnlockDenied) {
		t.Fatalf("setup denial error = %v, want ErrUnlockDenied", err)
	}
	data, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newVolumeTest(2, 3)
	restored.SetNow(keyslotNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != v.Config() {
		t.Fatalf("config = %+v, want %+v", restored.Config(), v.Config())
	}
	if !reflect.DeepEqual(restored.Status(), v.Status()) {
		t.Fatalf("restored status = %+v, want %+v", restored.Status(), v.Status())
	}
	if !reflect.DeepEqual(restored.Slots(), v.Slots()) {
		t.Fatalf("restored slots = %+v, want %+v", restored.Slots(), v.Slots())
	}
	if restored.Stats() != v.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), v.Stats())
	}
	if _, err := restored.Unlock("pass-a"); err != nil {
		t.Fatalf("unlock after restore failed: %v", err)
	}
	if _, err := restored.Enroll("pass-c", impl.PurposeUnlock, "digest-2"); !errors.Is(err, impl.ErrHeaderMismatch) {
		t.Fatalf("header mismatch after restore error = %v, want ErrHeaderMismatch", err)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	v := newVolumeTest(2, 3)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "pass-a", impl.PurposeUnlock, "digest-1")
	if err := v.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := v.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	slots := v.Slots()
	if slots[0].State != impl.SlotActive {
		t.Fatalf("slot after failed restore = %+v, want active", slots[0])
	}
	if result, err := v.Unlock("pass-a"); err != nil || result.SlotID != 0 {
		t.Fatalf("unlock after failed restore = %+v/%v", result, err)
	}
}

func TestAuditAndStats(t *testing.T) {
	v := newVolumeTest(2, 3)
	later := keyslotNow.Add(30 * time.Minute)
	mustInitialize(t, v, "digest-1")
	mustEnroll(t, v, "secret-a", impl.PurposeUnlock, "digest-1")
	mustEnroll(t, v, "secret-b", impl.PurposeUnlock, "digest-1")
	v.SetNow(later)
	if err := v.Retire(0, "digest-1"); err != nil {
		t.Fatalf("Retire failed: %v", err)
	}
	events := v.AuditLog()
	if len(events) != 4 {
		t.Fatalf("audit events = %d, want 4", len(events))
	}
	want := []string{"initialize", "enroll", "enroll", "retire"}
	for i, event := range events {
		if event.Seq != i+1 {
			t.Fatalf("event %d sequence = %d, want %d", i, event.Seq, i+1)
		}
		if event.Action != want[i] {
			t.Fatalf("event %d action = %q, want %q", i, event.Action, want[i])
		}
		if strings.Contains(event.Detail, "secret-a") || strings.Contains(event.Detail, "secret-b") {
			t.Fatalf("audit detail leaked a passphrase: %q", event.Detail)
		}
	}
	if !events[1].At.Equal(keyslotNow) || !events[3].At.Equal(later) {
		t.Fatalf("audit timestamps = %v/%v", events[1].At, events[3].At)
	}
	stats := v.Stats()
	if stats.Slots != 2 || stats.Active != 1 || stats.Retired != 1 || stats.Free != 0 || stats.AuditEvents != 4 {
		t.Fatalf("stats = %+v, want one active one retired", stats)
	}
}
