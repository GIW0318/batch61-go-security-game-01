package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// OtpSecretRotation owns one current secret and at most one pending secret per
// user, together with the used code values.
type OtpSecretRotation struct {
	cfg OtpConfig
	now time.Time
	mu  sync.Mutex
}

// NewOtpSecretRotation builds a rotation manager with the given overlap.
func NewOtpSecretRotation(cfg OtpConfig) (*OtpSecretRotation, error) {
	return &OtpSecretRotation{cfg: cfg}, nil
}

// Config returns the overlap duration of the manager.
func (r *OtpSecretRotation) Config() OtpConfig {
	return r.cfg
}

// SetNow moves the module clock used for overlap deadlines.
func (r *OtpSecretRotation) SetNow(now time.Time) {
	r.now = now
}

// Register installs the initial secret of one user.
func (r *OtpSecretRotation) Register(userID string, secret OtpSecret) (RotationState, error) {
	return RotationState{}, errNotImplemented
}

// BeginRotation stages the next secret generation for one user.
func (r *OtpSecretRotation) BeginRotation(userID string, pending OtpSecret) (RotationState, error) {
	return RotationState{}, errNotImplemented
}

// Confirm promotes the pending secret to the only current secret.
func (r *OtpSecretRotation) Confirm(userID string) (RotationState, error) {
	return RotationState{}, errNotImplemented
}

// Rollback discards the pending secret and keeps the current secret.
func (r *OtpSecretRotation) Rollback(userID string) (RotationState, error) {
	return RotationState{}, errNotImplemented
}

// Authenticate checks one code value at one step against the valid secrets.
func (r *OtpSecretRotation) Authenticate(userID, code string, step int) (AuthResult, error) {
	return AuthResult{}, errNotImplemented
}

// State returns the rotation state of one user.
func (r *OtpSecretRotation) State(userID string) (RotationState, bool) {
	return RotationState{}, false
}

// Stats reports user, rotation and authentication counts.
func (r *OtpSecretRotation) Stats() RotationStats {
	return RotationStats{}
}

// Snapshot exports users, secrets, deadlines, used codes and counters.
func (r *OtpSecretRotation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole rotation state from a snapshot.
func (r *OtpSecretRotation) Restore(data []byte) error {
	return errNotImplemented
}
