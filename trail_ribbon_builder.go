package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

// Errors reported while sampling trail anchors and building ribbons.
var (
	ErrInvalidRequest  = errors.New("invalid trail request")
	ErrFrameOpen       = errors.New("trail frame already open")
	ErrFrameOutOfOrder = errors.New("trail frame id out of order")
	ErrNoFrame         = errors.New("no trail frame open")
	ErrTrailExists     = errors.New("trail already exists")
	ErrTrailNotFound   = errors.New("trail not found")
	ErrTrailCollecting = errors.New("trail is collecting")
	ErrTrailGone       = errors.New("trail is gone")
	ErrSampleBudget    = errors.New("trail sample budget exhausted")
	ErrBadSnapshot     = errors.New("malformed trail snapshot")
)

// TrailConfig carries the anchor cap, spacing, lifetime and width of ribbons.
type TrailConfig struct {
	MaxAnchors         int
	MinSpacing         float64
	LifetimeFrames     int
	BaseWidth          float64
	MaxSamplesPerFrame int
}

// TrailState is the lifecycle state of one trail.
type TrailState string

const (
	TrailSampling   TrailState = "sampling"
	TrailCollecting TrailState = "collecting"
	TrailGone       TrailState = "gone"
)

// Vec2 is one anchor or ribbon vertex position.
type Vec2 struct {
	X float64
	Y float64
}

// Anchor is one sampled point of a trail.
type Anchor struct {
	X     float64
	Y     float64
	Frame uint64
}

// SampleResult reports what one sample request changed.
type SampleResult struct {
	Appended bool
	Distance float64
	Anchors  int
	Dropped  int
}

// RibbonQuad is one ribbon segment corner set.
type RibbonQuad struct {
	A Vec2
	B Vec2
	C Vec2
	D Vec2
}

// RibbonMesh is the ribbon built from the live anchors of one trail.
type RibbonMesh struct {
	TrailID  string
	Vertices []Vec2
	Quads    []RibbonQuad
	Widths   []float64
}

// TrailStats reports trail and sample counters.
type TrailStats struct {
	Trails   int
	Anchors  int
	Appended int
	Skipped  int
	Dropped  int
	Expired  int
	Samples  int
}

type trailRecord struct {
	state   TrailState
	anchors []Anchor
}

const trailSnapshotVersion = 1

type snapshotTrail struct {
	ID      string     `json:"id"`
	State   TrailState `json:"state"`
	Anchors []Anchor   `json:"anchors"`
}

type trailSnapshot struct {
	Version          int             `json:"version"`
	HasFrame         bool            `json:"hasFrame"`
	FrameOpen        bool            `json:"frameOpen"`
	FrameID          uint64          `json:"frameID"`
	SamplesThisFrame int             `json:"samplesThisFrame"`
	Stats            TrailStats      `json:"stats"`
	Trails           []snapshotTrail `json:"trails"`
}

// TrailRibbonBuilder owns trails, their anchor lists and the per-frame sample
// budget.
type TrailRibbonBuilder struct {
	cfg TrailConfig

	mu               sync.Mutex
	trails           map[string]*trailRecord
	hasFrame         bool
	frameOpen        bool
	frameID          uint64
	samplesThisFrame int
	stats            TrailStats
}

// NewTrailRibbonBuilder builds a builder with the supplied limits.
func NewTrailRibbonBuilder(cfg TrailConfig) *TrailRibbonBuilder {
	return &TrailRibbonBuilder{
		cfg:    cfg,
		trails: make(map[string]*trailRecord),
	}
}

// Config returns the limits the builder was built with.
func (b *TrailRibbonBuilder) Config() TrailConfig {
	return b.cfg
}

// BeginFrame opens one logical frame and ages every trail.
func (b *TrailRibbonBuilder) BeginFrame(frameID uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.frameOpen {
		return ErrFrameOpen
	}
	if b.hasFrame && frameID <= b.frameID {
		return ErrFrameOutOfOrder
	}

	b.hasFrame = true
	b.frameOpen = true
	b.frameID = frameID
	b.samplesThisFrame = 0

	for _, trail := range b.trails {
		if len(trail.anchors) == 0 {
			continue
		}
		kept := trail.anchors[:0]
		for _, anchor := range trail.anchors {
			if b.remainingFrames(anchor, frameID) <= 0 {
				b.stats.Expired++
				continue
			}
			kept = append(kept, anchor)
		}
		for i := len(kept); i < len(trail.anchors); i++ {
			trail.anchors[i] = Anchor{}
		}
		trail.anchors = kept
	}

	return nil
}

// EndFrame closes the current logical frame.
func (b *TrailRibbonBuilder) EndFrame() error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.frameOpen {
		return ErrNoFrame
	}
	b.frameOpen = false
	b.samplesThisFrame = 0
	return nil
}

// Spawn creates a trail at the given position in the open frame.
func (b *TrailRibbonBuilder) Spawn(trailID string, x, y float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.frameOpen {
		return ErrNoFrame
	}
	if trailID == "" {
		return ErrInvalidRequest
	}
	if _, ok := b.trails[trailID]; ok {
		return ErrTrailExists
	}
	if b.cfg.MaxAnchors <= 0 {
		return ErrInvalidRequest
	}
	if !validPoint(x, y) {
		return ErrInvalidRequest
	}

	b.trails[trailID] = &trailRecord{
		state:   TrailSampling,
		anchors: []Anchor{{X: x, Y: y, Frame: b.frameID}},
	}
	return nil
}

// Sample appends one anchor when the spacing rule is met.
func (b *TrailRibbonBuilder) Sample(trailID string, x, y float64) (SampleResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.frameOpen {
		return SampleResult{}, ErrNoFrame
	}

	trail, ok := b.trails[trailID]
	if !ok {
		return SampleResult{}, ErrTrailNotFound
	}
	result := SampleResult{Anchors: len(trail.anchors)}
	switch trail.state {
	case TrailGone:
		return result, ErrTrailGone
	case TrailCollecting:
		return result, ErrTrailCollecting
	case TrailSampling:
	default:
		return result, ErrInvalidRequest
	}

	if b.cfg.MaxSamplesPerFrame <= 0 || b.samplesThisFrame >= b.cfg.MaxSamplesPerFrame {
		return result, ErrSampleBudget
	}
	if !validPoint(x, y) {
		return result, ErrInvalidRequest
	}

	b.samplesThisFrame++
	b.stats.Samples++

	if len(trail.anchors) == 0 {
		trail.anchors = append(trail.anchors, Anchor{X: x, Y: y, Frame: b.frameID})
		b.stats.Appended++
		result.Appended = true
		result.Anchors = 1
		return result, nil
	}

	last := trail.anchors[len(trail.anchors)-1]
	result.Distance = math.Hypot(x-last.X, y-last.Y)
	if result.Distance < b.cfg.MinSpacing {
		b.stats.Skipped++
		return result, nil
	}

	trail.anchors = append(trail.anchors, Anchor{X: x, Y: y, Frame: b.frameID})
	b.stats.Appended++

	if len(trail.anchors) > b.cfg.MaxAnchors {
		drop := len(trail.anchors) - b.cfg.MaxAnchors
		for i := 0; i < drop; i++ {
			trail.anchors[i] = Anchor{}
		}
		trail.anchors = trail.anchors[drop:]
		b.stats.Dropped += drop
		result.Dropped = drop
	}

	result.Appended = true
	result.Anchors = len(trail.anchors)
	return result, nil
}

// Collect moves a sampling trail into the collecting state.
func (b *TrailRibbonBuilder) Collect(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return ErrTrailNotFound
	}
	switch trail.state {
	case TrailGone:
		return ErrTrailGone
	case TrailCollecting:
		return nil
	case TrailSampling:
		trail.state = TrailCollecting
		return nil
	default:
		return ErrInvalidRequest
	}
}

// Finish moves a trail into the gone state and clears its anchors.
func (b *TrailRibbonBuilder) Finish(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return ErrTrailNotFound
	}
	if trail.state == TrailGone {
		return ErrTrailGone
	}
	trail.state = TrailGone
	clear(trail.anchors)
	trail.anchors = nil
	return nil
}

// Remove drops a trail and all of its anchors.
func (b *TrailRibbonBuilder) Remove(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return ErrTrailNotFound
	}
	clear(trail.anchors)
	delete(b.trails, trailID)
	return nil
}

// Anchors returns a copy of the live anchor list of one trail.
func (b *TrailRibbonBuilder) Anchors(trailID string) ([]Anchor, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return nil, false
	}
	if len(trail.anchors) == 0 {
		return nil, true
	}
	out := make([]Anchor, len(trail.anchors))
	copy(out, trail.anchors)
	return out, true
}

// AnchorCount reports how many anchors one trail holds.
func (b *TrailRibbonBuilder) AnchorCount(trailID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return 0
	}
	return len(trail.anchors)
}

// State reports the lifecycle state of one trail.
func (b *TrailRibbonBuilder) State(trailID string) (TrailState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return "", false
	}
	return trail.state, true
}

// Ribbon builds the current ribbon mesh from the live anchors.
func (b *TrailRibbonBuilder) Ribbon(trailID string) (RibbonMesh, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	trail, ok := b.trails[trailID]
	if !ok {
		return RibbonMesh{}, ErrTrailNotFound
	}
	if trail.state == TrailGone {
		return RibbonMesh{}, ErrTrailGone
	}

	mesh := RibbonMesh{
		TrailID:  trailID,
		Vertices: make([]Vec2, 0, len(trail.anchors)*4),
		Quads:    make([]RibbonQuad, 0, maxInt(len(trail.anchors)-1, 0)),
		Widths:   make([]float64, len(trail.anchors)),
	}

	for i, anchor := range trail.anchors {
		mesh.Widths[i] = b.widthFor(anchor)
	}

	for i := 0; i+1 < len(trail.anchors); i++ {
		a := trail.anchors[i]
		next := trail.anchors[i+1]
		if a.X == next.X && a.Y == next.Y {
			continue
		}

		dx := next.X - a.X
		dy := next.Y - a.Y
		length := math.Hypot(dx, dy)
		if length == 0 {
			continue
		}

		nx := -dy / length
		ny := dx / length
		halfWidthA := mesh.Widths[i] / 2
		halfWidthB := mesh.Widths[i+1] / 2

		quad := RibbonQuad{
			A: Vec2{X: a.X + nx*halfWidthA, Y: a.Y + ny*halfWidthA},
			B: Vec2{X: a.X - nx*halfWidthA, Y: a.Y - ny*halfWidthA},
			C: Vec2{X: next.X - nx*halfWidthB, Y: next.Y - ny*halfWidthB},
			D: Vec2{X: next.X + nx*halfWidthB, Y: next.Y + ny*halfWidthB},
		}
		mesh.Quads = append(mesh.Quads, quad)
		mesh.Vertices = append(mesh.Vertices, quad.A, quad.B, quad.C, quad.D)
	}

	return mesh, nil
}

// Stats reports trail and sample counters.
func (b *TrailRibbonBuilder) Stats() TrailStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.statsLocked()
}

// Snapshot exports trails, anchors, frame cursor and counters.
func (b *TrailRibbonBuilder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ids := make([]string, 0, len(b.trails))
	for id := range b.trails {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	state := trailSnapshot{
		Version:          trailSnapshotVersion,
		HasFrame:         b.hasFrame,
		FrameOpen:        b.frameOpen,
		FrameID:          b.frameID,
		SamplesThisFrame: b.samplesThisFrame,
		Stats:            b.statsLocked(),
		Trails:           make([]snapshotTrail, 0, len(ids)),
	}
	for _, id := range ids {
		trail := b.trails[id]
		anchors := make([]Anchor, len(trail.anchors))
		copy(anchors, trail.anchors)
		state.Trails = append(state.Trails, snapshotTrail{
			ID:      id,
			State:   trail.state,
			Anchors: anchors,
		})
	}

	data, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces trails, anchors, frame cursor and counters.
func (b *TrailRibbonBuilder) Restore(data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state trailSnapshot
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Version != trailSnapshotVersion {
		return ErrBadSnapshot
	}
	if state.Trails == nil {
		return ErrBadSnapshot
	}
	if state.FrameOpen && !state.HasFrame {
		return ErrBadSnapshot
	}
	if !state.HasFrame && state.FrameID != 0 {
		return ErrBadSnapshot
	}
	if state.SamplesThisFrame < 0 {
		return ErrBadSnapshot
	}
	if !state.FrameOpen && state.SamplesThisFrame != 0 {
		return ErrBadSnapshot
	}
	if state.FrameOpen && b.cfg.MaxSamplesPerFrame > 0 && state.SamplesThisFrame > b.cfg.MaxSamplesPerFrame {
		return ErrBadSnapshot
	}
	if !validStats(state.Stats) {
		return ErrBadSnapshot
	}

	restored := make(map[string]*trailRecord, len(state.Trails))
	anchorTotal := 0
	for _, snapTrail := range state.Trails {
		if snapTrail.ID == "" {
			return ErrBadSnapshot
		}
		if _, exists := restored[snapTrail.ID]; exists {
			return ErrBadSnapshot
		}
		switch snapTrail.State {
		case TrailSampling, TrailCollecting, TrailGone:
		default:
			return ErrBadSnapshot
		}
		if snapTrail.State == TrailGone && len(snapTrail.Anchors) != 0 {
			return ErrBadSnapshot
		}
		if len(snapTrail.Anchors) > b.cfg.MaxAnchors {
			return ErrBadSnapshot
		}

		anchors := make([]Anchor, len(snapTrail.Anchors))
		copy(anchors, snapTrail.Anchors)
		for i, anchor := range anchors {
			if !validPoint(anchor.X, anchor.Y) {
				return ErrBadSnapshot
			}
			if !state.HasFrame || anchor.Frame > state.FrameID {
				return ErrBadSnapshot
			}
			if i > 0 && anchor.Frame < anchors[i-1].Frame {
				return ErrBadSnapshot
			}
			if b.cfg.LifetimeFrames > 0 && b.remainingFrames(anchor, state.FrameID) <= 0 {
				return ErrBadSnapshot
			}
		}
		anchorTotal += len(anchors)
		restored[snapTrail.ID] = &trailRecord{state: snapTrail.State, anchors: anchors}
	}

	if state.Stats.Trails != len(restored) || state.Stats.Anchors != anchorTotal {
		return ErrBadSnapshot
	}
	if state.Stats.Samples != state.Stats.Appended+state.Stats.Skipped {
		return ErrBadSnapshot
	}
	if !state.HasFrame && len(restored) != 0 {
		return ErrBadSnapshot
	}
	if !state.HasFrame && (state.SamplesThisFrame != 0 || state.Stats.Samples != 0) {
		return ErrBadSnapshot
	}

	b.trails = restored
	b.hasFrame = state.HasFrame
	b.frameOpen = state.FrameOpen
	b.frameID = state.FrameID
	b.samplesThisFrame = state.SamplesThisFrame
	b.stats = state.Stats
	b.stats.Trails = len(restored)
	b.stats.Anchors = anchorTotal
	return nil
}

func (b *TrailRibbonBuilder) statsLocked() TrailStats {
	stats := b.stats
	stats.Trails = len(b.trails)
	stats.Anchors = 0
	for _, trail := range b.trails {
		stats.Anchors += len(trail.anchors)
	}
	return stats
}

func (b *TrailRibbonBuilder) remainingFrames(anchor Anchor, frame uint64) int {
	if b.cfg.LifetimeFrames <= 0 {
		return 0
	}
	if anchor.Frame >= frame {
		return b.cfg.LifetimeFrames
	}
	age := frame - anchor.Frame
	if age >= uint64(b.cfg.LifetimeFrames) {
		return 0
	}
	return b.cfg.LifetimeFrames - int(age)
}

func (b *TrailRibbonBuilder) widthFor(anchor Anchor) float64 {
	remaining := b.remainingFrames(anchor, b.frameID)
	if b.cfg.LifetimeFrames <= 0 {
		return 0
	}
	return b.cfg.BaseWidth * float64(remaining) / float64(b.cfg.LifetimeFrames)
}

func validPoint(x, y float64) bool {
	return !math.IsNaN(x) && !math.IsInf(x, 0) && !math.IsNaN(y) && !math.IsInf(y, 0)
}

func validStats(stats TrailStats) bool {
	return stats.Trails >= 0 &&
		stats.Anchors >= 0 &&
		stats.Appended >= 0 &&
		stats.Skipped >= 0 &&
		stats.Dropped >= 0 &&
		stats.Expired >= 0 &&
		stats.Samples >= 0
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
