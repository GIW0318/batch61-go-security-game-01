package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-18"
)

func newLobby(t *testing.T) *impl.LobbyReadyCoordinator {
	t.Helper()
	return impl.NewLobbyReadyCoordinator(impl.LobbyConfig{
		MaxSeats:                4,
		MinSeats:                2,
		CountdownFrames:         5,
		MaxReadyChangesPerFrame: 4,
	})
}

func mustCreateRoom(t *testing.T, c *impl.LobbyReadyCoordinator, roomID string) {
	t.Helper()
	if err := c.CreateRoom(roomID); err != nil {
		t.Fatalf("CreateRoom(%q) failed: %v", roomID, err)
	}
}

func mustJoin(t *testing.T, c *impl.LobbyReadyCoordinator, roomID, playerID string) impl.Seat {
	t.Helper()
	seat, err := c.Join(roomID, playerID)
	if err != nil {
		t.Fatalf("Join(%q, %q) failed: %v", roomID, playerID, err)
	}
	return seat
}

func mustReady(t *testing.T, c *impl.LobbyReadyCoordinator, roomID, playerID string, ready bool, requestID string, frame int64) {
	t.Helper()
	if err := c.SetReady(roomID, playerID, ready, requestID, frame); err != nil {
		t.Fatalf("SetReady(%q, %q, %v, %q, %d) failed: %v", roomID, playerID, ready, requestID, frame, err)
	}
}

func mustRoom(t *testing.T, c *impl.LobbyReadyCoordinator, roomID string) impl.RoomState {
	t.Helper()
	room, err := c.Room(roomID)
	if err != nil {
		t.Fatalf("Room(%q) failed: %v", roomID, err)
	}
	return room
}

func TestConfigAndCreateRoom(t *testing.T) {
	c := newLobby(t)
	cfg := c.Config()
	if cfg.MaxSeats != 4 || cfg.MinSeats != 2 || cfg.CountdownFrames != 5 || cfg.MaxReadyChangesPerFrame != 4 {
		t.Fatalf("Config = %+v, want the constructed lobby limits", cfg)
	}
	if err := c.CreateRoom(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank room error = %v, want ErrInvalidRequest", err)
	}
	mustCreateRoom(t, c, "room-1")
	if err := c.CreateRoom("room-1"); !errors.Is(err, impl.ErrRoomExists) {
		t.Fatalf("duplicate room error = %v, want ErrRoomExists", err)
	}
	if _, err := c.Room("room-ghost"); !errors.Is(err, impl.ErrRoomUnknown) {
		t.Fatalf("unknown room error = %v, want ErrRoomUnknown", err)
	}
	if stats := c.Stats(); stats.Rooms != 1 {
		t.Fatalf("Rooms = %d, want 1", stats.Rooms)
	}
}

func TestJoinSeatsAndHost(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	first := mustJoin(t, c, "room-1", "player-1")
	second := mustJoin(t, c, "room-1", "player-2")
	if first.SeatIndex != 0 || first.PlayerID != "player-1" || first.Ready {
		t.Fatalf("first seat = %+v, want index 0 for player-1 and not ready", first)
	}
	if second.SeatIndex != 1 || second.PlayerID != "player-2" {
		t.Fatalf("second seat = %+v, want index 1 for player-2", second)
	}
	host, err := c.Host("room-1")
	if err != nil || host != "player-1" {
		t.Fatalf("Host = %q/%v, want player-1", host, err)
	}
	if _, err := c.Join("room-1", "player-1"); !errors.Is(err, impl.ErrPlayerSeated) {
		t.Fatalf("duplicate join error = %v, want ErrPlayerSeated", err)
	}
	if _, err := c.Join("room-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	mustCreateRoom(t, c, "room-2")
	mustJoin(t, c, "room-2", "player-3")
	if _, err := c.Join("room-1", "player-3"); !errors.Is(err, impl.ErrPlayerBusy) {
		t.Fatalf("busy player error = %v, want ErrPlayerBusy", err)
	}
	seats, err := c.Seats("room-1")
	if err != nil || len(seats) != 2 {
		t.Fatalf("Seats = %+v/%v, want two seats", seats, err)
	}
}

func TestJoinRoomFull(t *testing.T) {
	c := impl.NewLobbyReadyCoordinator(impl.LobbyConfig{
		MaxSeats:                2,
		MinSeats:                2,
		CountdownFrames:         3,
		MaxReadyChangesPerFrame: 2,
	})
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	if _, err := c.Join("room-1", "player-3"); !errors.Is(err, impl.ErrRoomFull) {
		t.Fatalf("full room error = %v, want ErrRoomFull", err)
	}
	if seats, err := c.Seats("room-1"); err != nil || len(seats) != 2 {
		t.Fatalf("Seats after full rejection = %+v/%v, want two seats", seats, err)
	}
}

func TestLeaveRemovesSeat(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustJoin(t, c, "room-1", "player-3")
	if err := c.Leave("room-1", "player-2"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	room := mustRoom(t, c, "room-1")
	if len(room.Seats) != 2 || room.Seats[0].PlayerID != "player-1" || room.Seats[1].PlayerID != "player-3" {
		t.Fatalf("seats after leave = %+v, want player-1 and player-3", room.Seats)
	}
	if room.Host != "player-1" {
		t.Fatalf("host after non-host leave = %q, want player-1", room.Host)
	}
	if err := c.Leave("room-1", "player-2"); !errors.Is(err, impl.ErrPlayerNotSeated) {
		t.Fatalf("second leave error = %v, want ErrPlayerNotSeated", err)
	}
	if stats := c.Stats(); stats.Seats != 2 {
		t.Fatalf("Seats = %d, want 2", stats.Seats)
	}
}

func TestLeaveUnknownRoomAndPlayer(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	if err := c.Leave("room-ghost", "player-1"); !errors.Is(err, impl.ErrRoomUnknown) {
		t.Fatalf("unknown room leave error = %v, want ErrRoomUnknown", err)
	}
	if err := c.Leave("room-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player leave error = %v, want ErrInvalidRequest", err)
	}
	if err := c.Leave("room-1", "player-ghost"); !errors.Is(err, impl.ErrPlayerNotSeated) {
		t.Fatalf("unknown player leave error = %v, want ErrPlayerNotSeated", err)
	}
}

func TestHostMigrationOnLeave(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustJoin(t, c, "room-1", "player-3")
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 1)
	if err := c.Leave("room-1", "player-1"); err != nil {
		t.Fatalf("host leave failed: %v", err)
	}
	room := mustRoom(t, c, "room-1")
	if room.Host != "player-2" {
		t.Fatalf("host after migration = %q, want player-2", room.Host)
	}
	if len(room.Seats) != 2 {
		t.Fatalf("seats after host leave = %+v, want two seats", room.Seats)
	}
	if stats := c.Stats(); stats.Migrations != 1 {
		t.Fatalf("Migrations = %d, want 1", stats.Migrations)
	}
}

func TestSetReadyValidation(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	if err := c.SetReady("room-ghost", "player-1", true, "req-1", 1); !errors.Is(err, impl.ErrRoomUnknown) {
		t.Fatalf("unknown room ready error = %v, want ErrRoomUnknown", err)
	}
	if err := c.SetReady("room-1", "player-ghost", true, "req-1", 1); !errors.Is(err, impl.ErrPlayerNotSeated) {
		t.Fatalf("unknown player ready error = %v, want ErrPlayerNotSeated", err)
	}
	if err := c.SetReady("room-1", "player-1", true, " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	mustReady(t, c, "room-1", "player-1", true, "req-1", 1)
	if err := c.SetReady("room-1", "player-1", false, "req-2", 0); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if !mustRoom(t, c, "room-1").Seats[0].Ready {
		t.Fatal("valid ready confirmation was not recorded")
	}
}

func TestSetReadyIdempotentRequest(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustReady(t, c, "room-1", "player-1", true, "req-1", 1)
	if err := c.SetReady("room-1", "player-1", false, "req-1", 1); err != nil {
		t.Fatalf("repeated request failed: %v", err)
	}
	room := mustRoom(t, c, "room-1")
	if !room.Seats[0].Ready {
		t.Fatal("repeated request changed the ready mark")
	}
	if stats := c.Stats(); stats.ReadySeats != 1 {
		t.Fatalf("ReadySeats = %d, want 1", stats.ReadySeats)
	}
}

func TestAllReadyStartsCountdown(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	room := mustRoom(t, c, "room-1")
	if room.State != "waiting" || room.CountdownEnd != 0 {
		t.Fatalf("room after one ready = %+v, want waiting without a countdown", room)
	}
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 2)
	room = mustRoom(t, c, "room-1")
	if room.State != "countdown" {
		t.Fatalf("room state = %q, want countdown", room.State)
	}
	if room.CountdownEnd != 7 {
		t.Fatalf("countdown end = %d, want 7", room.CountdownEnd)
	}
	for _, seat := range room.Seats {
		if !seat.Ready {
			t.Fatalf("seat %+v is not ready after all-ready confirmation", seat)
		}
	}
	if stats := c.Stats(); stats.ReadySeats != 2 {
		t.Fatalf("ReadySeats = %d, want 2", stats.ReadySeats)
	}
}

func TestCancelReadyFreezesCountdown(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 2)
	if room := mustRoom(t, c, "room-1"); room.State != "countdown" {
		t.Fatalf("room state = %q, want countdown", room.State)
	}
	mustReady(t, c, "room-1", "player-2", false, "req-p2-cancel", 3)
	room := mustRoom(t, c, "room-1")
	if room.State != "waiting" || room.CountdownEnd != 0 {
		t.Fatalf("room after cancel = %+v, want waiting with a cleared countdown", room)
	}
	room, err := c.AdvanceRoom("room-1", 10)
	if err != nil {
		t.Fatalf("AdvanceRoom failed: %v", err)
	}
	if room.State != "waiting" {
		t.Fatalf("room after advancing past the old countdown = %q, want waiting", room.State)
	}
	if stats := c.Stats(); stats.StartedRooms != 0 {
		t.Fatalf("StartedRooms = %d, want 0", stats.StartedRooms)
	}
}

func TestReadyChangeFrameBudget(t *testing.T) {
	c := impl.NewLobbyReadyCoordinator(impl.LobbyConfig{
		MaxSeats:                4,
		MinSeats:                2,
		CountdownFrames:         5,
		MaxReadyChangesPerFrame: 1,
	})
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	if err := c.SetReady("room-1", "player-2", true, "req-p2", 1); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("second change in one frame error = %v, want ErrFrameBudget", err)
	}
	room := mustRoom(t, c, "room-1")
	if room.Seats[1].Ready {
		t.Fatal("rejected ready change was applied")
	}
	mustReady(t, c, "room-1", "player-2", true, "req-p2-later", 2)
	if room := mustRoom(t, c, "room-1"); room.State != "countdown" {
		t.Fatalf("room state = %q, want countdown after the next frame", room.State)
	}
}

func TestAdvanceStartsAtEnd(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 2)
	room, err := c.AdvanceRoom("room-1", 6)
	if err != nil {
		t.Fatalf("AdvanceRoom(6) failed: %v", err)
	}
	if room.State != "countdown" || room.Frame != 6 {
		t.Fatalf("room before countdown end = %+v, want countdown at frame 6", room)
	}
	room, err = c.AdvanceRoom("room-1", 7)
	if err != nil {
		t.Fatalf("AdvanceRoom(7) failed: %v", err)
	}
	if room.State != "started" {
		t.Fatalf("room state = %q, want started", room.State)
	}
	if len(room.StartSeats) != 2 {
		t.Fatalf("start seats = %+v, want two seats", room.StartSeats)
	}
	for _, seat := range room.StartSeats {
		if !seat.Ready {
			t.Fatalf("start seat %+v is not ready", seat)
		}
	}
	room, err = c.AdvanceRoom("room-1", 8)
	if err != nil {
		t.Fatalf("AdvanceRoom(8) failed: %v", err)
	}
	if !reflect.DeepEqual(room.StartSeats, mustRoom(t, c, "room-1").StartSeats) {
		t.Fatal("start seat snapshot changed after the room started")
	}
	if stats := c.Stats(); stats.StartedRooms != 1 {
		t.Fatalf("StartedRooms = %d, want 1", stats.StartedRooms)
	}
}

func TestStartedRejectsChanges(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 2)
	if _, err := c.AdvanceRoom("room-1", 7); err != nil {
		t.Fatalf("AdvanceRoom failed: %v", err)
	}
	if err := c.SetReady("room-1", "player-1", false, "req-late", 8); !errors.Is(err, impl.ErrRoomStarted) {
		t.Fatalf("ready change after start error = %v, want ErrRoomStarted", err)
	}
	if _, err := c.Join("room-1", "player-3"); !errors.Is(err, impl.ErrRoomStarted) {
		t.Fatalf("join after start error = %v, want ErrRoomStarted", err)
	}
	if !mustRoom(t, c, "room-1").Seats[0].Ready {
		t.Fatal("rejected ready change altered the started room")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	mustJoin(t, c, "room-1", "player-3")
	mustReady(t, c, "room-1", "player-1", true, "req-p1", 1)
	mustReady(t, c, "room-1", "player-2", true, "req-p2", 2)
	if err := c.Leave("room-1", "player-3"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewLobbyReadyCoordinator(impl.LobbyConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != c.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), c.Config())
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	if !reflect.DeepEqual(mustRoom(t, restored, "room-1"), mustRoom(t, c, "room-1")) {
		t.Fatalf("restored room = %+v, want %+v", mustRoom(t, restored, "room-1"), mustRoom(t, c, "room-1"))
	}
	room, err := restored.AdvanceRoom("room-1", 7)
	if err != nil {
		t.Fatalf("advance on restored coordinator failed: %v", err)
	}
	if room.State != "started" {
		t.Fatalf("restored room state = %q, want started", room.State)
	}
	if len(room.StartSeats) != 2 {
		t.Fatalf("restored start seats = %+v, want two seats", room.StartSeats)
	}
}

func TestConcurrentReady(t *testing.T) {
	c := newLobby(t)
	mustCreateRoom(t, c, "room-1")
	mustJoin(t, c, "room-1", "player-1")
	mustJoin(t, c, "room-1", "player-2")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		playerID := "player-1"
		if i%2 == 1 {
			playerID = "player-2"
		}
		requestID := "req-" + playerID + "-" + string(rune('a'+i))
		wg.Add(1)
		go func(pid, rid string) {
			defer wg.Done()
			errs <- c.SetReady("room-1", pid, true, rid, 1)
		}(playerID, requestID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ready error = %v, want nil", err)
		}
	}
	room := mustRoom(t, c, "room-1")
	if room.State != "countdown" {
		t.Fatalf("room state = %q, want countdown", room.State)
	}
	for _, seat := range room.Seats {
		if !seat.Ready {
			t.Fatalf("seat %+v is not ready after concurrent confirmations", seat)
		}
	}
	if stats := c.Stats(); stats.ReadySeats != 2 || stats.StartedRooms != 0 {
		t.Fatalf("stats = %+v, want two ready seats and no started room", stats)
	}
}
