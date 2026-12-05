package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while compiling templates, evaluating policy and rendering.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrTemplateExists   = errors.New("template already exists")
	ErrTemplateNotFound = errors.New("template not found")
	ErrBadTemplate      = errors.New("malformed template")
	ErrNodeBudget       = errors.New("node budget exhausted")
	ErrDepthBudget      = errors.New("depth budget exhausted")
	ErrUnknownVariable  = errors.New("unknown variable")
	ErrDeniedMember     = errors.New("denied member access")
	ErrFunctionDenied   = errors.New("function denied by policy")
	ErrUnknownFunction  = errors.New("unknown function")
	ErrFilterDenied     = errors.New("filter denied by policy")
	ErrUnknownFilter    = errors.New("unknown filter")
	ErrTypeMismatch     = errors.New("filter type mismatch")
	ErrBadCall          = errors.New("malformed call")
	ErrBadSnapshot      = errors.New("malformed expression guard snapshot")
)

// GuardConfig carries the template node budget and expression depth budget. A
// non-positive value means no bound for that dimension.
type GuardConfig struct {
	MaxNodes int
	MaxDepth int
}

// EvalPolicy is the set of functions, filters and denied member names applied
// to one render. Generation is assigned by the guard.
type EvalPolicy struct {
	AllowedFunctions []string
	AllowedFilters   []string
	DeniedMembers    []string
	Generation       int
}

// TemplateInfo describes one compiled template.
type TemplateInfo struct {
	ID        string
	Source    string
	NodeCount int
	MaxDepth  int
}

// RenderResult is the output of one render and the policy generation that
// produced it.
type RenderResult struct {
	TemplateID       string
	Output           string
	PolicyGeneration int
	NodesEvaluated   int
}

// Rejection records one node path rejected during rendering.
type Rejection struct {
	TemplateID string
	NodePath   string
	Code       string
}

// GuardStats reports template, render and rejection counters.
type GuardStats struct {
	Templates         int
	PolicyGeneration  int
	Rendered          int
	Rejected          int
	RejectedTemplates int
}

// SstiExpressionGuard owns compiled templates and the active evaluation
// policy.
type SstiExpressionGuard struct {
	cfg GuardConfig
	mu  sync.Mutex
}

// NewSstiExpressionGuard builds an empty guard with a default policy.
func NewSstiExpressionGuard(cfg GuardConfig) *SstiExpressionGuard {
	return &SstiExpressionGuard{cfg: cfg}
}

// Config returns the budgets the guard was built with.
func (g *SstiExpressionGuard) Config() GuardConfig {
	return g.cfg
}

// SetPolicy installs a new evaluation policy and returns its generation. The
// generation starts at one.
func (g *SstiExpressionGuard) SetPolicy(policy EvalPolicy) int {
	return 0
}

// CurrentPolicy returns the active evaluation policy.
func (g *SstiExpressionGuard) CurrentPolicy() EvalPolicy {
	return EvalPolicy{}
}

// CompileTemplate parses and stores one template after checking the node and
// depth budgets.
func (g *SstiExpressionGuard) CompileTemplate(templateID, source string) (TemplateInfo, error) {
	return TemplateInfo{}, errNotImplemented
}

// LookupTemplate returns one compiled template.
func (g *SstiExpressionGuard) LookupTemplate(templateID string) (TemplateInfo, bool) {
	return TemplateInfo{}, false
}

// RemoveTemplate removes one compiled template.
func (g *SstiExpressionGuard) RemoveTemplate(templateID string) error {
	return errNotImplemented
}

// Render evaluates one template against the policy snapshot taken when the
// render starts.
func (g *SstiExpressionGuard) Render(templateID string, values map[string]string) (RenderResult, error) {
	return RenderResult{}, errNotImplemented
}

// Rejections returns the render rejections in occurrence order.
func (g *SstiExpressionGuard) Rejections() []Rejection {
	return nil
}

// Stats reports templates, policy generation, renders and rejections.
func (g *SstiExpressionGuard) Stats() GuardStats {
	return GuardStats{}
}

// Snapshot exports templates, policy, rejections and counters.
func (g *SstiExpressionGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *SstiExpressionGuard) Restore(data []byte) error {
	return errNotImplemented
}
