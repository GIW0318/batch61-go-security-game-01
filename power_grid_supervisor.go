package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// PowerGridSupervisor owns the consumers, the load budget and the trip and
// restore state machine of one base power grid.
type PowerGridSupervisor struct {
	cfg GridConfig
	mu  sync.Mutex
}

// NewPowerGridSupervisor builds an empty grid with the given limits.
func NewPowerGridSupervisor(cfg GridConfig) *PowerGridSupervisor {
	return &PowerGridSupervisor{cfg: cfg}
}

// Config returns the limits the grid was built with.
func (g *PowerGridSupervisor) Config() GridConfig {
	return g.cfg
}

// SetFrame advances the deterministic frame counter.
func (g *PowerGridSupervisor) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Frame returns the current deterministic frame.
func (g *PowerGridSupervisor) Frame() uint64 {
	return 0
}

// AddConsumer registers one consumer and settles the grid.
func (g *PowerGridSupervisor) AddConsumer(consumerID string, priority, load int) error {
	return errNotImplemented
}

// RemoveConsumer removes one consumer from the grid.
func (g *PowerGridSupervisor) RemoveConsumer(consumerID string) error {
	return errNotImplemented
}

// SetLoad changes the load of one consumer.
func (g *PowerGridSupervisor) SetLoad(consumerID string, load int) error {
	return errNotImplemented
}

// SetOnline connects or disconnects one consumer.
func (g *PowerGridSupervisor) SetOnline(consumerID string, online bool) error {
	return errNotImplemented
}

// Trip forces the grid into the tripped state.
func (g *PowerGridSupervisor) Trip() error {
	return errNotImplemented
}

// Reset starts one manual reset request after a trip.
func (g *PowerGridSupervisor) Reset(requestID string) (ResetResult, error) {
	return ResetResult{}, errNotImplemented
}

// ResumeNext restores the next consumer in ascending priority order.
func (g *PowerGridSupervisor) ResumeNext() (Consumer, error) {
	return Consumer{}, errNotImplemented
}

// Consumer returns the consumer record with the given identifier.
func (g *PowerGridSupervisor) Consumer(consumerID string) (Consumer, bool) {
	return Consumer{}, false
}

// Status returns the current grid status.
func (g *PowerGridSupervisor) Status() GridStatus {
	return GridStatus{}
}

// Stats reports consumer and grid counters.
func (g *PowerGridSupervisor) Stats() GridStats {
	return GridStats{}
}

// Snapshot exports the grid state.
func (g *PowerGridSupervisor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the grid state from a snapshot.
func (g *PowerGridSupervisor) Restore(data []byte) error {
	return errNotImplemented
}
