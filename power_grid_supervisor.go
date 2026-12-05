package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering consumers and settling the power grid.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrConsumerExists   = errors.New("consumer already exists")
	ErrConsumerNotFound = errors.New("consumer not found")
	ErrConsumerBudget   = errors.New("consumer budget exhausted")
	ErrGridTripped      = errors.New("grid is tripped")
	ErrResetNotRequired = errors.New("grid reset is not required")
	ErrResetReplayed    = errors.New("reset request already settled")
	ErrLoadBudget       = errors.New("load would exceed the grid budget")
	ErrRestoreComplete  = errors.New("grid restore is complete")
	ErrGridNotSupplying = errors.New("grid is not supplying")
	ErrFrameOrder       = errors.New("frame order violated")
	ErrBadSnapshot      = errors.New("malformed grid snapshot")
)

// GridConfig carries the total load budget and the consumer bound. A
// non-positive MaxConsumers means no bound.
type GridConfig struct {
	LoadBudget   int
	MaxConsumers int
}

// GridState is the lifecycle state of the power grid.
type GridState string

const (
	GridSupplying GridState = "supplying"
	GridShedding  GridState = "shedding"
	GridTripped   GridState = "tripped"
	GridRestoring GridState = "restoring"
)

// Consumer is one powered endpoint of the grid. Priority zero marks an
// un-sheddable base load; larger priorities are kept first.
type Consumer struct {
	ConsumerID string
	Priority   int
	Load       int
	Connected  bool
	Powered    bool
	Shed       bool
}

// GridStatus reports one grid snapshot.
type GridStatus struct {
	State       GridState
	TotalLoad   int
	PoweredLoad int
	Budget      int
	Consumers   int
	Powered     int
	Shed        int
}

// ResetResult reports the settlement of one manual reset request.
type ResetResult struct {
	RequestID string
	Accepted  bool
	Restored  int
	State     GridState
}

// GridStats reports consumer and grid counters.
type GridStats struct {
	Consumers   int
	Connected   int
	Powered     int
	Shed        int
	State       GridState
	TotalLoad   int
	PoweredLoad int
	Trips       int
	Resets      int
	Restored    int
}

const (
	snapshotMagic   = "gsb/batch61-go-game-dev-10/power-grid-supervisor"
	snapshotVersion = 1
)

// consumerRecord is the mutable internal record of one registered endpoint.
// Seq preserves registration order so equal-priority endpoints keep a stable
// order during retention and recovery.
type consumerRecord struct {
	ID        string `json:"id"`
	Priority  int    `json:"priority"`
	Load      int    `json:"load"`
	Connected bool   `json:"connected"`
	Powered   bool   `json:"powered"`
	Shed      bool   `json:"shed"`
	Seq       int    `json:"seq"`
}

// snapshotData is the versioned, self-describing persisted payload.
type snapshotData struct {
	Magic       string           `json:"magic"`
	Version     int              `json:"version"`
	Config      GridConfig       `json:"config"`
	Frame       uint64           `json:"frame"`
	State       GridState        `json:"state"`
	Trips       int              `json:"trips"`
	Resets      int              `json:"resets"`
	Restored    int              `json:"restored"`
	NextSeq     int              `json:"next_seq"`
	Consumers   []consumerRecord `json:"consumers"`
	UsedResets  []string         `json:"used_resets"`
	ResumeQueue []string         `json:"resume_queue"`
	ResumePos   int              `json:"resume_pos"`
}

// PowerGridSupervisor owns the consumers, the load budget and the trip and
// restore state machine of one base power grid. All public methods serialize
// on mu so that settlement and reset idempotency are atomic under concurrency.
type PowerGridSupervisor struct {
	cfg       GridConfig
	mu        sync.Mutex
	frame     uint64
	state     GridState
	consumers map[string]*consumerRecord
	nextSeq   int
	trips     int
	resets    int
	restored  int
	usedReset map[string]struct{}
	resumeQ   []string
	resumePos int
}

// NewPowerGridSupervisor builds an empty grid with the given limits.
func NewPowerGridSupervisor(cfg GridConfig) *PowerGridSupervisor {
	return &PowerGridSupervisor{
		cfg:       cfg,
		state:     GridSupplying,
		consumers: make(map[string]*consumerRecord),
		usedReset: make(map[string]struct{}),
	}
}

// Config returns the limits the grid was built with.
func (g *PowerGridSupervisor) Config() GridConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetFrame advances the deterministic frame counter. Frames are monotonic:
// moving backwards violates the commit order of settled changes.
func (g *PowerGridSupervisor) SetFrame(frame uint64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if frame < g.frame {
		return ErrFrameOrder
	}
	g.frame = frame
	return nil
}

// Frame returns the current deterministic frame.
func (g *PowerGridSupervisor) Frame() uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.frame
}

// AddConsumer registers one consumer and settles the grid.
func (g *PowerGridSupervisor) AddConsumer(consumerID string, priority, load int) error {
	if strings.TrimSpace(consumerID) == "" || priority < 0 || load < 0 {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.consumers[consumerID]; exists {
		return ErrConsumerExists
	}
	if g.cfg.MaxConsumers > 0 && len(g.consumers) >= g.cfg.MaxConsumers {
		return ErrConsumerBudget
	}
	g.nextSeq++
	g.consumers[consumerID] = &consumerRecord{
		ID:        consumerID,
		Priority:  priority,
		Load:      load,
		Connected: true,
		Seq:       g.nextSeq,
	}
	g.applyCommittedChangeLocked()
	return nil
}

// RemoveConsumer removes one consumer from the grid.
func (g *PowerGridSupervisor) RemoveConsumer(consumerID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.consumers[consumerID]; !ok {
		return ErrConsumerNotFound
	}
	delete(g.consumers, consumerID)
	g.pruneResumeQueueLocked(consumerID)
	g.applyCommittedChangeLocked()
	return nil
}

// SetLoad changes the load of one consumer.
func (g *PowerGridSupervisor) SetLoad(consumerID string, load int) error {
	if load < 0 {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.consumers[consumerID]
	if !ok {
		return ErrConsumerNotFound
	}
	record.Load = load
	g.applyCommittedChangeLocked()
	return nil
}

// SetOnline connects or disconnects one consumer.
func (g *PowerGridSupervisor) SetOnline(consumerID string, online bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.consumers[consumerID]
	if !ok {
		return ErrConsumerNotFound
	}
	record.Connected = online
	g.applyCommittedChangeLocked()
	return nil
}

// Trip forces the grid into the tripped state.
func (g *PowerGridSupervisor) Trip() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.state == GridTripped {
		return ErrGridTripped
	}
	g.tripLocked()
	return nil
}

// Reset starts one manual reset request after a trip. A request identifier is
// settled at most once; concurrent or repeated submissions replay the first
// settlement.
func (g *PowerGridSupervisor) Reset(requestID string) (ResetResult, error) {
	if strings.TrimSpace(requestID) == "" {
		return ResetResult{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, settled := g.usedReset[requestID]; settled {
		return ResetResult{}, ErrResetReplayed
	}
	if g.state != GridTripped {
		return ResetResult{}, ErrResetNotRequired
	}
	g.usedReset[requestID] = struct{}{}
	g.resets++
	g.state = GridRestoring
	g.restored = 0
	g.markAllStoppedLocked()
	g.resumeQ = g.buildResumeQueueLocked()
	g.resumePos = 0
	return ResetResult{
		RequestID: requestID,
		Accepted:  true,
		Restored:  0,
		State:     GridRestoring,
	}, nil
}

// ResumeNext restores the next consumer in ascending priority order. Each
// call energizes at most one consumer; a consumer that would breach the
// budget is left pending and the call returns ErrLoadBudget.
func (g *PowerGridSupervisor) ResumeNext() (Consumer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch g.state {
	case GridSupplying:
		return Consumer{}, ErrRestoreComplete
	case GridTripped:
		return Consumer{}, ErrGridTripped
	case GridShedding:
		return Consumer{}, ErrGridNotSupplying
	case GridRestoring:
	default:
		return Consumer{}, ErrGridNotSupplying
	}

	for g.resumePos < len(g.resumeQ) {
		consumerID := g.resumeQ[g.resumePos]
		record, ok := g.consumers[consumerID]
		if !ok || !record.Connected {
			g.resumePos++
			continue
		}
		poweredLoad := int64(0)
		for _, candidate := range g.consumers {
			if candidate.Powered {
				poweredLoad += int64(candidate.Load)
			}
		}
		if poweredLoad+int64(record.Load) > int64(g.cfg.LoadBudget) {
			return Consumer{}, ErrLoadBudget
		}
		record.Powered = true
		record.Shed = false
		g.resumePos++
		g.restored++
		if g.resumePos >= len(g.resumeQ) {
			g.state = GridSupplying
			g.settleLocked()
		}
		return g.toConsumer(record), nil
	}

	g.state = GridSupplying
	g.settleLocked()
	return Consumer{}, ErrRestoreComplete
}

// Consumer returns the consumer record with the given identifier.
func (g *PowerGridSupervisor) Consumer(consumerID string) (Consumer, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.consumers[consumerID]
	if !ok {
		return Consumer{}, false
	}
	return g.toConsumer(record), true
}

// Status returns the current grid status.
func (g *PowerGridSupervisor) Status() GridStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	status := GridStatus{State: g.state, Budget: g.cfg.LoadBudget}
	for _, record := range g.consumers {
		status.Consumers++
		if record.Connected {
			status.TotalLoad += record.Load
		}
		if record.Powered {
			status.Powered++
			status.PoweredLoad += record.Load
		}
		if record.Shed {
			status.Shed++
		}
	}
	return status
}

// Stats reports consumer and grid counters.
func (g *PowerGridSupervisor) Stats() GridStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := GridStats{
		State:    g.state,
		Trips:    g.trips,
		Resets:   g.resets,
		Restored: g.restored,
	}
	for _, record := range g.consumers {
		stats.Consumers++
		if record.Connected {
			stats.Connected++
			stats.TotalLoad += record.Load
		}
		if record.Powered {
			stats.Powered++
			stats.PoweredLoad += record.Load
		}
		if record.Shed {
			stats.Shed++
		}
	}
	return stats
}

// Snapshot exports the grid state as a versioned JSON payload.
func (g *PowerGridSupervisor) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	records := make([]consumerRecord, 0, len(g.consumers))
	for _, record := range g.consumers {
		records = append(records, *record)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].Seq < records[j].Seq })

	usedResets := make([]string, 0, len(g.usedReset))
	for requestID := range g.usedReset {
		usedResets = append(usedResets, requestID)
	}
	sort.Strings(usedResets)

	payload := snapshotData{
		Magic:       snapshotMagic,
		Version:     snapshotVersion,
		Config:      g.cfg,
		Frame:       g.frame,
		State:       g.state,
		Trips:       g.trips,
		Resets:      g.resets,
		Restored:    g.restored,
		NextSeq:     g.nextSeq,
		Consumers:   records,
		UsedResets:  usedResets,
		ResumeQueue: append([]string{}, g.resumeQ...),
		ResumePos:   g.resumePos,
	}
	return json.Marshal(payload)
}

// Restore replaces the grid state from a snapshot. Any unrecognized or
// malformed payload returns ErrBadSnapshot and leaves the current state intact.
func (g *PowerGridSupervisor) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotData
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	switch payload.State {
	case GridSupplying, GridShedding, GridTripped, GridRestoring:
	default:
		return ErrBadSnapshot
	}
	if payload.ResumePos < 0 || payload.ResumePos > len(payload.ResumeQueue) {
		return ErrBadSnapshot
	}

	records := make(map[string]*consumerRecord, len(payload.Consumers))
	for i := range payload.Consumers {
		record := payload.Consumers[i]
		if record.ID == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := records[record.ID]; duplicate {
			return ErrBadSnapshot
		}
		copyRecord := record
		records[record.ID] = &copyRecord
	}
	for _, requestID := range payload.ResumeQueue {
		if _, ok := records[requestID]; !ok {
			return ErrBadSnapshot
		}
	}
	usedResets := make(map[string]struct{}, len(payload.UsedResets))
	for _, requestID := range payload.UsedResets {
		usedResets[requestID] = struct{}{}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = payload.Config
	g.frame = payload.Frame
	g.state = payload.State
	g.trips = payload.Trips
	g.resets = payload.Resets
	g.restored = payload.Restored
	g.nextSeq = payload.NextSeq
	g.consumers = records
	g.usedReset = usedResets
	g.resumeQ = append([]string{}, payload.ResumeQueue...)
	g.resumePos = payload.ResumePos
	return nil
}

// applyCommittedChangeLocked reconciles the grid after a committed record
// mutation. In the supplying and shedding lifecycles the full priority
// settlement runs as one group. While tripped or restoring the lifecycle state
// owns energization, so the mutation only updates records.
func (g *PowerGridSupervisor) applyCommittedChangeLocked() {
	switch g.state {
	case GridTripped:
		g.markAllStoppedLocked()
	case GridRestoring:
		for _, record := range g.consumers {
			if !record.Powered {
				record.Shed = true
			}
		}
	default:
		g.settleLocked()
	}
}

// markAllStoppedLocked removes power from every endpoint and marks each record
// as protection-stopped. The caller holds mu.
func (g *PowerGridSupervisor) markAllStoppedLocked() {
	for _, record := range g.consumers {
		record.Powered = false
		record.Shed = true
	}
}

// tripLocked enters the tripped lifecycle, counts the trip and clears any
// in-flight recovery cursor. The caller holds mu.
func (g *PowerGridSupervisor) tripLocked() {
	g.state = GridTripped
	g.trips++
	g.markAllStoppedLocked()
	g.resumeQ = nil
	g.resumePos = 0
	g.restored = 0
}

// settleLocked recomputes the whole energization assignment from the committed
// loads and applies it atomically. Base (priority zero) loads are retained
// first; other endpoints are attempted from highest priority to lowest, with
// registration order breaking ties, and endpoints that do not fit are shed.
// A base load above the budget fails closed by tripping the grid.
func (g *PowerGridSupervisor) settleLocked() {
	type decision struct {
		powered bool
		shed    bool
	}
	decisions := make(map[string]decision, len(g.consumers))

	var baseLoad int64
	var baseConsumers []*consumerRecord
	var otherConsumers []*consumerRecord
	for _, record := range g.consumers {
		if !record.Connected {
			decisions[record.ID] = decision{}
			continue
		}
		if record.Priority == 0 {
			baseLoad += int64(record.Load)
			baseConsumers = append(baseConsumers, record)
		} else {
			otherConsumers = append(otherConsumers, record)
		}
	}

	if baseLoad > int64(g.cfg.LoadBudget) {
		g.tripLocked()
		return
	}

	poweredLoad := int64(0)
	for _, record := range baseConsumers {
		decisions[record.ID] = decision{powered: true}
		poweredLoad += int64(record.Load)
	}

	sort.SliceStable(otherConsumers, func(i, j int) bool {
		if otherConsumers[i].Priority != otherConsumers[j].Priority {
			return otherConsumers[i].Priority > otherConsumers[j].Priority
		}
		return otherConsumers[i].Seq < otherConsumers[j].Seq
	})

	hasShed := false
	for _, record := range otherConsumers {
		if poweredLoad+int64(record.Load) <= int64(g.cfg.LoadBudget) {
			decisions[record.ID] = decision{powered: true}
			poweredLoad += int64(record.Load)
		} else {
			decisions[record.ID] = decision{shed: true}
			hasShed = true
		}
	}

	for _, record := range g.consumers {
		next := decisions[record.ID]
		record.Powered = next.powered
		record.Shed = next.shed
	}
	if hasShed {
		g.state = GridShedding
	} else {
		g.state = GridSupplying
	}
}

// buildResumeQueueLocked orders the recoverable endpoints from lowest priority
// to highest, breaking ties by registration order. The caller holds mu.
func (g *PowerGridSupervisor) buildResumeQueueLocked() []string {
	ordered := make([]*consumerRecord, 0, len(g.consumers))
	for _, record := range g.consumers {
		if record.Connected {
			ordered = append(ordered, record)
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Priority != ordered[j].Priority {
			return ordered[i].Priority < ordered[j].Priority
		}
		return ordered[i].Seq < ordered[j].Seq
	})
	queue := make([]string, len(ordered))
	for i, record := range ordered {
		queue[i] = record.ID
	}
	return queue
}

// pruneResumeQueueLocked drops a removed endpoint from the recovery cursor and
// keeps the cursor index aligned. The caller holds mu.
func (g *PowerGridSupervisor) pruneResumeQueueLocked(consumerID string) {
	queue := g.resumeQ
	for i, queuedID := range queue {
		if queuedID != consumerID {
			continue
		}
		g.resumeQ = append(queue[:i], queue[i+1:]...)
		if i < g.resumePos {
			g.resumePos--
		}
		return
	}
}

// toConsumer returns a value copy of a record for the public API.
func (g *PowerGridSupervisor) toConsumer(record *consumerRecord) Consumer {
	return Consumer{
		ConsumerID: record.ID,
		Priority:   record.Priority,
		Load:       record.Load,
		Connected:  record.Connected,
		Powered:    record.Powered,
		Shed:       record.Shed,
	}
}
