package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while admitting users and managing scheduled entries.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrUserDenied       = errors.New("user is denied")
	ErrUserNotAllowed   = errors.New("user is not allowed")
	ErrEntryExists      = errors.New("entry already loaded")
	ErrEntryNotFound    = errors.New("entry not found")
	ErrEntryDisabled    = errors.New("entry is disabled")
	ErrEntryBudget      = errors.New("per-user entry budget exhausted")
	ErrRunBudget        = errors.New("per-user running instance budget exhausted")
	ErrInstanceNotFound = errors.New("instance not found")
	ErrBadSnapshot      = errors.New("malformed admission snapshot")
)

// Instance status values.
const (
	InstanceRunning  = "running"
	InstanceSkipped  = "skipped"
	InstanceFinished = "finished"
)

// CronConfig carries the per-user entry and running instance bounds plus the
// environment variable whitelist.
type CronConfig struct {
	MaxEntriesPerUser int
	MaxRunningPerUser int
	EnvAllowlist      []string
}

// JobEntry is one scheduled entry submitted for loading.
type JobEntry struct {
	EntryID string
	Owner   string
	Command string
	Env     map[string]string
}

// EntryInfo describes one loaded entry.
type EntryInfo struct {
	EntryID  string
	Owner    string
	Command  string
	Disabled bool
	LoadedAt time.Time
}

// RunInstance describes one triggered, skipped or finished instance.
type RunInstance struct {
	EntryID    string
	InstanceID string
	Owner      string
	Status     string
	Reason     string
	Env        map[string]string
	StartedAt  time.Time
	FinishedAt time.Time
}

// CronEvent is one audit record for a load, trigger, skip or finish.
type CronEvent struct {
	Seq        int
	EntryID    string
	InstanceID string
	Action     string
	At         time.Time
}

// CronStats reports entries and instance states.
type CronStats struct {
	Entries     int
	Disabled    int
	Running     int
	Skipped     int
	Finished    int
	AuditEvents int
}

// CronAdmissionGuard owns users, loaded entries, running instances and the
// overlap policy.
type CronAdmissionGuard struct {
	cfg CronConfig
	now time.Time
	mu  sync.Mutex
}

// NewCronAdmissionGuard builds an empty guard with the given bounds.
func NewCronAdmissionGuard(cfg CronConfig) *CronAdmissionGuard {
	return &CronAdmissionGuard{cfg: cfg}
}

// Config returns the limits and environment whitelist the guard was built
// with.
func (g *CronAdmissionGuard) Config() CronConfig {
	return g.cfg
}

// SetNow moves the module clock used for instance and audit records.
func (g *CronAdmissionGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// AllowUser adds one user to the allow list.
func (g *CronAdmissionGuard) AllowUser(user string) error {
	return errNotImplemented
}

// DenyUser adds one user to the deny list.
func (g *CronAdmissionGuard) DenyUser(user string) error {
	return errNotImplemented
}

// LoadEntry admits and loads one scheduled entry.
func (g *CronAdmissionGuard) LoadEntry(entry JobEntry) (EntryInfo, error) {
	return EntryInfo{}, errNotImplemented
}

// DisableEntry stops new triggers of one loaded entry.
func (g *CronAdmissionGuard) DisableEntry(entryID string) error {
	return errNotImplemented
}

// EnableEntry allows new triggers of one loaded entry again.
func (g *CronAdmissionGuard) EnableEntry(entryID string) error {
	return errNotImplemented
}

// Trigger starts one instance or records a skipped overlap.
func (g *CronAdmissionGuard) Trigger(entryID, instanceID string, env map[string]string) (RunInstance, error) {
	return RunInstance{}, errNotImplemented
}

// Finish ends one running instance.
func (g *CronAdmissionGuard) Finish(entryID, instanceID string) error {
	return errNotImplemented
}

// Instance returns one instance by entry and instance identifier.
func (g *CronAdmissionGuard) Instance(entryID, instanceID string) (RunInstance, bool) {
	return RunInstance{}, false
}

// AuditLog returns audit records in sequence order.
func (g *CronAdmissionGuard) AuditLog() []CronEvent {
	return nil
}

// Stats reports entries and instance states.
func (g *CronAdmissionGuard) Stats() CronStats {
	return CronStats{}
}

// Snapshot exports users, entries, instances, configuration and audit
// records.
func (g *CronAdmissionGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *CronAdmissionGuard) Restore(data []byte) error {
	return errNotImplemented
}
