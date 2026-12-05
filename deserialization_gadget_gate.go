package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering the class graph and evaluating entries.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrClassExists     = errors.New("class already registered")
	ErrClassUnknown    = errors.New("class not registered")
	ErrBudgetExhausted = errors.New("reachability budget exhausted")
	ErrBadSnapshot     = errors.New("malformed class graph snapshot")
)

// GateConfig carries the search bounds. Non-positive values select the
// built-in defaults.
type GateConfig struct {
	MaxDepth int
	MaxNodes int
}

// ClassNode is one node of the deserialization class graph. Parents are the
// inheritance edges, Calls are the reachable field and method edges and Sink
// marks a dangerous endpoint.
type ClassNode struct {
	Name    string
	Parents []string
	Calls   []string
	Sink    bool
}

// Verdict is the outcome of one entry evaluation.
type Verdict struct {
	Allowed    bool
	Entry      string
	Path       []string
	Reason     string
	Generation int
}

// GateStats reports the class graph and evaluation counters.
type GateStats struct {
	Classes     int
	Evaluations int
	Allowed     int
	Rejected    int
	Generation  int
}

// DeserializationGadgetGate owns the class graph and the whitelist generation
// used to judge deserialization entries.
type DeserializationGadgetGate struct {
	cfg GateConfig
	mu  sync.Mutex
}

// NewDeserializationGadgetGate builds an empty gate and applies default
// bounds for non-positive configuration values.
func NewDeserializationGadgetGate(cfg GateConfig) *DeserializationGadgetGate {
	return &DeserializationGadgetGate{cfg: cfg}
}

// Config returns the effective search bounds.
func (g *DeserializationGadgetGate) Config() GateConfig {
	return g.cfg
}

// RegisterClass adds one class node to the graph.
func (g *DeserializationGadgetGate) RegisterClass(node ClassNode) error {
	return errNotImplemented
}

// RemoveClass removes one class node from the graph.
func (g *DeserializationGadgetGate) RemoveClass(name string) error {
	return errNotImplemented
}

// SetWhitelist replaces the whole whitelist and returns the new generation.
func (g *DeserializationGadgetGate) SetWhitelist(classes []string) int {
	return 0
}

// WhitelistGeneration returns the current whitelist generation.
func (g *DeserializationGadgetGate) WhitelistGeneration() int {
	return 0
}

// Evaluate searches the class graph from one entry and returns the verdict.
func (g *DeserializationGadgetGate) Evaluate(entry string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// Class returns one registered class node.
func (g *DeserializationGadgetGate) Class(name string) (ClassNode, bool) {
	return ClassNode{}, false
}

// Stats reports class and evaluation counters.
func (g *DeserializationGadgetGate) Stats() GateStats {
	return GateStats{}
}

// Snapshot exports the class graph, the whitelist and the generation.
func (g *DeserializationGadgetGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *DeserializationGadgetGate) Restore(data []byte) error {
	return errNotImplemented
}
