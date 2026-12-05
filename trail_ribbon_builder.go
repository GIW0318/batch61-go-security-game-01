package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// TrailRibbonBuilder owns trails, their anchor lists and the per-frame sample
// budget.
type TrailRibbonBuilder struct {
	cfg TrailConfig
	mu  sync.Mutex
}

// NewTrailRibbonBuilder builds a builder with the supplied limits.
func NewTrailRibbonBuilder(cfg TrailConfig) *TrailRibbonBuilder {
	return &TrailRibbonBuilder{cfg: cfg}
}

// Config returns the limits the builder was built with.
func (b *TrailRibbonBuilder) Config() TrailConfig {
	return b.cfg
}

// BeginFrame opens one logical frame and ages every trail.
func (b *TrailRibbonBuilder) BeginFrame(frameID uint64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// EndFrame closes the current logical frame.
func (b *TrailRibbonBuilder) EndFrame() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// Spawn creates a trail at the given position in the open frame.
func (b *TrailRibbonBuilder) Spawn(trailID string, x, y float64) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// Sample appends one anchor when the spacing rule is met.
func (b *TrailRibbonBuilder) Sample(trailID string, x, y float64) (SampleResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return SampleResult{}, errNotImplemented
}

// Collect moves a sampling trail into the collecting state.
func (b *TrailRibbonBuilder) Collect(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// Finish moves a trail into the gone state and clears its anchors.
func (b *TrailRibbonBuilder) Finish(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// Remove drops a trail and all of its anchors.
func (b *TrailRibbonBuilder) Remove(trailID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}

// Anchors returns a copy of the live anchor list of one trail.
func (b *TrailRibbonBuilder) Anchors(trailID string) ([]Anchor, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return nil, false
}

// AnchorCount reports how many anchors one trail holds.
func (b *TrailRibbonBuilder) AnchorCount(trailID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return 0
}

// State reports the lifecycle state of one trail.
func (b *TrailRibbonBuilder) State(trailID string) (TrailState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return "", false
}

// Ribbon builds the current ribbon mesh from the live anchors.
func (b *TrailRibbonBuilder) Ribbon(trailID string) (RibbonMesh, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return RibbonMesh{}, errNotImplemented
}

// Stats reports trail and sample counters.
func (b *TrailRibbonBuilder) Stats() TrailStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return TrailStats{}
}

// Snapshot exports trails, anchors, frame cursor and counters.
func (b *TrailRibbonBuilder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return nil, errNotImplemented
}

// Restore replaces trails, anchors, frame cursor and counters.
func (b *TrailRibbonBuilder) Restore(data []byte) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return errNotImplemented
}
