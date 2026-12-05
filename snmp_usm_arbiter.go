package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering engines, localizing users and checking
// authenticated requests.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrEngineExists   = errors.New("engine already exists")
	ErrEngineNotFound = errors.New("engine not found")
	ErrUserExists     = errors.New("user already exists")
	ErrUserLimit      = errors.New("user limit reached")
	ErrUserNotFound   = errors.New("user not found")
	ErrBootMismatch   = errors.New("engine boot count mismatch")
	ErrTimeWindow     = errors.New("engine time outside window")
	ErrUsmRejected    = errors.New("authentication rejected")
	ErrBadSnapshot    = errors.New("malformed usm snapshot")
)

// UsmConfig carries the per-engine user bound and the allowed engine time
// deviation in seconds. A non-positive user bound means no bound.
type UsmConfig struct {
	MaxUsersPerEngine int
	TimeWindow        int64
}

// UsmEngine is the authoritative engine view of one engine.
type UsmEngine struct {
	EngineID   string
	Boots      int
	EngineTime int64
	Users      int
}

// UsmUser is one localized user and its current key generation.
type UsmUser struct {
	Name          string
	KeyGeneration int
	Active        bool
}

// UsmRequest is one authenticated request as received from a peer.
type UsmRequest struct {
	EngineID   string
	User       string
	Boots      int
	EngineTime int64
	Digest     string
}

// UsmStats reports engines, users and request counters.
type UsmStats struct {
	Engines      int
	Users        int
	Accepted     int
	Rejected     int
	BootMismatch int
	TimeRejected int
	KeyRotations int
}

// SnmpUsmArbiter owns authoritative engine state and localized user keys.
type SnmpUsmArbiter struct {
	cfg UsmConfig
	mu  sync.Mutex
}

// NewSnmpUsmArbiter builds an empty arbiter with the given bounds.
func NewSnmpUsmArbiter(cfg UsmConfig) *SnmpUsmArbiter {
	return &SnmpUsmArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *SnmpUsmArbiter) Config() UsmConfig {
	return a.cfg
}

// RegisterEngine registers one authoritative engine starting at boot count one
// and engine time zero.
func (a *SnmpUsmArbiter) RegisterEngine(engineID string) error {
	return errNotImplemented
}

// AddUser localizes one user for an engine and returns the initial key
// generation.
func (a *SnmpUsmArbiter) AddUser(engineID, user, secret string) (int, error) {
	return 0, errNotImplemented
}

// RotateUserKey advances the localized key generation of one user.
func (a *SnmpUsmArbiter) RotateUserKey(engineID, user string) (int, error) {
	return 0, errNotImplemented
}

// RestartEngine promotes the boot count, resets the engine time and invalidates
// the previous time window.
func (a *SnmpUsmArbiter) RestartEngine(engineID string) (int, error) {
	return 0, errNotImplemented
}

// AdvanceEngineTime moves the engine time watermark forward by a positive
// number of seconds.
func (a *SnmpUsmArbiter) AdvanceEngineTime(engineID string, seconds int64) (int64, error) {
	return 0, errNotImplemented
}

// LookupUser returns one localized user of an engine.
func (a *SnmpUsmArbiter) LookupUser(engineID, user string) (UsmUser, bool) {
	return UsmUser{}, false
}

// EngineState returns the current boot count, engine time and user count.
func (a *SnmpUsmArbiter) EngineState(engineID string) (UsmEngine, bool) {
	return UsmEngine{}, false
}

// LocalizedDigest returns the current localized digest of one user.
func (a *SnmpUsmArbiter) LocalizedDigest(engineID, user string) (string, error) {
	return "", errNotImplemented
}

// Authenticate checks one request against the engine boots, engine time window
// and localized digest.
func (a *SnmpUsmArbiter) Authenticate(req UsmRequest) error {
	return errNotImplemented
}

// Stats reports engines, users and request counters.
func (a *SnmpUsmArbiter) Stats() UsmStats {
	return UsmStats{}
}

// Snapshot exports engines, user generations and counters.
func (a *SnmpUsmArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *SnmpUsmArbiter) Restore(data []byte) error {
	return errNotImplemented
}
