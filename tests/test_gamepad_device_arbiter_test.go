package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-other-01"
)

func newArbiter(seats int, holdFrames uint64, maxPending int) *impl.GamepadDeviceArbiter {
	return impl.NewGamepadDeviceArbiter(impl.PadConfig{
		Seats:      seats,
		HoldFrames: holdFrames,
		MaxPending: maxPending,
	})
}

func mustAttach(t *testing.T, a *impl.GamepadDeviceArbiter, deviceID string) impl.PadDevice {
	t.Helper()
	device, err := a.Attach(deviceID)
	if err != nil {
		t.Fatalf("Attach(%q) failed: %v", deviceID, err)
	}
	return device
}

func mustSeat(t *testing.T, a *impl.GamepadDeviceArbiter, deviceID string, seat int) {
	t.Helper()
	if err := a.AssignSeat(deviceID, seat); err != nil {
		t.Fatalf("AssignSeat(%q, %d) failed: %v", deviceID, seat, err)
	}
}

func TestSetFrameAndStartMatch(t *testing.T) {
	a := newArbiter(4, 3, 4)
	if err := a.SetFrame(5); err != nil {
		t.Fatalf("SetFrame(5) failed: %v", err)
	}
	if got := a.Frame(); got != 5 {
		t.Fatalf("frame = %d, want 5", got)
	}
	if err := a.SetFrame(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := a.SetFrame(5); err != nil {
		t.Fatalf("same frame failed: %v", err)
	}
	if status := a.StartMatch(); status.Epoch != 1 {
		t.Fatalf("first match epoch = %d, want 1", status.Epoch)
	}
	if status := a.StartMatch(); status.Epoch != 2 {
		t.Fatalf("second match epoch = %d, want 2", status.Epoch)
	}
}

func TestAttachValidatesAndIsIdempotent(t *testing.T) {
	a := newArbiter(4, 3, 4)
	if _, err := a.Attach(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	first := mustAttach(t, a, "pad-1")
	if first.State != impl.DeviceAttached || first.Seat != -1 {
		t.Fatalf("attached device = %+v, want attached without a seat", first)
	}
	again := mustAttach(t, a, "pad-1")
	if again != first {
		t.Fatalf("second attach = %+v, want %+v", again, first)
	}
	stats := a.Stats()
	if stats.Devices != 1 || stats.Active != 1 {
		t.Fatalf("stats = %+v, want one active device", stats)
	}
	bad := newArbiter(0, 3, 4)
	if _, err := bad.Attach("pad-1"); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("bad config error = %v, want ErrInvalidConfig", err)
	}
}

func TestAttachBudgetCapsPendingDevices(t *testing.T) {
	a := newArbiter(4, 3, 1)
	mustAttach(t, a, "pad-1")
	if _, err := a.Attach("pad-2"); !errors.Is(err, impl.ErrPendingBudget) {
		t.Fatalf("over-budget attach error = %v, want ErrPendingBudget", err)
	}
	if _, ok := a.Device("pad-2"); ok {
		t.Fatal("rejected device was recorded")
	}
	if stats := a.Stats(); stats.Devices != 1 {
		t.Fatalf("stats = %+v, want one device", stats)
	}
}

func TestAssignSeatValidatesRangeAndAttachment(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	if err := a.AssignSeat("pad-1", -1); !errors.Is(err, impl.ErrSeatOutOfRange) {
		t.Fatalf("negative seat error = %v, want ErrSeatOutOfRange", err)
	}
	if err := a.AssignSeat("pad-1", 4); !errors.Is(err, impl.ErrSeatOutOfRange) {
		t.Fatalf("high seat error = %v, want ErrSeatOutOfRange", err)
	}
	if err := a.AssignSeat("pad-ghost", 0); !errors.Is(err, impl.ErrDeviceNotFound) {
		t.Fatalf("unknown device error = %v, want ErrDeviceNotFound", err)
	}
	mustSeat(t, a, "pad-1", 0)
	device, ok := a.Device("pad-1")
	if !ok || device.State != impl.DeviceSeated || device.Seat != 0 {
		t.Fatalf("device = %+v/%v, want seated on seat 0", device, ok)
	}
}

func TestAssignSeatConflictIsAtomic(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	mustAttach(t, a, "pad-2")
	if err := a.AssignSeat("pad-2", 0); !errors.Is(err, impl.ErrSeatTaken) {
		t.Fatalf("conflict error = %v, want ErrSeatTaken", err)
	}
	loser, ok := a.Device("pad-2")
	if !ok || loser.State != impl.DeviceAttached || loser.Seat != -1 {
		t.Fatalf("losing device = %+v/%v, want still attached without a seat", loser, ok)
	}
	owner, ok := a.Device("pad-1")
	if !ok || owner.Seat != 0 {
		t.Fatalf("owner device = %+v/%v, want seat 0", owner, ok)
	}
	info, ok := a.SeatInfo(0)
	if !ok || info.DeviceID != "pad-1" || info.Held {
		t.Fatalf("seat info = %+v/%v, want pad-1 on seat 0", info, ok)
	}
}

func TestAssignSameSeatIdempotentOtherSeatRejected(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.AssignSeat("pad-1", 0); err != nil {
		t.Fatalf("same seat assignment failed: %v", err)
	}
	if err := a.AssignSeat("pad-1", 1); !errors.Is(err, impl.ErrAlreadySeated) {
		t.Fatalf("second seat error = %v, want ErrAlreadySeated", err)
	}
	if info, ok := a.SeatInfo(1); ok {
		t.Fatalf("seat 1 = %+v, want it free", info)
	}
}

func TestAutoAssignSeatsSingleton(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	assignments, err := a.AutoAssign()
	if err != nil {
		t.Fatalf("AutoAssign failed: %v", err)
	}
	if len(assignments) != 1 || assignments[0].DeviceID != "pad-1" || assignments[0].Seat != 0 {
		t.Fatalf("assignments = %+v, want pad-1 on seat 0", assignments)
	}
	device, ok := a.Device("pad-1")
	if !ok || device.State != impl.DeviceSeated || device.Seat != 0 {
		t.Fatalf("device = %+v/%v, want seated on seat 0", device, ok)
	}
}

func TestAutoAssignUsesLowestFreeSeats(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustAttach(t, a, "pad-2")
	if err := a.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustAttach(t, a, "pad-3")
	assignments, err := a.AutoAssign()
	if err != nil {
		t.Fatalf("AutoAssign failed: %v", err)
	}
	if len(assignments) != 2 {
		t.Fatalf("assignments = %+v, want two", assignments)
	}
	if assignments[0].DeviceID != "pad-2" || assignments[0].Seat != 1 {
		t.Fatalf("first assignment = %+v, want pad-2 on seat 1", assignments[0])
	}
	if assignments[1].DeviceID != "pad-3" || assignments[1].Seat != 2 {
		t.Fatalf("second assignment = %+v, want pad-3 on seat 2", assignments[1])
	}
}

func TestDetachHoldsSeat(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	device, err := a.Detach("pad-1")
	if err != nil {
		t.Fatalf("Detach failed: %v", err)
	}
	if device.State != impl.DeviceHeld || device.Seat != 0 || device.HeldUntilFrame != 13 {
		t.Fatalf("detached device = %+v, want seat 0 held until frame 13", device)
	}
	info, ok := a.SeatInfo(0)
	if !ok || !info.Held || info.DeviceID != "pad-1" || info.HeldUntilFrame != 13 {
		t.Fatalf("seat info = %+v/%v, want a held seat 0", info, ok)
	}
	if stats := a.Stats(); stats.Held != 1 {
		t.Fatalf("stats = %+v, want one held seat", stats)
	}
	if match := a.Match(); !match.Paused || match.ActiveDevices != 0 || match.HeldSeats != 1 {
		t.Fatalf("match = %+v, want a paused match with one held seat", match)
	}
}

func TestHoldExpiresAfterFrames(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := a.Detach("pad-1"); err != nil {
		t.Fatalf("Detach failed: %v", err)
	}
	if err := a.SetFrame(13); err != nil {
		t.Fatalf("SetFrame(13) failed: %v", err)
	}
	if info, ok := a.SeatInfo(0); !ok || !info.Held {
		t.Fatalf("seat at frame 13 = %+v/%v, want still held", info, ok)
	}
	if err := a.SetFrame(14); err != nil {
		t.Fatalf("SetFrame(14) failed: %v", err)
	}
	if info, ok := a.SeatInfo(0); ok {
		t.Fatalf("seat at frame 14 = %+v, want it released", info)
	}
	device, ok := a.Device("pad-1")
	if !ok || device.State != impl.DeviceReleased || device.Seat != -1 {
		t.Fatalf("device = %+v/%v, want released without a seat", device, ok)
	}
	if stats := a.Stats(); stats.Held != 0 || stats.Released != 1 {
		t.Fatalf("stats = %+v, want no held seat and one released device", stats)
	}
}

func TestReattachWithinHoldRestoresSeat(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := a.Detach("pad-1"); err != nil {
		t.Fatalf("Detach failed: %v", err)
	}
	if err := a.SetFrame(12); err != nil {
		t.Fatalf("SetFrame(12) failed: %v", err)
	}
	device, err := a.Reattach("pad-1")
	if err != nil {
		t.Fatalf("Reattach failed: %v", err)
	}
	if device.State != impl.DeviceSeated || device.Seat != 0 {
		t.Fatalf("reattached device = %+v, want seated on seat 0", device)
	}
	info, ok := a.SeatInfo(0)
	if !ok || info.Held || info.DeviceID != "pad-1" {
		t.Fatalf("seat info = %+v/%v, want pad-1 actively on seat 0", info, ok)
	}
	if match := a.Match(); match.Paused || match.ActiveDevices != 1 {
		t.Fatalf("match = %+v, want an active unpaused match", match)
	}
}

func TestAllDetachedPausesMatch(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustAttach(t, a, "pad-2")
	mustSeat(t, a, "pad-2", 1)
	if err := a.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := a.Detach("pad-1"); err != nil {
		t.Fatalf("Detach(pad-1) failed: %v", err)
	}
	if err := a.SetFrame(11); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := a.Detach("pad-2"); err != nil {
		t.Fatalf("Detach(pad-2) failed: %v", err)
	}
	match := a.Match()
	if !match.Paused || match.ActiveDevices != 0 || match.HeldSeats != 2 {
		t.Fatalf("match = %+v, want paused with two held seats", match)
	}
	if stats := a.Stats(); stats.Active != 0 || stats.Held != 2 {
		t.Fatalf("stats = %+v, want two held devices", stats)
	}
}

func TestSnapshotRestorePreservesSeatsAndHolds(t *testing.T) {
	a := newArbiter(4, 3, 4)
	if err := a.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	mustAttach(t, a, "pad-2")
	mustAttach(t, a, "pad-3")
	mustSeat(t, a, "pad-3", 1)
	if err := a.SetFrame(10); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if _, err := a.Detach("pad-3"); err != nil {
		t.Fatalf("Detach failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(4, 3, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if restored.Match() != a.Match() {
		t.Fatalf("restored match = %+v, want %+v", restored.Match(), a.Match())
	}
	seated, ok := restored.Device("pad-1")
	if !ok || seated.State != impl.DeviceSeated || seated.Seat != 0 {
		t.Fatalf("restored pad-1 = %+v/%v, want seated on seat 0", seated, ok)
	}
	held, ok := restored.Device("pad-3")
	if !ok || held.State != impl.DeviceHeld || held.HeldUntilFrame != 13 {
		t.Fatalf("restored pad-3 = %+v/%v, want seat held until frame 13", held, ok)
	}
	if info, ok := restored.SeatInfo(1); !ok || !info.Held {
		t.Fatalf("restored seat 1 = %+v/%v, want held", info, ok)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newArbiter(4, 3, 4)
	mustAttach(t, a, "pad-1")
	mustSeat(t, a, "pad-1", 0)
	before := a.Stats()
	if err := a.Restore([]byte("not-an-arbiter-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	device, ok := a.Device("pad-1")
	if !ok || device.State != impl.DeviceSeated || device.Seat != 0 {
		t.Fatalf("device after bad restore = %+v/%v, want seated on seat 0", device, ok)
	}
	if a.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", a.Stats(), before)
	}
}

func TestAutoAssignAtomicWhenSeatsRunOut(t *testing.T) {
	a := newArbiter(1, 3, 4)
	mustAttach(t, a, "pad-1")
	if err := a.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustAttach(t, a, "pad-2")
	assignments, err := a.AutoAssign()
	if !errors.Is(err, impl.ErrSeatTaken) {
		t.Fatalf("over-capacity assign error = %v, want ErrSeatTaken", err)
	}
	if assignments != nil {
		t.Fatalf("assignments = %+v, want nil on failure", assignments)
	}
	for _, deviceID := range []string{"pad-1", "pad-2"} {
		device, ok := a.Device(deviceID)
		if !ok || device.State != impl.DeviceAttached || device.Seat != -1 {
			t.Fatalf("device %q = %+v/%v, want still attached without a seat", deviceID, device, ok)
		}
	}
	if info, ok := a.SeatInfo(0); ok {
		t.Fatalf("seat 0 = %+v, want it free", info)
	}
}
