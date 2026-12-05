package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while defining segments, converting frames and sampling the
// chroma plane.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrInvalidConfig   = errors.New("invalid siting config")
	ErrInvalidRange    = errors.New("invalid segment range")
	ErrInvalidSiting   = errors.New("invalid chroma siting")
	ErrSegmentExists   = errors.New("segment already exists")
	ErrSegmentNotFound = errors.New("segment not found")
	ErrSegmentOverlap  = errors.New("segment overlaps a previous segment")
	ErrSegmentGap      = errors.New("segment does not continue the previous one")
	ErrSegmentBudget   = errors.New("segment budget exhausted")
	ErrFrameOrder      = errors.New("frame order violation")
	ErrBadSnapshot     = errors.New("malformed siting snapshot")
)

// ChromaFormat names the target chroma subsampling layout.
type ChromaFormat string

const (
	// Format420 subsamples chroma in both directions.
	Format420 ChromaFormat = "420"
	// Format422 subsamples chroma horizontally only.
	Format422 ChromaFormat = "422"
)

// SitingPhase is one sample position expressed in half-pixel steps.
type SitingPhase int

const (
	// PhaseZero places the sample on the co-sited position.
	PhaseZero SitingPhase = 0
	// PhaseHalf places the sample half a pixel away.
	PhaseHalf SitingPhase = 1
)

// ChromaSiting is the horizontal and vertical sample position of one segment.
type ChromaSiting struct {
	Horizontal SitingPhase
	Vertical   SitingPhase
}

// SitingConfig carries the frame geometry, the chroma format, the segment
// budget and the last addressable frame. A non-positive MaxSegments means no
// segment budget; a zero MaxFrames means no frame bound.
type SitingConfig struct {
	Width       int
	Height      int
	Format      ChromaFormat
	MaxSegments int
	MaxFrames   uint64
}

// SegmentInfo describes one contiguous frame range and its sample position.
type SegmentInfo struct {
	ID        int
	FromFrame uint64
	ToFrame   uint64
	Siting    ChromaSiting
	Frames    int
}

// ChromaMapping is the luma source position of one chroma sample. Replicated
// flags mark an address that was pulled back onto the frame boundary.
type ChromaMapping struct {
	ChromaX     int
	ChromaY     int
	LumaX       int
	LumaY       int
	ReplicatedX bool
	ReplicatedY bool
}

// RowChromaPlan is the chroma plan of one row inside a converted frame.
type RowChromaPlan struct {
	FrameID        uint64
	Row            int
	Siting         ChromaSiting
	Samples        int
	FirstLumaX     int
	LastLumaX      int
	LastReplicated bool
}

// FrameChromaPlan is the cached plan of one converted frame.
type FrameChromaPlan struct {
	FrameID    uint64
	SegmentID  int
	Siting     ChromaSiting
	ChromaRows int
	ChromaCols int
	Samples    int
	Rebuilt    bool
}

// SitingStats reports segment and conversion activity.
type SitingStats struct {
	Segments          int
	ConvertedFrames   int
	RebuiltSegments   int
	ReplicatedSamples int
	LastFrameID       uint64
}

// ChromaSitingPlanner owns the segment table, the per-segment sample position
// and the cached chroma plans of converted frames.
type ChromaSitingPlanner struct {
	cfg SitingConfig
	mu  sync.Mutex
}

// NewChromaSitingPlanner builds an empty planner with the given geometry.
func NewChromaSitingPlanner(cfg SitingConfig) *ChromaSitingPlanner {
	return &ChromaSitingPlanner{cfg: cfg}
}

// Config returns the geometry the planner was built with.
func (p *ChromaSitingPlanner) Config() SitingConfig {
	return p.cfg
}

// DefineSegment appends one contiguous frame range with a fixed sample
// position. Segments cannot overlap and must start at frame one.
func (p *ChromaSitingPlanner) DefineSegment(segmentID int, fromFrame, toFrame uint64, siting ChromaSiting) error {
	return errNotImplemented
}

// SegmentCount returns the number of defined segments.
func (p *ChromaSitingPlanner) SegmentCount() int {
	return 0
}

// SegmentAt returns the segment that contains a frame.
func (p *ChromaSitingPlanner) SegmentAt(frameID uint64) (SegmentInfo, bool) {
	return SegmentInfo{}, false
}

// ConvertFrame builds or replays the chroma plan of one frame.
func (p *ChromaSitingPlanner) ConvertFrame(frameID uint64) (FrameChromaPlan, error) {
	return FrameChromaPlan{}, errNotImplemented
}

// CachedPlan returns the cached plan of a converted frame.
func (p *ChromaSitingPlanner) CachedPlan(frameID uint64) (FrameChromaPlan, bool) {
	return FrameChromaPlan{}, false
}

// ChromaSample maps one chroma sample of a converted frame onto the luma
// plane, replicating the boundary when the address leaves the frame.
func (p *ChromaSitingPlanner) ChromaSample(frameID uint64, cx, cy int) (ChromaMapping, bool) {
	return ChromaMapping{}, false
}

// RowPlan returns the chroma plan of one row of a converted frame.
func (p *ChromaSitingPlanner) RowPlan(frameID uint64, cy int) (RowChromaPlan, bool) {
	return RowChromaPlan{}, false
}

// RebuildSegment recomputes every cached frame of one segment and returns the
// number of rebuilt frames.
func (p *ChromaSitingPlanner) RebuildSegment(segmentID int) (int, error) {
	return 0, errNotImplemented
}

// Stats reports segment and conversion activity.
func (p *ChromaSitingPlanner) Stats() SitingStats {
	return SitingStats{}
}

// Snapshot exports the configuration, segment table and cached plans.
func (p *ChromaSitingPlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the planner state from a snapshot.
func (p *ChromaSitingPlanner) Restore(data []byte) error {
	return errNotImplemented
}
