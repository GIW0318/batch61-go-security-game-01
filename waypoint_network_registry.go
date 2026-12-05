package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// edgeKey is the canonical identity of an undirected connectivity edge. The two
// identifiers are stored in lexicographic order so that (a, b) and (b, a)
// map to the same edge.
type edgeKey struct {
	a string
	b string
}

func newEdgeKey(fromID, toID string) edgeKey {
	if fromID > toID {
		fromID, toID = toID, fromID
	}
	return edgeKey{a: fromID, b: toID}
}

const (
	snapshotVersion = 1
	snapshotKind    = "gsb/batch61-go-game-dev-09/waypoint-network-registry"
)

// snapshotEdge is the persisted form of one undirected edge.
type snapshotEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// snapshotEnvelope is the versioned payload produced by Snapshot and consumed
// by Restore.
type snapshotEnvelope struct {
	Version        int            `json:"version"`
	Kind           string         `json:"kind"`
	Config         WaypointConfig `json:"config"`
	Frame          uint64         `json:"frame"`
	Sites          []Waypoint     `json:"sites"`
	Edges          []snapshotEdge `json:"edges"`
	JumpsThisFrame int            `json:"jumps_this_frame"`
	CostThisFrame  int            `json:"cost_this_frame"`
	TotalJumps     int            `json:"total_jumps"`
	TotalCost      int            `json:"total_cost"`
}

// WaypointNetworkRegistry owns waypoints, their undirected connections and the
// frame-bounded travel settlements.
type WaypointNetworkRegistry struct {
	cfg WaypointConfig
	mu  sync.Mutex

	frame uint64

	sites map[string]*Waypoint
	edges map[edgeKey]struct{}

	jumpsThisFrame int
	costThisFrame  int
	totalJumps     int
	totalCost      int
}

// NewWaypointNetworkRegistry builds an empty registry with the given limits.
func NewWaypointNetworkRegistry(cfg WaypointConfig) *WaypointNetworkRegistry {
	return &WaypointNetworkRegistry{
		cfg:   cfg,
		sites: make(map[string]*Waypoint),
		edges: make(map[edgeKey]struct{}),
	}
}

// Config returns the limits the registry was built with.
func (r *WaypointNetworkRegistry) Config() WaypointConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetFrame advances the deterministic frame counter. Moving backwards is
// rejected with ErrFrameOrder. Advancing to a later frame clears the
// per-frame jump count and cost; repeating the current frame is a no-op.
func (r *WaypointNetworkRegistry) SetFrame(frame uint64) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if frame < r.frame {
		return ErrFrameOrder
	}
	if frame > r.frame {
		r.frame = frame
		r.jumpsThisFrame = 0
		r.costThisFrame = 0
	}
	return nil
}

// Frame returns the current deterministic frame.
func (r *WaypointNetworkRegistry) Frame() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.frame
}

// AddWaypoint registers one locked waypoint in a region.
func (r *WaypointNetworkRegistry) AddWaypoint(waypointID, regionID string) error {
	if strings.TrimSpace(waypointID) == "" || strings.TrimSpace(regionID) == "" {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.sites[waypointID]; exists {
		return ErrWaypointExists
	}
	if r.cfg.MaxSites > 0 && len(r.sites) >= r.cfg.MaxSites {
		return ErrWaypointBudget
	}

	r.sites[waypointID] = &Waypoint{
		WaypointID: waypointID,
		RegionID:   regionID,
	}
	return nil
}

// RemoveWaypoint removes one waypoint and every edge incident to it.
func (r *WaypointNetworkRegistry) RemoveWaypoint(waypointID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.sites[waypointID]; !exists {
		return ErrWaypointNotFound
	}

	delete(r.sites, waypointID)
	for key := range r.edges {
		if key.a == waypointID || key.b == waypointID {
			delete(r.edges, key)
		}
	}
	return nil
}

// AddEdge registers one undirected edge between two waypoints.
func (r *WaypointNetworkRegistry) AddEdge(fromID, toID string) error {
	if strings.TrimSpace(fromID) == "" || strings.TrimSpace(toID) == "" {
		return ErrInvalidRequest
	}
	if fromID == toID {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.sites[fromID]; !ok {
		return ErrWaypointNotFound
	}
	if _, ok := r.sites[toID]; !ok {
		return ErrWaypointNotFound
	}

	key := newEdgeKey(fromID, toID)
	if _, exists := r.edges[key]; exists {
		return ErrEdgeExists
	}
	r.edges[key] = struct{}{}
	return nil
}

// Unlock marks one waypoint as unlocked at the current frame.
func (r *WaypointNetworkRegistry) Unlock(waypointID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	waypoint, exists := r.sites[waypointID]
	if !exists {
		return ErrWaypointNotFound
	}
	if waypoint.Unlocked {
		return ErrWaypointUnlocked
	}

	waypoint.Unlocked = true
	waypoint.UnlockFrame = r.frame
	return nil
}

// Jump settles one jump along the shortest path that is live on the current
// frame. The jump is settled atomically: budget or limit rejection leaves all
// counters untouched.
func (r *WaypointNetworkRegistry) Jump(fromID, toID string) (TravelResult, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if fromID == toID {
		return TravelResult{}, ErrInvalidRequest
	}

	from, okFrom := r.sites[fromID]
	if !okFrom {
		return TravelResult{}, ErrWaypointNotFound
	}
	to, okTo := r.sites[toID]
	if !okTo {
		return TravelResult{}, ErrWaypointNotFound
	}
	if !from.Unlocked || !to.Unlocked {
		return TravelResult{}, ErrWaypointLocked
	}

	path, reachable := r.shortestPathLocked(fromID, toID)
	if !reachable {
		return TravelResult{}, ErrNotConnected
	}

	hops := len(path) - 1
	cost := hops * r.cfg.CostPerHop

	if r.cfg.MaxJumpsPerFrame > 0 && r.jumpsThisFrame >= r.cfg.MaxJumpsPerFrame {
		return TravelResult{}, ErrJumpBudget
	}
	if r.cfg.FrameCostBudget > 0 && r.costThisFrame+cost > r.cfg.FrameCostBudget {
		return TravelResult{}, ErrTravelBudget
	}

	r.jumpsThisFrame++
	r.costThisFrame += cost
	r.totalJumps++
	r.totalCost += cost

	return TravelResult{
		FromID: fromID,
		ToID:   toID,
		Hops:   hops,
		Cost:   cost,
		Frame:  r.frame,
		Path:   path,
	}, nil
}

// Path returns the shortest hop-count path using only edges that are effective
// on the current frame.
func (r *WaypointNetworkRegistry) Path(fromID, toID string) ([]string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	path, reachable := r.shortestPathLocked(fromID, toID)
	if !reachable {
		return nil, ErrNotConnected
	}
	return path, nil
}

// Lookup returns the waypoint record with the given identifier.
func (r *WaypointNetworkRegistry) Lookup(waypointID string) (Waypoint, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	waypoint, exists := r.sites[waypointID]
	if !exists {
		return Waypoint{}, false
	}
	return *waypoint, true
}

// Stats reports waypoint, edge and travel counters.
func (r *WaypointNetworkRegistry) Stats() NetworkStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	unlocked := 0
	for _, waypoint := range r.sites {
		if waypoint.Unlocked {
			unlocked++
		}
	}

	return NetworkStats{
		Waypoints:      len(r.sites),
		Unlocked:       unlocked,
		Edges:          len(r.edges),
		JumpsThisFrame: r.jumpsThisFrame,
		CostThisFrame:  r.costThisFrame,
		TotalJumps:     r.totalJumps,
		TotalCost:      r.totalCost,
	}
}

// Snapshot exports the configuration, frame, unlock state, unlock frames, all
// edges and the settled counters as a versioned byte payload.
func (r *WaypointNetworkRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	sites := make([]Waypoint, 0, len(r.sites))
	for _, waypoint := range r.sites {
		sites = append(sites, *waypoint)
	}
	sort.Slice(sites, func(i, j int) bool {
		return sites[i].WaypointID < sites[j].WaypointID
	})

	edges := make([]snapshotEdge, 0, len(r.edges))
	for key := range r.edges {
		edges = append(edges, snapshotEdge{From: key.a, To: key.b})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].From != edges[j].From {
			return edges[i].From < edges[j].From
		}
		return edges[i].To < edges[j].To
	})

	payload := snapshotEnvelope{
		Version:        snapshotVersion,
		Kind:           snapshotKind,
		Config:         r.cfg,
		Frame:          r.frame,
		Sites:          sites,
		Edges:          edges,
		JumpsThisFrame: r.jumpsThisFrame,
		CostThisFrame:  r.costThisFrame,
		TotalJumps:     r.totalJumps,
		TotalCost:      r.totalCost,
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the registry state from a snapshot produced by Snapshot.
// Empty or unrecognized payloads are rejected with ErrBadSnapshot and leave
// the current state untouched.
func (r *WaypointNetworkRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotEnvelope
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&payload); err != nil {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	sites := make(map[string]*Waypoint, len(payload.Sites))
	for i := range payload.Sites {
		record := payload.Sites[i]
		sites[record.WaypointID] = &record
	}

	edges := make(map[edgeKey]struct{}, len(payload.Edges))
	for _, edge := range payload.Edges {
		edges[newEdgeKey(edge.From, edge.To)] = struct{}{}
	}

	r.cfg = payload.Config
	r.frame = payload.Frame
	r.sites = sites
	r.edges = edges
	r.jumpsThisFrame = payload.JumpsThisFrame
	r.costThisFrame = payload.CostThisFrame
	r.totalJumps = payload.TotalJumps
	r.totalCost = payload.TotalCost
	return nil
}

// edgeActiveLocked reports whether the edge is usable on frame. The caller
// must hold r.mu. Same-region edges open on the frame both endpoints are
// unlocked; cross-region edges open one frame later.
func (r *WaypointNetworkRegistry) edgeActiveLocked(key edgeKey, frame uint64) bool {
	from, fromExists := r.sites[key.a]
	to, toExists := r.sites[key.b]
	if !fromExists || !toExists || !from.Unlocked || !to.Unlocked {
		return false
	}

	readyFrame := from.UnlockFrame
	if to.UnlockFrame > readyFrame {
		readyFrame = to.UnlockFrame
	}
	if from.RegionID != to.RegionID && readyFrame < ^uint64(0) {
		readyFrame++
	}
	return frame >= readyFrame
}

// shortestPathLocked returns a hop-minimal path over the edges active on the
// current frame, using lexicographic neighbor order for deterministic
// tie-breaking. The caller must hold r.mu.
func (r *WaypointNetworkRegistry) shortestPathLocked(fromID, toID string) ([]string, bool) {
	if fromID == toID {
		if _, exists := r.sites[fromID]; exists {
			return []string{fromID}, true
		}
		return nil, false
	}

	adjacency := make(map[string][]string)
	for key := range r.edges {
		if !r.edgeActiveLocked(key, r.frame) {
			continue
		}
		adjacency[key.a] = append(adjacency[key.a], key.b)
		adjacency[key.b] = append(adjacency[key.b], key.a)
	}
	for node := range adjacency {
		sort.Strings(adjacency[node])
	}

	parent := map[string]string{fromID: ""}
	queue := make([]string, 0, len(r.sites))
	queue = append(queue, fromID)

	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]

		if current == toID {
			path := []string{toID}
			for node := toID; node != fromID; node = parent[node] {
				path = append(path, parent[node])
			}
			for left, right := 0, len(path)-1; left < right; left, right = left+1, right-1 {
				path[left], path[right] = path[right], path[left]
			}
			return path, true
		}

		for _, next := range adjacency[current] {
			if _, visited := parent[next]; visited {
				continue
			}
			parent[next] = current
			queue = append(queue, next)
		}
	}

	return nil, false
}

// validateSnapshot checks the envelope shape and internal consistency before
// any live registry state is replaced.
func validateSnapshot(payload *snapshotEnvelope) error {
	if payload.Version != snapshotVersion || payload.Kind != snapshotKind {
		return ErrBadSnapshot
	}
	if payload.JumpsThisFrame < 0 || payload.CostThisFrame < 0 ||
		payload.TotalJumps < 0 || payload.TotalCost < 0 {
		return ErrBadSnapshot
	}

	siteIDs := make(map[string]struct{}, len(payload.Sites))
	for _, site := range payload.Sites {
		if strings.TrimSpace(site.WaypointID) == "" || strings.TrimSpace(site.RegionID) == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := siteIDs[site.WaypointID]; duplicate {
			return ErrBadSnapshot
		}
		siteIDs[site.WaypointID] = struct{}{}
	}

	edgeKeys := make(map[edgeKey]struct{}, len(payload.Edges))
	for _, edge := range payload.Edges {
		if strings.TrimSpace(edge.From) == "" || strings.TrimSpace(edge.To) == "" ||
			edge.From == edge.To {
			return ErrBadSnapshot
		}
		if _, exists := siteIDs[edge.From]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := siteIDs[edge.To]; !exists {
			return ErrBadSnapshot
		}
		key := newEdgeKey(edge.From, edge.To)
		if _, duplicate := edgeKeys[key]; duplicate {
			return ErrBadSnapshot
		}
		edgeKeys[key] = struct{}{}
	}

	return nil
}
