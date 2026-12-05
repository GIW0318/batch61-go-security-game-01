package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sync"
)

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

const (
	snapshotFormat  = "gsb-batch61-go-game-av-01/hdr-metadata-segmenter"
	snapshotVersion = 1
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

type snapshotPayload struct {
	Format         string                  `json:"format"`
	Version        int                     `json:"version"`
	Config         SegmentConfig           `json:"config"`
	NextFrame      int                     `json:"next_frame"`
	CurrentDynamic int                     `json:"current_dynamic"`
	HasPending     bool                    `json:"has_pending"`
	PendingDynamic int                     `json:"pending_dynamic"`
	StaticOrder    []int                   `json:"static_order"`
	Statics        map[int]StaticMastering `json:"statics"`
	Segments       []MetadataSegment       `json:"segments"`
	Frames         []FrameView             `json:"frames"`
}

// HdrMetadataSegmenter owns the static mastering registry, the frame
// declarations and the resulting metadata segment table.
type HdrMetadataSegmenter struct {
	cfg         SegmentConfig
	mu          sync.Mutex
	nextFrame   int
	hasPending  bool
	pending     int
	staticOrder []int
	statics     map[int]StaticMastering
	segments    []MetadataSegment
	frames      []FrameView
}

// NewHdrMetadataSegmenter builds an empty segmenter with the given bounds.
func NewHdrMetadataSegmenter(cfg SegmentConfig) *HdrMetadataSegmenter {
	return &HdrMetadataSegmenter{
		cfg:     cfg,
		statics: make(map[int]StaticMastering),
	}
}

// Config returns the bounds the segmenter was built with.
func (s *HdrMetadataSegmenter) Config() SegmentConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// AppendFrame accepts the next frame declaration and returns the resolved
// metadata of that frame.
func (s *HdrMetadataSegmenter) AppendFrame(decl FrameDecl) (FrameView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if decl.Frame != s.nextFrame {
		return FrameView{}, ErrFrameOrder
	}
	if decl.PeakNits <= 0 {
		return FrameView{}, ErrInvalidRequest
	}

	if decl.Static != nil && decl.Frame != 0 && !decl.Keyframe {
		return FrameView{}, ErrStaticSealed
	}
	if decl.Static != nil {
		if !validStaticMastering(decl.Static) {
			return FrameView{}, ErrInvalidRequest
		}
		if _, exists := s.statics[decl.Static.Generation]; exists {
			return FrameView{}, ErrStaticExists
		}
	}

	first := s.nextFrame == 0
	currentDynamic := 0
	if !first {
		currentDynamic = s.segments[len(s.segments)-1].Dynamic
	}

	dynamicChanges := !first && decl.Keyframe && decl.HasDynamic && decl.Dynamic != currentDynamic
	opensSegment := first || decl.Static != nil || dynamicChanges
	if opensSegment && len(s.segments) >= s.cfg.MaxSegments {
		return FrameView{}, ErrSegmentBudget
	}

	if opensSegment {
		if !first {
			previous := &s.segments[len(s.segments)-1]
			previous.Sealed = true
			previous.EndFrame = decl.Frame - 1
		}

		segment := MetadataSegment{
			Index:      len(s.segments),
			StartFrame: decl.Frame,
			EndFrame:   decl.Frame,
		}

		switch {
		case decl.Static != nil:
			static := *decl.Static
			s.statics[static.Generation] = static
			s.staticOrder = append(s.staticOrder, static.Generation)

			segment.StaticGeneration = static.Generation
			segment.MaxNits = static.MaxNits
			if dynamicChanges {
				segment.Kind = SegmentKindDynamic
				segment.Dynamic = decl.Dynamic
			} else {
				segment.Kind = SegmentKindStatic
				if first && decl.HasDynamic {
					segment.Dynamic = decl.Dynamic
				} else {
					segment.Dynamic = currentDynamic
				}
			}

		case first:
			segment.Kind = SegmentKindFallback
			if decl.HasDynamic {
				segment.Dynamic = decl.Dynamic
			}

		default:
			if len(s.staticOrder) > 0 {
				lastStatic := s.statics[s.staticOrder[len(s.staticOrder)-1]]
				segment.StaticGeneration = lastStatic.Generation
				segment.MaxNits = lastStatic.MaxNits
			}
			segment.Kind = SegmentKindFallback
			segment.Dynamic = decl.Dynamic
		}

		s.segments = append(s.segments, segment)
	}

	if !first && decl.Keyframe && decl.HasDynamic {
		s.hasPending = false
		s.pending = 0
	} else if !first && !decl.Keyframe && decl.HasDynamic {
		s.hasPending = true
		s.pending = decl.Dynamic
	}

	segment := &s.segments[len(s.segments)-1]
	segment.Frames++
	segment.EndFrame = decl.Frame

	overPeak := decl.PeakNits > segment.MaxNits
	if overPeak && s.cfg.MaxOverPeak > 0 && len(segment.OverPeakFrames) < s.cfg.MaxOverPeak {
		segment.OverPeakFrames = append(segment.OverPeakFrames, decl.Frame)
	}

	view := FrameView{
		Frame:            decl.Frame,
		SegmentIndex:     segment.Index,
		Kind:             segment.Kind,
		StaticGeneration: segment.StaticGeneration,
		MaxNits:          segment.MaxNits,
		Dynamic:          segment.Dynamic,
		PeakNits:         decl.PeakNits,
		OverPeak:         overPeak,
		Fallback:         segment.Kind == SegmentKindFallback,
	}

	s.frames = append(s.frames, view)
	s.nextFrame++
	return view, nil
}

// QueryFrame returns the resolved metadata of an already appended frame.
func (s *HdrMetadataSegmenter) QueryFrame(frame int) (FrameView, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if frame < 0 || frame >= len(s.frames) {
		return FrameView{}, false
	}
	return s.frames[frame], true
}

// Segments returns the current segment table in segment order.
func (s *HdrMetadataSegmenter) Segments() []MetadataSegment {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.segments) == 0 {
		return nil
	}

	segments := make([]MetadataSegment, len(s.segments))
	for index, segment := range s.segments {
		segments[index] = segment
		if segment.OverPeakFrames != nil {
			segments[index].OverPeakFrames = append([]int(nil), segment.OverPeakFrames...)
		}
	}
	return segments
}

// Stats reports segment, fallback and over-peak counters.
func (s *HdrMetadataSegmenter) Stats() SegmentStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := SegmentStats{Frames: s.nextFrame}
	for _, segment := range s.segments {
		stats.Segments++
		if segment.Sealed {
			stats.SealedSegments++
		}
		if segment.Kind == SegmentKindFallback {
			stats.FallbackSegments++
		}
		stats.OverPeakFrames += len(segment.OverPeakFrames)
	}
	return stats
}

// LastStatic returns the most recently registered static mastering value.
func (s *HdrMetadataSegmenter) LastStatic() (StaticMastering, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.staticOrder) == 0 {
		return StaticMastering{}, false
	}
	return s.statics[s.staticOrder[len(s.staticOrder)-1]], true
}

// PendingDynamic returns a dynamic value waiting for the next keyframe.
func (s *HdrMetadataSegmenter) PendingDynamic() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.hasPending {
		return 0, false
	}
	return s.pending, true
}

// Snapshot exports the segment table, the static registry and pending values.
func (s *HdrMetadataSegmenter) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	currentDynamic := 0
	if len(s.segments) > 0 {
		currentDynamic = s.segments[len(s.segments)-1].Dynamic
	}

	payload := snapshotPayload{
		Format:         snapshotFormat,
		Version:        snapshotVersion,
		Config:         s.cfg,
		NextFrame:      s.nextFrame,
		CurrentDynamic: currentDynamic,
		HasPending:     s.hasPending,
		PendingDynamic: s.pending,
		StaticOrder:    append([]int(nil), s.staticOrder...),
		Statics:        s.statics,
		Segments:       append([]MetadataSegment(nil), s.segments...),
		Frames:         append([]FrameView(nil), s.frames...),
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole segmenter state from a snapshot.
func (s *HdrMetadataSegmenter) Restore(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(payload); err != nil {
		return ErrBadSnapshot
	}

	s.cfg = payload.Config
	s.nextFrame = payload.NextFrame
	s.hasPending = payload.HasPending
	s.pending = payload.PendingDynamic
	s.staticOrder = payload.StaticOrder
	s.statics = payload.Statics
	if s.statics == nil {
		s.statics = make(map[int]StaticMastering)
	}
	s.segments = payload.Segments
	s.frames = payload.Frames
	return nil
}

func validStaticMastering(static *StaticMastering) bool {
	return static != nil &&
		static.Generation > 0 &&
		static.MaxNits > 0 &&
		static.MinNits <= static.MaxNits
}

func decodeSnapshot(data []byte) (*snapshotPayload, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()

	var payload snapshotPayload
	if err := decoder.Decode(&payload); err != nil {
		return nil, err
	}

	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, ErrBadSnapshot
	}
	return &payload, nil
}

func validateSnapshot(payload *snapshotPayload) error {
	if payload.Format != snapshotFormat || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if payload.NextFrame < 0 || len(payload.Frames) != payload.NextFrame {
		return ErrBadSnapshot
	}
	if !payload.HasPending && payload.PendingDynamic != 0 {
		return ErrBadSnapshot
	}

	if len(payload.StaticOrder) != len(payload.Statics) {
		return ErrBadSnapshot
	}
	registered := make(map[int]struct{}, len(payload.StaticOrder))
	for _, generation := range payload.StaticOrder {
		if generation <= 0 {
			return ErrBadSnapshot
		}
		static, ok := payload.Statics[generation]
		if !ok {
			return ErrBadSnapshot
		}
		if _, duplicate := registered[generation]; duplicate {
			return ErrBadSnapshot
		}
		registered[generation] = struct{}{}
		if static.Generation != generation || !validStaticMastering(&static) {
			return ErrBadSnapshot
		}
	}

	if payload.NextFrame == 0 {
		if len(payload.Segments) != 0 || len(payload.StaticOrder) != 0 || payload.CurrentDynamic != 0 {
			return ErrBadSnapshot
		}
		return nil
	}

	if len(payload.Segments) == 0 || payload.Config.MaxSegments <= 0 {
		return ErrBadSnapshot
	}
	if payload.Config.MaxSegments > 0 && len(payload.Segments) > payload.Config.MaxSegments {
		return ErrBadSnapshot
	}

	for index := range payload.Segments {
		segment := &payload.Segments[index]
		if segment.Index != index {
			return ErrBadSnapshot
		}

		expectedStart := 0
		if index > 0 {
			expectedStart = payload.Segments[index-1].EndFrame + 1
		}
		if segment.StartFrame != expectedStart || segment.EndFrame < segment.StartFrame {
			return ErrBadSnapshot
		}
		if segment.Frames != segment.EndFrame-segment.StartFrame+1 {
			return ErrBadSnapshot
		}
		if index < len(payload.Segments)-1 && !segment.Sealed {
			return ErrBadSnapshot
		}
		if index == len(payload.Segments)-1 && segment.Sealed {
			return ErrBadSnapshot
		}

		switch segment.Kind {
		case SegmentKindStatic, SegmentKindDynamic, SegmentKindFallback:
		default:
			return ErrBadSnapshot
		}
		if segment.StaticGeneration != 0 {
			static, ok := payload.Statics[segment.StaticGeneration]
			if !ok || static.MaxNits != segment.MaxNits {
				return ErrBadSnapshot
			}
		} else if segment.MaxNits != 0 {
			return ErrBadSnapshot
		}
		if segment.Kind == SegmentKindDynamic && segment.StaticGeneration == 0 {
			return ErrBadSnapshot
		}
		if payload.Config.MaxOverPeak > 0 && len(segment.OverPeakFrames) > payload.Config.MaxOverPeak {
			return ErrBadSnapshot
		}

		seenRecords := make(map[int]struct{}, len(segment.OverPeakFrames))
		for _, frame := range segment.OverPeakFrames {
			if frame < segment.StartFrame || frame > segment.EndFrame {
				return ErrBadSnapshot
			}
			if _, exists := seenRecords[frame]; exists {
				return ErrBadSnapshot
			}
			seenRecords[frame] = struct{}{}
		}
	}

	lastSegment := payload.Segments[len(payload.Segments)-1]
	if payload.CurrentDynamic != lastSegment.Dynamic {
		return ErrBadSnapshot
	}

	for index, view := range payload.Frames {
		if view.Frame != index {
			return ErrBadSnapshot
		}
		if view.SegmentIndex < 0 || view.SegmentIndex >= len(payload.Segments) {
			return ErrBadSnapshot
		}
		segment := payload.Segments[view.SegmentIndex]
		if index < segment.StartFrame || index > segment.EndFrame {
			return ErrBadSnapshot
		}
		if view.Kind != segment.Kind ||
			view.StaticGeneration != segment.StaticGeneration ||
			view.MaxNits != segment.MaxNits ||
			view.Dynamic != segment.Dynamic ||
			view.PeakNits != payload.Frames[index].PeakNits {
			return ErrBadSnapshot
		}
		if view.OverPeak != (view.PeakNits > segment.MaxNits) {
			return ErrBadSnapshot
		}
		if view.Fallback != (segment.Kind == SegmentKindFallback) {
			return ErrBadSnapshot
		}
	}

	for segmentIndex := range payload.Segments {
		segment := &payload.Segments[segmentIndex]
		expectedRecords := make([]int, 0)
		for _, view := range payload.Frames {
			if view.SegmentIndex == segmentIndex && view.OverPeak {
				expectedRecords = append(expectedRecords, view.Frame)
			}
		}
		switch {
		case payload.Config.MaxOverPeak > 0 && len(expectedRecords) > payload.Config.MaxOverPeak:
			expectedRecords = expectedRecords[:payload.Config.MaxOverPeak]
		case payload.Config.MaxOverPeak <= 0:
			expectedRecords = expectedRecords[:0]
		}
		if !equalIntSlices(segment.OverPeakFrames, expectedRecords) {
			return ErrBadSnapshot
		}
	}

	return nil
}

func equalIntSlices(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
