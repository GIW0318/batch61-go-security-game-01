package task

import (
	"encoding/json"
	"errors"
	"sync"
	"time"
)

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

const (
	snapshotMagic   = "credential-drop-sequencer-v1"
	snapshotVersion = 1

	actionClearSupplementary = "clear-supplementary"
	actionSwitchGroup        = "switch-group"
	actionSwitchUser         = "switch-user"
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
	cfg          DropConfig
	now          time.Time
	mu           sync.Mutex
	started      bool
	step         DropStep
	uid          int
	gid          int
	groups       []int
	savedUID     int
	irreversible bool
	steps        int
	rejected     int
	events       []DropEvent
}

// dropSnapshot is the versioned, portable representation of sequencer state.
type dropSnapshot struct {
	Magic        string      `json:"magic"`
	Version      int         `json:"version"`
	Started      bool        `json:"started"`
	Step         DropStep    `json:"step"`
	UID          int         `json:"uid"`
	GID          int         `json:"gid"`
	Groups       []int       `json:"groups"`
	SavedUID     int         `json:"saved_uid"`
	Irreversible bool        `json:"irreversible"`
	Steps        int         `json:"steps"`
	Rejected     int         `json:"rejected"`
	Events       []DropEvent `json:"events"`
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

// hasDuplicateGroup reports whether groups carry the same identifier twice.
func hasDuplicateGroup(groups []int) bool {
	seen := make(map[int]struct{}, len(groups))
	for _, group := range groups {
		if _, ok := seen[group]; ok {
			return true
		}
		seen[group] = struct{}{}
	}
	return false
}

// record appends one audit record using the module clock. Callers hold mu.
func (s *CredentialDropSequencer) record(action string, accepted bool) {
	s.events = append(s.events, DropEvent{
		Seq:      len(s.events) + 1,
		Action:   action,
		Accepted: accepted,
		At:       s.now,
	})
	if !accepted {
		s.rejected++
	}
}

// reject records an rejected attempt and returns the given error. Callers hold mu.
func (s *CredentialDropSequencer) reject(action string, err error) (DropProgress, error) {
	s.record(action, false)
	return DropProgress{}, err
}

// progress snapshots the identifiers for an accepted step. Callers hold mu.
func (s *CredentialDropSequencer) progress(step DropStep, truncated int) DropProgress {
	return DropProgress{
		Step:         step,
		UID:          s.uid,
		GID:          s.gid,
		Irreversible: s.irreversible,
		Truncated:    truncated,
	}
}

// Start records the initial privileged credential set.
func (s *CredentialDropSequencer) Start(uid, gid int, groups []int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return ErrInvalidState
	}
	if uid != 0 {
		return ErrPrivilegeMissing
	}
	if gid < 0 {
		return ErrInvalidRequest
	}
	if hasDuplicateGroup(groups) {
		return ErrInvalidRequest
	}
	s.started = true
	s.step = StepInitial
	s.uid = uid
	s.gid = gid
	s.groups = append([]int(nil), groups...)
	s.savedUID = 0
	s.irreversible = false
	s.steps = 0
	s.rejected = 0
	s.events = nil
	return nil
}

// ClearSupplementary clears the supplementary group set.
func (s *CredentialDropSequencer) ClearSupplementary(groups []int) (DropProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.irreversible {
		return s.reject(actionClearSupplementary, ErrIrreversible)
	}
	if s.step != StepInitial {
		return s.reject(actionClearSupplementary, ErrOutOfOrder)
	}
	if hasDuplicateGroup(groups) {
		return s.reject(actionClearSupplementary, ErrInvalidRequest)
	}
	kept := append([]int(nil), groups...)
	truncated := 0
	if s.cfg.MaxGroups > 0 && len(kept) > s.cfg.MaxGroups {
		truncated = len(kept) - s.cfg.MaxGroups
		kept = kept[:s.cfg.MaxGroups]
	}
	s.groups = kept
	s.step = StepGroupsCleared
	s.steps++
	s.record(actionClearSupplementary, true)
	return s.progress(StepGroupsCleared, truncated), nil
}

// SwitchGroup switches the primary group identifier.
func (s *CredentialDropSequencer) SwitchGroup(gid int) (DropProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.irreversible {
		return s.reject(actionSwitchGroup, ErrIrreversible)
	}
	if s.step == StepGroupDropped {
		return s.reject(actionSwitchGroup, ErrAlreadyDropped)
	}
	if s.step != StepGroupsCleared {
		return s.reject(actionSwitchGroup, ErrOutOfOrder)
	}
	if gid <= 0 {
		return s.reject(actionSwitchGroup, ErrInvalidRequest)
	}
	s.gid = gid
	s.step = StepGroupDropped
	s.steps++
	s.record(actionSwitchGroup, true)
	return s.progress(StepGroupDropped, 0), nil
}

// SwitchUser switches the user identifier and marks the drop irreversible.
func (s *CredentialDropSequencer) SwitchUser(uid int) (DropProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.irreversible {
		return s.reject(actionSwitchUser, ErrIrreversible)
	}
	if s.step != StepGroupDropped {
		return s.reject(actionSwitchUser, ErrOutOfOrder)
	}
	if uid <= 0 {
		return s.reject(actionSwitchUser, ErrInvalidRequest)
	}
	s.uid = uid
	s.savedUID = uid
	s.step = StepUserDropped
	s.irreversible = true
	s.steps++
	s.record(actionSwitchUser, true)
	return s.progress(StepUserDropped, 0), nil
}

// RestoreUser requests a return to the zero user identifier.
func (s *CredentialDropSequencer) RestoreUser(uid int) (DropProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.irreversible {
		return DropProgress{}, ErrIrreversible
	}
	if uid <= 0 {
		return DropProgress{}, ErrInvalidRequest
	}
	return DropProgress{}, ErrInvalidState
}

// State returns the current credential and sequence state.
func (s *CredentialDropSequencer) State() DropState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return DropState{
		Step:          s.step,
		UID:           s.uid,
		GID:           s.gid,
		Supplementary: len(s.groups),
		SavedUID:      s.savedUID,
		Irreversible:  s.irreversible,
	}
}

// AuditLog returns audit records in sequence order.
func (s *CredentialDropSequencer) AuditLog() []DropEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]DropEvent(nil), s.events...)
}

// Stats reports step progress, rejections and audit records.
func (s *CredentialDropSequencer) Stats() DropStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return DropStats{
		Steps:        s.steps,
		Rejected:     s.rejected,
		AuditEvents:  len(s.events),
		Irreversible: s.irreversible,
	}
}

// Snapshot exports the credential set, step state and audit records.
func (s *CredentialDropSequencer) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := dropSnapshot{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Started:      s.started,
		Step:         s.step,
		UID:          s.uid,
		GID:          s.gid,
		Groups:       append([]int(nil), s.groups...),
		SavedUID:     s.savedUID,
		Irreversible: s.irreversible,
		Steps:        s.steps,
		Rejected:     s.rejected,
		Events:       append([]DropEvent(nil), s.events...),
	}
	return json.Marshal(payload)
}

// Restore replaces the whole sequencer state from a snapshot.
func (s *CredentialDropSequencer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload dropSnapshot
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := payload.validate(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	groups := append([]int(nil), payload.Groups...)
	events := append([]DropEvent(nil), payload.Events...)
	s.started = payload.Started
	s.step = payload.Step
	s.uid = payload.UID
	s.gid = payload.GID
	s.groups = groups
	s.savedUID = payload.SavedUID
	s.irreversible = payload.Irreversible
	s.steps = payload.Steps
	s.rejected = payload.Rejected
	s.events = events
	return nil
}

// validate checks the structural invariants of a decoded snapshot without
// touching any live sequencer state.
func (d dropSnapshot) validate() error {
	if d.Magic != snapshotMagic || d.Version != snapshotVersion || !d.Started {
		return ErrBadSnapshot
	}
	switch d.Step {
	case StepInitial:
		if d.Irreversible || d.UID != 0 || d.SavedUID != 0 {
			return ErrBadSnapshot
		}
	case StepGroupsCleared:
		if d.Irreversible || d.UID != 0 || d.SavedUID != 0 {
			return ErrBadSnapshot
		}
	case StepGroupDropped:
		if d.Irreversible || d.UID != 0 || d.SavedUID != 0 || d.GID <= 0 {
			return ErrBadSnapshot
		}
	case StepUserDropped:
		if !d.Irreversible || d.UID <= 0 || d.SavedUID <= 0 || d.UID != d.SavedUID {
			return ErrBadSnapshot
		}
	default:
		return ErrBadSnapshot
	}
	if d.Steps != stepOrdinal(d.Step) || d.Rejected < 0 {
		return ErrBadSnapshot
	}
	rejected := 0
	for index, event := range d.Events {
		if event.Seq != index+1 {
			return ErrBadSnapshot
		}
		if !event.Accepted {
			rejected++
		}
	}
	if rejected != d.Rejected {
		return ErrBadSnapshot
	}
	return nil
}

// stepOrdinal maps a step to its position in the fixed drop sequence.
func stepOrdinal(step DropStep) int {
	switch step {
	case StepInitial:
		return 0
	case StepGroupsCleared:
		return 1
	case StepGroupDropped:
		return 2
	case StepUserDropped:
		return 3
	default:
		return -1
	}
}
