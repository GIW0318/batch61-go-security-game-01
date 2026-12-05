package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while configuring the grid, collecting triangles, building
// tile bins and restoring snapshots.
var (
	ErrInvalidConfig     = errors.New("invalid tile config")
	ErrFrameOrder        = errors.New("frame order violated")
	ErrNoFrame           = errors.New("no frame in collection")
	ErrInvalidTriangle   = errors.New("invalid screen triangle")
	ErrDuplicateTriangle = errors.New("duplicate triangle")
	ErrOutOfGrid         = errors.New("triangle outside tile grid")
	ErrNoTriangles       = errors.New("no triangles collected")
	ErrBuildOverflow     = errors.New("global index budget exceeded")
	ErrBadSnapshot       = errors.New("malformed tile snapshot")
)

// TileConfig carries the fixed tile grid, per-tile limits and global budget.
type TileConfig struct {
	TileSize        int
	TilesX          int
	TilesY          int
	PerTileLimit    int
	OverflowLimit   int
	MaxTotalIndices int
}

// Vec2 is one integer screen coordinate.
type Vec2 struct {
	X int
	Y int
}

// ScreenTriangle is one triangle in screen space with a stable identifier.
type ScreenTriangle struct {
	ID int
	V0 Vec2
	V1 Vec2
	V2 Vec2
}

// TileCoord identifies one tile in the grid.
type TileCoord struct {
	X int
	Y int
}

// TileBin is the committed index area and ordered overflow chain of one tile.
type TileBin struct {
	Tile     TileCoord
	Indices  []int
	Overflow []int
	Dropped  int
}

// TileStats reports the committed tile index tagged with the latest frame.
type TileStats struct {
	Frame      uint64
	Triangles  int
	Tiles      int
	Assigned   int
	Overflowed int
	Dropped    int
	Committed  bool
}

const (
	snapshotMagic   = "gsb/batch61-go-game-render-05/tile-index-assigner"
	snapshotVersion = 1
)

// snapshotPayload is the self-describing JSON envelope of a TileIndexAssigner
// snapshot. It carries the configuration, the frame cursor, the committed
// tile index and the open collection frame with its pending triangles.
type snapshotPayload struct {
	Magic              string           `json:"magic"`
	Version            int              `json:"version"`
	Config             TileConfig       `json:"config"`
	FrameCursor        uint64           `json:"frame_cursor"`
	OpenFrame          uint64           `json:"open_frame"`
	CommittedFrame     uint64           `json:"committed_frame"`
	CommittedTriangles int              `json:"committed_triangles"`
	Pending            []ScreenTriangle `json:"pending"`
	Bins               []TileBin        `json:"bins"`
}

// TileIndexAssigner owns the grid config, the committed tile bins, the
// collection buffer and the current frame number. Every exported method is
// safe for concurrent use: the mutex serializes state transitions and every
// commit replaces the whole bin slice at once so readers never observe a
// half-built frame.
type TileIndexAssigner struct {
	cfg TileConfig
	mu  sync.Mutex

	// frameCursor is the greatest frame number accepted by BeginFrame; the
	// next frame must be strictly greater. It survives successful builds.
	frameCursor uint64
	// openFrame is the frame currently accepting triangles. Zero means the
	// collection phase is closed (before the first BeginFrame or right after
	// a successful Build).
	openFrame uint64

	// pending holds the collected triangles of openFrame in arrival order.
	pending []ScreenTriangle
	seenIDs map[int]struct{}

	// committedFrame is the frame number of the last successful Build; zero
	// means nothing has been committed yet.
	committedFrame uint64
	// committedTriangles counts the triangles absorbed into the committed
	// index across all successfully built frames since Reset.
	committedTriangles int
	// bins is the committed tile index, always ordered by (Tile.X, Tile.Y).
	// It is replaced as a whole on every successful Build and on Restore.
	bins []TileBin
}

// NewTileIndexAssigner builds an empty assigner with the given grid config.
// The config is validated when a frame is opened or built so a constructor can
// still return an assigner whose configuration is reported through Config.
func NewTileIndexAssigner(cfg TileConfig) *TileIndexAssigner {
	return &TileIndexAssigner{cfg: cfg}
}

// Config returns the grid config the assigner was built with.
func (a *TileIndexAssigner) Config() TileConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// validateTileConfig enforces the positive grid/limit/budget invariants and
// the non-negative overflow chain capacity.
func validateTileConfig(cfg TileConfig) error {
	if cfg.TileSize <= 0 || cfg.TilesX <= 0 || cfg.TilesY <= 0 ||
		cfg.PerTileLimit <= 0 || cfg.MaxTotalIndices <= 0 ||
		cfg.OverflowLimit < 0 {
		return ErrInvalidConfig
	}
	return nil
}

// BeginFrame opens a new collection frame. Frame numbers must strictly
// increase; opening a frame discards the previous collection buffer while the
// already committed tile bins stay readable until the new frame builds.
func (a *TileIndexAssigner) BeginFrame(frame uint64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := validateTileConfig(a.cfg); err != nil {
		return err
	}
	if frame <= a.frameCursor {
		return ErrFrameOrder
	}

	a.frameCursor = frame
	a.openFrame = frame
	a.pending = make([]ScreenTriangle, 0)
	a.seenIDs = make(map[int]struct{})
	return nil
}

// AddTriangle appends one screen triangle to the open collection frame.
// Identifiers must be positive and unique within the frame; a bounding box
// that does not intersect the tile grid is rejected as out of grid.
func (a *TileIndexAssigner) AddTriangle(t ScreenTriangle) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := validateTileConfig(a.cfg); err != nil {
		return err
	}
	if a.openFrame == 0 {
		return ErrNoFrame
	}
	if t.ID <= 0 {
		return ErrInvalidTriangle
	}
	if _, duplicated := a.seenIDs[t.ID]; duplicated {
		return ErrDuplicateTriangle
	}
	if triangleOutsideGrid(t, a.cfg) {
		return ErrOutOfGrid
	}

	a.seenIDs[t.ID] = struct{}{}
	a.pending = append(a.pending, t)
	return nil
}

// Build assigns every collected triangle to its covered tiles and commits the
// whole frame atomically. The assignment is computed on a private copy of the
// committed index; a limit or budget failure discards that scratch state and
// leaves the previously committed bins and stats untouched.
func (a *TileIndexAssigner) Build() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := validateTileConfig(a.cfg); err != nil {
		return err
	}
	if len(a.pending) == 0 {
		return ErrNoTriangles
	}

	// Seed the scratch index with deep copies of the committed bins so the
	// hard per-tile caps keep applying across frames in arrival order.
	byTile := make(map[TileCoord]*TileBin, len(a.bins))
	for i := range a.bins {
		source := a.bins[i]
		bin := &TileBin{
			Tile:     source.Tile,
			Indices:  append([]int(nil), source.Indices...),
			Overflow: append([]int(nil), source.Overflow...),
			Dropped:  source.Dropped,
		}
		byTile[bin.Tile] = bin
	}

	frameWrites := 0
	for _, triangle := range a.pending {
		for _, coord := range coveredTiles(triangle, a.cfg) {
			bin := byTile[coord]
			if bin == nil {
				bin = &TileBin{Tile: coord, Indices: []int{}, Overflow: []int{}}
				byTile[coord] = bin
			}

			switch {
			case len(bin.Indices) < a.cfg.PerTileLimit:
				bin.Indices = append(bin.Indices, triangle.ID)
				frameWrites++
			case len(bin.Overflow) < a.cfg.OverflowLimit:
				bin.Overflow = append(bin.Overflow, triangle.ID)
				frameWrites++
			default:
				bin.Dropped++
			}
		}
	}

	// The global budget caps the entries actually written by this frame.
	// Exceeding it fails the build before any committed state is replaced.
	if frameWrites > a.cfg.MaxTotalIndices {
		return ErrBuildOverflow
	}

	bins := make([]TileBin, 0, len(byTile))
	for _, bin := range byTile {
		bins = append(bins, *bin)
	}
	sortTileBins(bins)

	// Atomic commit: readers observe either the old slice or this complete
	// new slice, never a partially populated one.
	a.bins = bins
	a.committedFrame = a.openFrame
	a.committedTriangles += len(a.pending)

	// The collection phase closes; the next frame starts with BeginFrame.
	a.pending = nil
	a.seenIDs = make(map[int]struct{})
	a.openFrame = 0
	return nil
}

// FrameBins returns deep copies of the committed tile bins ordered by the
// tile coordinates: X ascending first, then Y ascending.
func (a *TileIndexAssigner) FrameBins() []TileBin {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneTileBins(a.bins)
}

// BinAt returns a deep copy of the committed bin at (x, y) when that tile is
// part of the committed index.
func (a *TileIndexAssigner) BinAt(x, y int) (TileBin, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for i := range a.bins {
		if a.bins[i].Tile.X == x && a.bins[i].Tile.Y == y {
			return cloneTileBin(a.bins[i]), true
		}
	}
	return TileBin{}, false
}

// TriangleCount reports how many triangles are collected in the open frame.
func (a *TileIndexAssigner) TriangleCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.pending)
}

// Stats reports the committed tile index totals tagged with the latest
// successfully built frame. Only committed state is visible here; a frame
// still being collected or built does not affect the report.
func (a *TileIndexAssigner) Stats() TileStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := TileStats{
		Frame:     a.committedFrame,
		Triangles: a.committedTriangles,
		Committed: a.committedFrame != 0,
	}
	for _, bin := range a.bins {
		stats.Tiles++
		stats.Assigned += len(bin.Indices)
		stats.Overflowed += len(bin.Overflow)
		stats.Dropped += bin.Dropped
	}
	return stats
}

// Snapshot exports the configuration, frame cursor, committed tile index and
// the open collection frame with its pending triangles as a JSON payload.
func (a *TileIndexAssigner) Snapshot() ([]byte, error) {
	a.mu.Lock()
	payload := snapshotPayload{
		Magic:              snapshotMagic,
		Version:            snapshotVersion,
		Config:             a.cfg,
		FrameCursor:        a.frameCursor,
		OpenFrame:          a.openFrame,
		CommittedFrame:     a.committedFrame,
		CommittedTriangles: a.committedTriangles,
		Pending:            append([]ScreenTriangle(nil), a.pending...),
		Bins:               cloneTileBins(a.bins),
	}
	a.mu.Unlock()

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole assigner state from a snapshot. An empty or
// unrecognized/corrupt payload is rejected with ErrBadSnapshot and the live
// state is left completely untouched.
func (a *TileIndexAssigner) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return ErrBadSnapshot
	}

	pending := append([]ScreenTriangle(nil), payload.Pending...)
	seenIDs := make(map[int]struct{}, len(pending))
	for _, triangle := range pending {
		seenIDs[triangle.ID] = struct{}{}
	}
	bins := cloneTileBins(payload.Bins)

	a.mu.Lock()
	a.cfg = payload.Config
	a.frameCursor = payload.FrameCursor
	a.openFrame = payload.OpenFrame
	a.committedFrame = payload.CommittedFrame
	a.committedTriangles = payload.CommittedTriangles
	a.pending = pending
	a.seenIDs = seenIDs
	a.bins = bins
	a.mu.Unlock()
	return nil
}

// Reset clears the committed index, the collection buffer and the frame
// cursor while retaining the configuration, so frame numbering can restart
// from one.
func (a *TileIndexAssigner) Reset() error {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.frameCursor = 0
	a.openFrame = 0
	a.pending = nil
	a.seenIDs = nil
	a.committedFrame = 0
	a.committedTriangles = 0
	a.bins = nil
	return nil
}

// triangleBounds returns the axis-aligned bounding box of a triangle from its
// three vertices.
func triangleBounds(t ScreenTriangle) (minX, maxX, minY, maxY int) {
	minX = min(t.V0.X, t.V1.X, t.V2.X)
	maxX = max(t.V0.X, t.V1.X, t.V2.X)
	minY = min(t.V0.Y, t.V1.Y, t.V2.Y)
	maxY = max(t.V0.Y, t.V1.Y, t.V2.Y)
	return minX, maxX, minY, maxY
}

// triangleOutsideGrid reports whether the half-open bounding box
// [minX,maxX) x [minY,maxY) has no overlap with the tile grid rectangle
// [0,TilesX*TileSize) x [0,TilesY*TileSize).
func triangleOutsideGrid(t ScreenTriangle, cfg TileConfig) bool {
	minX, maxX, minY, maxY := triangleBounds(t)
	width := cfg.TilesX * cfg.TileSize
	height := cfg.TilesY * cfg.TileSize
	return maxX <= 0 || minX >= width || maxY <= 0 || minY >= height
}

// coveredTiles returns the tile coordinates covered by the triangle bounding
// box using left-closed/right-open intersection with the tile lattice. The
// box is clipped to the grid: negative parts are discarded, parts beyond the
// grid are ignored, and a right/bottom edge exactly on a tile start excludes
// that next tile. Coordinates are ordered by X ascending then Y ascending.
// A degenerate box (zero width or zero height) yields no tiles.
func coveredTiles(t ScreenTriangle, cfg TileConfig) []TileCoord {
	minX, maxX, minY, maxY := triangleBounds(t)
	width := cfg.TilesX * cfg.TileSize
	height := cfg.TilesY * cfg.TileSize

	loX := max(minX, 0)
	hiX := min(maxX, width)
	loY := max(minY, 0)
	hiY := min(maxY, height)
	if loX >= hiX || loY >= hiY {
		return nil
	}

	firstX := loX / cfg.TileSize
	lastX := (hiX - 1) / cfg.TileSize
	firstY := loY / cfg.TileSize
	lastY := (hiY - 1) / cfg.TileSize

	coords := make([]TileCoord, 0, (lastX-firstX+1)*(lastY-firstY+1))
	for x := firstX; x <= lastX; x++ {
		for y := firstY; y <= lastY; y++ {
			coords = append(coords, TileCoord{X: x, Y: y})
		}
	}
	return coords
}

func sortTileBins(bins []TileBin) {
	sort.Slice(bins, func(i, j int) bool {
		if bins[i].Tile.X != bins[j].Tile.X {
			return bins[i].Tile.X < bins[j].Tile.X
		}
		return bins[i].Tile.Y < bins[j].Tile.Y
	})
}

func cloneTileBin(src TileBin) TileBin {
	return TileBin{
		Tile:     src.Tile,
		Indices:  append([]int(nil), src.Indices...),
		Overflow: append([]int(nil), src.Overflow...),
		Dropped:  src.Dropped,
	}
}

func cloneTileBins(src []TileBin) []TileBin {
	out := make([]TileBin, len(src))
	for i := range src {
		out[i] = cloneTileBin(src[i])
	}
	return out
}

// validateSnapshotPayload fully checks a decoded envelope so a corrupted
// payload can never partially replace the live assigner state.
func validateSnapshotPayload(payload *snapshotPayload) error {
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateTileConfig(payload.Config); err != nil {
		return ErrBadSnapshot
	}
	if payload.FrameCursor == 0 && payload.OpenFrame != 0 {
		return ErrBadSnapshot
	}
	if payload.OpenFrame != 0 && payload.OpenFrame != payload.FrameCursor {
		return ErrBadSnapshot
	}
	if payload.CommittedFrame > payload.FrameCursor {
		return ErrBadSnapshot
	}
	if payload.CommittedFrame == 0 && len(payload.Bins) != 0 {
		return ErrBadSnapshot
	}
	if payload.CommittedFrame != 0 && payload.CommittedTriangles <= 0 {
		return ErrBadSnapshot
	}
	if payload.OpenFrame == 0 && len(payload.Pending) != 0 {
		return ErrBadSnapshot
	}

	seenIDs := make(map[int]struct{}, len(payload.Pending))
	for _, triangle := range payload.Pending {
		if triangle.ID <= 0 {
			return ErrBadSnapshot
		}
		if _, duplicated := seenIDs[triangle.ID]; duplicated {
			return ErrBadSnapshot
		}
		seenIDs[triangle.ID] = struct{}{}
		if triangleOutsideGrid(triangle, payload.Config) {
			return ErrBadSnapshot
		}
	}

	for i, bin := range payload.Bins {
		if bin.Tile.X < 0 || bin.Tile.X >= payload.Config.TilesX ||
			bin.Tile.Y < 0 || bin.Tile.Y >= payload.Config.TilesY {
			return ErrBadSnapshot
		}
		if len(bin.Indices) > payload.Config.PerTileLimit ||
			len(bin.Overflow) > payload.Config.OverflowLimit {
			return ErrBadSnapshot
		}
		if bin.Dropped < 0 {
			return ErrBadSnapshot
		}
		for _, id := range bin.Indices {
			if id <= 0 {
				return ErrBadSnapshot
			}
		}
		for _, id := range bin.Overflow {
			if id <= 0 {
				return ErrBadSnapshot
			}
		}
		if i > 0 {
			previous := payload.Bins[i-1].Tile
			if bin.Tile.X < previous.X ||
				(bin.Tile.X == previous.X && bin.Tile.Y <= previous.Y) {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
