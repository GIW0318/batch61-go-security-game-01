package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering binary formats and interpreters.
var (
	ErrInvalidRequest        = errors.New("invalid request")
	ErrInvalidPath           = errors.New("interpreter path is not canonical")
	ErrPathTooLong           = errors.New("interpreter path is too long")
	ErrInterpreterUnverified = errors.New("interpreter path is not verified")
	ErrInterpreterWritable   = errors.New("interpreter path is writable")
	ErrSymlinkLoop           = errors.New("interpreter symlink loop")
	ErrSymlinkDepth          = errors.New("interpreter symlink depth exceeded")
	ErrNameExists            = errors.New("registration name already exists")
	ErrNameUnknown           = errors.New("registration name unknown")
	ErrRegistrationBudget    = errors.New("registration budget exhausted")
	ErrBadSnapshot           = errors.New("malformed registration snapshot")
)

// BinfmtConfig carries the registration count, path length and symlink depth
// bounds. Non-positive values mean no bound.
type BinfmtConfig struct {
	MaxRegistrations int
	MaxPathLength    int
	MaxSymlinkDepth  int
}

// PathFact records one resolved filesystem fact used during interpreter
// admission.
type PathFact struct {
	Path          string
	Writable      bool
	SymlinkTarget string
}

// FormatRegistration is one binary format and its interpreter.
type FormatRegistration struct {
	Name        string
	Magic       []byte
	Mask        []byte
	Interpreter string
}

// RegistrationInfo describes one stored registration.
type RegistrationInfo struct {
	Name        string
	Magic       []byte
	Mask        []byte
	Interpreter string
	Resolved    string
	Order       int
	Generation  int
	Active      bool
}

// MatchResult is the first active registration matching a magic prefix.
type MatchResult struct {
	Name        string
	Interpreter string
	Resolved    string
	Order       int
	Generation  int
}

// BinfmtEvent is one audit record for a registration change.
type BinfmtEvent struct {
	Seq    int
	Name   string
	Action string
	At     time.Time
}

// BinfmtStats reports registrations, path facts and audit records.
type BinfmtStats struct {
	Registrations int
	Active        int
	Disabled      int
	PathFacts     int
	AuditEvents   int
}

// BinfmtRegistrationGuard owns binary format registrations, interpreter path
// facts and the ordered matching policy.
type BinfmtRegistrationGuard struct {
	cfg BinfmtConfig
	now time.Time
	mu  sync.Mutex
}

// NewBinfmtRegistrationGuard builds an empty guard with the given bounds.
func NewBinfmtRegistrationGuard(cfg BinfmtConfig) *BinfmtRegistrationGuard {
	return &BinfmtRegistrationGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *BinfmtRegistrationGuard) Config() BinfmtConfig {
	return g.cfg
}

// SetNow moves the module clock used for audit records.
func (g *BinfmtRegistrationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// SetPathFact records one interpreter path fact.
func (g *BinfmtRegistrationGuard) SetPathFact(fact PathFact) error {
	return errNotImplemented
}

// Register adds one active binary format registration.
func (g *BinfmtRegistrationGuard) Register(reg FormatRegistration) (RegistrationInfo, error) {
	return RegistrationInfo{}, errNotImplemented
}

// Replace swaps the interpreter of an existing registration in place.
func (g *BinfmtRegistrationGuard) Replace(name string, reg FormatRegistration) (RegistrationInfo, error) {
	return RegistrationInfo{}, errNotImplemented
}

// Disable removes one registration from matching while keeping its name.
func (g *BinfmtRegistrationGuard) Disable(name string) error {
	return errNotImplemented
}

// Enable returns one disabled registration to matching.
func (g *BinfmtRegistrationGuard) Enable(name string) error {
	return errNotImplemented
}

// Remove deletes one registration and frees its name.
func (g *BinfmtRegistrationGuard) Remove(name string) error {
	return errNotImplemented
}

// Match returns the first active registration matching the magic prefix.
func (g *BinfmtRegistrationGuard) Match(magic []byte) (MatchResult, bool) {
	return MatchResult{}, false
}

// Inspect returns one registration by name.
func (g *BinfmtRegistrationGuard) Inspect(name string) (RegistrationInfo, bool) {
	return RegistrationInfo{}, false
}

// List returns registrations sorted by registration order.
func (g *BinfmtRegistrationGuard) List() []RegistrationInfo {
	return nil
}

// Stats reports registrations, path facts and audit records.
func (g *BinfmtRegistrationGuard) Stats() BinfmtStats {
	return BinfmtStats{}
}

// Snapshot exports registrations, path facts and audit records.
func (g *BinfmtRegistrationGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *BinfmtRegistrationGuard) Restore(data []byte) error {
	return errNotImplemented
}
