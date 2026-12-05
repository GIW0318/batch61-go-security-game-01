package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering sanitizers and auditing merge paths.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrSanitizerExists  = errors.New("sanitizer already registered")
	ErrSanitizerUnknown = errors.New("sanitizer not registered")
	ErrRequestConflict  = errors.New("request id reused with different content")
	ErrLimitExceeded    = errors.New("merge request exceeds configured bound")
	ErrBadSnapshot      = errors.New("malformed audit snapshot")
)

// AuditConfig carries the path depth and key count bounds together with the
// sanitizer registration bound. Non-positive values mean no bound.
type AuditConfig struct {
	MaxPathDepth      int
	MaxKeysPerRequest int
	MaxSanitizers     int
}

// Sanitizer registers the key names one source and sink combination is
// allowed to carry up to Depth levels deep.
type Sanitizer struct {
	ID     string
	Source string
	Sink   string
	Keys   []string
	Depth  int
}

// MergeRequest is one object merge to audit.
type MergeRequest struct {
	RequestID string
	Source    string
	Sink      string
	Paths     []string
}

// AuditResult is the conclusion kept for one merge request.
type AuditResult struct {
	RequestID  string
	Allowed    bool
	Path       []string
	Reason     string
	Generation int
}

// AuditStats reports request and sanitizer counters.
type AuditStats struct {
	Requests   int
	Allowed    int
	Rejected   int
	Sanitizers int
	Generation int
}

// ProtoPollutionAuditor owns the sanitizer coverage registrations and the
// policy generation used to judge merge key paths.
type ProtoPollutionAuditor struct {
	cfg AuditConfig
	mu  sync.Mutex
}

// NewProtoPollutionAuditor builds an empty auditor with the given bounds.
func NewProtoPollutionAuditor(cfg AuditConfig) *ProtoPollutionAuditor {
	return &ProtoPollutionAuditor{cfg: cfg}
}

// Config returns the limits the auditor was built with.
func (a *ProtoPollutionAuditor) Config() AuditConfig {
	return a.cfg
}

// RegisterSanitizer registers one sanitizer and advances the policy
// generation.
func (a *ProtoPollutionAuditor) RegisterSanitizer(s Sanitizer) error {
	return errNotImplemented
}

// RemoveSanitizer removes one sanitizer and advances the policy generation.
func (a *ProtoPollutionAuditor) RemoveSanitizer(id string) error {
	return errNotImplemented
}

// AdvancePolicy starts a new policy generation and returns it.
func (a *ProtoPollutionAuditor) AdvancePolicy() int {
	return 0
}

// Normalize splits one key path into its segment sequence.
func (a *ProtoPollutionAuditor) Normalize(path string) ([]string, error) {
	return nil, errNotImplemented
}

// Audit evaluates one merge request and records its conclusion.
func (a *ProtoPollutionAuditor) Audit(req MergeRequest) (AuditResult, error) {
	return AuditResult{}, errNotImplemented
}

// Result returns the recorded conclusion when it still belongs to the current
// policy generation.
func (a *ProtoPollutionAuditor) Result(requestID string) (AuditResult, bool) {
	return AuditResult{}, false
}

// Generation returns the current policy generation.
func (a *ProtoPollutionAuditor) Generation() int {
	return 0
}

// Stats reports request and sanitizer counters.
func (a *ProtoPollutionAuditor) Stats() AuditStats {
	return AuditStats{}
}

// Snapshot exports sanitizers, the policy generation, request conclusions and
// counters.
func (a *ProtoPollutionAuditor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole auditor state from a snapshot.
func (a *ProtoPollutionAuditor) Restore(data []byte) error {
	return errNotImplemented
}
