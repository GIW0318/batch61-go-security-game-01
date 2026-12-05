package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// Snmpv3UsmWindow owns the authoritative engine record and the user table
// used to judge request freshness.
type Snmpv3UsmWindow struct {
	cfg UsmConfig
	mu  sync.Mutex
}

// NewSnmpv3UsmWindow builds an empty engine with the given window.
func NewSnmpv3UsmWindow(cfg UsmConfig) *Snmpv3UsmWindow {
	return &Snmpv3UsmWindow{cfg: cfg}
}

// Config returns the settings the engine was built with.
func (w *Snmpv3UsmWindow) Config() UsmConfig {
	return w.cfg
}

// StartEngine discovers and configures the authoritative engine identity.
func (w *Snmpv3UsmWindow) StartEngine(engineID string, boots int) error {
	return errNotImplemented
}

// NextBoot advances the boot counter and resets the engine time base.
func (w *Snmpv3UsmWindow) NextBoot(boots int) error {
	return errNotImplemented
}

// Advance moves the logical engine time forward.
func (w *Snmpv3UsmWindow) Advance(seconds uint32) (uint32, error) {
	return 0, errNotImplemented
}

// Engine returns the current authoritative engine record.
func (w *Snmpv3UsmWindow) Engine() EngineRecord {
	return EngineRecord{}
}

// AddUser registers one user under the current engine identity.
func (w *Snmpv3UsmWindow) AddUser(user UsmUser) error {
	return errNotImplemented
}

// RemoveUser removes one user record.
func (w *Snmpv3UsmWindow) RemoveUser(name string) error {
	return errNotImplemented
}

// LookupUser returns one user record by name.
func (w *Snmpv3UsmWindow) LookupUser(name string) (UsmUser, bool) {
	return UsmUser{}, false
}

// Authenticate checks engine identity, boot counter, time window and user
// authentication parameters in that order.
func (w *Snmpv3UsmWindow) Authenticate(req UsmRequest) (UsmResult, error) {
	return UsmResult{}, errNotImplemented
}

// Stats reports engine and authentication counters.
func (w *Snmpv3UsmWindow) Stats() UsmStats {
	return UsmStats{}
}

// Snapshot exports the engine record, users and counters.
func (w *Snmpv3UsmWindow) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the engine state from a snapshot.
func (w *Snmpv3UsmWindow) Restore(data []byte) error {
	return errNotImplemented
}
