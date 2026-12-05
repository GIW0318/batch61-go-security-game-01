package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while advancing a credential drop sequence.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrInvalidState     = errors.New("invalid sequencer state")
	ErrPrivilegeMissing = errors.New("required privilege is missing")
	ErrOutOfOrder       = errors.New("credential drop step is out of order")
	ErrAlreadyDropped   = errors.New("credential step already completed")
	ErrIrreversible     = errors.New("credential drop is irreversible")
	ErrBadSnapshot      = errors.New("malformed credential snapshot")
)

// DropStep names one position in the ordered credential drop sequence.
type DropStep string

// Ordered credential drop steps.
const (
	StepInitial       DropStep = "initial"
	StepGroupsCleared DropStep = "groups-cleared"
	StepGroupDropped  DropStep = "group-dropped"
	StepUserDropped   DropStep = "user-dropped"
)

// DropConfig carries the bound on supplementary groups kept by one drop.
// A non-positive value means no bound.
type DropConfig struct {
	MaxGroups int
}

// DropState reports the current credential set and sequence position.
type DropState struct {
	Step          DropStep
	UID           int
	GID           int
	Supplementary int
	SavedUID      int
	Irreversible  bool
}

// DropProgress is returned by every accepted step.
type DropProgress struct {
	Step         DropStep
	UID          int
	GID          int
	Irreversible bool
	Truncated    int
}

// DropEvent is one audit record for an accepted or rejected step.
type DropEvent struct {
	Seq      int
	Action   string
	Accepted bool
	At       time.Time
}

// DropStats reports completed steps, rejections and audit records.
type DropStats struct {
	Steps        int
	Rejected     int
	AuditEvents  int
	Irreversible bool
}

// CredentialDropSequencer owns the ordered privilege drop state of one
// process credential set.
type CredentialDropSequencer struct {
	cfg DropConfig
	now time.Time
	mu  sync.Mutex
}

// NewCredentialDropSequencer builds an empty sequencer with the given bound.
func NewCredentialDropSequencer(cfg DropConfig) *CredentialDropSequencer {
	return &CredentialDropSequencer{cfg: cfg}
}

// Config returns the limits the sequencer was built with.
func (s *CredentialDropSequencer) Config() DropConfig {
	return s.cfg
}

// SetNow moves the module clock used for audit records.
func (s *CredentialDropSequencer) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// Start records the initial privileged credential set.
func (s *CredentialDropSequencer) Start(uid, gid int, groups []int) error {
	return errNotImplemented
}

// ClearSupplementary clears the supplementary group set.
func (s *CredentialDropSequencer) ClearSupplementary(groups []int) (DropProgress, error) {
	return DropProgress{}, errNotImplemented
}

// SwitchGroup switches the primary group identifier.
func (s *CredentialDropSequencer) SwitchGroup(gid int) (DropProgress, error) {
	return DropProgress{}, errNotImplemented
}

// SwitchUser switches the user identifier and marks the drop irreversible.
func (s *CredentialDropSequencer) SwitchUser(uid int) (DropProgress, error) {
	return DropProgress{}, errNotImplemented
}

// RestoreUser requests a return to the zero user identifier.
func (s *CredentialDropSequencer) RestoreUser(uid int) (DropProgress, error) {
	return DropProgress{}, errNotImplemented
}

// State returns the current credential and sequence state.
func (s *CredentialDropSequencer) State() DropState {
	return DropState{}
}

// AuditLog returns audit records in sequence order.
func (s *CredentialDropSequencer) AuditLog() []DropEvent {
	return nil
}

// Stats reports step progress, rejections and audit records.
func (s *CredentialDropSequencer) Stats() DropStats {
	return DropStats{}
}

// Snapshot exports the credential set, step state and audit records.
func (s *CredentialDropSequencer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *CredentialDropSequencer) Restore(data []byte) error {
	return errNotImplemented
}
