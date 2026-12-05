package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotFormat       = "gsb/batch61-go-safety-sys-01/project_disk_quota_warden"
	snapshotVersion      = 1
	reservationPending   = "pending"
	reservationCommitted = "committed"
	reservationCanceled  = "canceled"
	changeKindTransfer   = "transfer"
)

type projectRecord struct {
	ProjectID      string
	Limits         QuotaLimits
	UsedBlocks     int64
	UsedInodes     int64
	ReservedBlocks int64
	ReservedInodes int64
	Active         bool
	GraceUntil     time.Time
}

type snapshotProject struct {
	ProjectID      string      `json:"project_id"`
	Limits         QuotaLimits `json:"limits"`
	UsedBlocks     int64       `json:"used_blocks"`
	UsedInodes     int64       `json:"used_inodes"`
	ReservedBlocks int64       `json:"reserved_blocks"`
	ReservedInodes int64       `json:"reserved_inodes"`
	Active         bool        `json:"active"`
	GraceUntil     time.Time   `json:"grace_until"`
}

type snapshotData struct {
	Format         string             `json:"format"`
	Version        int                `json:"version"`
	Now            time.Time          `json:"now"`
	ReservationSeq int64              `json:"reservation_seq"`
	Projects       []snapshotProject  `json:"projects"`
	Reservations   []QuotaReservation `json:"reservations"`
	Audit          []QuotaChange      `json:"audit"`
}

// ProjectDiskQuotaWarden owns project entries, two-dimensional usage, grace
// deadlines and the transfer audit log.
type ProjectDiskQuotaWarden struct {
	cfg            QuotaConfig
	now            time.Time
	mu             sync.Mutex
	projects       map[string]*projectRecord
	reservations   map[string]*QuotaReservation
	audit          []QuotaChange
	reservationSeq int64
}

// NewProjectDiskQuotaWarden builds an empty warden with the given bounds.
func NewProjectDiskQuotaWarden(cfg QuotaConfig) *ProjectDiskQuotaWarden {
	return &ProjectDiskQuotaWarden{
		cfg:          cfg,
		projects:     make(map[string]*projectRecord),
		reservations: make(map[string]*QuotaReservation),
	}
}

// Config returns the bounds the warden was built with.
func (w *ProjectDiskQuotaWarden) Config() QuotaConfig {
	return w.cfg
}

// SetNow moves the logical clock used for grace deadlines and audit records.
func (w *ProjectDiskQuotaWarden) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

func (w *ProjectDiskQuotaWarden) ensureLocked() {
	if w.projects == nil {
		w.projects = make(map[string]*projectRecord)
	}
	if w.reservations == nil {
		w.reservations = make(map[string]*QuotaReservation)
	}
}

func validProjectID(projectID string) bool {
	return strings.TrimSpace(projectID) != ""
}

func validateLimits(limits QuotaLimits) error {
	if limits.HardBlocks <= 0 || limits.HardInodes <= 0 {
		return ErrInvalidRequest
	}
	if limits.SoftBlocks < 0 || limits.SoftInodes < 0 {
		return ErrInvalidRequest
	}
	if limits.SoftBlocks > limits.HardBlocks || limits.SoftInodes > limits.HardInodes {
		return ErrInvalidRequest
	}
	return nil
}

func addNonNegative(left, right int64) (int64, bool) {
	if left < 0 || right < 0 {
		return 0, false
	}
	if right > math.MaxInt64-left {
		return 0, false
	}
	return left + right, true
}

func projectedTotals(project *projectRecord) (blocks, inodes int64, ok bool) {
	blocks, ok = addNonNegative(project.UsedBlocks, project.ReservedBlocks)
	if !ok {
		return 0, 0, false
	}
	inodes, ok = addNonNegative(project.UsedInodes, project.ReservedInodes)
	if !ok {
		return 0, 0, false
	}
	return blocks, inodes, true
}

func (project *projectRecord) overSoftLimit() bool {
	blocks, inodes, ok := projectedTotals(project)
	if !ok {
		return true
	}
	return blocks > project.Limits.SoftBlocks || inodes > project.Limits.SoftInodes
}

// graceAllowsLocked reports whether the current logical instant is still in
// the grace window. A zero deadline means no window has been opened yet; the
// operation that first crosses the soft limit opens the window and is admitted
// subject to the hard limit. The deadline instant itself is expired.
func graceAllowsLocked(project *projectRecord, now time.Time) bool {
	if project.GraceUntil.IsZero() {
		return true
	}
	return now.Before(project.GraceUntil)
}

func (w *ProjectDiskQuotaWarden) refreshGraceLocked(project *projectRecord, now time.Time) {
	if !project.overSoftLimit() {
		project.GraceUntil = time.Time{}
		return
	}
	if !project.GraceUntil.IsZero() {
		return
	}
	gracePeriod := w.cfg.GracePeriod
	if gracePeriod < 0 {
		gracePeriod = 0
	}
	project.GraceUntil = now.Add(gracePeriod)
}

// admitProjectionLocked checks a proposed addition against both dimensions.
// The projection is used plus all existing reservations plus the new amount.
func (w *ProjectDiskQuotaWarden) admitProjectionLocked(project *projectRecord, addBlocks, addInodes int64, now time.Time) error {
	currentBlocks, ok := addNonNegative(project.UsedBlocks, project.ReservedBlocks)
	if !ok {
		return ErrQuotaExceeded
	}
	currentInodes, ok := addNonNegative(project.UsedInodes, project.ReservedInodes)
	if !ok {
		return ErrQuotaExceeded
	}
	candidateBlocks, ok := addNonNegative(currentBlocks, addBlocks)
	if !ok {
		return ErrQuotaExceeded
	}
	candidateInodes, ok := addNonNegative(currentInodes, addInodes)
	if !ok {
		return ErrQuotaExceeded
	}

	if candidateBlocks > project.Limits.HardBlocks || candidateInodes > project.Limits.HardInodes {
		return ErrQuotaExceeded
	}

	crossesSoft := candidateBlocks > project.Limits.SoftBlocks || candidateInodes > project.Limits.SoftInodes
	if crossesSoft && !graceAllowsLocked(project, now) {
		return ErrQuotaExceeded
	}
	return nil
}

func newReservationID(sequence int64) string {
	return fmt.Sprintf("reservation-%020d", sequence)
}

// CreateProject registers one project with explicit block and inode limits.
func (w *ProjectDiskQuotaWarden) CreateProject(projectID string, limits QuotaLimits) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	if !validProjectID(projectID) {
		return ErrInvalidRequest
	}
	if err := validateLimits(limits); err != nil {
		return err
	}
	if _, exists := w.projects[projectID]; exists {
		return ErrProjectExists
	}
	if w.cfg.MaxProjects > 0 && len(w.projects) >= w.cfg.MaxProjects {
		return ErrProjectLimit
	}

	w.projects[projectID] = &projectRecord{
		ProjectID: projectID,
		Limits:    limits,
		Active:    true,
	}
	return nil
}

// SetLimits replaces the limits of one project.
func (w *ProjectDiskQuotaWarden) SetLimits(projectID string, limits QuotaLimits) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	if !validProjectID(projectID) {
		return ErrInvalidRequest
	}
	if err := validateLimits(limits); err != nil {
		return err
	}
	project, ok := w.projects[projectID]
	if !ok {
		return ErrProjectNotFound
	}

	projectedBlocks, projectedInodes, ok := projectedTotals(project)
	if !ok {
		return ErrQuotaExceeded
	}
	if limits.HardBlocks < projectedBlocks || limits.HardInodes < projectedInodes {
		return ErrQuotaExceeded
	}

	project.Limits = limits
	project.GraceUntil = time.Time{}
	w.refreshGraceLocked(project, w.now)
	return nil
}

// DisableProject stops new reservations for one project.
func (w *ProjectDiskQuotaWarden) DisableProject(projectID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !validProjectID(projectID) {
		return ErrInvalidRequest
	}
	project, ok := w.projects[projectID]
	if !ok {
		return ErrProjectNotFound
	}
	project.Active = false
	return nil
}

// EnableProject allows reservations for one project again.
func (w *ProjectDiskQuotaWarden) EnableProject(projectID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !validProjectID(projectID) {
		return ErrInvalidRequest
	}
	project, ok := w.projects[projectID]
	if !ok {
		return ErrProjectNotFound
	}
	project.Active = true
	return nil
}

// Reserve checks both dimensions in projection and records one pending
// reservation.
func (w *ProjectDiskQuotaWarden) Reserve(projectID string, blocks, inodes int64) (QuotaReservation, error) {
	if blocks < 0 || inodes < 0 || (blocks == 0 && inodes == 0) {
		return QuotaReservation{}, ErrInvalidRequest
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	project, ok := w.projects[projectID]
	if !ok {
		return QuotaReservation{}, ErrProjectNotFound
	}
	if !project.Active {
		return QuotaReservation{}, ErrProjectDisabled
	}

	now := w.now
	if err := w.admitProjectionLocked(project, blocks, inodes, now); err != nil {
		return QuotaReservation{}, err
	}

	w.reservationSeq++
	reservation := &QuotaReservation{
		ID:        newReservationID(w.reservationSeq),
		ProjectID: projectID,
		Blocks:    blocks,
		Inodes:    inodes,
		Status:    reservationPending,
	}
	w.reservations[reservation.ID] = reservation

	project.ReservedBlocks += blocks
	project.ReservedInodes += inodes
	w.refreshGraceLocked(project, now)

	return *reservation, nil
}

// Commit converts one pending reservation into used blocks and inodes.
func (w *ProjectDiskQuotaWarden) Commit(reservationID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	reservation, ok := w.reservations[reservationID]
	if !ok {
		return ErrReservationNotFound
	}
	if reservation.Status != reservationPending {
		return ErrReservationClosed
	}
	project, ok := w.projects[reservation.ProjectID]
	if !ok {
		return ErrProjectNotFound
	}

	project.UsedBlocks += reservation.Blocks
	project.UsedInodes += reservation.Inodes
	project.ReservedBlocks -= reservation.Blocks
	project.ReservedInodes -= reservation.Inodes
	reservation.Status = reservationCommitted

	w.refreshGraceLocked(project, w.now)
	return nil
}

// Cancel releases one pending reservation without changing used usage.
func (w *ProjectDiskQuotaWarden) Cancel(reservationID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	reservation, ok := w.reservations[reservationID]
	if !ok {
		return ErrReservationNotFound
	}
	if reservation.Status != reservationPending {
		return ErrReservationClosed
	}
	project, ok := w.projects[reservation.ProjectID]
	if !ok {
		return ErrProjectNotFound
	}

	project.ReservedBlocks -= reservation.Blocks
	project.ReservedInodes -= reservation.Inodes
	reservation.Status = reservationCanceled

	w.refreshGraceLocked(project, w.now)
	return nil
}

// Transfer moves used blocks and inodes between two projects in one step and
// appends an audit record.
func (w *ProjectDiskQuotaWarden) Transfer(fromProjectID, toProjectID string, blocks, inodes int64) error {
	if blocks < 0 || inodes < 0 || (blocks == 0 && inodes == 0) {
		return ErrInvalidRequest
	}
	if !validProjectID(fromProjectID) || !validProjectID(toProjectID) {
		return ErrInvalidRequest
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	from, ok := w.projects[fromProjectID]
	if !ok {
		return ErrProjectNotFound
	}
	to, ok := w.projects[toProjectID]
	if !ok {
		return ErrProjectNotFound
	}

	if from.UsedBlocks < blocks || from.UsedInodes < inodes {
		return ErrInsufficientUsage
	}

	if fromProjectID != toProjectID {
		if err := w.admitProjectionLocked(to, blocks, inodes, w.now); err != nil {
			return err
		}

		from.UsedBlocks -= blocks
		from.UsedInodes -= inodes
		to.UsedBlocks += blocks
		to.UsedInodes += inodes
		w.refreshGraceLocked(from, w.now)
		w.refreshGraceLocked(to, w.now)
	}

	w.audit = append(w.audit, QuotaChange{
		Kind:   changeKindTransfer,
		From:   fromProjectID,
		To:     toProjectID,
		Blocks: blocks,
		Inodes: inodes,
		At:     w.now,
	})
	return nil
}

// DeleteProject removes one project that has no usage and no reservation.
func (w *ProjectDiskQuotaWarden) DeleteProject(projectID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !validProjectID(projectID) {
		return ErrInvalidRequest
	}
	project, ok := w.projects[projectID]
	if !ok {
		return ErrProjectNotFound
	}
	if project.UsedBlocks != 0 || project.UsedInodes != 0 ||
		project.ReservedBlocks != 0 || project.ReservedInodes != 0 {
		return ErrProjectInUse
	}

	delete(w.projects, projectID)
	return nil
}

// Lookup returns the current quota view of one project.
func (w *ProjectDiskQuotaWarden) Lookup(projectID string) (ProjectQuota, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	project, ok := w.projects[projectID]
	if !ok {
		return ProjectQuota{}, false
	}
	blocks, inodes, _ := projectedTotals(project)
	return ProjectQuota{
		ProjectID:      project.ProjectID,
		UsedBlocks:     project.UsedBlocks,
		UsedInodes:     project.UsedInodes,
		ReservedBlocks: project.ReservedBlocks,
		ReservedInodes: project.ReservedInodes,
		SoftBlocks:     project.Limits.SoftBlocks,
		HardBlocks:     project.Limits.HardBlocks,
		SoftInodes:     project.Limits.SoftInodes,
		HardInodes:     project.Limits.HardInodes,
		GraceUntil:     project.GraceUntil,
		OverSoft:       blocks > project.Limits.SoftBlocks || inodes > project.Limits.SoftInodes,
		Active:         project.Active,
	}, true
}

// AuditLog returns the recorded transfers from oldest to newest.
func (w *ProjectDiskQuotaWarden) AuditLog() []QuotaChange {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]QuotaChange(nil), w.audit...)
}

// Stats reports projects, reservations, grace projects and usage totals.
func (w *ProjectDiskQuotaWarden) Stats() QuotaStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	stats := QuotaStats{Projects: len(w.projects), Audits: len(w.audit)}
	for _, project := range w.projects {
		if project.Active {
			stats.ActiveProjects++
		}
		stats.UsedBlocks += project.UsedBlocks
		stats.UsedInodes += project.UsedInodes
		if project.overSoftLimit() {
			stats.GraceProjects++
		}
	}
	for _, reservation := range w.reservations {
		if reservation.Status == reservationPending {
			stats.Reservations++
		}
	}
	return stats
}

// Snapshot exports projects, reservations, audit records and counters.
func (w *ProjectDiskQuotaWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	snapshot := snapshotData{
		Format:         snapshotFormat,
		Version:        snapshotVersion,
		Now:            w.now,
		ReservationSeq: w.reservationSeq,
		Audit:          append([]QuotaChange(nil), w.audit...),
	}

	projectIDs := make([]string, 0, len(w.projects))
	for projectID := range w.projects {
		projectIDs = append(projectIDs, projectID)
	}
	sort.Strings(projectIDs)
	for _, projectID := range projectIDs {
		project := w.projects[projectID]
		snapshot.Projects = append(snapshot.Projects, snapshotProject{
			ProjectID:      project.ProjectID,
			Limits:         project.Limits,
			UsedBlocks:     project.UsedBlocks,
			UsedInodes:     project.UsedInodes,
			ReservedBlocks: project.ReservedBlocks,
			ReservedInodes: project.ReservedInodes,
			Active:         project.Active,
			GraceUntil:     project.GraceUntil,
		})
	}

	reservationIDs := make([]string, 0, len(w.reservations))
	for reservationID := range w.reservations {
		reservationIDs = append(reservationIDs, reservationID)
	}
	sort.Strings(reservationIDs)
	for _, reservationID := range reservationIDs {
		snapshot.Reservations = append(snapshot.Reservations, *w.reservations[reservationID])
	}

	return json.Marshal(snapshot)
}

func validateSnapshot(snapshot *snapshotData) (map[string]*projectRecord, map[string]*QuotaReservation, error) {
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return nil, nil, ErrBadSnapshot
	}
	if snapshot.ReservationSeq < 0 {
		return nil, nil, ErrBadSnapshot
	}

	projects := make(map[string]*projectRecord, len(snapshot.Projects))
	for index := range snapshot.Projects {
		item := snapshot.Projects[index]
		if !validProjectID(item.ProjectID) {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := projects[item.ProjectID]; exists {
			return nil, nil, ErrBadSnapshot
		}
		if err := validateLimits(item.Limits); err != nil {
			return nil, nil, ErrBadSnapshot
		}
		if item.UsedBlocks < 0 || item.UsedInodes < 0 ||
			item.ReservedBlocks < 0 || item.ReservedInodes < 0 {
			return nil, nil, ErrBadSnapshot
		}
		projectedBlocks, ok := addNonNegative(item.UsedBlocks, item.ReservedBlocks)
		if !ok || projectedBlocks > item.Limits.HardBlocks {
			return nil, nil, ErrBadSnapshot
		}
		projectedInodes, ok := addNonNegative(item.UsedInodes, item.ReservedInodes)
		if !ok || projectedInodes > item.Limits.HardInodes {
			return nil, nil, ErrBadSnapshot
		}

		projects[item.ProjectID] = &projectRecord{
			ProjectID:      item.ProjectID,
			Limits:         item.Limits,
			UsedBlocks:     item.UsedBlocks,
			UsedInodes:     item.UsedInodes,
			ReservedBlocks: item.ReservedBlocks,
			ReservedInodes: item.ReservedInodes,
			Active:         item.Active,
			GraceUntil:     item.GraceUntil,
		}
	}

	reservations := make(map[string]*QuotaReservation, len(snapshot.Reservations))
	pendingBlocks := make(map[string]int64, len(projects))
	pendingInodes := make(map[string]int64, len(projects))
	for index := range snapshot.Reservations {
		item := snapshot.Reservations[index]
		if item.ID == "" || item.ProjectID == "" {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := reservations[item.ID]; exists {
			return nil, nil, ErrBadSnapshot
		}
		if _, exists := projects[item.ProjectID]; !exists {
			return nil, nil, ErrBadSnapshot
		}
		if item.Blocks < 0 || item.Inodes < 0 || (item.Blocks == 0 && item.Inodes == 0) {
			return nil, nil, ErrBadSnapshot
		}
		switch item.Status {
		case reservationPending, reservationCommitted, reservationCanceled:
		default:
			return nil, nil, ErrBadSnapshot
		}

		reservation := item
		reservations[item.ID] = &reservation
		if item.Status == reservationPending {
			var ok bool
			pendingBlocks[item.ProjectID], ok = addNonNegative(pendingBlocks[item.ProjectID], item.Blocks)
			if !ok {
				return nil, nil, ErrBadSnapshot
			}
			pendingInodes[item.ProjectID], ok = addNonNegative(pendingInodes[item.ProjectID], item.Inodes)
			if !ok {
				return nil, nil, ErrBadSnapshot
			}
		}
	}

	for projectID, project := range projects {
		if pendingBlocks[projectID] != project.ReservedBlocks ||
			pendingInodes[projectID] != project.ReservedInodes {
			return nil, nil, ErrBadSnapshot
		}
	}

	for _, change := range snapshot.Audit {
		if change.Kind != changeKindTransfer ||
			!validProjectID(change.From) || !validProjectID(change.To) ||
			change.Blocks < 0 || change.Inodes < 0 ||
			(change.Blocks == 0 && change.Inodes == 0) {
			return nil, nil, ErrBadSnapshot
		}
	}

	return projects, reservations, nil
}

// Restore replaces the warden state from a snapshot.
func (w *ProjectDiskQuotaWarden) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	projects, reservations, err := validateSnapshot(&snapshot)
	if err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	w.ensureLocked()

	w.now = snapshot.Now
	w.reservationSeq = snapshot.ReservationSeq
	w.projects = projects
	w.reservations = reservations
	w.audit = append([]QuotaChange(nil), snapshot.Audit...)
	return nil
}
