package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering dialogue segments and nodes and while
// entering or revisiting them.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrSegmentExists   = errors.New("segment already exists")
	ErrSegmentNotFound = errors.New("segment not found")
	ErrSegmentSealed   = errors.New("segment sealed")
	ErrNodeExists      = errors.New("node already exists")
	ErrNodeNotFound    = errors.New("node not found")
	ErrNodeLocked      = errors.New("node locked")
	ErrNodePending     = errors.New("node still pending")
	ErrEntryBudget     = errors.New("entry budget exhausted")
	ErrSummaryBudget   = errors.New("summary budget exhausted")
	ErrBadSnapshot     = errors.New("malformed dialogue snapshot")
)

// DialogueConfig carries the per-segment entry and summary budgets. A
// non-positive value means no budget.
type DialogueConfig struct {
	MaxEntriesPerSegment   int
	MaxSummariesPerSegment int
}

// NodeState is the lifecycle state of one dialogue node.
type NodeState int

const (
	NodePending NodeState = iota
	NodeConsumed
	NodeLocked
)

// DialogueNode describes one node registered in a dialogue segment.
type DialogueNode struct {
	SegmentID string
	NodeID    string
	GroupID   string
	OneShot   bool
	State     NodeState
	Entries   int
}

// EntryResult is returned by Enter for a fresh settlement or a replay.
type EntryResult struct {
	RequestID    string
	SegmentID    string
	NodeID       string
	Applied      bool
	Revisit      bool
	Replay       bool
	State        NodeState
	Entries      int
	SummaryCount int
}

// RevisitSummary is the read-only view of an already consumed or locked node.
type RevisitSummary struct {
	SegmentID string
	NodeID    string
	State     NodeState
	Entries   int
	ReadOnly  bool
}

// DialogueStats reports the current segment and node occupancy.
type DialogueStats struct {
	Segments  int
	Nodes     int
	Pending   int
	Consumed  int
	Locked    int
	Entries   int
	Summaries int
}

// DialogueBranchRegistry owns dialogue segments, their nodes, exclusive group
// locks and the read-only revisit summaries.
type DialogueBranchRegistry struct {
	cfg   DialogueConfig
	frame uint64
	mu    sync.Mutex
}

// NewDialogueBranchRegistry builds an empty registry with the given budgets.
func NewDialogueBranchRegistry(cfg DialogueConfig) *DialogueBranchRegistry {
	return &DialogueBranchRegistry{cfg: cfg}
}

// Config returns the budgets the registry was built with.
func (r *DialogueBranchRegistry) Config() DialogueConfig {
	return r.cfg
}

// SetFrame moves the logical frame used to adjudicate same-frame arrivals.
func (r *DialogueBranchRegistry) SetFrame(frame uint64) {}

// Frame returns the current logical frame.
func (r *DialogueBranchRegistry) Frame() uint64 {
	return 0
}

// CreateSegment registers one dialogue segment.
func (r *DialogueBranchRegistry) CreateSegment(segmentID string) error {
	return errNotImplemented
}

// AddNode registers one node inside an existing segment.
func (r *DialogueBranchRegistry) AddNode(segmentID, nodeID, groupID string, oneShot bool) error {
	return errNotImplemented
}

// Enter consumes a pending node or replays a read-only summary.
func (r *DialogueBranchRegistry) Enter(requestID, segmentID, nodeID string) (EntryResult, error) {
	return EntryResult{}, errNotImplemented
}

// InspectNode returns the current state of one node.
func (r *DialogueBranchRegistry) InspectNode(segmentID, nodeID string) (DialogueNode, bool) {
	return DialogueNode{}, false
}

// Revisit returns the read-only summary of a consumed or locked node.
func (r *DialogueBranchRegistry) Revisit(segmentID, nodeID string) (RevisitSummary, error) {
	return RevisitSummary{}, errNotImplemented
}

// SealSegment closes a segment against further entries.
func (r *DialogueBranchRegistry) SealSegment(segmentID string) error {
	return errNotImplemented
}

// Stats reports segment, node, entry and summary counts.
func (r *DialogueBranchRegistry) Stats() DialogueStats {
	return DialogueStats{}
}

// Snapshot exports segments, nodes, locks and request records.
func (r *DialogueBranchRegistry) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole registry state from a snapshot.
func (r *DialogueBranchRegistry) Restore(data []byte) error {
	return errNotImplemented
}
