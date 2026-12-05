package task

import (
	"errors"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering type policies, ingesting uploads and
// resolving inspections.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrTooLarge         = errors.New("upload exceeds the byte budget")
	ErrQuarantineFull   = errors.New("quarantine budget for the scope is full")
	ErrPolicyExists     = errors.New("media type policy already registered")
	ErrPolicyLimit      = errors.New("media type policy budget exhausted")
	ErrUploadIDConflict = errors.New("upload identifier reused for different content")
	ErrUnknownUpload    = errors.New("upload not found")
	ErrBadSnapshot      = errors.New("malformed upload snapshot")
)

// Decisions reported for one inspected upload.
const (
	DecisionPass     = "pass"
	DecisionReject   = "reject"
	DecisionDownload = "download"
)

// Lifecycle states of one upload record.
const (
	StatusQuarantined = "quarantined"
	StatusPassed      = "passed"
	StatusRejected    = "rejected"
	StatusDownload    = "download"
	StatusExpired     = "expired"
)

// GateConfig carries the budgets applied to every upload and to the policy
// table. Non-positive integer budgets mean no bound; a non-positive pixel
// budget disables the decoded pixel check.
type GateConfig struct {
	MaxBytes              int
	MaxPixels             int
	QuarantineTTL         time.Duration
	MaxQuarantinePerScope int
	MaxPolicies           int
}

// TypePolicy pins one declared media type to its expected extension, magic
// prefix and inspection mode.
type TypePolicy struct {
	MediaType    string
	Extension    string
	Magic        []byte
	Image        bool
	DownloadOnly bool
}

// UploadRequest is one submitted file.
type UploadRequest struct {
	UploadID     string
	Scope        string
	Filename     string
	DeclaredType string
	Content      []byte
}

// UploadRecord is the stored view of one submitted upload.
type UploadRecord struct {
	UploadID         string
	Scope            string
	Digest           string
	Filename         string
	DeclaredType     string
	Status           string
	PolicyGeneration int
	StoredPath       string
	CreatedAt        time.Time
}

// UploadVerdict is the outcome of inspecting one upload.
type UploadVerdict struct {
	UploadID   string
	Digest     string
	Decision   string
	Reason     string
	StoredPath string
}

// UploadStats reports the occupancy of the gate.
type UploadStats struct {
	Quarantined int
	Inspected   int
	Passed      int
	Rejected    int
	Downloads   int
	Expired     int
}

// UploadPolyglotGate owns the quarantine area, the type policy table and the
// verdicts produced from content digests.
type UploadPolyglotGate struct {
	cfg GateConfig
	now time.Time
}

// NewUploadPolyglotGate builds an empty gate with the given budgets.
func NewUploadPolyglotGate(cfg GateConfig) *UploadPolyglotGate {
	return &UploadPolyglotGate{cfg: cfg}
}

// Config returns the budgets the gate was built with.
func (g *UploadPolyglotGate) Config() GateConfig {
	return g.cfg
}

// SetNow moves the logical clock used for quarantine expiry.
func (g *UploadPolyglotGate) SetNow(now time.Time) {
	g.now = now
}

// PolicyGeneration reports the current type policy generation.
func (g *UploadPolyglotGate) PolicyGeneration() int {
	return 0
}

// AddTypePolicy registers one media type policy and returns the generation it
// belongs to.
func (g *UploadPolyglotGate) AddTypePolicy(p TypePolicy) (int, error) {
	return 0, errNotImplemented
}

// Ingest validates a submission and places it in the quarantine area.
func (g *UploadPolyglotGate) Ingest(req UploadRequest) (UploadRecord, error) {
	return UploadRecord{}, errNotImplemented
}

// Inspect runs the type, magic, image and active content checks for one
// quarantined upload and records a sticky verdict.
func (g *UploadPolyglotGate) Inspect(uploadID string) (UploadVerdict, error) {
	return UploadVerdict{}, errNotImplemented
}

// Lookup returns the verdict recorded for a content digest.
func (g *UploadPolyglotGate) Lookup(digest string) (UploadVerdict, bool) {
	return UploadVerdict{}, false
}

// Record returns the stored record of one upload identifier.
func (g *UploadPolyglotGate) Record(uploadID string) (UploadRecord, bool) {
	return UploadRecord{}, false
}

// ExpireQuarantine drops quarantined uploads whose lifetime has elapsed and
// returns how many were removed.
func (g *UploadPolyglotGate) ExpireQuarantine() int {
	return 0
}

// Stats reports quarantine and verdict occupancy.
func (g *UploadPolyglotGate) Stats() UploadStats {
	return UploadStats{}
}

// Snapshot exports policies, records, verdicts, digests and counters.
func (g *UploadPolyglotGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *UploadPolyglotGate) Restore(data []byte) error {
	return errNotImplemented
}
