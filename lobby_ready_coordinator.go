package task

import "errors"

var errNotImplemented = errors.New("not implemented")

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

// LobbyReadyCoordinator owns rooms, seats, ready marks and countdowns.
type LobbyReadyCoordinator struct {
	cfg LobbyConfig
}

// NewLobbyReadyCoordinator builds an empty coordinator with the given limits.
func NewLobbyReadyCoordinator(cfg LobbyConfig) *LobbyReadyCoordinator {
	return &LobbyReadyCoordinator{cfg: cfg}
}

// Config returns the limits the coordinator was built with.
func (c *LobbyReadyCoordinator) Config() LobbyConfig {
	return c.cfg
}

// CreateRoom registers one room under the configured seat limit.
func (c *LobbyReadyCoordinator) CreateRoom(roomID string) error {
	return errNotImplemented
}

// Join seats one player in a room and reports the assigned seat.
func (c *LobbyReadyCoordinator) Join(roomID, playerID string) (Seat, error) {
	return Seat{}, errNotImplemented
}

// Leave removes one player from a room and migrates the host when needed.
func (c *LobbyReadyCoordinator) Leave(roomID, playerID string) error {
	return errNotImplemented
}

// SetReady records one ready confirmation or cancellation for a seat.
func (c *LobbyReadyCoordinator) SetReady(roomID, playerID string, ready bool, requestID string, frame int64) error {
	return errNotImplemented
}

// Room returns a copy of the current room state.
func (c *LobbyReadyCoordinator) Room(roomID string) (RoomState, error) {
	return RoomState{}, errNotImplemented
}

// Seats returns a copy of the current seats of one room.
func (c *LobbyReadyCoordinator) Seats(roomID string) ([]Seat, error) {
	return nil, errNotImplemented
}

// Host returns the host player identifier of one room.
func (c *LobbyReadyCoordinator) Host(roomID string) (string, error) {
	return "", errNotImplemented
}

// AdvanceRoom moves the logical frame of one room and settles the countdown.
func (c *LobbyReadyCoordinator) AdvanceRoom(roomID string, frame int64) (RoomState, error) {
	return RoomState{}, errNotImplemented
}

// Stats reports room, seat, ready and migration counters.
func (c *LobbyReadyCoordinator) Stats() LobbyStats {
	return LobbyStats{}
}

// Snapshot exports rooms, seats, ready marks, countdowns and request records.
func (c *LobbyReadyCoordinator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole coordinator state from a snapshot.
func (c *LobbyReadyCoordinator) Restore(data []byte) error {
	return errNotImplemented
}
