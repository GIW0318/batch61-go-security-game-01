package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while reserving seats, suspending players and resuming a
// disconnected match session.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrSeatNotFound       = errors.New("seat not found")
	ErrSeatExists         = errors.New("seat already exists")
	ErrSeatBudget         = errors.New("seat budget exhausted")
	ErrSeatSuspended      = errors.New("seat is suspended")
	ErrSeatReleased       = errors.New("seat is released")
	ErrSeatOnline         = errors.New("seat is online")
	ErrCredentialMismatch = errors.New("resume credential mismatch")
	ErrCredentialConsumed = errors.New("resume credential already consumed")
	ErrFrameOrder         = errors.New("frame order violated")
	ErrBadSnapshot        = errors.New("malformed resume snapshot")
)

// ResumeConfig carries the seat bound of one match and the number of frames a
// disconnected seat is kept before it is released. A non-positive MaxSeats
// means no bound.
type ResumeConfig struct {
	MaxSeats        int
	RetentionFrames int
}

// SeatState is the lifecycle state of one reserved match seat.
type SeatState string

const (
	SeatOnlineState    SeatState = "online"
	SeatSuspendedState SeatState = "suspended"
	SeatReleasedState  SeatState = "released"
)

// Seat describes one reserved seat of a match.
type Seat struct {
	SeatID           string
	MatchID          string
	PlayerID         string
	State            SeatState
	JoinedFrame      uint64
	ConfirmedFrame   uint64
	SuspendedFrame   uint64
	DeadlineFrame    uint64
	ResumeCredential string
	CredentialUsed   bool
}

// ResumeTicket is handed to a disconnected player and bound to the latest
// confirmed frame of the seat.
type ResumeTicket struct {
	SeatID         string
	Credential     string
	ConfirmedFrame uint64
	DeadlineFrame  uint64
}

// ResumeResult reports the frames that must be replayed after a successful
// resume.
type ResumeResult struct {
	SeatID     string
	Credential string
	FromFrame  uint64
	ToFrame    uint64
	Baseline   bool
	Increments []uint64
}

// ResumeStats reports the current occupancy of the coordinator.
type ResumeStats struct {
	Seats            int
	Online           int
	Suspended        int
	Released         int
	Resumes          int
	RetentionExpired int
	Keyframes        int
}

// SessionResumeCoordinator owns match seats, their confirmation frames and the
// short-lived resume credentials issued on disconnect.
type SessionResumeCoordinator struct {
	cfg ResumeConfig
	mu  sync.Mutex
}

// NewSessionResumeCoordinator builds an empty coordinator with the given
// limits.
func NewSessionResumeCoordinator(cfg ResumeConfig) *SessionResumeCoordinator {
	return &SessionResumeCoordinator{cfg: cfg}
}

// Config returns the limits the coordinator was built with.
func (c *SessionResumeCoordinator) Config() ResumeConfig {
	return c.cfg
}

// SetFrame advances the deterministic frame counter used by the coordinator.
func (c *SessionResumeCoordinator) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current deterministic frame.
func (c *SessionResumeCoordinator) Frame() uint64 {
	return 0
}

// Join reserves a seat for one player in one match.
func (c *SessionResumeCoordinator) Join(matchID, playerID string) (Seat, error) {
	return Seat{}, errNotImplemented
}

// Disconnect suspends an online seat and issues a resume credential.
func (c *SessionResumeCoordinator) Disconnect(seatID string) (ResumeTicket, error) {
	return ResumeTicket{}, errNotImplemented
}

// Resume restores a suspended seat and returns the increments that follow the
// last confirmed frame.
func (c *SessionResumeCoordinator) Resume(seatID, credential string) (ResumeResult, error) {
	return ResumeResult{}, errNotImplemented
}

// Confirm advances the latest confirmed frame of an online seat.
func (c *SessionResumeCoordinator) Confirm(seatID string, frame uint64) error {
	return errNotImplemented
}

// Release frees a seat and keeps its record for inspection.
func (c *SessionResumeCoordinator) Release(seatID string) error {
	return errNotImplemented
}

// Seat returns the seat record with the given identifier.
func (c *SessionResumeCoordinator) Seat(seatID string) (Seat, bool) {
	return Seat{}, false
}

// MarkKeyframe records the latest keyframe of the match frame stream.
func (c *SessionResumeCoordinator) MarkKeyframe(frame uint64) error {
	return errNotImplemented
}

// Stats reports seat counts and resume counters.
func (c *SessionResumeCoordinator) Stats() ResumeStats {
	return ResumeStats{}
}

// Snapshot exports the coordinator state.
func (c *SessionResumeCoordinator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the coordinator state from a snapshot.
func (c *SessionResumeCoordinator) Restore(data []byte) error {
	return errNotImplemented
}
