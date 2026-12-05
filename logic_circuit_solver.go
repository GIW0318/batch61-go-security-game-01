package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// LogicCircuitSolver owns gates, external inputs and the per-frame signal
// propagation state of one logic circuit.
type LogicCircuitSolver struct {
	cfg CircuitConfig
	mu  sync.Mutex
}

// NewLogicCircuitSolver builds an empty circuit with the given frame bounds.
func NewLogicCircuitSolver(cfg CircuitConfig) *LogicCircuitSolver {
	return &LogicCircuitSolver{cfg: cfg}
}

// Config returns the frame bounds the circuit was built with.
func (s *LogicCircuitSolver) Config() CircuitConfig {
	return s.cfg
}

// AddGate adds one gate. Inputs may reference already added gates or the gate
// itself, which forms a feedback loop.
func (s *LogicCircuitSolver) AddGate(spec GateSpec) error {
	return errNotImplemented
}

// RemoveGate removes a gate that is not used as an input by another gate.
func (s *LogicCircuitSolver) RemoveGate(id int) error {
	return errNotImplemented
}

// SetInput changes the value held by one external input gate.
func (s *LogicCircuitSolver) SetInput(id int, value bool) error {
	return errNotImplemented
}

// Step evaluates one frame and returns what happened during it.
func (s *LogicCircuitSolver) Step() (FrameReport, error) {
	return FrameReport{}, errNotImplemented
}

// Output returns the current output of one gate.
func (s *LogicCircuitSolver) Output(id int) (bool, bool) {
	return false, false
}

// Stable reports whether the last frame was stable.
func (s *LogicCircuitSolver) Stable() bool {
	return false
}

// Oscillating returns the sorted identifiers of isolated oscillating gates.
func (s *LogicCircuitSolver) Oscillating() []int {
	return nil
}

// Reset clears frame, outputs, input values, stable streaks and oscillation
// marks while keeping the gate structure.
func (s *LogicCircuitSolver) Reset() {
}

// Stats reports gates, wires, frame and evaluation state.
func (s *LogicCircuitSolver) Stats() CircuitStats {
	return CircuitStats{}
}

// Snapshot exports the gate structure and the full runtime state.
func (s *LogicCircuitSolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the circuit state from a snapshot.
func (s *LogicCircuitSolver) Restore(data []byte) error {
	return errNotImplemented
}
