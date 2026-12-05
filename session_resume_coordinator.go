package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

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

const resumeSnapshotVersion = 1

type resumeSnapshot struct {
	Version          int          `json:"version"`
	Config           ResumeConfig `json:"config"`
	Frame            uint64       `json:"frame"`
	NextSeatID       uint64       `json:"next_seat_id"`
	Keyframe         uint64       `json:"keyframe"`
	HasKeyframe      bool         `json:"has_keyframe"`
	KeyframeMarks    int          `json:"keyframe_marks"`
	Resumes          int          `json:"resumes"`
	RetentionExpired int          `json:"retention_expired"`
	Seats            []Seat       `json:"seats"`
}

// SessionResumeCoordinator owns match seats, their confirmation frames and the
// short-lived resume credentials issued on disconnect.
type SessionResumeCoordinator struct {
	cfg                   ResumeConfig
	mu                    sync.Mutex
	frame                 uint64
	nextSeatID            uint64
	seats                 map[string]Seat
	resumeCount           int
	retentionExpiredCount int
	keyframe              uint64
	hasKeyframe           bool
	keyframeMarkCount     int
}

// NewSessionResumeCoordinator builds an empty coordinator with the given
// limits.
func NewSessionResumeCoordinator(cfg ResumeConfig) *SessionResumeCoordinator {
	return &SessionResumeCoordinator{
		cfg:        cfg,
		nextSeatID: 1,
		seats:      make(map[string]Seat),
	}
}

// Config returns the limits the coordinator was built with.
func (c *SessionResumeCoordinator) Config() ResumeConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetFrame advances the deterministic frame counter used by the coordinator.
func (c *SessionResumeCoordinator) SetFrame(frame uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if frame < c.frame {
		return ErrFrameOrder
	}

	c.frame = frame
	c.expireLocked(frame)
	return nil
}

// Frame returns the current deterministic frame.
func (c *SessionResumeCoordinator) Frame() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frame
}

// Join reserves a seat for one player in one match.
func (c *SessionResumeCoordinator) Join(matchID, playerID string) (Seat, error) {
	matchID = strings.TrimSpace(matchID)
	playerID = strings.TrimSpace(playerID)
	if matchID == "" || playerID == "" {
		return Seat{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)

	activeSeats := 0
	for _, seat := range c.seats {
		if seat.MatchID != matchID || seat.State == SeatReleasedState {
			continue
		}
		activeSeats++
		if seat.PlayerID == playerID &&
			(seat.State == SeatOnlineState || seat.State == SeatSuspendedState) {
			return Seat{}, ErrSeatExists
		}
	}

	if c.cfg.MaxSeats > 0 && activeSeats >= c.cfg.MaxSeats {
		return Seat{}, ErrSeatBudget
	}

	seatID := c.allocateSeatIDLocked()
	seat := Seat{
		SeatID:         seatID,
		MatchID:        matchID,
		PlayerID:       playerID,
		State:          SeatOnlineState,
		JoinedFrame:    c.frame,
		ConfirmedFrame: c.frame,
	}
	c.seats[seatID] = seat
	return seat, nil
}

// Disconnect suspends an online seat and issues a resume credential.
func (c *SessionResumeCoordinator) Disconnect(seatID string) (ResumeTicket, error) {
	seatID = strings.TrimSpace(seatID)
	if seatID == "" {
		return ResumeTicket{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seat, exists := c.seats[seatID]
	if !exists {
		return ResumeTicket{}, ErrSeatNotFound
	}

	switch seat.State {
	case SeatSuspendedState:
		return ResumeTicket{}, ErrSeatSuspended
	case SeatReleasedState:
		return ResumeTicket{}, ErrSeatReleased
	case SeatOnlineState:
		if c.cfg.RetentionFrames <= 0 {
			return ResumeTicket{}, ErrInvalidRequest
		}

		credential, err := newResumeCredential()
		if err != nil {
			return ResumeTicket{}, fmt.Errorf("issue resume credential: %w", err)
		}

		suspendedFrame := c.frame
		deadlineFrame := suspendedFrame + uint64(c.cfg.RetentionFrames)
		seat.State = SeatSuspendedState
		seat.SuspendedFrame = suspendedFrame
		seat.DeadlineFrame = deadlineFrame
		seat.ResumeCredential = credential
		seat.CredentialUsed = false
		c.seats[seatID] = seat

		return ResumeTicket{
			SeatID:         seat.SeatID,
			Credential:     credential,
			ConfirmedFrame: seat.ConfirmedFrame,
			DeadlineFrame:  deadlineFrame,
		}, nil
	default:
		return ResumeTicket{}, ErrSeatReleased
	}
}

// Resume restores a suspended seat and returns the increments that follow the
// last confirmed frame.
func (c *SessionResumeCoordinator) Resume(seatID, credential string) (ResumeResult, error) {
	seatID = strings.TrimSpace(seatID)
	if seatID == "" {
		return ResumeResult{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seat, exists := c.seats[seatID]
	if !exists {
		return ResumeResult{}, ErrSeatNotFound
	}

	if seat.State == SeatReleasedState {
		return ResumeResult{}, ErrSeatReleased
	}

	if seat.State == SeatOnlineState {
		if seat.CredentialUsed && credential == seat.ResumeCredential {
			return ResumeResult{}, ErrCredentialConsumed
		}
		return ResumeResult{}, ErrSeatOnline
	}

	if credential != seat.ResumeCredential {
		return ResumeResult{}, ErrCredentialMismatch
	}
	if seat.CredentialUsed {
		return ResumeResult{}, ErrCredentialConsumed
	}

	fromFrame, baseline := c.resumeStartLocked(seat)
	toFrame := c.frame
	increments := make([]uint64, 0)
	if fromFrame <= toFrame {
		for frame := fromFrame; frame <= toFrame; frame++ {
			increments = append(increments, frame)
		}
	}

	result := ResumeResult{
		SeatID:     seat.SeatID,
		Credential: credential,
		FromFrame:  fromFrame,
		ToFrame:    toFrame,
		Baseline:   baseline,
		Increments: increments,
	}

	seat.State = SeatOnlineState
	seat.CredentialUsed = true
	seat.ConfirmedFrame = toFrame
	c.seats[seatID] = seat
	c.resumeCount++

	return result, nil
}

// Confirm advances the latest confirmed frame of an online seat.
func (c *SessionResumeCoordinator) Confirm(seatID string, frame uint64) error {
	seatID = strings.TrimSpace(seatID)
	if seatID == "" {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seat, exists := c.seats[seatID]
	if !exists {
		return ErrSeatNotFound
	}

	if seat.State == SeatSuspendedState {
		return ErrSeatSuspended
	}
	if seat.State == SeatReleasedState {
		return ErrSeatReleased
	}

	if frame <= seat.ConfirmedFrame || frame > c.frame {
		return ErrFrameOrder
	}

	seat.ConfirmedFrame = frame
	c.seats[seatID] = seat
	return nil
}

// Release frees a seat and keeps its record for inspection.
func (c *SessionResumeCoordinator) Release(seatID string) error {
	seatID = strings.TrimSpace(seatID)
	if seatID == "" {
		return ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seat, exists := c.seats[seatID]
	if !exists {
		return ErrSeatNotFound
	}
	if seat.State == SeatReleasedState {
		return ErrSeatReleased
	}

	seat.State = SeatReleasedState
	c.seats[seatID] = seat
	return nil
}

// Seat returns the seat record with the given identifier.
func (c *SessionResumeCoordinator) Seat(seatID string) (Seat, bool) {
	seatID = strings.TrimSpace(seatID)

	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seat, exists := c.seats[seatID]
	return seat, exists
}

// MarkKeyframe records the latest keyframe of the match frame stream.
func (c *SessionResumeCoordinator) MarkKeyframe(frame uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.keyframe = frame
	c.hasKeyframe = true
	c.keyframeMarkCount++
	return nil
}

// Stats returns the current occupancy and lifecycle counters.
func (c *SessionResumeCoordinator) Stats() ResumeStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	stats := ResumeStats{
		Seats:            len(c.seats),
		Resumes:          c.resumeCount,
		RetentionExpired: c.retentionExpiredCount,
		Keyframes:        c.keyframeMarkCount,
	}

	for _, seat := range c.seats {
		switch seat.State {
		case SeatOnlineState:
			stats.Online++
		case SeatSuspendedState:
			stats.Suspended++
		case SeatReleasedState:
			stats.Released++
		}
	}

	return stats
}

// Snapshot serializes the complete coordinator state.
func (c *SessionResumeCoordinator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.expireLocked(c.frame)
	seats := make([]Seat, 0, len(c.seats))
	for _, seat := range c.seats {
		seats = append(seats, seat)
	}
	sort.Slice(seats, func(i, j int) bool {
		return seats[i].SeatID < seats[j].SeatID
	})

	snapshot := resumeSnapshot{
		Version:          resumeSnapshotVersion,
		Config:           c.cfg,
		Frame:            c.frame,
		NextSeatID:       c.nextSeatID,
		Keyframe:         c.keyframe,
		HasKeyframe:      c.hasKeyframe,
		KeyframeMarks:    c.keyframeMarkCount,
		Resumes:          c.resumeCount,
		RetentionExpired: c.retentionExpiredCount,
		Seats:            seats,
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode resume snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the coordinator state with a previously produced snapshot.
// Invalid snapshots leave the current coordinator unchanged.
func (c *SessionResumeCoordinator) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var snapshot resumeSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Version != resumeSnapshotVersion || snapshot.Seats == nil {
		return ErrBadSnapshot
	}
	if snapshot.Resumes < 0 || snapshot.RetentionExpired < 0 || snapshot.KeyframeMarks < 0 {
		return ErrBadSnapshot
	}

	seats := make(map[string]Seat, len(snapshot.Seats))
	for _, seat := range snapshot.Seats {
		if strings.TrimSpace(seat.SeatID) == "" ||
			strings.TrimSpace(seat.MatchID) == "" ||
			strings.TrimSpace(seat.PlayerID) == "" {
			return ErrBadSnapshot
		}
		switch seat.State {
		case SeatOnlineState, SeatSuspendedState, SeatReleasedState:
		default:
			return ErrBadSnapshot
		}
		if _, exists := seats[seat.SeatID]; exists {
			return ErrBadSnapshot
		}
		seats[seat.SeatID] = seat
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.cfg = snapshot.Config
	c.frame = snapshot.Frame
	c.nextSeatID = snapshot.NextSeatID
	if c.nextSeatID == 0 {
		c.nextSeatID = 1
	}
	c.seats = seats
	c.resumeCount = snapshot.Resumes
	c.retentionExpiredCount = snapshot.RetentionExpired
	c.keyframe = snapshot.Keyframe
	c.hasKeyframe = snapshot.HasKeyframe
	c.keyframeMarkCount = snapshot.KeyframeMarks
	return nil
}

func (c *SessionResumeCoordinator) allocateSeatIDLocked() string {
	for {
		seatID := fmt.Sprintf("seat-%d", c.nextSeatID)
		c.nextSeatID++
		if _, exists := c.seats[seatID]; !exists {
			return seatID
		}
	}
}

func (c *SessionResumeCoordinator) expireLocked(frame uint64) {
	for seatID, seat := range c.seats {
		if seat.State == SeatSuspendedState && frame > seat.DeadlineFrame {
			seat.State = SeatReleasedState
			c.seats[seatID] = seat
			c.retentionExpiredCount++
		}
	}
}

func (c *SessionResumeCoordinator) resumeStartLocked(seat Seat) (uint64, bool) {
	startFrame := seat.ConfirmedFrame + 1
	baseline := false
	if c.hasKeyframe && seat.ConfirmedFrame < c.keyframe {
		startFrame = c.keyframe + 1
		baseline = true
	}
	return startFrame, baseline
}

func newResumeCredential() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return "rc-" + hex.EncodeToString(raw[:]), nil
}
