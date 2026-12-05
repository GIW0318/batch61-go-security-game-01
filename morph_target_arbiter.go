package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering morph targets, setting weights, fading
// targets, committing a frame and restoring snapshots.
var (
	ErrInvalidRequest  = errors.New("invalid morph request")
	ErrTargetExists    = errors.New("morph target already registered")
	ErrTargetUnknown   = errors.New("morph target unknown")
	ErrInvalidWeight   = errors.New("morph weight out of range")
	ErrInvalidFade     = errors.New("invalid morph fade")
	ErrTargetNotActive = errors.New("morph target not active")
	ErrBadSnapshot     = errors.New("malformed morph snapshot")
)

// MorphConfig carries the number of morph targets that may be active in one
// committed frame. A non-positive value means no limit.
type MorphConfig struct {
	MaxActive int
}

// Vec3 is one sparse vertex offset in milli-units.
type Vec3 struct {
	X int64
	Y int64
	Z int64
}

// VertexDelta is the offset one morph target applies to one vertex.
type VertexDelta struct {
	Vertex int
	Offset Vec3
}

// MorphTargetDefinition is the immutable sparse shape of one morph target.
// Priority orders the channel; the highest priority channel wins per vertex.
type MorphTargetDefinition struct {
	ID       string
	Channel  string
	Priority int
	Deltas   []VertexDelta
}

// MorphState is the lifecycle state of one registered morph target.
type MorphState string

const (
	MorphRegistered MorphState = "registered"
	MorphActive     MorphState = "active"
	MorphFading     MorphState = "fading"
	MorphStopped    MorphState = "stopped"
)

// MorphTargetInfo is the observable state of one morph target.
type MorphTargetInfo struct {
	ID         string
	Channel    string
	Priority   int
	State      MorphState
	Weight     int
	Normalized int
	FadeLeft   int
	Selected   bool
}

// MorphComposition is the result of committing one frame.
type MorphComposition struct {
	Frame    uint64
	Selected []string
	Weights  map[string]int
	Deltas   map[int]Vec3
}

// MorphStats reports target counts and the last committed frame.
type MorphStats struct {
	Registered int
	Active     int
	Fading     int
	Stopped    int
	Excluded   int
	Frame      uint64
}

// MorphTargetArbiter owns morph target definitions, their channel priorities,
// per-frame weights, fade progress and the last committed composition.
type MorphTargetArbiter struct {
	cfg MorphConfig
	mu  sync.Mutex
}

// NewMorphTargetArbiter builds an empty arbiter with the given active quota.
func NewMorphTargetArbiter(cfg MorphConfig) *MorphTargetArbiter {
	return &MorphTargetArbiter{cfg: cfg}
}

// Config returns the limits the arbiter was built with.
func (a *MorphTargetArbiter) Config() MorphConfig {
	return a.cfg
}

// Register adds one sparse morph target definition. Registering the same ID
// again keeps the first definition and reports ErrTargetExists.
func (a *MorphTargetArbiter) Register(def MorphTargetDefinition) error {
	return errNotImplemented
}

// Unregister removes one target and its live state.
func (a *MorphTargetArbiter) Unregister(id string) error {
	return errNotImplemented
}

// Activate moves a registered, stopped or fading target into the active state.
// Activation always restarts the weight at zero.
func (a *MorphTargetArbiter) Activate(id string) error {
	return errNotImplemented
}

// SetWeight stores the raw per-frame weight of one target in the 0..1000 range.
func (a *MorphTargetArbiter) SetWeight(id string, weight int) error {
	return errNotImplemented
}

// FadeOut starts a linear fade of an active target over the given frames.
func (a *MorphTargetArbiter) FadeOut(id string, frames int) error {
	return errNotImplemented
}

// CommitFrame advances the frame, resolves the active quota, normalizes the
// kept weights and returns the sparse vertex composition once.
func (a *MorphTargetArbiter) CommitFrame() (MorphComposition, error) {
	return MorphComposition{}, errNotImplemented
}

// Targets returns one info record per registered target ordered by ID.
func (a *MorphTargetArbiter) Targets() []MorphTargetInfo {
	return nil
}

// Stats reports registered, active, fading, stopped and excluded counts.
func (a *MorphTargetArbiter) Stats() MorphStats {
	return MorphStats{}
}

// Snapshot exports definitions, weights, states, fade progress and frame.
func (a *MorphTargetArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *MorphTargetArbiter) Restore(data []byte) error {
	return errNotImplemented
}
