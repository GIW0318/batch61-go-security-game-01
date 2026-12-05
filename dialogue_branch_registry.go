package task

import (
	"encoding/json"
	"errors"
	"sync"
)

const dialogueSnapshotFormat = "dialogue-branch-registry/v1"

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
	mu       sync.Mutex
	cfg      DialogueConfig
	frame    uint64
	segments map[string]*dialogueSegment
	requests map[string]EntryResult
}

type dialogueSegment struct {
	ID        string                   `json:"id"`
	Sealed    bool                     `json:"sealed"`
	Entries   int                      `json:"entries"`
	Summaries int                      `json:"summaries"`
	Nodes     map[string]*DialogueNode `json:"nodes"`
}

type dialogueSnapshot struct {
	Format   string                      `json:"format"`
	Config   DialogueConfig              `json:"config"`
	Frame    uint64                      `json:"frame"`
	Segments map[string]*dialogueSegment `json:"segments"`
	Requests map[string]EntryResult      `json:"requests"`
}

// NewDialogueBranchRegistry builds an empty registry with the given budgets.
func NewDialogueBranchRegistry(cfg DialogueConfig) *DialogueBranchRegistry {
	return &DialogueBranchRegistry{
		cfg:      cfg,
		segments: make(map[string]*dialogueSegment),
		requests: make(map[string]EntryResult),
	}
}

// Config returns the budgets the registry was built with.
func (r *DialogueBranchRegistry) Config() DialogueConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetFrame moves the logical frame used to adjudicate same-frame arrivals.
func (r *DialogueBranchRegistry) SetFrame(frame uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.frame = frame
}

// Frame returns the current logical frame.
func (r *DialogueBranchRegistry) Frame() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.frame
}

// CreateSegment registers one dialogue segment.
func (r *DialogueBranchRegistry) CreateSegment(segmentID string) error {
	if segmentID == "" {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.segments[segmentID]; ok {
		return ErrSegmentExists
	}
	r.segments[segmentID] = &dialogueSegment{
		ID:    segmentID,
		Nodes: make(map[string]*DialogueNode),
	}
	return nil
}

// AddNode registers one node inside an existing segment.
func (r *DialogueBranchRegistry) AddNode(segmentID, nodeID, groupID string, oneShot bool) error {
	if nodeID == "" {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	segment, ok := r.segments[segmentID]
	if !ok {
		return ErrSegmentNotFound
	}
	if _, ok := segment.Nodes[nodeID]; ok {
		return ErrNodeExists
	}
	segment.Nodes[nodeID] = &DialogueNode{
		SegmentID: segmentID,
		NodeID:    nodeID,
		GroupID:   groupID,
		OneShot:   oneShot,
		State:     NodePending,
	}
	return nil
}

// Enter consumes a pending node or replays a read-only summary.
func (r *DialogueBranchRegistry) Enter(requestID, segmentID, nodeID string) (EntryResult, error) {
	if requestID == "" || segmentID == "" || nodeID == "" {
		return EntryResult{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if first, ok := r.requests[requestID]; ok {
		first.Applied = false
		first.Replay = true
		return first, nil
	}

	segment, ok := r.segments[segmentID]
	if !ok {
		return EntryResult{}, ErrSegmentNotFound
	}
	node, ok := segment.Nodes[nodeID]
	if !ok {
		return EntryResult{}, ErrNodeNotFound
	}

	switch node.State {
	case NodeLocked:
		return EntryResult{}, ErrNodeLocked
	case NodeConsumed:
		return r.enterSummary(requestID, segment, node)
	case NodePending:
		if segment.Sealed {
			return EntryResult{}, ErrSegmentSealed
		}
		if r.cfg.MaxEntriesPerSegment > 0 && segment.Entries >= r.cfg.MaxEntriesPerSegment {
			return EntryResult{}, ErrEntryBudget
		}

		node.State = NodeConsumed
		node.Entries++
		segment.Entries++
		if node.OneShot && node.GroupID != "" {
			for _, other := range segment.Nodes {
				if other.NodeID != node.NodeID && other.GroupID == node.GroupID && other.State == NodePending {
					other.State = NodeLocked
				}
			}
		}

		result := EntryResult{
			RequestID:    requestID,
			SegmentID:    segmentID,
			NodeID:       nodeID,
			Applied:      true,
			State:        node.State,
			Entries:      node.Entries,
			SummaryCount: segment.Summaries,
		}
		r.requests[requestID] = result
		return result, nil
	default:
		return EntryResult{}, ErrInvalidRequest
	}
}

// InspectNode returns the current state of one node.
func (r *DialogueBranchRegistry) InspectNode(segmentID, nodeID string) (DialogueNode, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()

	segment, ok := r.segments[segmentID]
	if !ok {
		return DialogueNode{}, false
	}
	node, ok := segment.Nodes[nodeID]
	if !ok {
		return DialogueNode{}, false
	}
	return *node, true
}

// Revisit returns the read-only summary of a consumed or locked node.
func (r *DialogueBranchRegistry) Revisit(segmentID, nodeID string) (RevisitSummary, error) {
	if segmentID == "" || nodeID == "" {
		return RevisitSummary{}, ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	segment, ok := r.segments[segmentID]
	if !ok {
		return RevisitSummary{}, ErrSegmentNotFound
	}
	node, ok := segment.Nodes[nodeID]
	if !ok {
		return RevisitSummary{}, ErrNodeNotFound
	}
	if node.State == NodePending {
		return RevisitSummary{}, ErrNodePending
	}
	if r.cfg.MaxSummariesPerSegment > 0 && segment.Summaries >= r.cfg.MaxSummariesPerSegment {
		return RevisitSummary{}, ErrSummaryBudget
	}

	segment.Summaries++
	return RevisitSummary{
		SegmentID: segmentID,
		NodeID:    nodeID,
		State:     node.State,
		Entries:   node.Entries,
		ReadOnly:  true,
	}, nil
}

// SealSegment closes a segment against further entries.
func (r *DialogueBranchRegistry) SealSegment(segmentID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	segment, ok := r.segments[segmentID]
	if !ok {
		return ErrSegmentNotFound
	}
	segment.Sealed = true
	return nil
}

// Stats reports segment, node, entry and summary counts.
func (r *DialogueBranchRegistry) Stats() DialogueStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := DialogueStats{Segments: len(r.segments)}
	for _, segment := range r.segments {
		stats.Entries += segment.Entries
		stats.Summaries += segment.Summaries
		for _, node := range segment.Nodes {
			stats.Nodes++
			switch node.State {
			case NodePending, NodeLocked:
				stats.Pending++
			case NodeConsumed:
				stats.Consumed++
			}
			if node.State == NodeLocked {
				stats.Locked++
			}
		}
	}
	return stats
}

// Snapshot exports segments, nodes, locks and request records.
func (r *DialogueBranchRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	return json.Marshal(dialogueSnapshot{
		Format:   dialogueSnapshotFormat,
		Config:   r.cfg,
		Frame:    r.frame,
		Segments: r.segments,
		Requests: r.requests,
	})
}

// Restore replaces the whole registry state from a snapshot.
func (r *DialogueBranchRegistry) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot dialogueSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateDialogueSnapshot(snapshot); err != nil {
		return ErrBadSnapshot
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.cfg = snapshot.Config
	r.frame = snapshot.Frame
	r.segments = snapshot.Segments
	r.requests = snapshot.Requests
	return nil
}

func (r *DialogueBranchRegistry) enterSummary(requestID string, segment *dialogueSegment, node *DialogueNode) (EntryResult, error) {
	if r.cfg.MaxSummariesPerSegment > 0 && segment.Summaries >= r.cfg.MaxSummariesPerSegment {
		return EntryResult{}, ErrSummaryBudget
	}

	segment.Summaries++
	result := EntryResult{
		RequestID:    requestID,
		SegmentID:    node.SegmentID,
		NodeID:       node.NodeID,
		Revisit:      true,
		State:        node.State,
		Entries:      node.Entries,
		SummaryCount: segment.Summaries,
	}
	r.requests[requestID] = result
	return result, nil
}

func validateDialogueSnapshot(snapshot dialogueSnapshot) error {
	if snapshot.Format != dialogueSnapshotFormat ||
		snapshot.Segments == nil ||
		snapshot.Requests == nil {
		return ErrBadSnapshot
	}

	for segmentID, segment := range snapshot.Segments {
		if segmentID == "" || segment == nil || segment.ID != segmentID ||
			segment.Entries < 0 || segment.Summaries < 0 || segment.Nodes == nil {
			return ErrBadSnapshot
		}
		for nodeID, node := range segment.Nodes {
			if nodeID == "" || node == nil ||
				node.NodeID != nodeID ||
				node.SegmentID != segmentID ||
				node.Entries < 0 ||
				node.State < NodePending ||
				node.State > NodeLocked {
				return ErrBadSnapshot
			}
		}
	}

	for requestID, result := range snapshot.Requests {
		if requestID == "" || result.RequestID != requestID ||
			result.Entries < 0 ||
			result.SummaryCount < 0 ||
			result.State < NodePending ||
			result.State > NodeLocked {
			return ErrBadSnapshot
		}
	}
	return nil
}
