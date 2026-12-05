package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while building, evaluating and restoring a circuit.
var (
	ErrInvalidGateSpec = errors.New("invalid gate specification")
	ErrGateExists      = errors.New("gate already exists")
	ErrGateNotFound    = errors.New("gate not found")
	ErrGateInUse       = errors.New("gate is still used as an input")
	ErrNotInputGate    = errors.New("gate is not an external input")
	ErrNoGates         = errors.New("circuit has no gates")
	ErrBadSnapshot     = errors.New("malformed circuit snapshot")
)

// GateKind identifies the operation performed by one gate.
type GateKind int

const (
	GateInput GateKind = iota
	GateAND
	GateOR
	GateNOT
	GateXOR
)

// CircuitConfig carries the per-frame evaluation budget and the propagation
// round bound. A non-positive budget means no bound.
type CircuitConfig struct {
	MaxEvaluationsPerFrame int
	MaxRoundsPerFrame      int
}

// GateSpec describes one gate before it is added to the circuit.
type GateSpec struct {
	ID     int
	Kind   GateKind
	Layer  int
	Inputs []int
}

// FrameReport summarizes one evaluated frame.
type FrameReport struct {
	Frame       int
	Evaluated   int
	Rounds      int
	Stable      bool
	Truncated   bool
	Oscillating []int
	Outputs     map[int]bool
}

// CircuitStats reports the current circuit occupancy.
type CircuitStats struct {
	Gates                int
	Wires                int
	Frame                int
	EvaluationsLastFrame int
	OscillatingGates     int
	Stable               bool
}

type gate struct {
	id         int
	kind       GateKind
	layer      int
	inputs     []int
	inputValue bool
	output     bool
}

// LogicCircuitSolver owns gates, external inputs and the per-frame signal
// propagation state of one logic circuit.
type LogicCircuitSolver struct {
	cfg CircuitConfig
	mu  sync.Mutex

	gates           map[int]*gate
	frame           int
	stableCount     int
	oscillating     map[int]struct{}
	previousOutputs map[int]bool
	lastEvaluated   int
}

// NewLogicCircuitSolver builds an empty circuit with the given frame bounds.
func NewLogicCircuitSolver(cfg CircuitConfig) *LogicCircuitSolver {
	return &LogicCircuitSolver{
		cfg:         cfg,
		gates:       make(map[int]*gate),
		oscillating: make(map[int]struct{}),
	}
}

// Config returns the frame bounds the circuit was built with.
func (s *LogicCircuitSolver) Config() CircuitConfig {
	return s.cfg
}

// AddGate adds one gate. Inputs may reference already added gates or the gate
// itself, which forms a feedback loop.
func (s *LogicCircuitSolver) AddGate(spec GateSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if spec.ID <= 0 {
		return ErrInvalidGateSpec
	}
	if _, ok := s.gates[spec.ID]; ok {
		return ErrGateExists
	}
	if err := validateGateShape(spec.ID, spec.Kind, spec.Layer, spec.Inputs); err != nil {
		return err
	}
	for _, input := range spec.Inputs {
		if input == spec.ID {
			continue
		}
		if _, ok := s.gates[input]; !ok {
			return ErrGateNotFound
		}
	}

	inputs := append([]int(nil), spec.Inputs...)
	s.gates[spec.ID] = &gate{
		id:     spec.ID,
		kind:   spec.Kind,
		layer:  spec.Layer,
		inputs: inputs,
	}
	s.stableCount = 0
	s.previousOutputs = nil
	return nil
}

// RemoveGate removes a gate that is not used as an input by another gate.
func (s *LogicCircuitSolver) RemoveGate(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.gates[id]; !ok {
		return ErrGateNotFound
	}
	for otherID, other := range s.gates {
		if otherID == id {
			continue
		}
		for _, input := range other.inputs {
			if input == id {
				return ErrGateInUse
			}
		}
	}

	delete(s.gates, id)
	delete(s.oscillating, id)
	s.clearOscillating()
	s.stableCount = 0
	s.previousOutputs = nil
	return nil
}

// SetInput changes the value held by one external input gate.
func (s *LogicCircuitSolver) SetInput(id int, value bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	g, ok := s.gates[id]
	if !ok {
		return ErrGateNotFound
	}
	if g.kind != GateInput {
		return ErrNotInputGate
	}
	if g.inputValue == value {
		return nil
	}
	g.inputValue = value
	g.output = value
	s.stableCount = 0
	s.clearOscillating()
	return nil
}

// Step evaluates one frame and returns what happened during it.
func (s *LogicCircuitSolver) Step() (FrameReport, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if len(s.gates) == 0 {
		return FrameReport{}, ErrNoGates
	}

	s.frame++
	if s.isStableLocked() {
		s.lastEvaluated = 0
		return s.frameReport(0, 0, true, false), nil
	}

	ordered := s.orderedGatesLocked()
	active := make([]*gate, 0, len(ordered))
	for _, g := range ordered {
		if g.kind == GateInput {
			continue
		}
		if _, isolated := s.oscillating[g.id]; isolated {
			continue
		}
		active = append(active, g)
	}

	frameStart := s.outputsLocked()
	needsRounds := s.needsPropagationRoundsLocked(ordered)
	limit := s.cfg.MaxEvaluationsPerFrame
	maxRounds := s.cfg.MaxRoundsPerFrame

	evaluated := 0
	rounds := 0
	truncated := false
	oscillated := false
	changedIDs := make([]int, 0)

	seenStates := make(map[string]struct{})
	if maxRounds <= 0 && needsRounds {
		seenStates[outputStateKey(ordered)] = struct{}{}
	}

	if len(active) > 0 {
		for {
			if limit > 0 && evaluated >= limit {
				truncated = true
				break
			}

			roundStart := s.outputsLocked()
			changedIDs = changedIDs[:0]
			changed := false
			roundTruncated := false

			for _, g := range active {
				if limit > 0 && evaluated >= limit {
					roundTruncated = true
					break
				}
				old := g.output
				g.output = s.evaluateLocked(g, roundStart)
				evaluated++
				if g.output != old {
					changed = true
					changedIDs = append(changedIDs, g.id)
				}
			}
			rounds++

			if roundTruncated {
				truncated = true
				break
			}
			if !needsRounds || !changed {
				break
			}
			if maxRounds > 0 && rounds >= maxRounds {
				oscillated = true
				break
			}
			if maxRounds <= 0 {
				key := outputStateKey(ordered)
				if _, seen := seenStates[key]; seen {
					oscillated = true
					break
				}
				seenStates[key] = struct{}{}
			}
		}
	}

	if truncated {
		s.stableCount = 0
	} else if oscillated {
		for _, id := range changedIDs {
			s.oscillating[id] = struct{}{}
		}
		for _, id := range changedIDs {
			if start, ok := frameStart[id]; ok {
				s.gates[id].output = start
			}
		}
		s.stableCount = 0
	} else {
		final := s.outputsLocked()
		if s.previousOutputs != nil && outputsEqual(final, s.previousOutputs) {
			s.stableCount++
		} else {
			s.stableCount = 0
		}
	}

	s.lastEvaluated = evaluated
	final := s.outputsLocked()
	s.previousOutputs = copyOutputs(final)
	return s.frameReport(evaluated, rounds, !truncated && !oscillated && s.isStableLocked(), truncated), nil
}

// Output returns the current output of one gate.
func (s *LogicCircuitSolver) Output(id int) (bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	g, ok := s.gates[id]
	if !ok {
		return false, false
	}
	return g.output, true
}

// Stable reports whether the last frame was stable.
func (s *LogicCircuitSolver) Stable() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.isStableLocked()
}

// Oscillating returns the sorted identifiers of isolated oscillating gates.
func (s *LogicCircuitSolver) Oscillating() []int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.oscillatingIDsLocked()
}

// Reset clears frame, outputs, input values, stable streaks and oscillation
// marks while keeping the gate structure.
func (s *LogicCircuitSolver) Reset() {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, g := range s.gates {
		g.output = false
		g.inputValue = false
	}
	s.frame = 0
	s.stableCount = 0
	s.oscillating = make(map[int]struct{})
	s.previousOutputs = nil
	s.lastEvaluated = 0
}

// Stats reports gates, wires, frame and evaluation state.
func (s *LogicCircuitSolver) Stats() CircuitStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	wires := 0
	for _, g := range s.gates {
		wires += len(g.inputs)
	}
	return CircuitStats{
		Gates:                len(s.gates),
		Wires:                wires,
		Frame:                s.frame,
		EvaluationsLastFrame: s.lastEvaluated,
		OscillatingGates:     len(s.oscillating),
		Stable:               s.isStableLocked(),
	}
}

type snapshotGate struct {
	ID         int      `json:"id"`
	Kind       GateKind `json:"kind"`
	Layer      int      `json:"layer"`
	Inputs     []int    `json:"inputs"`
	InputValue bool     `json:"input_value"`
	Output     bool     `json:"output"`
}

type snapshotDocument struct {
	Format          string         `json:"format"`
	Version         int            `json:"version"`
	Frame           int            `json:"frame"`
	StableCount     int            `json:"stable_count"`
	EvaluationsLast int            `json:"evaluations_last_frame"`
	Oscillating     []int          `json:"oscillating"`
	Gates           []snapshotGate `json:"gates"`
	PreviousOutputs map[int]bool   `json:"previous_outputs"`
}

const (
	snapshotFormat  = "gsb-logic-circuit-solver"
	snapshotVersion = 1
)

// Snapshot exports the gate structure and the full runtime state.
func (s *LogicCircuitSolver) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	ordered := s.orderedGatesLocked()
	doc := snapshotDocument{
		Format:          snapshotFormat,
		Version:         snapshotVersion,
		Frame:           s.frame,
		StableCount:     s.stableCount,
		EvaluationsLast: s.lastEvaluated,
		Oscillating:     s.oscillatingIDsLocked(),
		Gates:           make([]snapshotGate, 0, len(ordered)),
	}
	if s.previousOutputs != nil {
		doc.PreviousOutputs = copyOutputs(s.previousOutputs)
	}
	for _, g := range ordered {
		doc.Gates = append(doc.Gates, snapshotGate{
			ID:         g.id,
			Kind:       g.kind,
			Layer:      g.layer,
			Inputs:     append([]int(nil), g.inputs...),
			InputValue: g.inputValue,
			Output:     g.output,
		})
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the circuit state from a snapshot.
func (s *LogicCircuitSolver) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var doc snapshotDocument
	if err := decoder.Decode(&doc); err != nil {
		return ErrBadSnapshot
	}
	if decoder.Decode(&struct{}{}) != io.EOF {
		return ErrBadSnapshot
	}
	if doc.Format != snapshotFormat || doc.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if doc.Frame < 0 || doc.StableCount < 0 || doc.EvaluationsLast < 0 {
		return ErrBadSnapshot
	}

	gates := make(map[int]*gate, len(doc.Gates))
	for _, sg := range doc.Gates {
		if sg.ID <= 0 {
			return ErrBadSnapshot
		}
		if _, exists := gates[sg.ID]; exists {
			return ErrBadSnapshot
		}
		if err := validateGateShape(sg.ID, sg.Kind, sg.Layer, sg.Inputs); err != nil {
			return ErrBadSnapshot
		}
		gates[sg.ID] = &gate{
			id:         sg.ID,
			kind:       sg.Kind,
			layer:      sg.Layer,
			inputs:     append([]int(nil), sg.Inputs...),
			inputValue: sg.InputValue,
			output:     sg.Output,
		}
	}
	for id, g := range gates {
		for _, input := range g.inputs {
			if input == id {
				continue
			}
			if _, ok := gates[input]; !ok {
				return ErrBadSnapshot
			}
		}
	}

	oscillating := make(map[int]struct{}, len(doc.Oscillating))
	for _, id := range doc.Oscillating {
		if _, ok := gates[id]; !ok {
			return ErrBadSnapshot
		}
		if _, duplicate := oscillating[id]; duplicate {
			return ErrBadSnapshot
		}
		oscillating[id] = struct{}{}
	}

	var previousOutputs map[int]bool
	if doc.PreviousOutputs != nil {
		previousOutputs = make(map[int]bool, len(doc.PreviousOutputs))
		for id, value := range doc.PreviousOutputs {
			if _, ok := gates[id]; !ok {
				return ErrBadSnapshot
			}
			previousOutputs[id] = value
		}
		if len(previousOutputs) != len(gates) {
			return ErrBadSnapshot
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.gates = gates
	s.frame = doc.Frame
	s.stableCount = doc.StableCount
	s.oscillating = oscillating
	s.previousOutputs = previousOutputs
	s.lastEvaluated = doc.EvaluationsLast
	return nil
}

func validateGateShape(id int, kind GateKind, layer int, inputs []int) error {
	if id <= 0 || layer < 0 {
		return ErrInvalidGateSpec
	}
	switch kind {
	case GateInput:
		if layer != 0 || len(inputs) != 0 {
			return ErrInvalidGateSpec
		}
	case GateNOT:
		if len(inputs) != 1 {
			return ErrInvalidGateSpec
		}
	case GateAND, GateOR, GateXOR:
		if len(inputs) < 1 {
			return ErrInvalidGateSpec
		}
	default:
		return ErrInvalidGateSpec
	}
	return nil
}

func (s *LogicCircuitSolver) orderedGatesLocked() []*gate {
	ordered := make([]*gate, 0, len(s.gates))
	for _, g := range s.gates {
		ordered = append(ordered, g)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].layer != ordered[j].layer {
			return ordered[i].layer < ordered[j].layer
		}
		return ordered[i].id < ordered[j].id
	})
	return ordered
}

func (s *LogicCircuitSolver) evaluateLocked(g *gate, roundStart map[int]bool) bool {
	values := make([]bool, 0, len(g.inputs))
	for _, input := range g.inputs {
		src := s.gates[input]
		if src.layer < g.layer {
			values = append(values, src.output)
		} else {
			values = append(values, roundStart[input])
		}
	}

	switch g.kind {
	case GateAND:
		value := true
		for _, input := range values {
			value = value && input
		}
		return value
	case GateOR:
		value := false
		for _, input := range values {
			value = value || input
		}
		return value
	case GateNOT:
		return !values[0]
	case GateXOR:
		value := false
		for _, input := range values {
			value = value != input
		}
		return value
	default:
		return g.output
	}
}

func (s *LogicCircuitSolver) needsPropagationRoundsLocked(ordered []*gate) bool {
	for _, g := range ordered {
		if g.kind == GateInput {
			continue
		}
		if _, isolated := s.oscillating[g.id]; isolated {
			continue
		}
		for _, input := range g.inputs {
			if _, isolated := s.oscillating[input]; isolated {
				continue
			}
			src := s.gates[input]
			if src.layer >= g.layer {
				return true
			}
		}
	}
	return false
}

func (s *LogicCircuitSolver) outputsLocked() map[int]bool {
	outputs := make(map[int]bool, len(s.gates))
	for id, g := range s.gates {
		outputs[id] = g.output
	}
	return outputs
}

func copyOutputs(outputs map[int]bool) map[int]bool {
	if outputs == nil {
		return nil
	}
	copied := make(map[int]bool, len(outputs))
	for id, value := range outputs {
		copied[id] = value
	}
	return copied
}

func outputsEqual(a, b map[int]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for id, value := range a {
		if other, ok := b[id]; !ok || other != value {
			return false
		}
	}
	return true
}

func outputStateKey(ordered []*gate) string {
	var b strings.Builder
	b.Grow(len(ordered) * 2)
	for _, g := range ordered {
		b.WriteString(strconv.Itoa(g.id))
		if g.output {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
		b.WriteByte(';')
	}
	return b.String()
}

func (s *LogicCircuitSolver) isStableLocked() bool {
	return s.stableCount >= 2 && len(s.oscillating) == 0
}

func (s *LogicCircuitSolver) oscillatingIDsLocked() []int {
	ids := make([]int, 0, len(s.oscillating))
	for id := range s.oscillating {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	return ids
}

func (s *LogicCircuitSolver) clearOscillating() {
	s.oscillating = make(map[int]struct{})
}

func (s *LogicCircuitSolver) frameReport(evaluated, rounds int, stable, truncated bool) FrameReport {
	return FrameReport{
		Frame:       s.frame,
		Evaluated:   evaluated,
		Rounds:      rounds,
		Stable:      stable,
		Truncated:   truncated,
		Oscillating: s.oscillatingIDsLocked(),
		Outputs:     s.outputsLocked(),
	}
}
