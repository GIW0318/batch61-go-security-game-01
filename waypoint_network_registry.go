package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering waypoints and settling travel.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrWaypointNotFound = errors.New("waypoint not found")
	ErrWaypointExists   = errors.New("waypoint already exists")
	ErrWaypointBudget   = errors.New("waypoint budget exhausted")
	ErrWaypointUnlocked = errors.New("waypoint already unlocked")
	ErrWaypointLocked   = errors.New("waypoint is locked")
	ErrEdgeExists       = errors.New("edge already exists")
	ErrNotConnected     = errors.New("waypoints are not connected")
	ErrJumpBudget       = errors.New("jump budget exhausted")
	ErrTravelBudget     = errors.New("travel cost budget exhausted")
	ErrFrameOrder       = errors.New("frame order violated")
	ErrBadSnapshot      = errors.New("malformed waypoint snapshot")
)

// WaypointConfig carries the per-frame jump bound, the per-frame cost budget,
// the cost of one hop and the waypoint site bound. Non-positive bounds mean no
// bound.
type WaypointConfig struct {
	MaxJumpsPerFrame int
	FrameCostBudget  int
	CostPerHop       int
	MaxSites         int
}

// Waypoint is one teleport point and its unlock state.
type Waypoint struct {
	WaypointID  string
	RegionID    string
	Unlocked    bool
	UnlockFrame uint64
}

// TravelResult reports one settled jump.
type TravelResult struct {
	FromID string
	ToID   string
	Hops   int
	Cost   int
	Frame  uint64
	Path   []string
}

// NetworkStats reports waypoint, edge and travel counters.
type NetworkStats struct {
	Waypoints      int
	Unlocked       int
	Edges          int
	JumpsThisFrame int
	CostThisFrame  int
	TotalJumps     int
	TotalCost      int
}

// WaypointNetworkRegistry owns waypoints, their undirected connections and the
// frame-bounded travel settlements.
type WaypointNetworkRegistry struct {
	cfg WaypointConfig
	mu  sync.Mutex
}

// NewWaypointNetworkRegistry builds an empty registry with the given limits.
func NewWaypointNetworkRegistry(cfg WaypointConfig) *WaypointNetworkRegistry {
	return &WaypointNetworkRegistry{cfg: cfg}
}

// Config returns the limits the registry was built with.
func (r *WaypointNetworkRegistry) Config() WaypointConfig {
	return r.cfg
}

// SetFrame advances the deterministic frame counter.
func (r *WaypointNetworkRegistry) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current deterministic frame.
func (r *WaypointNetworkRegistry) Frame() uint64 {
	return 0
}

// AddWaypoint registers one locked waypoint in a region.
func (r *WaypointNetworkRegistry) AddWaypoint(waypointID, regionID string) error {
	return errNotImplemented
}

// RemoveWaypoint removes one waypoint and its incident edges.
func (r *WaypointNetworkRegistry) RemoveWaypoint(waypointID string) error {
	return errNotImplemented
}

// AddEdge registers one undirected edge between two waypoints.
func (r *WaypointNetworkRegistry) AddEdge(fromID, toID string) error {
	return errNotImplemented
}

// Unlock marks one waypoint as unlocked at the current frame.
func (r *WaypointNetworkRegistry) Unlock(waypointID string) error {
	return errNotImplemented
}

// Jump settles one jump from the source to the destination.
func (r *WaypointNetworkRegistry) Jump(fromID, toID string) (TravelResult, error) {
	return TravelResult{}, errNotImplemented
}

// Path returns the shortest currently usable path between two waypoints.
func (r *WaypointNetworkRegistry) Path(fromID, toID string) ([]string, error) {
	return nil, errNotImplemented
}

// Lookup returns the waypoint record with the given identifier.
func (r *WaypointNetworkRegistry) Lookup(waypointID string) (Waypoint, bool) {
	return Waypoint{}, false
}

// Stats reports waypoint, edge and travel counters.
func (r *WaypointNetworkRegistry) Stats() NetworkStats {
	return NetworkStats{}
}

// Snapshot exports the registry state.
func (r *WaypointNetworkRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the registry state from a snapshot.
func (r *WaypointNetworkRegistry) Restore(data []byte) error {
	return errNotImplemented
}
