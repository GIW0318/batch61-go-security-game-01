package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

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

// PublicView is the view bound to a seat whose retired target is no longer
// available.
const PublicView = "public"

const snapshotFormat = "spectator-seat-coordinator/v1"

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
	cfg              SpectatorConfig
	frame            uint64
	seats            map[string]*SpectatorSeat
	waitlist         []waitingApplication
	switchCount      int
	switchRequests   int
	switchesApplied  int
	nextSeatSequence uint64
	mu               sync.Mutex
}

type waitingApplication struct {
	SpectatorID string
	TargetID    string
}

type snapshotPayload struct {
	Format           string               `json:"format"`
	Config           SpectatorConfig      `json:"config"`
	Frame            uint64               `json:"frame"`
	Seats            []SpectatorSeat      `json:"seats"`
	Waitlist         []waitingApplication `json:"waitlist"`
	SwitchCount      int                  `json:"switch_count"`
	SwitchRequests   int                  `json:"switch_requests"`
	SwitchesApplied  int                  `json:"switches_applied"`
	NextSeatSequence uint64               `json:"next_seat_sequence"`
}

// NewSpectatorSeatCoordinator builds an empty coordinator with the given
// limits.
func NewSpectatorSeatCoordinator(cfg SpectatorConfig) *SpectatorSeatCoordinator {
	return &SpectatorSeatCoordinator{
		cfg:   cfg,
		seats: make(map[string]*SpectatorSeat),
	}
}

// Config returns the limits the coordinator was built with.
func (c *SpectatorSeatCoordinator) Config() SpectatorConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetFrame advances the deterministic frame counter.
func (c *SpectatorSeatCoordinator) SetFrame(frame uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if frame < c.frame {
		return ErrFrameOrder
	}
	if frame == c.frame {
		return nil
	}
	c.frame = frame
	c.switchCount = 0
	c.advanceLocked()
	return nil
}

// Frame returns the current deterministic frame.
func (c *SpectatorSeatCoordinator) Frame() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frame
}

// Apply requests one spectator seat bound to the given target.
func (c *SpectatorSeatCoordinator) Apply(spectatorID, targetID string) (SpectatorSeat, error) {
	spectatorID = strings.TrimSpace(spectatorID)
	targetID = strings.TrimSpace(targetID)
	if spectatorID == "" || targetID == "" {
		return SpectatorSeat{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.DelayFrames <= 0 {
		return SpectatorSeat{}, ErrInvalidRequest
	}
	if c.hasSpectatorLocked(spectatorID) {
		return SpectatorSeat{}, ErrApplicationExists
	}
	if c.cfg.MaxSeats > 0 && c.activeSeatsLocked() >= c.cfg.MaxSeats {
		c.waitlist = append(c.waitlist, waitingApplication{
			SpectatorID: spectatorID,
			TargetID:    targetID,
		})
		return SpectatorSeat{}, ErrNoSeat
	}
	seat := c.createSeatLocked(spectatorID, targetID)
	return *seat, nil
}

// GrantNext turns the earliest waiting application into a holding seat when a
// seat is free.
func (c *SpectatorSeatCoordinator) GrantNext() (SpectatorSeat, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.waitlist) == 0 {
		return SpectatorSeat{}, false
	}
	if c.cfg.MaxSeats > 0 && c.activeSeatsLocked() >= c.cfg.MaxSeats {
		return SpectatorSeat{}, false
	}
	next := c.waitlist[0]
	c.waitlist = c.waitlist[1:]
	seat := c.createSeatLocked(next.SpectatorID, next.TargetID)
	return *seat, true
}

// RetireTarget clears the seats that currently follow the retired target.
func (c *SpectatorSeatCoordinator) RetireTarget(targetID string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	affected := 0
	for _, seat := range c.seats {
		if seat.State == SpectatorReleased {
			continue
		}
		matched := false
		if seat.TargetID == targetID {
			seat.TargetID = PublicView
			matched = true
		}
		if seat.PendingTarget == targetID {
			seat.PendingTarget = ""
			seat.EffectiveFrame = 0
			matched = true
		}
		if matched {
			affected++
		}
	}
	return affected
}

// Seat returns the seat record with the given identifier.
func (c *SpectatorSeatCoordinator) Seat(seatID string) (SpectatorSeat, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seat, ok := c.seats[seatID]
	if !ok {
		return SpectatorSeat{}, false
	}
	return *seat, true
}

// SwitchView schedules a view change at the next delayed frame boundary.
func (c *SpectatorSeatCoordinator) SwitchView(seatID, targetID string) (SpectatorSeat, error) {
	seatID = strings.TrimSpace(seatID)
	targetID = strings.TrimSpace(targetID)
	if seatID == "" || targetID == "" {
		return SpectatorSeat{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	seat, ok := c.seats[seatID]
	if !ok {
		return SpectatorSeat{}, ErrSeatNotFound
	}
	switch seat.State {
	case SpectatorReleased:
		return SpectatorSeat{}, ErrSeatReleased
	case SpectatorHolding:
		return SpectatorSeat{}, ErrSeatHolding
	}
	if c.cfg.MaxSwitchPerFrame > 0 && c.switchCount >= c.cfg.MaxSwitchPerFrame {
		return SpectatorSeat{}, ErrSwitchBudget
	}
	seat.PendingTarget = targetID
	seat.EffectiveFrame = c.nextBoundaryLocked(seat.BoundFrame)
	c.switchCount++
	c.switchRequests++
	return *seat, nil
}

// Disconnect releases a spectator seat immediately.
func (c *SpectatorSeatCoordinator) Disconnect(seatID string) error {
	seatID = strings.TrimSpace(seatID)
	if seatID == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	seat, ok := c.seats[seatID]
	if !ok {
		return ErrSeatNotFound
	}
	if seat.State == SpectatorReleased {
		return ErrSeatReleased
	}
	seat.State = SpectatorReleased
	seat.ReleasedFrame = c.frame
	seat.PendingTarget = ""
	seat.EffectiveFrame = 0
	return nil
}

// Stats reports seat occupancy and switch counters.
func (c *SpectatorSeatCoordinator) Stats() SpectatorStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := SpectatorStats{
		Seats:           len(c.seats),
		Waiting:         len(c.waitlist),
		SwitchRequests:  c.switchRequests,
		SwitchesApplied: c.switchesApplied,
	}
	for _, seat := range c.seats {
		switch seat.State {
		case SpectatorHolding:
			stats.Holding++
		case SpectatorWatching:
			stats.Watching++
		case SpectatorReleased:
			stats.Released++
		}
	}
	return stats
}

// Snapshot exports the coordinator state.
func (c *SpectatorSeatCoordinator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	seats := make([]SpectatorSeat, 0, len(c.seats))
	for _, seat := range c.seats {
		seats = append(seats, *seat)
	}
	waitlist := make([]waitingApplication, len(c.waitlist))
	copy(waitlist, c.waitlist)
	payload := snapshotPayload{
		Format:           snapshotFormat,
		Config:           c.cfg,
		Frame:            c.frame,
		Seats:            seats,
		Waitlist:         waitlist,
		SwitchCount:      c.switchCount,
		SwitchRequests:   c.switchRequests,
		SwitchesApplied:  c.switchesApplied,
		NextSeatSequence: c.nextSeatSequence,
	}
	return json.Marshal(payload)
}

// Restore replaces the coordinator state from a snapshot.
func (c *SpectatorSeatCoordinator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat {
		return ErrBadSnapshot
	}
	seats := make(map[string]*SpectatorSeat, len(payload.Seats))
	for i := range payload.Seats {
		seat := payload.Seats[i]
		if seat.SeatID == "" {
			return ErrBadSnapshot
		}
		if _, exists := seats[seat.SeatID]; exists {
			return ErrBadSnapshot
		}
		seats[seat.SeatID] = &seat
	}
	waitlist := make([]waitingApplication, len(payload.Waitlist))
	copy(waitlist, payload.Waitlist)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Config
	c.frame = payload.Frame
	c.seats = seats
	c.waitlist = waitlist
	c.switchCount = payload.SwitchCount
	c.switchRequests = payload.SwitchRequests
	c.switchesApplied = payload.SwitchesApplied
	c.nextSeatSequence = payload.NextSeatSequence
	return nil
}

func (c *SpectatorSeatCoordinator) activeSeatsLocked() int {
	count := 0
	for _, seat := range c.seats {
		if seat.State != SpectatorReleased {
			count++
		}
	}
	return count
}

func (c *SpectatorSeatCoordinator) hasSpectatorLocked(spectatorID string) bool {
	for _, seat := range c.seats {
		if seat.State != SpectatorReleased && seat.SpectatorID == spectatorID {
			return true
		}
	}
	for _, application := range c.waitlist {
		if application.SpectatorID == spectatorID {
			return true
		}
	}
	return false
}

func (c *SpectatorSeatCoordinator) createSeatLocked(spectatorID, targetID string) *SpectatorSeat {
	c.nextSeatSequence++
	seat := &SpectatorSeat{
		SeatID:       fmt.Sprintf("seat-%d", c.nextSeatSequence),
		SpectatorID:  spectatorID,
		TargetID:     targetID,
		State:        SpectatorHolding,
		AppliedFrame: c.frame,
		BoundFrame:   c.frame,
	}
	c.seats[seat.SeatID] = seat
	c.advanceSeatLocked(seat)
	return seat
}

func (c *SpectatorSeatCoordinator) advanceLocked() {
	for _, seat := range c.seats {
		c.advanceSeatLocked(seat)
	}
}

func (c *SpectatorSeatCoordinator) advanceSeatLocked(seat *SpectatorSeat) {
	if seat.State == SpectatorHolding && c.frame >= seat.BoundFrame+uint64(c.cfg.DelayFrames) {
		seat.State = SpectatorWatching
		seat.WatchingFrame = seat.BoundFrame + uint64(c.cfg.DelayFrames)
	}
	if seat.State == SpectatorWatching && seat.PendingTarget != "" && c.frame >= seat.EffectiveFrame {
		seat.TargetID = seat.PendingTarget
		seat.PendingTarget = ""
		seat.EffectiveFrame = 0
		c.switchesApplied++
	}
}

func (c *SpectatorSeatCoordinator) nextBoundaryLocked(boundFrame uint64) uint64 {
	delay := uint64(c.cfg.DelayFrames)
	stride := c.frame - boundFrame
	return boundFrame + (stride/delay+1)*delay
}
