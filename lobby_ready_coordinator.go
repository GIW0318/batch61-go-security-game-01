package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Room lifecycle states.
const (
	stateWaiting   = "waiting"
	stateCountdown = "countdown"
	stateStarted   = "started"
)

// Errors reported while seating players, tracking ready marks and running the
// countdown of one room.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrRoomExists      = errors.New("room already exists")
	ErrRoomUnknown     = errors.New("room unknown")
	ErrPlayerSeated    = errors.New("player already seated in this room")
	ErrPlayerBusy      = errors.New("player seated in another room")
	ErrPlayerNotSeated = errors.New("player not seated")
	ErrRoomFull        = errors.New("room seat limit reached")
	ErrRoomStarted     = errors.New("room already started")
	ErrFrameOrder      = errors.New("frame moved backwards")
	ErrFrameBudget     = errors.New("ready change frame budget exhausted")
	ErrBadSnapshot     = errors.New("malformed lobby snapshot")
)

// LobbyConfig bounds seats, countdown length and per-frame ready changes.
type LobbyConfig struct {
	MaxSeats                int
	MinSeats                int
	CountdownFrames         int64
	MaxReadyChangesPerFrame int
}

// Seat is one occupied seat in a room.
type Seat struct {
	SeatIndex int
	PlayerID  string
	Ready     bool
}

// RoomState is the observable state of one room.
type RoomState struct {
	RoomID       string
	State        string
	Host         string
	Seats        []Seat
	CountdownEnd int64
	StartSeats   []Seat
	Frame        int64
}

// LobbyStats reports room, seat, ready and migration counters.
type LobbyStats struct {
	Rooms        int
	Seats        int
	ReadySeats   int
	StartedRooms int
	Migrations   int
}

// room is the internal mutable state of one room.
type room struct {
	id           string
	state        string
	host         string
	seats        []Seat // sorted by SeatIndex
	countdownEnd int64
	startSeats   []Seat
	frame        int64
	requests     map[string]struct{}
	frameChanges map[int64]int
}

// LobbyReadyCoordinator owns rooms, seats, ready marks and countdowns.
type LobbyReadyCoordinator struct {
	mu         sync.Mutex
	cfg        LobbyConfig
	rooms      map[string]*room
	playerRoom map[string]string
	migrations int
}

// NewLobbyReadyCoordinator builds an empty coordinator with the given limits.
func NewLobbyReadyCoordinator(cfg LobbyConfig) *LobbyReadyCoordinator {
	return &LobbyReadyCoordinator{
		cfg:        cfg,
		rooms:      make(map[string]*room),
		playerRoom: make(map[string]string),
	}
}

// Config returns the limits the coordinator was built with.
func (c *LobbyReadyCoordinator) Config() LobbyConfig {
	return c.cfg
}

// CreateRoom registers one room under the configured seat limit.
func (c *LobbyReadyCoordinator) CreateRoom(roomID string) error {
	if strings.TrimSpace(roomID) == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.rooms[roomID]; ok {
		return ErrRoomExists
	}
	c.rooms[roomID] = &room{
		id:           roomID,
		state:        stateWaiting,
		requests:     make(map[string]struct{}),
		frameChanges: make(map[int64]int),
	}
	return nil
}

// Join seats one player in a room and reports the assigned seat.
func (c *LobbyReadyCoordinator) Join(roomID, playerID string) (Seat, error) {
	if strings.TrimSpace(playerID) == "" {
		return Seat{}, ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return Seat{}, ErrRoomUnknown
	}
	if r.state == stateStarted {
		return Seat{}, ErrRoomStarted
	}
	if other, seated := c.playerRoom[playerID]; seated {
		if other == roomID {
			return Seat{}, ErrPlayerSeated
		}
		return Seat{}, ErrPlayerBusy
	}
	if len(r.seats) >= c.cfg.MaxSeats {
		return Seat{}, ErrRoomFull
	}
	used := make(map[int]bool, len(r.seats))
	for _, s := range r.seats {
		used[s.SeatIndex] = true
	}
	index := 0
	for used[index] {
		index++
	}
	seat := Seat{SeatIndex: index, PlayerID: playerID}
	r.seats = append(r.seats, seat)
	sort.Slice(r.seats, func(i, j int) bool { return r.seats[i].SeatIndex < r.seats[j].SeatIndex })
	if len(r.seats) == 1 {
		r.host = playerID
	}
	c.playerRoom[playerID] = roomID
	c.reevaluate(r)
	return seat, nil
}

// Leave removes one player from a room and migrates the host when needed.
func (c *LobbyReadyCoordinator) Leave(roomID, playerID string) error {
	if strings.TrimSpace(playerID) == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return ErrRoomUnknown
	}
	pos := -1
	for i, s := range r.seats {
		if s.PlayerID == playerID {
			pos = i
			break
		}
	}
	if pos < 0 {
		return ErrPlayerNotSeated
	}
	r.seats = append(r.seats[:pos], r.seats[pos+1:]...)
	delete(c.playerRoom, playerID)
	if r.host == playerID {
		if len(r.seats) > 0 {
			r.host = r.seats[0].PlayerID
			c.migrations++
		} else {
			r.host = ""
		}
	}
	c.reevaluate(r)
	return nil
}

// SetReady records one ready confirmation or cancellation for a seat.
func (c *LobbyReadyCoordinator) SetReady(roomID, playerID string, ready bool, requestID string, frame int64) error {
	if strings.TrimSpace(playerID) == "" {
		return ErrInvalidRequest
	}
	if strings.TrimSpace(requestID) == "" {
		return ErrInvalidRequest
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return ErrRoomUnknown
	}
	pos := -1
	for i, s := range r.seats {
		if s.PlayerID == playerID {
			pos = i
			break
		}
	}
	if pos < 0 {
		return ErrPlayerNotSeated
	}
	if _, seen := r.requests[requestID]; seen {
		return nil
	}
	if r.state == stateStarted {
		return ErrRoomStarted
	}
	if frame < r.frame {
		return ErrFrameOrder
	}
	if r.seats[pos].Ready == ready {
		r.requests[requestID] = struct{}{}
		r.frame = frame
		return nil
	}
	if r.frameChanges[frame] >= c.cfg.MaxReadyChangesPerFrame {
		return ErrFrameBudget
	}
	r.frameChanges[frame]++
	r.seats[pos].Ready = ready
	r.requests[requestID] = struct{}{}
	r.frame = frame
	c.reevaluate(r)
	return nil
}

// reevaluate settles the countdown state after seats or ready marks change.
// It must be called with the coordinator lock held.
func (c *LobbyReadyCoordinator) reevaluate(r *room) {
	if r.state == stateStarted {
		return
	}
	allReady := len(r.seats) > 0 && len(r.seats) >= c.cfg.MinSeats
	for _, s := range r.seats {
		if !s.Ready {
			allReady = false
			break
		}
	}
	switch {
	case allReady && r.state == stateWaiting:
		r.state = stateCountdown
		r.countdownEnd = r.frame + c.cfg.CountdownFrames
	case !allReady && r.state == stateCountdown:
		r.state = stateWaiting
		r.countdownEnd = 0
	}
}

// roomStateLocked builds a copy of the observable room state.
func roomStateLocked(r *room) RoomState {
	seats := make([]Seat, len(r.seats))
	copy(seats, r.seats)
	var startSeats []Seat
	if r.startSeats != nil {
		startSeats = make([]Seat, len(r.startSeats))
		copy(startSeats, r.startSeats)
	}
	return RoomState{
		RoomID:       r.id,
		State:        r.state,
		Host:         r.host,
		Seats:        seats,
		CountdownEnd: r.countdownEnd,
		StartSeats:   startSeats,
		Frame:        r.frame,
	}
}

// Room returns a copy of the current room state.
func (c *LobbyReadyCoordinator) Room(roomID string) (RoomState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return RoomState{}, ErrRoomUnknown
	}
	return roomStateLocked(r), nil
}

// Seats returns a copy of the current seats of one room.
func (c *LobbyReadyCoordinator) Seats(roomID string) ([]Seat, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return nil, ErrRoomUnknown
	}
	seats := make([]Seat, len(r.seats))
	copy(seats, r.seats)
	return seats, nil
}

// Host returns the host player identifier of one room.
func (c *LobbyReadyCoordinator) Host(roomID string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return "", ErrRoomUnknown
	}
	return r.host, nil
}

// AdvanceRoom moves the logical frame of one room and settles the countdown.
func (c *LobbyReadyCoordinator) AdvanceRoom(roomID string, frame int64) (RoomState, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.rooms[roomID]
	if !ok {
		return RoomState{}, ErrRoomUnknown
	}
	if frame < r.frame {
		return RoomState{}, ErrFrameOrder
	}
	r.frame = frame
	if r.state == stateCountdown && frame >= r.countdownEnd {
		r.state = stateStarted
		r.startSeats = make([]Seat, len(r.seats))
		copy(r.startSeats, r.seats)
	}
	return roomStateLocked(r), nil
}

// Stats reports room, seat, ready and migration counters.
func (c *LobbyReadyCoordinator) Stats() LobbyStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	stats := LobbyStats{Migrations: c.migrations}
	for _, r := range c.rooms {
		stats.Rooms++
		stats.Seats += len(r.seats)
		for _, s := range r.seats {
			if s.Ready {
				stats.ReadySeats++
			}
		}
		if r.state == stateStarted {
			stats.StartedRooms++
		}
	}
	return stats
}

// snapshotRoom is the serialized form of one room.
type snapshotRoom struct {
	RoomID       string        `json:"room_id"`
	State        string        `json:"state"`
	Host         string        `json:"host"`
	Seats        []Seat        `json:"seats"`
	CountdownEnd int64         `json:"countdown_end"`
	StartSeats   []Seat        `json:"start_seats,omitempty"`
	Frame        int64         `json:"frame"`
	Requests     []string      `json:"requests"`
	FrameChanges map[int64]int `json:"frame_changes,omitempty"`
}

// snapshotData is the serialized form of the whole coordinator.
type snapshotData struct {
	Config     LobbyConfig    `json:"config"`
	Rooms      []snapshotRoom `json:"rooms"`
	Migrations int            `json:"migrations"`
}

// Snapshot exports rooms, seats, ready marks, countdowns and request records.
func (c *LobbyReadyCoordinator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	data := snapshotData{
		Config:     c.cfg,
		Migrations: c.migrations,
		Rooms:      make([]snapshotRoom, 0, len(c.rooms)),
	}
	ids := make([]string, 0, len(c.rooms))
	for id := range c.rooms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := c.rooms[id]
		sr := snapshotRoom{
			RoomID:       r.id,
			State:        r.state,
			Host:         r.host,
			CountdownEnd: r.countdownEnd,
			Frame:        r.frame,
			Seats:        append([]Seat(nil), r.seats...),
			Requests:     make([]string, 0, len(r.requests)),
		}
		if r.startSeats != nil {
			sr.StartSeats = append([]Seat(nil), r.startSeats...)
		}
		if len(r.frameChanges) > 0 {
			sr.FrameChanges = make(map[int64]int, len(r.frameChanges))
			for f, n := range r.frameChanges {
				sr.FrameChanges[f] = n
			}
		}
		for req := range r.requests {
			sr.Requests = append(sr.Requests, req)
		}
		sort.Strings(sr.Requests)
		data.Rooms = append(data.Rooms, sr)
	}
	return json.Marshal(data)
}

// Restore replaces the whole coordinator state from a snapshot.
func (c *LobbyReadyCoordinator) Restore(data []byte) error {
	var parsed snapshotData
	if err := json.Unmarshal(data, &parsed); err != nil {
		return ErrBadSnapshot
	}
	rooms := make(map[string]*room, len(parsed.Rooms))
	playerRoom := make(map[string]string)
	for _, sr := range parsed.Rooms {
		if strings.TrimSpace(sr.RoomID) == "" {
			return ErrBadSnapshot
		}
		if _, dup := rooms[sr.RoomID]; dup {
			return ErrBadSnapshot
		}
		switch sr.State {
		case stateWaiting, stateCountdown, stateStarted:
		default:
			return ErrBadSnapshot
		}
		r := &room{
			id:           sr.RoomID,
			state:        sr.State,
			host:         sr.Host,
			countdownEnd: sr.CountdownEnd,
			frame:        sr.Frame,
			requests:     make(map[string]struct{}, len(sr.Requests)),
			frameChanges: make(map[int64]int, len(sr.FrameChanges)),
		}
		seenIndex := make(map[int]bool, len(sr.Seats))
		for _, s := range sr.Seats {
			if strings.TrimSpace(s.PlayerID) == "" || seenIndex[s.SeatIndex] {
				return ErrBadSnapshot
			}
			if _, dup := playerRoom[s.PlayerID]; dup {
				return ErrBadSnapshot
			}
			seenIndex[s.SeatIndex] = true
			playerRoom[s.PlayerID] = sr.RoomID
			r.seats = append(r.seats, s)
		}
		sort.Slice(r.seats, func(i, j int) bool { return r.seats[i].SeatIndex < r.seats[j].SeatIndex })
		if sr.StartSeats != nil {
			r.startSeats = append([]Seat(nil), sr.StartSeats...)
		}
		for _, req := range sr.Requests {
			r.requests[req] = struct{}{}
		}
		for f, n := range sr.FrameChanges {
			r.frameChanges[f] = n
		}
		rooms[sr.RoomID] = r
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = parsed.Config
	c.rooms = rooms
	c.playerRoom = playerRoom
	c.migrations = parsed.Migrations
	return nil
}
