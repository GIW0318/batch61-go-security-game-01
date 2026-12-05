package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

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

const (
	snapshotMagic   = "snmp-usm-arbiter-snapshot"
	snapshotVersion = 1
	digestLabel     = "snmp-usm-localized-v1"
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

// usmUserState holds the localized key material of one user together with its
// current key generation.
type usmUserState struct {
	secret     string
	generation int
}

// usmEngineState is the authoritative state of one registered engine.
type usmEngineState struct {
	boots      int
	engineTime int64
	users      map[string]*usmUserState
}

// SnmpUsmArbiter owns authoritative engine state and localized user keys.
type SnmpUsmArbiter struct {
	cfg     UsmConfig
	mu      sync.Mutex
	engines map[string]*usmEngineState
	stats   UsmStats
}

// snapshotUser is the on-wire representation of one localized user.
type snapshotUser struct {
	Name       string `json:"name"`
	Secret     string `json:"secret"`
	Generation int    `json:"generation"`
}

// snapshotEngine is the on-wire representation of one engine.
type snapshotEngine struct {
	EngineID   string         `json:"engine_id"`
	Boots      int            `json:"boots"`
	EngineTime int64          `json:"engine_time"`
	Users      []snapshotUser `json:"users"`
}

// snapshotData is the versioned envelope used by Snapshot and Restore.
type snapshotData struct {
	Magic   string           `json:"magic"`
	Version int              `json:"version"`
	Engines []snapshotEngine `json:"engines"`
	Stats   UsmStats         `json:"stats"`
}

// NewSnmpUsmArbiter builds an empty arbiter with the given bounds.
func NewSnmpUsmArbiter(cfg UsmConfig) *SnmpUsmArbiter {
	return &SnmpUsmArbiter{
		cfg:     cfg,
		engines: make(map[string]*usmEngineState),
	}
}

// Config returns the bounds the arbiter was built with.
func (a *SnmpUsmArbiter) Config() UsmConfig {
	return a.cfg
}

// RegisterEngine registers one authoritative engine starting at boot count one
// and engine time zero.
func (a *SnmpUsmArbiter) RegisterEngine(engineID string) error {
	if isBlank(engineID) {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, ok := a.engines[engineID]; ok {
		return ErrEngineExists
	}
	a.engines[engineID] = &usmEngineState{
		boots: 1,
		users: make(map[string]*usmUserState),
	}
	a.stats.Engines++
	return nil
}

// AddUser localizes one user for an engine and returns the initial key
// generation.
func (a *SnmpUsmArbiter) AddUser(engineID, user, secret string) (int, error) {
	if isBlank(engineID) || isBlank(user) || isBlank(secret) {
		return 0, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return 0, ErrEngineNotFound
	}
	if _, ok := engine.users[user]; ok {
		return 0, ErrUserExists
	}
	if a.cfg.MaxUsersPerEngine > 0 && len(engine.users) >= a.cfg.MaxUsersPerEngine {
		return 0, ErrUserLimit
	}
	engine.users[user] = &usmUserState{secret: secret, generation: 1}
	a.stats.Users++
	return 1, nil
}

// RotateUserKey advances the localized key generation of one user. The previous
// generation digest stops validating immediately because only the current
// generation is retained.
func (a *SnmpUsmArbiter) RotateUserKey(engineID, user string) (int, error) {
	if isBlank(engineID) || isBlank(user) {
		return 0, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return 0, ErrEngineNotFound
	}
	localized, ok := engine.users[user]
	if !ok {
		return 0, ErrUserNotFound
	}
	localized.generation++
	a.stats.KeyRotations++
	return localized.generation, nil
}

// RestartEngine promotes the boot count, resets the engine time and invalidates
// the previous time window in one atomic step.
func (a *SnmpUsmArbiter) RestartEngine(engineID string) (int, error) {
	if isBlank(engineID) {
		return 0, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return 0, ErrEngineNotFound
	}
	engine.boots++
	engine.engineTime = 0
	return engine.boots, nil
}

// AdvanceEngineTime moves the engine time watermark forward by a positive
// number of seconds.
func (a *SnmpUsmArbiter) AdvanceEngineTime(engineID string, seconds int64) (int64, error) {
	if isBlank(engineID) {
		return 0, ErrInvalidRequest
	}
	if seconds <= 0 {
		return 0, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return 0, ErrEngineNotFound
	}
	engine.engineTime += seconds
	return engine.engineTime, nil
}

// LookupUser returns one localized user of an engine.
func (a *SnmpUsmArbiter) LookupUser(engineID, user string) (UsmUser, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return UsmUser{}, false
	}
	localized, ok := engine.users[user]
	if !ok {
		return UsmUser{}, false
	}
	return UsmUser{
		Name:          user,
		KeyGeneration: localized.generation,
		Active:        true,
	}, true
}

// EngineState returns the current boot count, engine time and user count.
func (a *SnmpUsmArbiter) EngineState(engineID string) (UsmEngine, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return UsmEngine{}, false
	}
	return UsmEngine{
		EngineID:   engineID,
		Boots:      engine.boots,
		EngineTime: engine.engineTime,
		Users:      len(engine.users),
	}, true
}

// LocalizedDigest returns the current localized digest of one user. The digest
// is a pure function of the engine, user, secret and generation, so it is
// deterministic for one generation regardless of call order.
func (a *SnmpUsmArbiter) LocalizedDigest(engineID, user string) (string, error) {
	if isBlank(engineID) || isBlank(user) {
		return "", ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, ok := a.engines[engineID]
	if !ok {
		return "", ErrEngineNotFound
	}
	localized, ok := engine.users[user]
	if !ok {
		return "", ErrUserNotFound
	}
	return computeLocalizedDigest(engineID, user, localized.secret, localized.generation), nil
}

// Authenticate checks one request against the engine boots, engine time window
// and localized digest. Unknown engines and users share one rejection result so
// the caller cannot infer whether a user exists.
func (a *SnmpUsmArbiter) Authenticate(req UsmRequest) error {
	if isBlank(req.EngineID) || isBlank(req.User) {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	engine, engineOK := a.engines[req.EngineID]
	if !engineOK {
		a.stats.Rejected++
		return ErrUsmRejected
	}
	localized, userOK := engine.users[req.User]
	if !userOK {
		a.stats.Rejected++
		return ErrUsmRejected
	}

	if req.Boots != engine.boots {
		a.stats.BootMismatch++
		a.stats.Rejected++
		return ErrBootMismatch
	}

	deviation := req.EngineTime - engine.engineTime
	if deviation < 0 {
		deviation = -deviation
	}
	if deviation > a.cfg.TimeWindow {
		a.stats.TimeRejected++
		a.stats.Rejected++
		return ErrTimeWindow
	}

	if req.Digest != computeLocalizedDigest(req.EngineID, req.User, localized.secret, localized.generation) {
		a.stats.Rejected++
		return ErrUsmRejected
	}

	a.stats.Accepted++
	return nil
}

// Stats reports engines, users and request counters.
func (a *SnmpUsmArbiter) Stats() UsmStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

// Snapshot exports engines, user generations, key material and counters.
func (a *SnmpUsmArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	snap := snapshotData{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Engines: make([]snapshotEngine, 0, len(a.engines)),
		Stats:   a.stats,
	}
	for engineID, engine := range a.engines {
		entry := snapshotEngine{
			EngineID:   engineID,
			Boots:      engine.boots,
			EngineTime: engine.engineTime,
			Users:      make([]snapshotUser, 0, len(engine.users)),
		}
		for user, localized := range engine.users {
			entry.Users = append(entry.Users, snapshotUser{
				Name:       user,
				Secret:     localized.secret,
				Generation: localized.generation,
			})
		}
		snap.Engines = append(snap.Engines, entry)
	}
	return json.Marshal(snap)
}

// Restore replaces the arbiter state from a snapshot. Empty or unrecognized
// payloads are rejected with ErrBadSnapshot and leave the existing state
// untouched.
func (a *SnmpUsmArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	engines := make(map[string]*usmEngineState, len(snap.Engines))
	userCount := 0
	for _, entry := range snap.Engines {
		if isBlank(entry.EngineID) || entry.Boots < 1 {
			return ErrBadSnapshot
		}
		if _, exists := engines[entry.EngineID]; exists {
			return ErrBadSnapshot
		}
		engine := &usmEngineState{
			boots:      entry.Boots,
			engineTime: entry.EngineTime,
			users:      make(map[string]*usmUserState, len(entry.Users)),
		}
		for _, stored := range entry.Users {
			if isBlank(stored.Name) || isBlank(stored.Secret) || stored.Generation < 1 {
				return ErrBadSnapshot
			}
			if _, exists := engine.users[stored.Name]; exists {
				return ErrBadSnapshot
			}
			engine.users[stored.Name] = &usmUserState{
				secret:     stored.Secret,
				generation: stored.Generation,
			}
			userCount++
		}
		engines[entry.EngineID] = engine
	}
	if snap.Stats.Engines != len(engines) || snap.Stats.Users != userCount {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.engines = engines
	a.stats = snap.Stats
	return nil
}

// computeLocalizedDigest derives the digest of the current key generation. It
// depends only on its inputs so identical generations always yield identical
// digests, including across snapshot and restore.
func computeLocalizedDigest(engineID, user, secret string, generation int) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00engine=%s\x00user=%s\x00secret=%s\x00generation=%d",
		digestLabel, engineID, user, secret, generation)
	return hex.EncodeToString(h.Sum(nil))
}

func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}
