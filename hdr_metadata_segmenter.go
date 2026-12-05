package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while merging static mastering metadata with per-frame
// dynamic declarations.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrStaticExists   = errors.New("static mastering already registered")
	ErrStaticSealed   = errors.New("segment sealed")
	ErrSegmentBudget  = errors.New("segment budget exhausted")
	ErrBadSnapshot    = errors.New("malformed hdr metadata snapshot")
)

// Segment kinds produced by the segmenter.
const (
	SegmentKindStatic   = "static"
	SegmentKindDynamic  = "dynamic"
	SegmentKindFallback = "fallback"
)

// SegmentConfig carries the segment count and over-peak record bounds.
type SegmentConfig struct {
	MaxSegments int
	MaxOverPeak int
}

// StaticMastering is one registered static mastering declaration.
type StaticMastering struct {
	Generation int
	MaxNits    int
	MinNits    int
	Primaries  string
}

// FrameDecl is one frame level declaration submitted to the segmenter.
type FrameDecl struct {
	Frame      int
	PeakNits   int
	Keyframe   bool
	Dynamic    int
	HasDynamic bool
	Static     *StaticMastering
}

// FrameView is the resolved metadata of one frame.
type FrameView struct {
	Frame            int
	SegmentIndex     int
	Kind             string
	StaticGeneration int
	MaxNits          int
	Dynamic          int
	PeakNits         int
	OverPeak         bool
	Fallback         bool
}

// MetadataSegment is one sealed or open metadata segment.
type MetadataSegment struct {
	Index            int
	StartFrame       int
	EndFrame         int
	Kind             string
	StaticGeneration int
	MaxNits          int
	Dynamic          int
	Frames           int
	Sealed           bool
	OverPeakFrames   []int
}

// SegmentStats reports the current segment table occupancy.
type SegmentStats struct {
	Segments         int
	SealedSegments   int
	FallbackSegments int
	Frames           int
	OverPeakFrames   int
}

// HdrMetadataSegmenter owns the static mastering registry, the frame
// declarations and the resulting metadata segment table.
type HdrMetadataSegmenter struct {
	cfg SegmentConfig
	mu  sync.Mutex
}

// NewHdrMetadataSegmenter builds an empty segmenter with the given bounds.
func NewHdrMetadataSegmenter(cfg SegmentConfig) *HdrMetadataSegmenter {
	return &HdrMetadataSegmenter{cfg: cfg}
}

// Config returns the bounds the segmenter was built with.
func (s *HdrMetadataSegmenter) Config() SegmentConfig {
	return s.cfg
}

// AppendFrame accepts the next frame declaration and returns the resolved
// metadata of that frame.
func (s *HdrMetadataSegmenter) AppendFrame(decl FrameDecl) (FrameView, error) {
	return FrameView{}, errNotImplemented
}

// QueryFrame returns the resolved metadata of an already appended frame.
func (s *HdrMetadataSegmenter) QueryFrame(frame int) (FrameView, bool) {
	return FrameView{}, false
}

// Segments returns the current segment table in segment order.
func (s *HdrMetadataSegmenter) Segments() []MetadataSegment {
	return nil
}

// Stats reports segment, fallback and over-peak counters.
func (s *HdrMetadataSegmenter) Stats() SegmentStats {
	return SegmentStats{}
}

// LastStatic returns the most recently registered static mastering value.
func (s *HdrMetadataSegmenter) LastStatic() (StaticMastering, bool) {
	return StaticMastering{}, false
}

// PendingDynamic returns a dynamic value waiting for the next keyframe.
func (s *HdrMetadataSegmenter) PendingDynamic() (int, bool) {
	return 0, false
}

// Snapshot exports the segment table, the static registry and pending values.
func (s *HdrMetadataSegmenter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole segmenter state from a snapshot.
func (s *HdrMetadataSegmenter) Restore(data []byte) error {
	return errNotImplemented
}
