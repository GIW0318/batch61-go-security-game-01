package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering secrets and rotating one-time credentials.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrUserExists         = errors.New("otp user already registered")
	ErrUserNotFound       = errors.New("otp user not found")
	ErrRotationInProgress = errors.New("otp rotation already in progress")
	ErrNoPendingRotation  = errors.New("no pending otp rotation")
	ErrOverlapExpired     = errors.New("otp overlap expired")
	ErrBadSnapshot        = errors.New("malformed otp rotation snapshot")
)

// Authentication rejection reasons.
const (
	ReasonCodeMismatch = "code_mismatch"
	ReasonCodeReused   = "code_reused"
)

// Rotation phases reported for one user.
const (
	PhaseSingle     = "single"
	PhaseOverlap    = "overlap"
	PhaseConfirmed  = "confirmed"
	PhaseRolledBack = "rolled_back"
)

const snapshotFormat = "otp-secret-rotation/v1"

// OtpConfig carries the overlap duration used when a new secret is staged.
type OtpConfig struct {
	Overlap time.Duration
}

// OtpSecret is one secret generation with a step-indexed table of code values.
type OtpSecret struct {
	SecretID   string
	Generation int
	Codes      map[int]string
}

// RotationState describes the secret generations of one user.
type RotationState struct {
	UserID            string
	Phase             string
	CurrentGeneration int
	CurrentSecretID   string
	PendingSecretID   string
	OverlapDeadline   time.Time
}

// AuthResult is the outcome of authenticating one code value.
type AuthResult struct {
	Accepted       bool
	Reason         string
	UsedGeneration int
	Code           string
}

// RotationStats reports users, rotations, accepted and rejected codes.
type RotationStats struct {
	Users           int
	ActiveRotations int
	Confirmed       int
	RolledBack      int
	UsedCodes       int
	Accepted        int
	Rejected        int
}

// otpUserEntry owns the current secret, at most one pending secret and the
// used code values shared across both secrets of one user.
type otpUserEntry struct {
	phase    string
	current  OtpSecret
	pending  *OtpSecret
	deadline time.Time
	used     map[string]bool
}

// OtpSecretRotation owns one current secret and at most one pending secret per
// user, together with the used code values.
type OtpSecretRotation struct {
	cfg        OtpConfig
	now        time.Time
	mu         sync.Mutex
	users      map[string]*otpUserEntry
	confirmed  int
	rolledBack int
	accepted   int
	rejected   int
}

// validOtpSecret checks the identity, generation and step-indexed code table.
func validOtpSecret(secret OtpSecret) bool {
	if strings.TrimSpace(secret.SecretID) == "" || secret.Generation < 1 || len(secret.Codes) == 0 {
		return false
	}
	for step, code := range secret.Codes {
		if step < 0 || strings.TrimSpace(code) == "" {
			return false
		}
	}
	return true
}

// NewOtpSecretRotation builds a rotation manager with the given overlap.
func NewOtpSecretRotation(cfg OtpConfig) (*OtpSecretRotation, error) {
	if cfg.Overlap <= 0 {
		return nil, ErrInvalidRequest
	}
	return &OtpSecretRotation{
		cfg:   cfg,
		users: make(map[string]*otpUserEntry),
	}, nil
}

// Config returns the overlap duration of the manager.
func (r *OtpSecretRotation) Config() OtpConfig {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.cfg
}

// SetNow moves the module clock used for overlap deadlines.
func (r *OtpSecretRotation) SetNow(now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = now
}

// rollbackLocked discards the pending secret and restores the single phase;
// the caller must hold mu and only call it while the phase is overlap.
func (r *OtpSecretRotation) rollbackLocked(entry *otpUserEntry) {
	entry.pending = nil
	entry.deadline = time.Time{}
	entry.phase = PhaseRolledBack
	r.rolledBack++
}

// expireUserLocked performs the one-shot deadline rollback of one user once
// the module clock reaches the overlap deadline.
func (r *OtpSecretRotation) expireUserLocked(entry *otpUserEntry) {
	if entry.phase == PhaseOverlap && !r.now.Before(entry.deadline) {
		r.rollbackLocked(entry)
	}
}

// stateLocked copies the entry into the externally visible RotationState.
func stateLocked(userID string, entry *otpUserEntry) RotationState {
	state := RotationState{
		UserID:            userID,
		Phase:             entry.phase,
		CurrentGeneration: entry.current.Generation,
		CurrentSecretID:   entry.current.SecretID,
		OverlapDeadline:   entry.deadline,
	}
	if entry.pending != nil {
		state.PendingSecretID = entry.pending.SecretID
	}
	return state
}

// Register installs the initial secret of one user.
func (r *OtpSecretRotation) Register(userID string, secret OtpSecret) (RotationState, error) {
	if strings.TrimSpace(userID) == "" || !validOtpSecret(secret) {
		return RotationState{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.users[userID]; exists {
		return RotationState{}, ErrUserExists
	}
	entry := &otpUserEntry{
		phase:   PhaseSingle,
		current: secret,
		used:    make(map[string]bool),
	}
	r.users[userID] = entry
	return stateLocked(userID, entry), nil
}

// BeginRotation stages the next secret generation for one user.
func (r *OtpSecretRotation) BeginRotation(userID string, pending OtpSecret) (RotationState, error) {
	if !validOtpSecret(pending) {
		return RotationState{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.users[userID]
	if !ok {
		return RotationState{}, ErrUserNotFound
	}
	r.expireUserLocked(entry)
	if entry.phase == PhaseOverlap {
		return RotationState{}, ErrRotationInProgress
	}
	if pending.Generation != entry.current.Generation+1 {
		return RotationState{}, ErrInvalidRequest
	}
	staged := pending
	entry.pending = &staged
	entry.deadline = r.now.Add(r.cfg.Overlap)
	entry.phase = PhaseOverlap
	return stateLocked(userID, entry), nil
}

// Confirm promotes the pending secret to the only current secret.
func (r *OtpSecretRotation) Confirm(userID string) (RotationState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.users[userID]
	if !ok {
		return RotationState{}, ErrUserNotFound
	}
	if entry.phase != PhaseOverlap {
		return RotationState{}, ErrNoPendingRotation
	}
	if !r.now.Before(entry.deadline) {
		r.rollbackLocked(entry)
		return RotationState{}, ErrOverlapExpired
	}
	entry.current = *entry.pending
	entry.pending = nil
	entry.deadline = time.Time{}
	entry.phase = PhaseConfirmed
	r.confirmed++
	return stateLocked(userID, entry), nil
}

// Rollback discards the pending secret and keeps the current secret.
func (r *OtpSecretRotation) Rollback(userID string) (RotationState, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.users[userID]
	if !ok {
		return RotationState{}, ErrUserNotFound
	}
	r.expireUserLocked(entry)
	if entry.phase != PhaseOverlap {
		return RotationState{}, ErrNoPendingRotation
	}
	r.rollbackLocked(entry)
	return stateLocked(userID, entry), nil
}

// Authenticate checks one code value at one step against the valid secrets.
func (r *OtpSecretRotation) Authenticate(userID, code string, step int) (AuthResult, error) {
	if strings.TrimSpace(code) == "" || step < 0 {
		return AuthResult{}, ErrInvalidRequest
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.users[userID]
	if !ok {
		return AuthResult{}, ErrUserNotFound
	}
	r.expireUserLocked(entry)

	reject := func(reason string) AuthResult {
		r.rejected++
		return AuthResult{Accepted: false, Reason: reason, Code: code}
	}

	// The used record is shared by both secrets, so a replay is rejected
	// before any table lookup and a concurrent duplicate can never win.
	if entry.used[code] {
		return reject(ReasonCodeReused), nil
	}
	if entry.current.Codes[step] == code {
		entry.used[code] = true
		r.accepted++
		return AuthResult{Accepted: true, UsedGeneration: entry.current.Generation, Code: code}, nil
	}
	if entry.phase == PhaseOverlap && entry.pending != nil && entry.pending.Codes[step] == code {
		entry.used[code] = true
		r.accepted++
		return AuthResult{Accepted: true, UsedGeneration: entry.pending.Generation, Code: code}, nil
	}
	return reject(ReasonCodeMismatch), nil
}

// State returns the rotation state of one user.
func (r *OtpSecretRotation) State(userID string) (RotationState, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.users[userID]
	if !ok {
		return RotationState{}, false
	}
	r.expireUserLocked(entry)
	return stateLocked(userID, entry), true
}

// Stats reports user, rotation and authentication counts.
func (r *OtpSecretRotation) Stats() RotationStats {
	r.mu.Lock()
	defer r.mu.Unlock()
	stats := RotationStats{
		Users:      len(r.users),
		Confirmed:  r.confirmed,
		RolledBack: r.rolledBack,
		Accepted:   r.accepted,
		Rejected:   r.rejected,
	}
	for _, entry := range r.users {
		r.expireUserLocked(entry)
		if entry.phase == PhaseOverlap {
			stats.ActiveRotations++
		}
		stats.UsedCodes += len(entry.used)
	}
	return stats
}

// otpUserSnapshot is the persisted view of one user entry.
type otpUserSnapshot struct {
	Phase    string
	Current  OtpSecret
	Pending  *OtpSecret
	Deadline time.Time
	Used     map[string]bool
}

// otpSnapshot is the persisted view of the whole rotation manager.
type otpSnapshot struct {
	Format     string
	Overlap    time.Duration
	Users      map[string]otpUserSnapshot
	Confirmed  int
	RolledBack int
	Accepted   int
	Rejected   int
}

// Snapshot exports users, secrets, deadlines, used codes and counters.
func (r *OtpSecretRotation) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	snap := otpSnapshot{
		Format:     snapshotFormat,
		Overlap:    r.cfg.Overlap,
		Users:      make(map[string]otpUserSnapshot, len(r.users)),
		Confirmed:  r.confirmed,
		RolledBack: r.rolledBack,
		Accepted:   r.accepted,
		Rejected:   r.rejected,
	}
	for userID, entry := range r.users {
		userSnap := otpUserSnapshot{
			Phase:    entry.phase,
			Current:  entry.current,
			Pending:  entry.pending,
			Deadline: entry.deadline,
			Used:     make(map[string]bool, len(entry.used)),
		}
		for code := range entry.used {
			userSnap.Used[code] = true
		}
		snap.Users[userID] = userSnap
	}
	return json.Marshal(snap)
}

// Restore replaces the whole rotation state from a snapshot.
func (r *OtpSecretRotation) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap otpSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Format != snapshotFormat || snap.Overlap <= 0 ||
		snap.Confirmed < 0 || snap.RolledBack < 0 || snap.Accepted < 0 || snap.Rejected < 0 {
		return ErrBadSnapshot
	}
	users := make(map[string]*otpUserEntry, len(snap.Users))
	for userID, userSnap := range snap.Users {
		if strings.TrimSpace(userID) == "" || !validOtpSecret(userSnap.Current) {
			return ErrBadSnapshot
		}
		entry := &otpUserEntry{
			phase:    userSnap.Phase,
			current:  userSnap.Current,
			pending:  userSnap.Pending,
			deadline: userSnap.Deadline,
			used:     make(map[string]bool, len(userSnap.Used)),
		}
		for code := range userSnap.Used {
			if strings.TrimSpace(code) == "" {
				return ErrBadSnapshot
			}
			entry.used[code] = true
		}
		switch userSnap.Phase {
		case PhaseSingle, PhaseConfirmed, PhaseRolledBack:
			if userSnap.Pending != nil || !userSnap.Deadline.IsZero() {
				return ErrBadSnapshot
			}
		case PhaseOverlap:
			if userSnap.Pending == nil || userSnap.Deadline.IsZero() ||
				!validOtpSecret(*userSnap.Pending) ||
				userSnap.Pending.Generation != userSnap.Current.Generation+1 {
				return ErrBadSnapshot
			}
		default:
			return ErrBadSnapshot
		}
		users[userID] = entry
	}

	r.mu.Lock()
	r.cfg = OtpConfig{Overlap: snap.Overlap}
	r.users = users
	r.confirmed = snap.Confirmed
	r.rolledBack = snap.RolledBack
	r.accepted = snap.Accepted
	r.rejected = snap.Rejected
	r.mu.Unlock()
	return nil
}
