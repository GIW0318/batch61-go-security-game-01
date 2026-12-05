package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while mapping source frames onto the five position cadence.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrSegmentActive   = errors.New("segment already active")
	ErrSegmentExists   = errors.New("segment identifier already used")
	ErrSegmentBudget   = errors.New("segment budget exhausted")
	ErrSourceBudget    = errors.New("source budget exhausted")
	ErrNoSegment       = errors.New("no active segment")
	ErrOutputOrder     = errors.New("output index moved backwards")
	ErrOutputGap       = errors.New("output index skipped ahead")
	ErrSourceExhausted = errors.New("source frames exhausted")
	ErrBadSnapshot     = errors.New("malformed cadence snapshot")
)

// CadenceConfig carries the per-segment source bound and the segment bound.
type CadenceConfig struct {
	MaxSourcesPerSegment int
	MaxSegments          int
}

// SourceFrame is one source frame registered for a segment.
type SourceFrame struct {
	Index    int
	Timecode int
}

// OutputPlan is one output frame produced from the cadence.
type OutputPlan struct {
	OutputIndex    int
	SegmentID      string
	SourceIndex    int
	SourceTimecode int
	Position       int
	Repeat         bool
}

// SegmentSummary reports what one segment contributed.
type SegmentSummary struct {
	SegmentID   string
	Sources     int
	Outputs     int
	StartOutput int
	EndOutput   int
	StartPhase  int
	EndPhase    int
}

// CadenceStats reports cadence counters.
type CadenceStats struct {
	Segments int
	Sources  int
	Outputs  int
	Repeats  int
}

// PulldownCadenceMapper owns the five position cadence phase and the emitted
// output plans.
type PulldownCadenceMapper struct {
	cfg CadenceConfig
	mu  sync.Mutex
}

// NewPulldownCadenceMapper builds an empty mapper with the given bounds.
func NewPulldownCadenceMapper(cfg CadenceConfig) *PulldownCadenceMapper {
	return &PulldownCadenceMapper{cfg: cfg}
}

// Config returns the bounds the mapper was built with.
func (m *PulldownCadenceMapper) Config() CadenceConfig {
	return m.cfg
}

// BeginSegment registers the next source frames and opens a segment.
func (m *PulldownCadenceMapper) BeginSegment(segmentID string, sources []SourceFrame) error {
	return errNotImplemented
}

// PlanOutput plans one output frame at the given output index.
func (m *PulldownCadenceMapper) PlanOutput(outputIndex int) (OutputPlan, error) {
	return OutputPlan{}, errNotImplemented
}

// EndSegment closes the active segment and returns its summary.
func (m *PulldownCadenceMapper) EndSegment() (SegmentSummary, error) {
	return SegmentSummary{}, errNotImplemented
}

// Reverse returns the emitted plan of one output frame.
func (m *PulldownCadenceMapper) Reverse(outputIndex int) (OutputPlan, bool) {
	return OutputPlan{}, false
}

// Phase returns the current cadence position.
func (m *PulldownCadenceMapper) Phase() int {
	return 0
}

// OutputCount returns the number of emitted output frames.
func (m *PulldownCadenceMapper) OutputCount() int {
	return 0
}

// Stats reports segment, source, output and repeat counters.
func (m *PulldownCadenceMapper) Stats() CadenceStats {
	return CadenceStats{}
}

// Snapshot exports the phase, active segment and emitted plans.
func (m *PulldownCadenceMapper) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole mapper state from a snapshot.
func (m *PulldownCadenceMapper) Restore(data []byte) error {
	return errNotImplemented
}
