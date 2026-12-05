package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while defining binding plans and binding request fields.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPlanUnknown      = errors.New("binding plan not found")
	ErrPrincipalUnknown = errors.New("principal has no role")
	ErrPlanMissing      = errors.New("binding plan missing for role and operation")
	ErrRequestConflict  = errors.New("request id reused with different content")
	ErrLimitExceeded    = errors.New("binding request exceeds configured bound")
	ErrBadSnapshot      = errors.New("malformed binder snapshot")
)

// BindConfig carries the per-request field bound and the per-field depth
// bound. Non-positive values mean no bound.
type BindConfig struct {
	MaxDepth  int
	MaxFields int
}

// BindPlan is the set of writable and privileged attribute paths for one role
// and operation.
type BindPlan struct {
	Role       string
	Operation  string
	Writable   []string
	Privileged []string
}

// BindRequest is one field submission to bind.
type BindRequest struct {
	RequestID string
	Principal string
	Operation string
	Fields    map[string]string
}

// BindResult is the conclusion kept for one bind request.
type BindResult struct {
	RequestID  string
	Role       string
	Bound      map[string]string
	Rejected   map[string]string
	Generation int
}

// BindStats reports plan, principal and binding counters.
type BindStats struct {
	Plans          int
	Principals     int
	Requests       int
	BoundFields    int
	RejectedFields int
	Generation     int
}

// MassAssignmentBinder owns the binding plans, the principal roles and the
// binding conclusions.
type MassAssignmentBinder struct {
	cfg BindConfig
	mu  sync.Mutex
}

// NewMassAssignmentBinder builds an empty binder with the given bounds.
func NewMassAssignmentBinder(cfg BindConfig) *MassAssignmentBinder {
	return &MassAssignmentBinder{cfg: cfg}
}

// Config returns the limits the binder was built with.
func (b *MassAssignmentBinder) Config() BindConfig {
	return b.cfg
}

// DefinePlan installs or replaces one binding plan and returns the new plan
// generation.
func (b *MassAssignmentBinder) DefinePlan(plan BindPlan) (int, error) {
	return 0, errNotImplemented
}

// RemovePlan removes one binding plan.
func (b *MassAssignmentBinder) RemovePlan(role, operation string) error {
	return errNotImplemented
}

// AssignRole points one principal at one role.
func (b *MassAssignmentBinder) AssignRole(principal, role string) error {
	return errNotImplemented
}

// Plan returns one installed binding plan.
func (b *MassAssignmentBinder) Plan(role, operation string) (BindPlan, bool) {
	return BindPlan{}, false
}

// Bind resolves the principal role plan and binds the submitted fields.
func (b *MassAssignmentBinder) Bind(req BindRequest) (BindResult, error) {
	return BindResult{}, errNotImplemented
}

// Result returns the conclusion kept for one bind request.
func (b *MassAssignmentBinder) Result(requestID string) (BindResult, bool) {
	return BindResult{}, false
}

// Generation returns the current plan generation.
func (b *MassAssignmentBinder) Generation() int {
	return 0
}

// Stats reports plan, principal and binding counters.
func (b *MassAssignmentBinder) Stats() BindStats {
	return BindStats{}
}

// Snapshot exports plans, principal roles, the plan generation and binding
// conclusions.
func (b *MassAssignmentBinder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole binder state from a snapshot.
func (b *MassAssignmentBinder) Restore(data []byte) error {
	return errNotImplemented
}
