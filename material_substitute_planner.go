package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering material balances and substitute rules
// and while planning, committing or releasing reservations.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrRuleExists     = errors.New("substitute rule already exists")
	ErrUnsatisfiable  = errors.New("demand cannot be satisfied")
	ErrPlanBudget     = errors.New("plan budget exhausted")
	ErrPlanNotFound   = errors.New("plan not found")
	ErrPlanCommitted  = errors.New("plan already committed")
	ErrBadSnapshot    = errors.New("malformed planner snapshot")
)

// SubstituteConfig carries the substitution depth and plan line bounds. A
// non-positive value means no bound.
type SubstituteConfig struct {
	MaxDepth        int
	MaxPlanBranches int
}

// MaterialDemand asks for a quantity of one material.
type MaterialDemand struct {
	MaterialID string
	Quantity   int
}

// PlanLine is one reserved material in a plan.
type PlanLine struct {
	MaterialID string
	Quantity   int
	Direct     bool
	Depth      int
}

// PlanState is the lifecycle state of one plan.
type PlanState int

const (
	PlanReserved PlanState = iota
	PlanCommitted
	PlanReleased
)

// PlanResult reports one reserved plan.
type PlanResult struct {
	RequestID     string
	State         PlanState
	Lines         []PlanLine
	TotalReserved int
	Replay        bool
}

// PlannerStats reports material balances and plan counts.
type PlannerStats struct {
	Materials      int
	AvailableTotal int
	ReservedLines  int
	CommittedPlans int
	ReleasedPlans  int
	Unsatisfiable  int
	Requests       int
}

// MaterialSubstitutePlanner owns material balances, substitute rules and
// reserved plans.
type MaterialSubstitutePlanner struct {
	cfg SubstituteConfig
	mu  sync.Mutex
}

// NewMaterialSubstitutePlanner builds an empty planner with the given bounds.
func NewMaterialSubstitutePlanner(cfg SubstituteConfig) *MaterialSubstitutePlanner {
	return &MaterialSubstitutePlanner{cfg: cfg}
}

// Config returns the bounds the planner was built with.
func (p *MaterialSubstitutePlanner) Config() SubstituteConfig {
	return p.cfg
}

// SetAvailable overwrites the available quantity of one material.
func (p *MaterialSubstitutePlanner) SetAvailable(materialID string, quantity int) error {
	return errNotImplemented
}

// Available returns the available quantity of one material.
func (p *MaterialSubstitutePlanner) Available(materialID string) (int, bool) {
	return 0, false
}

// AddSubstitute registers one directed substitute rule.
func (p *MaterialSubstitutePlanner) AddSubstitute(fromID, toID string, num, den int) error {
	return errNotImplemented
}

// Plan reserves every material of one demand ticket atomically.
func (p *MaterialSubstitutePlanner) Plan(requestID string, demands []MaterialDemand) (PlanResult, error) {
	return PlanResult{}, errNotImplemented
}

// Commit turns one reservation into a committed plan.
func (p *MaterialSubstitutePlanner) Commit(requestID string) (PlanResult, error) {
	return PlanResult{}, errNotImplemented
}

// Release returns one reservation to the available quantities.
func (p *MaterialSubstitutePlanner) Release(requestID string) error {
	return errNotImplemented
}

// AdjustDemand replaces one reservation with a freshly planned demand list.
func (p *MaterialSubstitutePlanner) AdjustDemand(requestID string, demands []MaterialDemand) (PlanResult, error) {
	return PlanResult{}, errNotImplemented
}

// Inspect returns the recorded plan of one request.
func (p *MaterialSubstitutePlanner) Inspect(requestID string) (PlanResult, bool) {
	return PlanResult{}, false
}

// Stats reports material balances and plan counts.
func (p *MaterialSubstitutePlanner) Stats() PlannerStats {
	return PlannerStats{}
}

// Snapshot exports balances, rules, plans and request records.
func (p *MaterialSubstitutePlanner) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole planner state from a snapshot.
func (p *MaterialSubstitutePlanner) Restore(data []byte) error {
	return errNotImplemented
}
