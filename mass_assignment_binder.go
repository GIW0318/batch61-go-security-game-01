package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

// Per-field rejection reasons recorded in BindResult.Rejected.
const (
	reasonNotWritable = "not writable"
	reasonPrivileged  = "privileged"
	reasonTooDeep     = "too deep"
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

type planKey struct {
	role      string
	operation string
}

type requestFingerprint struct {
	Principal string
	Operation string
	Fields    map[string]string
}

type binderSnapshot struct {
	Generation int                           `json:"generation"`
	Plans      []BindPlan                    `json:"plans"`
	Roles      map[string]string             `json:"roles"`
	Requests   map[string]requestFingerprint `json:"requests"`
	Results    map[string]BindResult         `json:"results"`
}

// MassAssignmentBinder owns the binding plans, the principal roles and the
// binding conclusions. A single mutex linearizes plan replacement and
// binding so that one bind always runs against one complete plan.
type MassAssignmentBinder struct {
	cfg        BindConfig
	mu         sync.Mutex
	plans      map[planKey]BindPlan
	roles      map[string]string
	requests   map[string]requestFingerprint
	results    map[string]BindResult
	generation int
}

// NewMassAssignmentBinder builds an empty binder with the given bounds.
func NewMassAssignmentBinder(cfg BindConfig) *MassAssignmentBinder {
	return &MassAssignmentBinder{
		cfg:      cfg,
		plans:    make(map[planKey]BindPlan),
		roles:    make(map[string]string),
		requests: make(map[string]requestFingerprint),
		results:  make(map[string]BindResult),
	}
}

// Config returns the limits the binder was built with.
func (b *MassAssignmentBinder) Config() BindConfig {
	return b.cfg
}

// validPath reports whether path is a non-empty dotted attribute path with no
// empty segments.
func validPath(path string) bool {
	if path == "" {
		return false
	}
	for _, segment := range strings.Split(path, ".") {
		if segment == "" {
			return false
		}
	}
	return true
}

// validatePlan checks the plan identity and every registered path, rejecting
// blank role/operation, paths with empty segments, duplicate paths inside one
// list and overlaps between the writable and privileged lists.
func validatePlan(plan BindPlan) error {
	if plan.Role == "" || plan.Operation == "" {
		return ErrInvalidRequest
	}
	seen := make(map[string]bool)
	for _, path := range plan.Writable {
		if !validPath(path) || seen[path] {
			return ErrInvalidRequest
		}
		seen[path] = true
	}
	for _, path := range plan.Privileged {
		if !validPath(path) || seen[path] {
			return ErrInvalidRequest
		}
		seen[path] = true
	}
	return nil
}

// DefinePlan installs or replaces one binding plan and returns the new plan
// generation. Repeated registration for the same role and operation replaces
// the whole plan and bumps the generation.
func (b *MassAssignmentBinder) DefinePlan(plan BindPlan) (int, error) {
	if err := validatePlan(plan); err != nil {
		return 0, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.plans[planKey{role: plan.Role, operation: plan.Operation}] = clonePlan(plan)
	b.generation++
	return b.generation, nil
}

// RemovePlan removes one binding plan.
func (b *MassAssignmentBinder) RemovePlan(role, operation string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	key := planKey{role: role, operation: operation}
	if _, ok := b.plans[key]; !ok {
		return ErrPlanUnknown
	}
	delete(b.plans, key)
	return nil
}

// AssignRole points one principal at one role. Reassignment only affects
// later binds.
func (b *MassAssignmentBinder) AssignRole(principal, role string) error {
	if principal == "" || role == "" {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roles[principal] = role
	return nil
}

// Plan returns one installed binding plan.
func (b *MassAssignmentBinder) Plan(role, operation string) (BindPlan, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	plan, ok := b.plans[planKey{role: role, operation: operation}]
	if !ok {
		return BindPlan{}, false
	}
	return clonePlan(plan), true
}

// Bind resolves the principal role plan and binds the submitted fields. Each
// field is adjudicated independently: privileged fields and fields deeper
// than MaxDepth are rejected with their own reasons, unregistered fields are
// rejected as not writable and matching writable fields are bound. The whole
// request runs against one immutable plan snapshot.
func (b *MassAssignmentBinder) Bind(req BindRequest) (BindResult, error) {
	if req.RequestID == "" || req.Principal == "" || req.Operation == "" || len(req.Fields) == 0 {
		return BindResult{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	fingerprint := requestFingerprint{
		Principal: req.Principal,
		Operation: req.Operation,
		Fields:    cloneFields(req.Fields),
	}
	if prior, ok := b.requests[req.RequestID]; ok {
		if !equalFingerprint(prior, fingerprint) {
			return BindResult{}, ErrRequestConflict
		}
		return cloneResult(b.results[req.RequestID]), nil
	}

	role, ok := b.roles[req.Principal]
	if !ok {
		return BindResult{}, ErrPrincipalUnknown
	}
	plan, ok := b.plans[planKey{role: role, operation: req.Operation}]
	if !ok {
		return BindResult{}, ErrPlanMissing
	}
	if b.cfg.MaxFields > 0 && len(req.Fields) > b.cfg.MaxFields {
		return BindResult{}, ErrLimitExceeded
	}

	writable := make(map[string]bool, len(plan.Writable))
	for _, path := range plan.Writable {
		writable[path] = true
	}
	privileged := make(map[string]bool, len(plan.Privileged))
	for _, path := range plan.Privileged {
		privileged[path] = true
	}

	bound := make(map[string]string)
	rejected := make(map[string]string)
	keys := make([]string, 0, len(req.Fields))
	for path := range req.Fields {
		keys = append(keys, path)
	}
	sort.Strings(keys)
	for _, path := range keys {
		value := req.Fields[path]
		switch {
		case b.cfg.MaxDepth > 0 && strings.Count(path, ".")+1 > b.cfg.MaxDepth:
			rejected[path] = reasonTooDeep
		case privileged[path]:
			rejected[path] = reasonPrivileged
		case writable[path]:
			bound[path] = value
		default:
			rejected[path] = reasonNotWritable
		}
	}

	result := BindResult{
		RequestID:  req.RequestID,
		Role:       role,
		Bound:      bound,
		Rejected:   rejected,
		Generation: b.generation,
	}
	b.requests[req.RequestID] = fingerprint
	b.results[req.RequestID] = cloneResult(result)
	return result, nil
}

// Result returns the conclusion kept for one bind request.
func (b *MassAssignmentBinder) Result(requestID string) (BindResult, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	result, ok := b.results[requestID]
	if !ok {
		return BindResult{}, false
	}
	return cloneResult(result), true
}

// Generation returns the current plan generation.
func (b *MassAssignmentBinder) Generation() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.generation
}

// Stats reports plan, principal and binding counters.
func (b *MassAssignmentBinder) Stats() BindStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	stats := BindStats{
		Plans:      len(b.plans),
		Principals: len(b.roles),
		Requests:   len(b.results),
		Generation: b.generation,
	}
	for _, result := range b.results {
		stats.BoundFields += len(result.Bound)
		stats.RejectedFields += len(result.Rejected)
	}
	return stats
}

// Snapshot exports plans, principal roles, the plan generation and binding
// conclusions.
func (b *MassAssignmentBinder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	snapshot := binderSnapshot{
		Generation: b.generation,
		Plans:      make([]BindPlan, 0, len(b.plans)),
		Roles:      make(map[string]string, len(b.roles)),
		Requests:   make(map[string]requestFingerprint, len(b.requests)),
		Results:    make(map[string]BindResult, len(b.results)),
	}

	planKeys := make([]planKey, 0, len(b.plans))
	for key := range b.plans {
		planKeys = append(planKeys, key)
	}
	sort.Slice(planKeys, func(i, j int) bool {
		if planKeys[i].role != planKeys[j].role {
			return planKeys[i].role < planKeys[j].role
		}
		return planKeys[i].operation < planKeys[j].operation
	})
	for _, key := range planKeys {
		snapshot.Plans = append(snapshot.Plans, clonePlan(b.plans[key]))
	}
	for principal, role := range b.roles {
		snapshot.Roles[principal] = role
	}
	for requestID, fingerprint := range b.requests {
		snapshot.Requests[requestID] = requestFingerprint{
			Principal: fingerprint.Principal,
			Operation: fingerprint.Operation,
			Fields:    cloneFields(fingerprint.Fields),
		}
	}
	for requestID, result := range b.results {
		snapshot.Results[requestID] = cloneResult(result)
	}
	return json.Marshal(snapshot)
}

// Restore replaces the whole binder state from a snapshot. Empty or malformed
// payloads are rejected with ErrBadSnapshot and leave the existing state
// untouched.
func (b *MassAssignmentBinder) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}
	var snapshot binderSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}

	plans := make(map[planKey]BindPlan, len(snapshot.Plans))
	for _, plan := range snapshot.Plans {
		if err := validatePlan(plan); err != nil {
			return ErrBadSnapshot
		}
		key := planKey{role: plan.Role, operation: plan.Operation}
		if _, dup := plans[key]; dup {
			return ErrBadSnapshot
		}
		plans[key] = clonePlan(plan)
	}
	roles := make(map[string]string, len(snapshot.Roles))
	for principal, role := range snapshot.Roles {
		if principal == "" || role == "" {
			return ErrBadSnapshot
		}
		roles[principal] = role
	}
	if len(snapshot.Requests) != len(snapshot.Results) {
		return ErrBadSnapshot
	}
	requests := make(map[string]requestFingerprint, len(snapshot.Requests))
	results := make(map[string]BindResult, len(snapshot.Results))
	for requestID, fingerprint := range snapshot.Requests {
		if requestID == "" || fingerprint.Principal == "" || fingerprint.Operation == "" || len(fingerprint.Fields) == 0 {
			return ErrBadSnapshot
		}
		requests[requestID] = requestFingerprint{
			Principal: fingerprint.Principal,
			Operation: fingerprint.Operation,
			Fields:    cloneFields(fingerprint.Fields),
		}
	}
	for requestID, result := range snapshot.Results {
		if requestID == "" || result.RequestID != requestID || result.Bound == nil || result.Rejected == nil {
			return ErrBadSnapshot
		}
		results[requestID] = cloneResult(result)
	}
	if snapshot.Generation < 0 {
		return ErrBadSnapshot
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.plans = plans
	b.roles = roles
	b.requests = requests
	b.results = results
	b.generation = snapshot.Generation
	return nil
}

func clonePlan(plan BindPlan) BindPlan {
	clone := BindPlan{
		Role:      plan.Role,
		Operation: plan.Operation,
	}
	if plan.Writable != nil {
		clone.Writable = append([]string(nil), plan.Writable...)
	}
	if plan.Privileged != nil {
		clone.Privileged = append([]string(nil), plan.Privileged...)
	}
	return clone
}

func cloneFields(fields map[string]string) map[string]string {
	clone := make(map[string]string, len(fields))
	for path, value := range fields {
		clone[path] = value
	}
	return clone
}

func cloneResult(result BindResult) BindResult {
	clone := BindResult{
		RequestID:  result.RequestID,
		Role:       result.Role,
		Generation: result.Generation,
		Bound:      cloneFields(result.Bound),
		Rejected:   cloneFields(result.Rejected),
	}
	return clone
}

func equalFingerprint(left, right requestFingerprint) bool {
	if left.Principal != right.Principal || left.Operation != right.Operation {
		return false
	}
	if len(left.Fields) != len(right.Fields) {
		return false
	}
	for path, value := range left.Fields {
		other, ok := right.Fields[path]
		if !ok || other != value {
			return false
		}
	}
	return true
}
