package task

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while binding phone numbers and handling one-time codes.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrSessionExists        = errors.New("session already registered")
	ErrSessionUnknown       = errors.New("session not registered")
	ErrSessionMismatch      = errors.New("session belongs to another user")
	ErrConfirmationRequired = errors.New("confirmation required")
	ErrUserUnbound          = errors.New("user has no active binding")
	ErrBindingUnknown       = errors.New("phone is not the active binding")
	ErrCooling              = errors.New("phone is cooling down")
	ErrCodeBudget           = errors.New("active code budget exhausted")
	ErrCodeMismatch         = errors.New("code mismatch")
	ErrCodeUsed             = errors.New("code already used")
	ErrBadSnapshot          = errors.New("malformed phone factor snapshot")
)

// Verdict reasons reported by VerifyCode, AuthenticateWithPhone and
// RequestRecovery.
const (
	ReasonUsable  = "usable"
	ReasonCooling = "cooling"
)

// PhoneFactorConfig carries the cooling window and the active code bound.
type PhoneFactorConfig struct {
	CoolingPeriod  time.Duration
	MaxActiveCodes int
}

// PhoneBinding is one stored phone binding generation.
type PhoneBinding struct {
	UserID       string
	Fingerprint  string
	Generation   int
	BoundAt      time.Time
	CoolingUntil time.Time
	Trusted      bool
	Active       bool
}

// FactorVerdict is the outcome of a phone factor check.
type FactorVerdict struct {
	Usable     bool
	Reason     string
	Generation int
	Priority   int
}

// PhoneStats summarizes the tracked bindings and codes.
type PhoneStats struct {
	Users         int
	Bindings      int
	Cooling       int
	Active        int
	Rebinds       int
	CodesIssued   int
	CodesVerified int
	Rejected      int
}

type phoneUser struct {
	bindings []PhoneBinding
}

type phoneCode struct {
	UserID      string `json:"user_id"`
	Fingerprint string `json:"fingerprint"`
	Generation  int    `json:"generation"`
	Used        bool   `json:"used"`
}

// PhoneFactorCooling stores phone bindings by generation and enforces the
// cooling window on one-time codes.
type PhoneFactorCooling struct {
	cfg PhoneFactorConfig
	now time.Time
	mu  sync.Mutex

	sessions map[string]string
	users    map[string]*phoneUser
	codes    map[string]*phoneCode
	stats    PhoneStats
	codeSeq  uint64
}

// NewPhoneFactorCooling builds an empty store with the given policy.
func NewPhoneFactorCooling(cfg PhoneFactorConfig) *PhoneFactorCooling {
	return &PhoneFactorCooling{
		cfg:      cfg,
		now:      time.Now(),
		sessions: make(map[string]string),
		users:    make(map[string]*phoneUser),
		codes:    make(map[string]*phoneCode),
	}
}

// Config returns the configured cooling policy.
func (p *PhoneFactorCooling) Config() PhoneFactorConfig {
	return p.cfg
}

// SetNow sets the module clock used for binding and cooling records.
func (p *PhoneFactorCooling) SetNow(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

// RegisterSession records one authenticated session for a user.
func (p *PhoneFactorCooling) RegisterSession(userID, sessionID string) error {
	if blank(userID) || blank(sessionID) {
		return ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	if _, exists := p.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	p.sessions[sessionID] = userID
	return nil
}

// Bind starts a new binding generation for a confirmed phone number.
func (p *PhoneFactorCooling) Bind(userID, sessionID, phone string, confirmed, trusted bool) (PhoneBinding, error) {
	if blank(userID) || blank(sessionID) {
		return PhoneBinding{}, ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	owner, ok := p.sessions[sessionID]
	if !ok {
		return PhoneBinding{}, ErrSessionUnknown
	}
	if owner != userID {
		return PhoneBinding{}, ErrSessionMismatch
	}
	if !confirmed {
		return PhoneBinding{}, ErrConfirmationRequired
	}
	if blank(phone) {
		return PhoneBinding{}, ErrInvalidRequest
	}

	fingerprint := phoneFingerprint(phone)
	user := p.users[userID]
	if user != nil {
		if idx := activeBindingIndex(user); idx >= 0 && user.bindings[idx].Fingerprint == fingerprint {
			p.stats.Rejected++
			return PhoneBinding{}, ErrInvalidRequest
		}
	}

	generation := 1
	if user != nil && len(user.bindings) > 0 {
		generation = user.bindings[len(user.bindings)-1].Generation + 1
		p.stats.Rebinds++
		for i := range user.bindings {
			user.bindings[i].Active = false
		}
	} else {
		user = &phoneUser{}
		p.users[userID] = user
	}

	binding := PhoneBinding{
		UserID:       userID,
		Fingerprint:  fingerprint,
		Generation:   generation,
		BoundAt:      p.now,
		CoolingUntil: p.now.Add(p.cfg.CoolingPeriod),
		Trusted:      trusted,
		Active:       true,
	}
	user.bindings = append(user.bindings, binding)
	return binding, nil
}

// RemoveBinding deactivates the current binding without resetting its
// generation.
func (p *PhoneFactorCooling) RemoveBinding(userID string) error {
	if blank(userID) {
		return ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, ok := p.users[userID]
	if !ok {
		return ErrUserUnbound
	}
	idx := activeBindingIndex(user)
	if idx < 0 {
		return ErrUserUnbound
	}
	user.bindings[idx].Active = false
	return nil
}

// IssueCode issues one one-time code for the active binding.
func (p *PhoneFactorCooling) IssueCode(userID, phone string) (string, error) {
	if blank(userID) || blank(phone) {
		return "", ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, idx, err := p.activeBindingLocked(userID)
	if err != nil {
		p.stats.Rejected++
		return "", err
	}
	binding := &user.bindings[idx]
	if phoneFingerprint(phone) != binding.Fingerprint {
		p.stats.Rejected++
		return "", ErrBindingUnknown
	}
	if p.now.Before(binding.CoolingUntil) {
		p.stats.Rejected++
		return "", ErrCooling
	}

	active := p.activeCodeCountLocked(*binding)
	if p.cfg.MaxActiveCodes <= 0 || active >= p.cfg.MaxActiveCodes {
		p.stats.Rejected++
		return "", ErrCodeBudget
	}

	code := p.newCodeLocked()
	p.codes[code] = &phoneCode{
		UserID:      binding.UserID,
		Fingerprint: binding.Fingerprint,
		Generation:  binding.Generation,
	}
	p.stats.CodesIssued++
	return code, nil
}

// VerifyCode verifies and consumes one one-time code.
func (p *PhoneFactorCooling) VerifyCode(userID, phone, code string) (FactorVerdict, error) {
	if blank(userID) || blank(phone) {
		return FactorVerdict{}, ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, idx, err := p.activeBindingLocked(userID)
	if err != nil {
		p.stats.Rejected++
		return FactorVerdict{}, err
	}
	binding := &user.bindings[idx]
	if phoneFingerprint(phone) != binding.Fingerprint {
		p.stats.Rejected++
		return FactorVerdict{}, ErrBindingUnknown
	}
	if p.now.Before(binding.CoolingUntil) {
		p.stats.Rejected++
		return FactorVerdict{}, ErrCooling
	}
	if blank(code) {
		return FactorVerdict{}, ErrInvalidRequest
	}

	stored, ok := p.codes[code]
	if !ok {
		p.stats.Rejected++
		return FactorVerdict{}, ErrCodeMismatch
	}
	if stored.Used {
		p.stats.Rejected++
		return FactorVerdict{}, ErrCodeUsed
	}
	if stored.UserID != binding.UserID || stored.Fingerprint != binding.Fingerprint || stored.Generation != binding.Generation {
		p.stats.Rejected++
		return FactorVerdict{}, ErrCodeMismatch
	}

	stored.Used = true
	p.stats.CodesVerified++
	return FactorVerdict{
		Usable:     true,
		Reason:     ReasonUsable,
		Generation: binding.Generation,
	}, nil
}

// AuthenticateWithPhone checks the binding and cooling window without
// consuming a code.
func (p *PhoneFactorCooling) AuthenticateWithPhone(userID, phone string) (FactorVerdict, error) {
	if blank(userID) || blank(phone) {
		return FactorVerdict{}, ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, idx, err := p.activeBindingLocked(userID)
	if err != nil {
		p.stats.Rejected++
		return FactorVerdict{}, err
	}
	binding := &user.bindings[idx]
	if phoneFingerprint(phone) != binding.Fingerprint {
		p.stats.Rejected++
		return FactorVerdict{}, ErrBindingUnknown
	}
	if p.now.Before(binding.CoolingUntil) {
		p.stats.Rejected++
		return FactorVerdict{
			Usable:     false,
			Reason:     ReasonCooling,
			Generation: binding.Generation,
		}, nil
	}
	return FactorVerdict{
		Usable:     true,
		Reason:     ReasonUsable,
		Generation: binding.Generation,
	}, nil
}

// RequestRecovery checks whether the phone may be used for recovery.
func (p *PhoneFactorCooling) RequestRecovery(userID, phone string) (FactorVerdict, error) {
	if blank(userID) || blank(phone) {
		return FactorVerdict{}, ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, idx, err := p.activeBindingLocked(userID)
	if err != nil {
		p.stats.Rejected++
		return FactorVerdict{}, err
	}
	binding := &user.bindings[idx]
	if phoneFingerprint(phone) != binding.Fingerprint {
		p.stats.Rejected++
		return FactorVerdict{}, ErrBindingUnknown
	}
	if p.now.Before(binding.CoolingUntil) {
		p.stats.Rejected++
		return FactorVerdict{
			Usable:     false,
			Reason:     ReasonCooling,
			Generation: binding.Generation,
		}, nil
	}
	return FactorVerdict{
		Usable:     true,
		Reason:     ReasonUsable,
		Generation: binding.Generation,
		Priority:   recoveryPriority(binding.Trusted),
	}, nil
}

// RecoveryPriority reports the recovery priority after cooling ends.
func (p *PhoneFactorCooling) RecoveryPriority(userID string) int {
	if blank(userID) {
		return 0
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, idx, err := p.activeBindingLocked(userID)
	if err != nil {
		return 0
	}
	binding := &user.bindings[idx]
	if p.now.Before(binding.CoolingUntil) {
		return 0
	}
	return recoveryPriority(binding.Trusted)
}

// Lookup returns the stored binding of one user.
func (p *PhoneFactorCooling) Lookup(userID string) (PhoneBinding, bool) {
	if blank(userID) {
		return PhoneBinding{}, false
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	user, ok := p.users[userID]
	if !ok || len(user.bindings) == 0 {
		return PhoneBinding{}, false
	}
	return user.bindings[len(user.bindings)-1], true
}

// Stats reports bindings, cooling windows and code counters.
func (p *PhoneFactorCooling) Stats() PhoneStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()
	return p.statsLocked()
}

const (
	phoneSnapshotMagic   = "gsb.phone-factor-cooling"
	phoneSnapshotVersion = 1
)

type phoneSnapshotEnvelope struct {
	Magic   string          `json:"magic"`
	Version int             `json:"version"`
	Payload json.RawMessage `json:"payload"`
	Digest  string          `json:"digest"`
}

type phoneSnapshotState struct {
	Sessions map[string]string     `json:"sessions"`
	Users    []phoneSnapshotUser   `json:"users"`
	Codes    map[string]*phoneCode `json:"codes"`
	Stats    PhoneStats            `json:"stats"`
	CodeSeq  uint64                `json:"code_seq,omitempty"`
}

type phoneSnapshotUser struct {
	UserID   string         `json:"user_id"`
	Bindings []PhoneBinding `json:"bindings"`
}

// Snapshot exports bindings, generations, cooling deadlines and codes.
func (p *PhoneFactorCooling) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()

	state := phoneSnapshotState{
		Sessions: make(map[string]string, len(p.sessions)),
		Users:    make([]phoneSnapshotUser, 0, len(p.users)),
		Codes:    make(map[string]*phoneCode, len(p.codes)),
		Stats:    p.statsLocked(),
		CodeSeq:  p.codeSeq,
	}
	for sessionID, userID := range p.sessions {
		state.Sessions[sessionID] = userID
	}

	userIDs := make([]string, 0, len(p.users))
	for userID := range p.users {
		userIDs = append(userIDs, userID)
	}
	sort.Strings(userIDs)
	for _, userID := range userIDs {
		user := p.users[userID]
		bindings := make([]PhoneBinding, len(user.bindings))
		copy(bindings, user.bindings)
		state.Users = append(state.Users, phoneSnapshotUser{
			UserID:   userID,
			Bindings: bindings,
		})
	}

	for code, stored := range p.codes {
		copy := *stored
		state.Codes[code] = &copy
	}

	payload, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(payload)
	envelope := phoneSnapshotEnvelope{
		Magic:   phoneSnapshotMagic,
		Version: phoneSnapshotVersion,
		Payload: payload,
		Digest:  hex.EncodeToString(sum[:]),
	}
	return json.Marshal(envelope)
}

// Restore replaces the store state from a snapshot.
func (p *PhoneFactorCooling) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope phoneSnapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != phoneSnapshotMagic || envelope.Version != phoneSnapshotVersion || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	sum := sha256.Sum256(envelope.Payload)
	if envelope.Digest != hex.EncodeToString(sum[:]) {
		return ErrBadSnapshot
	}

	var state phoneSnapshotState
	if err := json.Unmarshal(envelope.Payload, &state); err != nil {
		return ErrBadSnapshot
	}
	sessions, users, codes, err := validatePhoneSnapshot(state)
	if err != nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.initLocked()
	p.sessions = sessions
	p.users = users
	p.codes = codes
	p.stats = state.Stats
	p.codeSeq = state.CodeSeq
	return nil
}

func validatePhoneSnapshot(state phoneSnapshotState) (map[string]string, map[string]*phoneUser, map[string]*phoneCode, error) {
	sessions := make(map[string]string, len(state.Sessions))
	for sessionID, userID := range state.Sessions {
		if blank(sessionID) || blank(userID) {
			return nil, nil, nil, ErrBadSnapshot
		}
		sessions[sessionID] = userID
	}

	users := make(map[string]*phoneUser, len(state.Users))
	for _, snapshotUser := range state.Users {
		if blank(snapshotUser.UserID) || len(snapshotUser.Bindings) == 0 {
			return nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := users[snapshotUser.UserID]; exists {
			return nil, nil, nil, ErrBadSnapshot
		}

		user := &phoneUser{bindings: make([]PhoneBinding, len(snapshotUser.Bindings))}
		for i, binding := range snapshotUser.Bindings {
			if blank(binding.Fingerprint) || binding.UserID != snapshotUser.UserID {
				return nil, nil, nil, ErrBadSnapshot
			}
			if binding.Generation != i+1 || binding.BoundAt.IsZero() {
				return nil, nil, nil, ErrBadSnapshot
			}
			if binding.Active && i != len(snapshotUser.Bindings)-1 {
				return nil, nil, nil, ErrBadSnapshot
			}
			user.bindings[i] = binding
		}
		users[snapshotUser.UserID] = user
	}

	codes := make(map[string]*phoneCode, len(state.Codes))
	for code, stored := range state.Codes {
		if blank(code) || stored == nil || blank(stored.UserID) || blank(stored.Fingerprint) || stored.Generation < 1 {
			return nil, nil, nil, ErrBadSnapshot
		}
		user, ok := users[stored.UserID]
		if !ok || stored.Generation > len(user.bindings) {
			return nil, nil, nil, ErrBadSnapshot
		}
		if user.bindings[stored.Generation-1].Fingerprint != stored.Fingerprint {
			return nil, nil, nil, ErrBadSnapshot
		}
		copy := *stored
		codes[code] = &copy
	}

	stats := state.Stats
	if stats.Users < 0 || stats.Bindings < 0 || stats.Cooling < 0 || stats.Active < 0 ||
		stats.Rebinds < 0 || stats.CodesIssued < 0 || stats.CodesVerified < 0 || stats.Rejected < 0 {
		return nil, nil, nil, ErrBadSnapshot
	}
	return sessions, users, codes, nil
}

func (p *PhoneFactorCooling) initLocked() {
	if p.sessions == nil {
		p.sessions = make(map[string]string)
	}
	if p.users == nil {
		p.users = make(map[string]*phoneUser)
	}
	if p.codes == nil {
		p.codes = make(map[string]*phoneCode)
	}
}

func (p *PhoneFactorCooling) activeBindingLocked(userID string) (*phoneUser, int, error) {
	user, ok := p.users[userID]
	if !ok {
		return nil, -1, ErrUserUnbound
	}
	idx := activeBindingIndex(user)
	if idx < 0 {
		return nil, -1, ErrUserUnbound
	}
	return user, idx, nil
}

func activeBindingIndex(user *phoneUser) int {
	for i := len(user.bindings) - 1; i >= 0; i-- {
		if user.bindings[i].Active {
			return i
		}
	}
	return -1
}

func (p *PhoneFactorCooling) activeCodeCountLocked(binding PhoneBinding) int {
	count := 0
	for _, stored := range p.codes {
		if stored == nil || stored.Used {
			continue
		}
		if stored.UserID == binding.UserID && stored.Fingerprint == binding.Fingerprint && stored.Generation == binding.Generation {
			count++
		}
	}
	return count
}

func (p *PhoneFactorCooling) newCodeLocked() string {
	for {
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err == nil {
			code := "otp-" + hex.EncodeToString(raw)
			if _, exists := p.codes[code]; !exists {
				return code
			}
			continue
		}
		p.codeSeq++
		code := fmt.Sprintf("otp-%d", p.codeSeq)
		if _, exists := p.codes[code]; !exists {
			return code
		}
	}
}

func (p *PhoneFactorCooling) statsLocked() PhoneStats {
	out := p.stats
	out.Users = len(p.users)
	out.Bindings = 0
	out.Cooling = 0
	out.Active = 0
	for _, user := range p.users {
		out.Bindings += len(user.bindings)
		for i := range user.bindings {
			binding := &user.bindings[i]
			if !binding.Active {
				continue
			}
			out.Active++
			if p.now.Before(binding.CoolingUntil) {
				out.Cooling++
			}
		}
	}
	return out
}

func recoveryPriority(trusted bool) int {
	if trusted {
		return 2
	}
	return 1
}

func phoneFingerprint(phone string) string {
	sum := sha256.Sum256([]byte("phone-factor-cooling:v1:" + strings.TrimSpace(phone)))
	return hex.EncodeToString(sum[:])
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}
