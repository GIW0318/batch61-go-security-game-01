package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating projects, reserving quota and moving usage
// between projects.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrProjectExists       = errors.New("project already exists")
	ErrProjectNotFound     = errors.New("project not found")
	ErrProjectLimit        = errors.New("project limit reached")
	ErrProjectDisabled     = errors.New("project disabled")
	ErrProjectInUse        = errors.New("project still has usage")
	ErrQuotaExceeded       = errors.New("quota exceeded")
	ErrReservationNotFound = errors.New("reservation not found")
	ErrReservationClosed   = errors.New("reservation already closed")
	ErrInsufficientUsage   = errors.New("source project has insufficient usage")
	ErrBadSnapshot         = errors.New("malformed quota snapshot")
)

// QuotaConfig carries the project bound and the grace period applied when a
// project crosses a soft limit. A non-positive project bound means no bound.
type QuotaConfig struct {
	MaxProjects int
	GracePeriod time.Duration
}

// QuotaLimits are the soft and hard limits of both quota dimensions.
type QuotaLimits struct {
	SoftBlocks int64
	HardBlocks int64
	SoftInodes int64
	HardInodes int64
}

// ProjectQuota is the current usage and limit view of one project.
type ProjectQuota struct {
	ProjectID      string
	UsedBlocks     int64
	UsedInodes     int64
	ReservedBlocks int64
	ReservedInodes int64
	SoftBlocks     int64
	HardBlocks     int64
	SoftInodes     int64
	HardInodes     int64
	GraceUntil     time.Time
	OverSoft       bool
	Active         bool
}

// QuotaReservation is one pending or closed reservation.
type QuotaReservation struct {
	ID        string
	ProjectID string
	Blocks    int64
	Inodes    int64
	Status    string
}

// QuotaChange is one audited usage transfer between projects.
type QuotaChange struct {
	Kind   string
	From   string
	To     string
	Blocks int64
	Inodes int64
	At     time.Time
}

// QuotaStats reports projects, reservations and usage totals.
type QuotaStats struct {
	Projects       int
	ActiveProjects int
	Reservations   int
	GraceProjects  int
	UsedBlocks     int64
	UsedInodes     int64
	Audits         int
}

// ProjectDiskQuotaWarden owns project entries, two-dimensional usage, grace
// deadlines and the transfer audit log.
type ProjectDiskQuotaWarden struct {
	cfg QuotaConfig
	now time.Time
	mu  sync.Mutex
}

// NewProjectDiskQuotaWarden builds an empty warden with the given bounds.
func NewProjectDiskQuotaWarden(cfg QuotaConfig) *ProjectDiskQuotaWarden {
	return &ProjectDiskQuotaWarden{cfg: cfg}
}

// Config returns the bounds the warden was built with.
func (w *ProjectDiskQuotaWarden) Config() QuotaConfig {
	return w.cfg
}

// SetNow moves the logical clock used for grace deadlines and audit records.
func (w *ProjectDiskQuotaWarden) SetNow(now time.Time) {
	w.now = now
}

// CreateProject registers one project with explicit block and inode limits.
func (w *ProjectDiskQuotaWarden) CreateProject(projectID string, limits QuotaLimits) error {
	return errNotImplemented
}

// SetLimits replaces the limits of one project.
func (w *ProjectDiskQuotaWarden) SetLimits(projectID string, limits QuotaLimits) error {
	return errNotImplemented
}

// DisableProject stops new reservations for one project.
func (w *ProjectDiskQuotaWarden) DisableProject(projectID string) error {
	return errNotImplemented
}

// EnableProject allows reservations for one project again.
func (w *ProjectDiskQuotaWarden) EnableProject(projectID string) error {
	return errNotImplemented
}

// Reserve checks both dimensions in projection and records one pending
// reservation.
func (w *ProjectDiskQuotaWarden) Reserve(projectID string, blocks, inodes int64) (QuotaReservation, error) {
	return QuotaReservation{}, errNotImplemented
}

// Commit converts one pending reservation into used blocks and inodes.
func (w *ProjectDiskQuotaWarden) Commit(reservationID string) error {
	return errNotImplemented
}

// Cancel releases one pending reservation without changing used usage.
func (w *ProjectDiskQuotaWarden) Cancel(reservationID string) error {
	return errNotImplemented
}

// Transfer moves used blocks and inodes between two projects in one step and
// appends an audit record.
func (w *ProjectDiskQuotaWarden) Transfer(fromProjectID, toProjectID string, blocks, inodes int64) error {
	return errNotImplemented
}

// DeleteProject removes one project that has no usage and no reservation.
func (w *ProjectDiskQuotaWarden) DeleteProject(projectID string) error {
	return errNotImplemented
}

// Lookup returns the current quota view of one project.
func (w *ProjectDiskQuotaWarden) Lookup(projectID string) (ProjectQuota, bool) {
	return ProjectQuota{}, false
}

// AuditLog returns the recorded transfers from oldest to newest.
func (w *ProjectDiskQuotaWarden) AuditLog() []QuotaChange {
	return nil
}

// Stats reports projects, reservations, grace projects and usage totals.
func (w *ProjectDiskQuotaWarden) Stats() QuotaStats {
	return QuotaStats{}
}

// Snapshot exports projects, reservations, audit records and counters.
func (w *ProjectDiskQuotaWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the warden state from a snapshot.
func (w *ProjectDiskQuotaWarden) Restore(data []byte) error {
	return errNotImplemented
}
