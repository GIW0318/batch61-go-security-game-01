package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while configuring the authoritative engine, registering
// users and checking authentication freshness.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrEngineNotReady      = errors.New("authoritative engine not configured")
	ErrBootsRollback       = errors.New("boot counter rollback")
	ErrUnknownUser         = errors.New("unknown user")
	ErrUserExists          = errors.New("user already exists")
	ErrUserNotFound        = errors.New("user not found")
	ErrUserBudget          = errors.New("user budget exhausted")
	ErrUnsupportedProtocol = errors.New("unsupported protocol")
	ErrEngineMismatch      = errors.New("engine identity mismatch")
	ErrNotFresh            = errors.New("request is not fresh")
	ErrNotInWindow         = errors.New("request time outside the window")
	ErrAuthParamMismatch   = errors.New("authentication parameters mismatch")
	ErrBadSnapshot         = errors.New("malformed engine snapshot")
)

const (
	snapshotMagic   = "gsb/batch61-go-safety-net-02/snmpv3-usm-window"
	snapshotVersion = 1
)

// UsmConfig carries the accepted time window and the user budget. A
// non-positive MaxUsers means no budget.
type UsmConfig struct {
	TimeWindow uint32
	MaxUsers   int
}

// EngineRecord is the authoritative engine identity and logical time.
type EngineRecord struct {
	EngineID   string
	Boots      int
	EngineTime uint32
	Users      int
}

// UsmUser is one user bound to the engine identity at registration time.
type UsmUser struct {
	UserName     string
	EngineID     string
	AuthProtocol string
	PrivProtocol string
}

// UsmRequest is one authentication attempt carrying its own freshness data.
type UsmRequest struct {
	EngineID     string
	Boots        int
	Time         uint32
	UserName     string
	AuthProtocol string
	PrivProtocol string
}

// UsmResult is returned for an accepted request.
type UsmResult struct {
	UserName string
	EngineID string
	Boots    int
	Time     uint32
	Accepted bool
}

// UsmStats reports engine and authentication counters.
type UsmStats struct {
	Users      int
	Checks     int
	Accepted   int
	Rejected   int
	Boots      int
	EngineTime uint32
}

type usmSnapshot struct {
	Magic      string    `json:"magic"`
	Version    int       `json:"version"`
	Started    bool      `json:"started"`
	EngineID   string    `json:"engine_id"`
	Boots      int       `json:"boots"`
	EngineTime uint32    `json:"engine_time"`
	Users      []UsmUser `json:"users"`
	Checks     int       `json:"checks"`
	Accepted   int       `json:"accepted"`
	Rejected   int       `json:"rejected"`
}

// Snmpv3UsmWindow owns the authoritative engine record and the user table
// used to judge request freshness.
type Snmpv3UsmWindow struct {
	cfg UsmConfig
	mu  sync.Mutex

	started    bool
	engineID   string
	boots      int
	engineTime uint32
	users      map[string]UsmUser

	checks   int
	accepted int
	rejected int
}

// NewSnmpv3UsmWindow builds an empty engine with the given window.
func NewSnmpv3UsmWindow(cfg UsmConfig) *Snmpv3UsmWindow {
	return &Snmpv3UsmWindow{
		cfg:   cfg,
		users: make(map[string]UsmUser),
	}
}

// Config returns the settings the engine was built with.
func (w *Snmpv3UsmWindow) Config() UsmConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// StartEngine discovers and configures the authoritative engine identity.
func (w *Snmpv3UsmWindow) StartEngine(engineID string, boots int) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if isBlank(engineID) {
		return ErrInvalidRequest
	}
	if boots < 1 {
		return ErrInvalidRequest
	}

	if !w.started {
		w.started = true
		w.engineID = engineID
		w.boots = boots
		w.engineTime = 0
		if w.users == nil {
			w.users = make(map[string]UsmUser)
		}
		return nil
	}

	if engineID == w.engineID {
		switch {
		case boots == w.boots:
			return nil
		case boots > w.boots:
			w.boots = boots
			w.engineTime = 0
			return nil
		default:
			return ErrBootsRollback
		}
	}

	w.engineID = engineID
	w.boots = boots
	w.engineTime = 0
	return nil
}

// NextBoot advances the boot counter and resets the engine time base.
func (w *Snmpv3UsmWindow) NextBoot(boots int) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.started {
		return ErrEngineNotReady
	}
	if boots <= w.boots {
		return ErrBootsRollback
	}

	w.boots = boots
	w.engineTime = 0
	return nil
}

// Advance moves the logical engine time forward.
func (w *Snmpv3UsmWindow) Advance(seconds uint32) (uint32, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.started {
		return 0, ErrEngineNotReady
	}

	w.engineTime += seconds
	return w.engineTime, nil
}

// Engine returns the current authoritative engine record.
func (w *Snmpv3UsmWindow) Engine() EngineRecord {
	w.mu.Lock()
	defer w.mu.Unlock()

	return EngineRecord{
		EngineID:   w.engineID,
		Boots:      w.boots,
		EngineTime: w.engineTime,
		Users:      len(w.users),
	}
}

// AddUser registers one user under the current engine identity.
func (w *Snmpv3UsmWindow) AddUser(user UsmUser) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !w.started {
		return ErrEngineNotReady
	}
	if isBlank(user.UserName) {
		return ErrInvalidRequest
	}
	if !supportedAuthProtocol(user.AuthProtocol) {
		return ErrUnsupportedProtocol
	}
	if !supportedPrivProtocol(user.PrivProtocol) {
		return ErrUnsupportedProtocol
	}
	if _, exists := w.users[user.UserName]; exists {
		return ErrUserExists
	}
	if w.cfg.MaxUsers > 0 && len(w.users) >= w.cfg.MaxUsers {
		return ErrUserBudget
	}

	user.EngineID = w.engineID
	if w.users == nil {
		w.users = make(map[string]UsmUser)
	}
	w.users[user.UserName] = user
	return nil
}

// RemoveUser removes one user record.
func (w *Snmpv3UsmWindow) RemoveUser(name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, exists := w.users[name]; !exists {
		return ErrUserNotFound
	}
	delete(w.users, name)
	return nil
}

// LookupUser returns one user record by name.
func (w *Snmpv3UsmWindow) LookupUser(name string) (UsmUser, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	user, ok := w.users[name]
	return user, ok
}

// Authenticate checks engine identity, boot counter, time window and user
// authentication parameters in that order.
func (w *Snmpv3UsmWindow) Authenticate(req UsmRequest) (UsmResult, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.checks++
	reject := func(err error) (UsmResult, error) {
		w.rejected++
		return UsmResult{}, err
	}

	user, exists := w.users[req.UserName]
	if !exists {
		return reject(ErrUnknownUser)
	}

	if req.EngineID != w.engineID || user.EngineID != w.engineID {
		return reject(ErrEngineMismatch)
	}

	if req.Boots != w.boots {
		return reject(ErrNotFresh)
	}

	if logicalDistance(req.Time, w.engineTime) >= w.cfg.TimeWindow {
		return reject(ErrNotInWindow)
	}

	if req.AuthProtocol != user.AuthProtocol || req.PrivProtocol != user.PrivProtocol {
		return reject(ErrAuthParamMismatch)
	}

	w.accepted++
	return UsmResult{
		UserName: req.UserName,
		EngineID: req.EngineID,
		Boots:    req.Boots,
		Time:     req.Time,
		Accepted: true,
	}, nil
}

// Stats reports engine and authentication counters.
func (w *Snmpv3UsmWindow) Stats() UsmStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	return UsmStats{
		Users:      len(w.users),
		Checks:     w.checks,
		Accepted:   w.accepted,
		Rejected:   w.rejected,
		Boots:      w.boots,
		EngineTime: w.engineTime,
	}
}

// Snapshot exports the engine record, users and counters.
func (w *Snmpv3UsmWindow) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	users := make([]UsmUser, 0, len(w.users))
	for _, user := range w.users {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool {
		return users[i].UserName < users[j].UserName
	})

	snapshot := usmSnapshot{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		Started:    w.started,
		EngineID:   w.engineID,
		Boots:      w.boots,
		EngineTime: w.engineTime,
		Users:      users,
		Checks:     w.checks,
		Accepted:   w.accepted,
		Rejected:   w.rejected,
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode USM snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the engine state from a snapshot.
func (w *Snmpv3UsmWindow) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot usmSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Checks < 0 || snapshot.Accepted < 0 || snapshot.Rejected < 0 ||
		snapshot.Accepted > snapshot.Checks || snapshot.Rejected > snapshot.Checks {
		return ErrBadSnapshot
	}
	if snapshot.Started {
		if isBlank(snapshot.EngineID) || snapshot.Boots < 1 {
			return ErrBadSnapshot
		}
	}

	users := make(map[string]UsmUser, len(snapshot.Users))
	for _, user := range snapshot.Users {
		if isBlank(user.UserName) || isBlank(user.EngineID) ||
			!supportedAuthProtocol(user.AuthProtocol) ||
			!supportedPrivProtocol(user.PrivProtocol) {
			return ErrBadSnapshot
		}
		if _, duplicate := users[user.UserName]; duplicate {
			return ErrBadSnapshot
		}
		users[user.UserName] = user
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	w.started = snapshot.Started
	w.engineID = snapshot.EngineID
	w.boots = snapshot.Boots
	w.engineTime = snapshot.EngineTime
	w.users = users
	w.checks = snapshot.Checks
	w.accepted = snapshot.Accepted
	w.rejected = snapshot.Rejected
	return nil
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func supportedAuthProtocol(protocol string) bool {
	switch protocol {
	case "MD5", "SHA1", "SHA256":
		return true
	default:
		return false
	}
}

func supportedPrivProtocol(protocol string) bool {
	switch protocol {
	case "NONE", "DES", "AES128":
		return true
	default:
		return false
	}
}

func logicalDistance(left uint32, right uint32) uint32 {
	if left >= right {
		return left - right
	}
	return right - left
}
