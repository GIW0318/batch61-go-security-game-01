package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while planning clip time and sampling bone tracks.
var (
	ErrInvalidClip    = errors.New("invalid clip range")
	ErrInvalidRequest = errors.New("invalid pose request")
	ErrBoneExists     = errors.New("bone track already exists")
	ErrEmptyTrack     = errors.New("empty bone track")
	ErrKeyOrder       = errors.New("track keys out of order")
	ErrKeyOutOfRange  = errors.New("key time out of clip range")
	ErrInvalidInterp  = errors.New("invalid interpolation mode")
	ErrEventExists    = errors.New("event key already exists")
	ErrInvalidSpeed   = errors.New("invalid playback speed")
	ErrNotPlaying     = errors.New("clip is not playing")
	ErrBadSnapshot    = errors.New("malformed pose snapshot")
)

// PosePlanConfig carries the logical frame length and the per-frame bone budget.
type PosePlanConfig struct {
	FrameSeconds  float64
	BonesPerFrame int
}

// InterpMode selects how a bone track is sampled between keys.
type InterpMode string

const (
	InterpStep   InterpMode = "step"
	InterpLinear InterpMode = "linear"
)

// TrackKey is one bone transform key on the clip timeline.
type TrackKey struct {
	Time  float64
	Value float64
}

// BonePose is the sampled value of one bone at the current local time.
type BonePose struct {
	BoneID string
	Value  float64
}

// PoseFrame reports the result of one logical frame advance.
type PoseFrame struct {
	Frame     uint64
	LocalTime float64
	Wrapped   bool
	Sampled   []BonePose
	Events    []string
	Cursor    int
}

// PoseState is the playback state of the clip.
type PoseState string

const (
	PoseStopped PoseState = "stopped"
	PosePlaying PoseState = "playing"
	PosePaused  PoseState = "paused"
)

// PoseStats reports frame, wrap, event and sampling counters.
type PoseStats struct {
	Frames    int
	Wraps     int
	Events    int
	Sampled   int
	Tracks    int
	EventKeys int
}

// PoseSamplePlanner owns the clip timeline, bone tracks, event keys and the
// rotating per-frame bone budget.
type PoseSamplePlanner struct {
	cfg PosePlanConfig
	mu  sync.Mutex
}

// NewPoseSamplePlanner builds a planner with the supplied frame length and
// bone budget.
func NewPoseSamplePlanner(cfg PosePlanConfig) *PoseSamplePlanner {
	return &PoseSamplePlanner{cfg: cfg}
}

// Config returns the frame length and bone budget the planner was built with.
func (p *PoseSamplePlanner) Config() PosePlanConfig {
	return p.cfg
}

// SetClip sets the loop interval of the clip.
func (p *PoseSamplePlanner) SetClip(loopStart, loopEnd float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// AddTrack registers one bone track with its keys and interpolation mode.
func (p *PoseSamplePlanner) AddTrack(boneID string, mode InterpMode, keys []TrackKey) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// AddEventKey registers one event key on the clip timeline.
func (p *PoseSamplePlanner) AddEventKey(eventID string, when float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// TrackCount reports how many bone tracks are registered.
func (p *PoseSamplePlanner) TrackCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return 0
}

// Play starts or resumes playback at the given speed.
func (p *PoseSamplePlanner) Play(speed float64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// Pause keeps the local time and the bone cursor.
func (p *PoseSamplePlanner) Pause() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// Stop resets the local time, the bone cursor and the frame counter.
func (p *PoseSamplePlanner) Stop() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}

// State reports the playback state.
func (p *PoseSamplePlanner) State() PoseState {
	p.mu.Lock()
	defer p.mu.Unlock()
	return ""
}

// LocalTime returns the current clip local time.
func (p *PoseSamplePlanner) LocalTime() float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return 0
}

// AdvanceFrame advances one logical frame, wraps the clip and samples the bone
// budget of this frame.
func (p *PoseSamplePlanner) AdvanceFrame() (PoseFrame, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PoseFrame{}, errNotImplemented
}

// BoneCursor reports where the next frame starts sampling bone tracks.
func (p *PoseSamplePlanner) BoneCursor() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return 0
}

// Stats reports frame, wrap, event and sampling counters.
func (p *PoseSamplePlanner) Stats() PoseStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return PoseStats{}
}

// Snapshot exports clip, tracks, events, playback state and counters.
func (p *PoseSamplePlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return nil, errNotImplemented
}

// Restore replaces clip, tracks, events, playback state and counters.
func (p *PoseSamplePlanner) Restore(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return errNotImplemented
}
