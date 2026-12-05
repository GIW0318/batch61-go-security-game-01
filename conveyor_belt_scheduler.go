package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring, feeding, advancing and restoring a belt.
var (
	ErrInvalidConfig   = errors.New("invalid belt config")
	ErrInvalidBranch   = errors.New("invalid branch")
	ErrInvalidItem     = errors.New("invalid item")
	ErrItemExists      = errors.New("item already exists")
	ErrSegmentNotFound = errors.New("segment not found")
	ErrSegmentLimit    = errors.New("segment count limit reached")
	ErrNoSegments      = errors.New("belt has no segments")
	ErrBranchFull      = errors.New("branch staging buffer full")
	ErrEntryClosed     = errors.New("entry closed by backpressure")
	ErrBadSnapshot     = errors.New("malformed belt snapshot")
)

// BeltConfig carries the belt bounds and the branch recovery delay.
type BeltConfig struct {
	MaxSegments      int
	SegmentLimit     int
	BranchLimit      int
	MaxMovesPerFrame int
	RecoveryFrames   int
}

// BeltItem is one item currently travelling on the belt.
type BeltItem struct {
	ID       string
	Segment  int
	Position int
}

// BeltSegment is the public view of one belt segment.
type BeltSegment struct {
	Index   int
	Items   []string
	Blocked bool
}

// FrameReport summarizes one advanced frame.
type FrameReport struct {
	Frame     int
	Phase     string
	Injected  []string
	Moved     int
	Delivered []string
	EntryOpen bool
	Blocked   []int
}

// ConveyorStats reports belt occupancy and entry state.
type ConveyorStats struct {
	Segments        int
	Items           int
	Staged          int
	Delivered       int
	Frame           int
	EntryOpen       bool
	BlockedSegments int
	Phase           string
}

// ConveyorBeltScheduler owns belt segments, staged branch items, merge phase
// and backpressure state.
type ConveyorBeltScheduler struct {
	cfg BeltConfig
	mu  sync.Mutex
}

// NewConveyorBeltScheduler builds an empty belt with the given bounds.
func NewConveyorBeltScheduler(cfg BeltConfig) *ConveyorBeltScheduler {
	return &ConveyorBeltScheduler{cfg: cfg}
}

// Config returns the bounds the belt was built with.
func (s *ConveyorBeltScheduler) Config() BeltConfig {
	return s.cfg
}

// AddSegment appends one segment and returns its index.
func (s *ConveyorBeltScheduler) AddSegment() (int, error) {
	return 0, errNotImplemented
}

// Enqueue stages one item on branch A or branch B.
func (s *ConveyorBeltScheduler) Enqueue(branch, itemID string) error {
	return errNotImplemented
}

// Advance moves the belt by one frame and admits the phase branch item.
func (s *ConveyorBeltScheduler) Advance() (FrameReport, error) {
	return FrameReport{}, errNotImplemented
}

// SetBlocked changes the blocked state of one segment.
func (s *ConveyorBeltScheduler) SetBlocked(segment int, blocked bool) error {
	return errNotImplemented
}

// Segment returns one segment by index.
func (s *ConveyorBeltScheduler) Segment(index int) (BeltSegment, bool) {
	return BeltSegment{}, false
}

// Items returns every item on the belt ordered by segment and position.
func (s *ConveyorBeltScheduler) Items() []BeltItem {
	return nil
}

// Delivered returns every item that has left the belt in delivery order.
func (s *ConveyorBeltScheduler) Delivered() []string {
	return nil
}

// Phase returns the branch that will be admitted on the next frame.
func (s *ConveyorBeltScheduler) Phase() string {
	return ""
}

// Stats reports segments, items, staged items, delivery count and entry state.
func (s *ConveyorBeltScheduler) Stats() ConveyorStats {
	return ConveyorStats{}
}

// Snapshot exports segments, staged items, phase and backpressure state.
func (s *ConveyorBeltScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the belt state from a snapshot.
func (s *ConveyorBeltScheduler) Restore(data []byte) error {
	return errNotImplemented
}
