package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while building roles and evaluating reachable grants.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrRoleExists      = errors.New("role already exists")
	ErrRoleNotFound    = errors.New("role not found")
	ErrRoleNotDraft    = errors.New("role is not a draft")
	ErrRoleNotActive   = errors.New("role is not active")
	ErrRoleRetired     = errors.New("role already retired")
	ErrRuleInvalid     = errors.New("rule is invalid")
	ErrBindingNotFound = errors.New("binding not found")
	ErrMemberNotFound  = errors.New("group member not found")
	ErrGraphBudget     = errors.New("graph traversal budget exhausted")
	ErrBadSnapshot     = errors.New("malformed escalation graph snapshot")
)

// GraphConfig carries the traversal budget and the returned path cap. A
// non-positive value means no bound.
type GraphConfig struct {
	MaxVisited int
	MaxPaths   int
}

// Rule is one set of verbs over a set of resources.
type Rule struct {
	Verbs     []string
	Resources []string
}

// Role is one role together with its labels, aggregation labels and rules.
type Role struct {
	ID                string
	State             string
	Labels            []string
	AggregationLabels []string
	Rules             []Rule
	Revision          int
}

// EscalationPath is one deterministic path from the subject to a rule that
// grants a governance capability.
type EscalationPath struct {
	SubjectID string
	Roles     []string
	Verb      string
	Resource  string
	ViaGroup  bool
}

// Verdict is the result of one subject evaluation.
type Verdict struct {
	SubjectID     string
	Privileged    bool
	Paths         []EscalationPath
	Truncated     bool
	GraphRevision int
}

// GraphStats reports role, binding, group and evaluation counters.
type GraphStats struct {
	Roles        int
	ActiveRoles  int
	Bindings     int
	GroupMembers int
	Evaluations  int
	Privileged   int
	CacheHits    int
}

// ClusterRoleEscalationGraph owns roles, bindings, group membership and the
// subject evaluation cache.
type ClusterRoleEscalationGraph struct {
	cfg GraphConfig
	mu  sync.Mutex
}

// NewClusterRoleEscalationGraph builds an empty graph with the given bounds.
func NewClusterRoleEscalationGraph(cfg GraphConfig) *ClusterRoleEscalationGraph {
	return &ClusterRoleEscalationGraph{cfg: cfg}
}

// Config returns the bounds the graph was built with.
func (g *ClusterRoleEscalationGraph) Config() GraphConfig {
	return g.cfg
}

// CreateRole registers one role in the draft state at revision one.
func (g *ClusterRoleEscalationGraph) CreateRole(roleID string) error {
	return errNotImplemented
}

// ActivateRole moves one draft role to the active state.
func (g *ClusterRoleEscalationGraph) ActivateRole(roleID string) error {
	return errNotImplemented
}

// RetireRole retires one active role and removes its bindings from evaluation.
func (g *ClusterRoleEscalationGraph) RetireRole(roleID string) error {
	return errNotImplemented
}

// LabelRole replaces the labels carried by one role.
func (g *ClusterRoleEscalationGraph) LabelRole(roleID string, labels []string) error {
	return errNotImplemented
}

// SetAggregation replaces the label selector used to aggregate other roles.
func (g *ClusterRoleEscalationGraph) SetAggregation(roleID string, labels []string) error {
	return errNotImplemented
}

// AddRule appends one rule to a role and advances the role revision.
func (g *ClusterRoleEscalationGraph) AddRule(roleID string, rule Rule) error {
	return errNotImplemented
}

// Bind grants one role to a subject or to one group under the group prefix.
func (g *ClusterRoleEscalationGraph) Bind(subjectID, roleID string) error {
	return errNotImplemented
}

// Unbind removes one role grant from a subject or group.
func (g *ClusterRoleEscalationGraph) Unbind(subjectID, roleID string) error {
	return errNotImplemented
}

// AddGroupMember adds one subject, or a nested group, to a group.
func (g *ClusterRoleEscalationGraph) AddGroupMember(groupID, subjectID string) error {
	return errNotImplemented
}

// RemoveGroupMember removes one member from a group.
func (g *ClusterRoleEscalationGraph) RemoveGroupMember(groupID, subjectID string) error {
	return errNotImplemented
}

// ReviseRole advances the role revision and invalidates every cached verdict.
func (g *ClusterRoleEscalationGraph) ReviseRole(roleID string) (int, error) {
	return 0, errNotImplemented
}

// Evaluate walks the bindings, group membership and aggregation edges of one
// subject and returns deterministic escalation paths.
func (g *ClusterRoleEscalationGraph) Evaluate(subjectID string) (Verdict, error) {
	return Verdict{}, errNotImplemented
}

// EffectiveRules returns the deduplicated rules reachable by one subject.
func (g *ClusterRoleEscalationGraph) EffectiveRules(subjectID string) ([]Rule, error) {
	return nil, errNotImplemented
}

// LookupRole returns one role by identifier.
func (g *ClusterRoleEscalationGraph) LookupRole(roleID string) (Role, bool) {
	return Role{}, false
}

// Stats reports role, binding, group and evaluation counters.
func (g *ClusterRoleEscalationGraph) Stats() GraphStats {
	return GraphStats{}
}

// Snapshot exports roles, bindings, group membership, revisions and counters.
func (g *ClusterRoleEscalationGraph) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole graph state from a snapshot.
func (g *ClusterRoleEscalationGraph) Restore(data []byte) error {
	return errNotImplemented
}
