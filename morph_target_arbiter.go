package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while registering morph targets, setting weights, fading
// targets, committing a frame and restoring snapshots.
var (
	ErrInvalidRequest  = errors.New("invalid morph request")
	ErrTargetExists    = errors.New("morph target already registered")
	ErrTargetUnknown   = errors.New("morph target unknown")
	ErrInvalidWeight   = errors.New("morph weight out of range")
	ErrInvalidFade     = errors.New("invalid morph fade")
	ErrTargetNotActive = errors.New("morph target not active")
	ErrBadSnapshot     = errors.New("malformed morph snapshot")
)

// MorphConfig carries the number of morph targets that may be active in one
// committed frame. A non-positive value means no limit.
type MorphConfig struct {
	MaxActive int
}

// Vec3 is one sparse vertex offset in milli-units.
type Vec3 struct {
	X int64
	Y int64
	Z int64
}

// VertexDelta is the offset one morph target applies to one vertex.
type VertexDelta struct {
	Vertex int
	Offset Vec3
}

// MorphTargetDefinition is the immutable sparse shape of one morph target.
// Priority orders the channel; the highest priority channel wins per vertex.
type MorphTargetDefinition struct {
	ID       string
	Channel  string
	Priority int
	Deltas   []VertexDelta
}

// MorphState is the lifecycle state of one registered morph target.
type MorphState string

const (
	MorphRegistered MorphState = "registered"
	MorphActive     MorphState = "active"
	MorphFading     MorphState = "fading"
	MorphStopped    MorphState = "stopped"
)

// MorphTargetInfo is the observable state of one morph target.
type MorphTargetInfo struct {
	ID         string
	Channel    string
	Priority   int
	State      MorphState
	Weight     int
	Normalized int
	FadeLeft   int
	Selected   bool
}

// MorphComposition is the result of committing one frame.
type MorphComposition struct {
	Frame    uint64
	Selected []string
	Weights  map[string]int
	Deltas   map[int]Vec3
}

// MorphStats reports target counts and the last committed frame.
type MorphStats struct {
	Registered int
	Active     int
	Fading     int
	Stopped    int
	Excluded   int
	Frame      uint64
}

const maxMorphWeight = 1000

// morphTarget is the live record of one registered morph target.
type morphTarget struct {
	def        MorphTargetDefinition
	state      MorphState
	weight     int
	fadeLeft   int
	fadeStep   int
	selected   bool
	excluded   bool
	normalized int
}

// MorphTargetArbiter owns morph target definitions, their channel priorities,
// per-frame weights, fade progress and the last committed composition.
type MorphTargetArbiter struct {
	cfg     MorphConfig
	mu      sync.Mutex
	targets map[string]*morphTarget
	frame   uint64
}

// NewMorphTargetArbiter builds an empty arbiter with the given active quota.
func NewMorphTargetArbiter(cfg MorphConfig) *MorphTargetArbiter {
	return &MorphTargetArbiter{cfg: cfg, targets: make(map[string]*morphTarget)}
}

// Config returns the limits the arbiter was built with.
func (a *MorphTargetArbiter) Config() MorphConfig {
	return a.cfg
}

// validateDefinition checks identifiers, priority and the sparse delta list.
func validateDefinition(def MorphTargetDefinition) error {
	if strings.TrimSpace(def.ID) == "" || strings.TrimSpace(def.Channel) == "" {
		return ErrInvalidRequest
	}
	if def.Priority < 0 {
		return ErrInvalidRequest
	}
	seen := make(map[int]bool, len(def.Deltas))
	for _, delta := range def.Deltas {
		if delta.Vertex < 0 {
			return ErrInvalidRequest
		}
		if seen[delta.Vertex] {
			return ErrInvalidRequest
		}
		seen[delta.Vertex] = true
	}
	return nil
}

// Register adds one sparse morph target definition. Registering the same ID
// again keeps the first definition and reports ErrTargetExists.
func (a *MorphTargetArbiter) Register(def MorphTargetDefinition) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.targets[def.ID]; ok {
		return ErrTargetExists
	}
	if err := validateDefinition(def); err != nil {
		return err
	}
	deltas := make([]VertexDelta, len(def.Deltas))
	copy(deltas, def.Deltas)
	def.Deltas = deltas
	a.targets[def.ID] = &morphTarget{def: def, state: MorphRegistered}
	return nil
}

// Unregister removes one target and its live state.
func (a *MorphTargetArbiter) Unregister(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.targets[id]; !ok {
		return ErrTargetUnknown
	}
	delete(a.targets, id)
	return nil
}

// Activate moves a registered, stopped or fading target into the active state.
// Activation always restarts the weight at zero.
func (a *MorphTargetArbiter) Activate(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.targets[id]
	if !ok {
		return ErrTargetUnknown
	}
	t.state = MorphActive
	t.weight = 0
	t.fadeLeft = 0
	t.fadeStep = 0
	return nil
}

// SetWeight stores the raw per-frame weight of one target in the 0..1000 range.
func (a *MorphTargetArbiter) SetWeight(id string, weight int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.targets[id]
	if !ok {
		return ErrTargetUnknown
	}
	if weight < 0 || weight > maxMorphWeight {
		return ErrInvalidWeight
	}
	if t.state != MorphActive && t.state != MorphFading {
		return ErrTargetNotActive
	}
	t.weight = weight
	return nil
}

// FadeOut starts a linear fade of an active target over the given frames.
func (a *MorphTargetArbiter) FadeOut(id string, frames int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.targets[id]
	if !ok {
		return ErrTargetUnknown
	}
	if frames <= 0 {
		return ErrInvalidFade
	}
	if t.state != MorphActive {
		return ErrInvalidFade
	}
	t.state = MorphFading
	t.fadeLeft = frames
	t.fadeStep = t.weight / frames
	return nil
}

// CommitFrame advances the frame, resolves the active quota, normalizes the
// kept weights and returns the sparse vertex composition once.
func (a *MorphTargetArbiter) CommitFrame() (MorphComposition, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.frame++

	// Fade steps apply at the start of the frame; targets that reach zero
	// weight or run out of fade frames stop and skip this frame.
	for _, t := range a.targets {
		t.selected = false
		t.excluded = false
		t.normalized = 0
		if t.state != MorphFading {
			continue
		}
		t.weight -= t.fadeStep
		t.fadeLeft--
		if t.weight <= 0 || t.fadeLeft <= 0 {
			t.weight = 0
			t.state = MorphStopped
			t.fadeLeft = 0
			t.fadeStep = 0
		}
	}

	// Only positive-weight active or fading targets compete for the quota.
	participants := make([]*morphTarget, 0, len(a.targets))
	for _, t := range a.targets {
		if (t.state == MorphActive || t.state == MorphFading) && t.weight > 0 {
			participants = append(participants, t)
		}
	}
	sort.Slice(participants, func(i, j int) bool {
		if participants[i].weight != participants[j].weight {
			return participants[i].weight > participants[j].weight
		}
		return participants[i].def.ID < participants[j].def.ID
	})

	kept := participants
	if a.cfg.MaxActive > 0 && len(participants) > a.cfg.MaxActive {
		kept = participants[:a.cfg.MaxActive]
		for _, t := range participants[a.cfg.MaxActive:] {
			t.excluded = true
		}
	}

	total := 0
	for _, t := range kept {
		total += t.weight
	}
	for _, t := range kept {
		t.selected = true
		t.normalized = t.weight * maxMorphWeight / total
	}

	comp := MorphComposition{
		Frame:    a.frame,
		Selected: make([]string, 0, len(kept)),
		Weights:  make(map[string]int, len(kept)),
		Deltas:   make(map[int]Vec3),
	}
	for _, t := range kept {
		comp.Weights[t.def.ID] = t.normalized
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].def.ID < kept[j].def.ID })
	for _, t := range kept {
		comp.Selected = append(comp.Selected, t.def.ID)
	}

	// Per vertex only the highest priority channel contributes; targets
	// inside that channel accumulate in ascending ID order.
	best := make(map[int]int)
	for _, t := range kept {
		norm := int64(t.normalized)
		for _, delta := range t.def.Deltas {
			priority := t.def.Priority
			winning, seen := best[delta.Vertex]
			if seen && priority < winning {
				continue
			}
			scaled := Vec3{
				X: delta.Offset.X * norm / maxMorphWeight,
				Y: delta.Offset.Y * norm / maxMorphWeight,
				Z: delta.Offset.Z * norm / maxMorphWeight,
			}
			if !seen || priority > winning {
				best[delta.Vertex] = priority
				comp.Deltas[delta.Vertex] = scaled
				continue
			}
			sum := comp.Deltas[delta.Vertex]
			sum.X += scaled.X
			sum.Y += scaled.Y
			sum.Z += scaled.Z
			comp.Deltas[delta.Vertex] = sum
		}
	}
	return comp, nil
}

// Targets returns one info record per registered target ordered by ID.
func (a *MorphTargetArbiter) Targets() []MorphTargetInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	ids := make([]string, 0, len(a.targets))
	for id := range a.targets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	infos := make([]MorphTargetInfo, 0, len(ids))
	for _, id := range ids {
		t := a.targets[id]
		infos = append(infos, MorphTargetInfo{
			ID:         t.def.ID,
			Channel:    t.def.Channel,
			Priority:   t.def.Priority,
			State:      t.state,
			Weight:     t.weight,
			Normalized: t.normalized,
			FadeLeft:   t.fadeLeft,
			Selected:   t.selected,
		})
	}
	return infos
}

// Stats reports registered, active, fading, stopped and excluded counts.
func (a *MorphTargetArbiter) Stats() MorphStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := MorphStats{Registered: len(a.targets), Frame: a.frame}
	for _, t := range a.targets {
		if t.excluded {
			stats.Excluded++
			continue
		}
		switch t.state {
		case MorphActive:
			stats.Active++
		case MorphFading:
			stats.Fading++
		case MorphStopped:
			stats.Stopped++
		}
	}
	return stats
}

const snapshotMagic = "morph-target-arbiter"
const snapshotVersion = 1

type snapshotTarget struct {
	ID       string        `json:"id"`
	Channel  string        `json:"channel"`
	Priority int           `json:"priority"`
	Deltas   []VertexDelta `json:"deltas"`
	State    MorphState    `json:"state"`
	Weight   int           `json:"weight"`
	FadeLeft int           `json:"fade_left"`
	FadeStep int           `json:"fade_step"`
}

type snapshotFile struct {
	Magic   string           `json:"magic"`
	Version int              `json:"version"`
	Frame   uint64           `json:"frame"`
	Targets []snapshotTarget `json:"targets"`
}

// Snapshot exports definitions, weights, states, fade progress and frame.
func (a *MorphTargetArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	ids := make([]string, 0, len(a.targets))
	for id := range a.targets {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	file := snapshotFile{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Frame:   a.frame,
		Targets: make([]snapshotTarget, 0, len(ids)),
	}
	for _, id := range ids {
		t := a.targets[id]
		deltas := make([]VertexDelta, len(t.def.Deltas))
		copy(deltas, t.def.Deltas)
		file.Targets = append(file.Targets, snapshotTarget{
			ID:       t.def.ID,
			Channel:  t.def.Channel,
			Priority: t.def.Priority,
			Deltas:   deltas,
			State:    t.state,
			Weight:   t.weight,
			FadeLeft: t.fadeLeft,
			FadeStep: t.fadeStep,
		})
	}
	return json.Marshal(file)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *MorphTargetArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var file snapshotFile
	if err := json.Unmarshal(data, &file); err != nil {
		return ErrBadSnapshot
	}
	if file.Magic != snapshotMagic || file.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	targets := make(map[string]*morphTarget, len(file.Targets))
	for _, entry := range file.Targets {
		def := MorphTargetDefinition{
			ID:       entry.ID,
			Channel:  entry.Channel,
			Priority: entry.Priority,
			Deltas:   entry.Deltas,
		}
		if err := validateDefinition(def); err != nil {
			return ErrBadSnapshot
		}
		if _, ok := targets[def.ID]; ok {
			return ErrBadSnapshot
		}
		switch entry.State {
		case MorphRegistered, MorphActive, MorphFading, MorphStopped:
		default:
			return ErrBadSnapshot
		}
		if entry.Weight < 0 || entry.Weight > maxMorphWeight {
			return ErrBadSnapshot
		}
		if entry.FadeLeft < 0 || entry.FadeStep < 0 {
			return ErrBadSnapshot
		}
		deltas := make([]VertexDelta, len(entry.Deltas))
		copy(deltas, entry.Deltas)
		def.Deltas = deltas
		targets[def.ID] = &morphTarget{
			def:      def,
			state:    entry.State,
			weight:   entry.Weight,
			fadeLeft: entry.FadeLeft,
			fadeStep: entry.FadeStep,
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.targets = targets
	a.frame = file.Frame
	return nil
}
