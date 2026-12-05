package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while attaching gamepads, assigning seats and handling
// disconnected gamepads.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrInvalidConfig  = errors.New("invalid arbiter config")
	ErrFrameOrder     = errors.New("frame order violation")
	ErrDeviceNotFound = errors.New("device not found")
	ErrDeviceHeld     = errors.New("device seat still held")
	ErrSeatOutOfRange = errors.New("seat out of range")
	ErrSeatTaken      = errors.New("seat already taken")
	ErrSeatHeld       = errors.New("seat still held")
	ErrAlreadySeated  = errors.New("device already seated elsewhere")
	ErrPendingBudget  = errors.New("pending attach budget exhausted")
	ErrNotAttached    = errors.New("device not attached")
	ErrNotHeld        = errors.New("device seat not held")
	ErrBadSnapshot    = errors.New("malformed arbiter snapshot")
)

// PadConfig carries the local seat count, the hold duration in logical frames
// and the pending attach budget.
type PadConfig struct {
	Seats      int
	HoldFrames uint64
	MaxPending int
}

// DeviceState is the state of one local gamepad record.
type DeviceState string

const (
	// DeviceDetached marks a gamepad that never attached.
	DeviceDetached DeviceState = "detached"
	// DeviceAttached marks an attached gamepad without a seat.
	DeviceAttached DeviceState = "attached"
	// DeviceSeated marks an attached gamepad with a seat.
	DeviceSeated DeviceState = "seated"
	// DeviceHeld marks a disconnected gamepad whose seat is still held.
	DeviceHeld DeviceState = "held"
	// DeviceReleased marks a gamepad whose seat hold expired.
	DeviceReleased DeviceState = "released"
)

// PadDevice is one local gamepad record.
type PadDevice struct {
	DeviceID       string
	State          DeviceState
	Seat           int
	AttachedFrame  uint64
	DetachedFrame  uint64
	HeldUntilFrame uint64
}

// SeatInfo reports the current holder of one seat.
type SeatInfo struct {
	Seat           int
	DeviceID       string
	Held           bool
	HeldUntilFrame uint64
}

// SeatAssignment is one device-to-seat pair produced by AutoAssign.
type SeatAssignment struct {
	DeviceID string
	Seat     int
}

// MatchStatus reports the local match pause state.
type MatchStatus struct {
	Frame         uint64
	Paused        bool
	ActiveDevices int
	HeldSeats     int
	Epoch         uint64
}

// PadStats reports device and seat occupancy.
type PadStats struct {
	Devices  int
	Active   int
	Held     int
	Released int
	Seats    int
	Paused   bool
	Frame    uint64
}

// GamepadDeviceArbiter owns local gamepads, the player seat table and the
// pause state of the local match.
type GamepadDeviceArbiter struct {
	cfg PadConfig
	mu  sync.Mutex
}

// NewGamepadDeviceArbiter builds an empty arbiter with the given bounds.
func NewGamepadDeviceArbiter(cfg PadConfig) *GamepadDeviceArbiter {
	return &GamepadDeviceArbiter{cfg: cfg}
}

// Config returns the local seat count, hold duration and pending budget.
func (a *GamepadDeviceArbiter) Config() PadConfig {
	return a.cfg
}

// SetFrame moves the logical frame. Frames must not go backwards.
func (a *GamepadDeviceArbiter) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current logical frame.
func (a *GamepadDeviceArbiter) Frame() uint64 {
	return 0
}

// StartMatch opens a new local match and advances the match epoch.
func (a *GamepadDeviceArbiter) StartMatch() MatchStatus {
	return MatchStatus{}
}

// Attach records one local gamepad at the current logical frame.
func (a *GamepadDeviceArbiter) Attach(deviceID string) (PadDevice, error) {
	return PadDevice{}, errNotImplemented
}

// AssignSeat binds one attached gamepad to one seat atomically.
func (a *GamepadDeviceArbiter) AssignSeat(deviceID string, seat int) error {
	return errNotImplemented
}

// AutoAssign seats every attached gamepad in stable device order or changes
// nothing when free seats are insufficient.
func (a *GamepadDeviceArbiter) AutoAssign() ([]SeatAssignment, error) {
	return nil, errNotImplemented
}

// Detach disconnects one gamepad. A seated gamepad keeps its seat for the
// configured hold duration.
func (a *GamepadDeviceArbiter) Detach(deviceID string) (PadDevice, error) {
	return PadDevice{}, errNotImplemented
}

// Reattach restores a disconnected gamepad to its still-held seat.
func (a *GamepadDeviceArbiter) Reattach(deviceID string) (PadDevice, error) {
	return PadDevice{}, errNotImplemented
}

// SeatInfo returns the current holder of one seat.
func (a *GamepadDeviceArbiter) SeatInfo(seat int) (SeatInfo, bool) {
	return SeatInfo{}, false
}

// Device returns one gamepad record.
func (a *GamepadDeviceArbiter) Device(deviceID string) (PadDevice, bool) {
	return PadDevice{}, false
}

// Match reports the local pause state.
func (a *GamepadDeviceArbiter) Match() MatchStatus {
	return MatchStatus{}
}

// Stats reports device and seat occupancy.
func (a *GamepadDeviceArbiter) Stats() PadStats {
	return PadStats{}
}

// Snapshot exports the configuration, device records, seats and pause state.
func (a *GamepadDeviceArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *GamepadDeviceArbiter) Restore(data []byte) error {
	return errNotImplemented
}
