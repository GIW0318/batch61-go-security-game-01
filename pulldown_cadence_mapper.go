package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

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

const (
	cadencePositions = 5
	repeatPosition   = 2
	snapshotVersion  = 1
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

// activeSegment tracks the open segment and how far its sources have been
// consumed by the cadence.
type activeSegment struct {
	id          string
	sources     []SourceFrame
	cursor      int
	startOutput int
	endOutput   int
	startPhase  int
	outputs     int
}

// PulldownCadenceMapper owns the five position cadence phase and the emitted
// output plans.
type PulldownCadenceMapper struct {
	cfg          CadenceConfig
	mu           sync.Mutex
	phase        int
	nextOutput   int
	nextSource   int
	totalSources int
	repeats      int
	usedIDs      map[string]struct{}
	active       *activeSegment
	lastSource   *SourceFrame
	plans        []OutputPlan
}

// snapshotActive is the serialized form of an open segment.
type snapshotActive struct {
	ID          string
	Sources     []SourceFrame
	Cursor      int
	StartOutput int
	EndOutput   int
	StartPhase  int
	Outputs     int
}

// snapshotPayload is the serialized form of the whole mapper state.
type snapshotPayload struct {
	Version      int             `json:"version"`
	Config       CadenceConfig   `json:"config"`
	Phase        int             `json:"phase"`
	NextOutput   int             `json:"next_output"`
	NextSource   int             `json:"next_source"`
	TotalSources int             `json:"total_sources"`
	Repeats      int             `json:"repeats"`
	UsedIDs      []string        `json:"used_ids"`
	LastSource   *SourceFrame    `json:"last_source,omitempty"`
	Plans        []OutputPlan    `json:"plans"`
	Active       *snapshotActive `json:"active,omitempty"`
}

// NewPulldownCadenceMapper builds an empty mapper with the given bounds.
func NewPulldownCadenceMapper(cfg CadenceConfig) *PulldownCadenceMapper {
	return &PulldownCadenceMapper{
		cfg:     cfg,
		usedIDs: make(map[string]struct{}),
	}
}

// Config returns the bounds the mapper was built with.
func (m *PulldownCadenceMapper) Config() CadenceConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// BeginSegment registers the next source frames and opens a segment.
func (m *PulldownCadenceMapper) BeginSegment(segmentID string, sources []SourceFrame) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if segmentID == "" || len(sources) == 0 {
		return ErrInvalidRequest
	}
	if m.active != nil {
		return ErrSegmentActive
	}
	if _, ok := m.usedIDs[segmentID]; ok {
		return ErrSegmentExists
	}
	if len(m.usedIDs) >= m.cfg.MaxSegments {
		return ErrSegmentBudget
	}
	if len(sources) > m.cfg.MaxSourcesPerSegment {
		return ErrSourceBudget
	}
	for offset, frame := range sources {
		if frame.Index != m.nextSource+offset {
			return ErrInvalidRequest
		}
	}

	m.usedIDs[segmentID] = struct{}{}
	m.totalSources += len(sources)
	m.nextSource += len(sources)
	m.active = &activeSegment{
		id:          segmentID,
		sources:     append([]SourceFrame(nil), sources...),
		startOutput: m.nextOutput,
		endOutput:   m.nextOutput - 1,
		startPhase:  m.phase,
	}
	return nil
}

// PlanOutput plans one output frame at the given output index.
func (m *PulldownCadenceMapper) PlanOutput(outputIndex int) (OutputPlan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return OutputPlan{}, ErrNoSegment
	}
	if outputIndex < m.nextOutput {
		return OutputPlan{}, ErrOutputOrder
	}
	if outputIndex > m.nextOutput {
		return OutputPlan{}, ErrOutputGap
	}

	plan := OutputPlan{
		OutputIndex: m.nextOutput,
		SegmentID:   m.active.id,
		Position:    m.phase,
	}
	if m.phase == repeatPosition {
		if m.lastSource == nil {
			return OutputPlan{}, ErrSourceExhausted
		}
		plan.SourceIndex = m.lastSource.Index
		plan.SourceTimecode = m.lastSource.Timecode
		plan.Repeat = true
		m.repeats++
	} else {
		if m.active.cursor >= len(m.active.sources) {
			return OutputPlan{}, ErrSourceExhausted
		}
		frame := m.active.sources[m.active.cursor]
		m.active.cursor++
		plan.SourceIndex = frame.Index
		plan.SourceTimecode = frame.Timecode
		last := frame
		m.lastSource = &last
	}

	m.plans = append(m.plans, plan)
	m.nextOutput++
	m.phase = (m.phase + 1) % cadencePositions
	m.active.outputs++
	m.active.endOutput = plan.OutputIndex
	return plan, nil
}

// EndSegment closes the active segment and returns its summary.
func (m *PulldownCadenceMapper) EndSegment() (SegmentSummary, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.active == nil {
		return SegmentSummary{}, ErrNoSegment
	}
	summary := SegmentSummary{
		SegmentID:   m.active.id,
		Sources:     len(m.active.sources),
		Outputs:     m.active.outputs,
		StartOutput: m.active.startOutput,
		EndOutput:   m.active.endOutput,
		StartPhase:  m.active.startPhase,
		EndPhase:    m.phase,
	}
	m.active = nil
	return summary, nil
}

// Reverse returns the emitted plan of one output frame.
func (m *PulldownCadenceMapper) Reverse(outputIndex int) (OutputPlan, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if outputIndex < 0 || outputIndex >= len(m.plans) {
		return OutputPlan{}, false
	}
	return m.plans[outputIndex], true
}

// Phase returns the current cadence position.
func (m *PulldownCadenceMapper) Phase() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.phase
}

// OutputCount returns the number of emitted output frames.
func (m *PulldownCadenceMapper) OutputCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.plans)
}

// Stats reports segment, source, output and repeat counters.
func (m *PulldownCadenceMapper) Stats() CadenceStats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return CadenceStats{
		Segments: len(m.usedIDs),
		Sources:  m.totalSources,
		Outputs:  len(m.plans),
		Repeats:  m.repeats,
	}
}

// Snapshot exports the phase, active segment and emitted plans.
func (m *PulldownCadenceMapper) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	ids := make([]string, 0, len(m.usedIDs))
	for id := range m.usedIDs {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	payload := snapshotPayload{
		Version:      snapshotVersion,
		Config:       m.cfg,
		Phase:        m.phase,
		NextOutput:   m.nextOutput,
		NextSource:   m.nextSource,
		TotalSources: m.totalSources,
		Repeats:      m.repeats,
		UsedIDs:      ids,
		Plans:        append([]OutputPlan(nil), m.plans...),
	}
	if m.lastSource != nil {
		last := *m.lastSource
		payload.LastSource = &last
	}
	if m.active != nil {
		payload.Active = &snapshotActive{
			ID:          m.active.id,
			Sources:     append([]SourceFrame(nil), m.active.sources...),
			Cursor:      m.active.cursor,
			StartOutput: m.active.startOutput,
			EndOutput:   m.active.endOutput,
			StartPhase:  m.active.startPhase,
			Outputs:     m.active.outputs,
		}
	}
	return json.Marshal(payload)
}

// Restore replaces the whole mapper state from a snapshot.
func (m *PulldownCadenceMapper) Restore(data []byte) error {
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := payload.validate(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	usedIDs := make(map[string]struct{}, len(payload.UsedIDs))
	for _, id := range payload.UsedIDs {
		usedIDs[id] = struct{}{}
	}

	var active *activeSegment
	if payload.Active != nil {
		active = &activeSegment{
			id:          payload.Active.ID,
			sources:     append([]SourceFrame(nil), payload.Active.Sources...),
			cursor:      payload.Active.Cursor,
			startOutput: payload.Active.StartOutput,
			endOutput:   payload.Active.EndOutput,
			startPhase:  payload.Active.StartPhase,
			outputs:     payload.Active.Outputs,
		}
	}

	var lastSource *SourceFrame
	if payload.LastSource != nil {
		last := *payload.LastSource
		lastSource = &last
	}

	m.cfg = payload.Config
	m.phase = payload.Phase
	m.nextOutput = payload.NextOutput
	m.nextSource = payload.NextSource
	m.totalSources = payload.TotalSources
	m.repeats = payload.Repeats
	m.usedIDs = usedIDs
	m.active = active
	m.lastSource = lastSource
	m.plans = append([]OutputPlan(nil), payload.Plans...)
	return nil
}

// validate checks a decoded snapshot before it touches the live mapper state.
func (p snapshotPayload) validate() error {
	if p.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if p.Phase < 0 || p.Phase >= cadencePositions {
		return ErrBadSnapshot
	}
	if p.NextOutput < 0 || p.NextSource < 0 || p.TotalSources < 0 || p.Repeats < 0 {
		return ErrBadSnapshot
	}
	if len(p.Plans) != p.NextOutput {
		return ErrBadSnapshot
	}
	for index, plan := range p.Plans {
		if plan.OutputIndex != index || plan.Position < 0 || plan.Position >= cadencePositions {
			return ErrBadSnapshot
		}
	}
	if p.Phase > 0 && p.LastSource == nil {
		return ErrBadSnapshot
	}
	if p.Active != nil {
		if p.Active.ID == "" {
			return ErrBadSnapshot
		}
		known := false
		for _, id := range p.UsedIDs {
			if id == p.Active.ID {
				known = true
				break
			}
		}
		if !known {
			return ErrBadSnapshot
		}
		if p.Active.Cursor < 0 || p.Active.Cursor > len(p.Active.Sources) {
			return ErrBadSnapshot
		}
		if p.Active.Outputs < 0 || p.Active.StartOutput < 0 {
			return ErrBadSnapshot
		}
	}
	return nil
}
