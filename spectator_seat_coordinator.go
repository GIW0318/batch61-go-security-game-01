package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while granting spectator seats and changing their view.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrApplicationExists = errors.New("application already exists")
	ErrNoSeat            = errors.New("no spectator seat available")
	ErrSeatNotFound      = errors.New("seat not found")
	ErrSeatReleased      = errors.New("seat is released")
	ErrSeatHolding       = errors.New("seat is still delaying")
	ErrSwitchBudget      = errors.New("switch budget exhausted")
	ErrFrameOrder        = errors.New("frame order violated")
	ErrBadSnapshot       = errors.New("malformed spectator snapshot")
)

// SpectatorConfig carries the seat bound, the fixed frame delay and the
// per-frame view switch budget. A non-positive MaxSeats or MaxSwitchPerFrame
// means no bound.
type SpectatorConfig struct {
	MaxSeats          int
	DelayFrames       int
	MaxSwitchPerFrame int
}

// SpectatorState is the lifecycle state of one spectator seat.
type SpectatorState string

const (
	SpectatorHolding  SpectatorState = "holding"
	SpectatorWatching SpectatorState = "watching"
	SpectatorReleased SpectatorState = "released"
)

// SpectatorSeat describes one spectator seat and its view binding.
type SpectatorSeat struct {
	SeatID         string
	SpectatorID    string
	TargetID       string
	PendingTarget  string
	EffectiveFrame uint64
	State          SpectatorState
	AppliedFrame   uint64
	BoundFrame     uint64
	WatchingFrame  uint64
	ReleasedFrame  uint64
}

// SpectatorStats reports seat occupancy and switch counters.
type SpectatorStats struct {
	Seats           int
	Holding         int
	Watching        int
	Released        int
	Waiting         int
	SwitchRequests  int
	SwitchesApplied int
}

// SpectatorSeatCoordinator owns spectator seats, their delayed view bindings
// and the pending applications that wait for a free seat.
type SpectatorSeatCoordinator struct {
	cfg SpectatorConfig
	mu  sync.Mutex
}

// NewSpectatorSeatCoordinator builds an empty coordinator with the given
// limits.
func NewSpectatorSeatCoordinator(cfg SpectatorConfig) *SpectatorSeatCoordinator {
	return &SpectatorSeatCoordinator{cfg: cfg}
}

// Config returns the limits the coordinator was built with.
func (c *SpectatorSeatCoordinator) Config() SpectatorConfig {
	return c.cfg
}

// SetFrame advances the deterministic frame counter.
func (c *SpectatorSeatCoordinator) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current deterministic frame.
func (c *SpectatorSeatCoordinator) Frame() uint64 {
	return 0
}

// Apply requests one spectator seat bound to the given target.
func (c *SpectatorSeatCoordinator) Apply(spectatorID, targetID string) (SpectatorSeat, error) {
	return SpectatorSeat{}, errNotImplemented
}

// GrantNext turns the earliest waiting application into a holding seat when a
// seat is free.
func (c *SpectatorSeatCoordinator) GrantNext() (SpectatorSeat, bool) {
	return SpectatorSeat{}, false
}

// RetireTarget clears the seats that currently follow the retired target.
func (c *SpectatorSeatCoordinator) RetireTarget(targetID string) int {
	return 0
}

// Seat returns the seat record with the given identifier.
func (c *SpectatorSeatCoordinator) Seat(seatID string) (SpectatorSeat, bool) {
	return SpectatorSeat{}, false
}

// SwitchView schedules a view change at the next delayed frame boundary.
func (c *SpectatorSeatCoordinator) SwitchView(seatID, targetID string) (SpectatorSeat, error) {
	return SpectatorSeat{}, errNotImplemented
}

// Disconnect releases a spectator seat immediately.
func (c *SpectatorSeatCoordinator) Disconnect(seatID string) error {
	return errNotImplemented
}

// Stats reports seat occupancy and switch counters.
func (c *SpectatorSeatCoordinator) Stats() SpectatorStats {
	return SpectatorStats{}
}

// Snapshot exports the coordinator state.
func (c *SpectatorSeatCoordinator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the coordinator state from a snapshot.
func (c *SpectatorSeatCoordinator) Restore(data []byte) error {
	return errNotImplemented
}
