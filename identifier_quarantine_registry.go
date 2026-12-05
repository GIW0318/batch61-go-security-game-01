package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while claiming identifiers, quarantining them and releasing
// them for a new generation.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrIdentifierTaken     = errors.New("identifier already owned")
	ErrQuarantined         = errors.New("identifier quarantined")
	ErrNotOwned            = errors.New("identifier not owned")
	ErrQuarantineActive    = errors.New("quarantine still active")
	ErrGenerationStale     = errors.New("credential generation stale")
	ErrRecoveryUnavailable = errors.New("recovery channel unavailable")
	ErrBadSnapshot         = errors.New("malformed identifier snapshot")
)

const (
	stateOwned       = "owned"
	stateQuarantined = "quarantined"
	stateFree        = "free"

	snapshotVersion = 1
)

// QuarantineConfig carries the quarantine duration and the per-identifier
// history bound.
type QuarantineConfig struct {
	QuarantinePeriod time.Duration
	MaxHistory       int
}

// Ownership describes one active or released identifier generation.
type Ownership struct {
	Identifier string
	Holder     string
	Generation int
	GrantedAt  time.Time
}

// RecoveryChannel is the recovery channel of the current owner generation.
type RecoveryChannel struct {
	Identifier string
	Generation int
	Channel    string
}

// IdentifierState is the current record of one login identifier.
type IdentifierState struct {
	Identifier      string
	State           string
	Holder          string
	Generation      int
	QuarantineUntil time.Time
	RecoveryChannel string
	History         []string
}

// RegistryStats reports identifier states and successful recoveries.
type RegistryStats struct {
	Identifiers int
	Owned       int
	Quarantined int
	Available   int
	Recoveries  int
}

type identifierRecord struct {
	identifier         string
	state              string
	holder             string
	generation         int
	grantedAt          time.Time
	quarantineUntil    time.Time
	recoveryChannel    string
	recoveryGeneration int
	history            []string
}

// IdentifierQuarantineRegistry owns identifier ownership generations,
// quarantine deadlines and recovery channels.
type IdentifierQuarantineRegistry struct {
	cfg QuarantineConfig
	now time.Time
	mu  sync.Mutex

	records    map[string]*identifierRecord
	recoveries int
}

// NewIdentifierQuarantineRegistry builds an empty registry with the given
// quarantine policy.
func NewIdentifierQuarantineRegistry(cfg QuarantineConfig) *IdentifierQuarantineRegistry {
	return &IdentifierQuarantineRegistry{
		cfg:     cfg,
		now:     time.Now(),
		records: make(map[string]*identifierRecord),
	}
}

// Config returns the quarantine policy the registry was built with.
func (r *IdentifierQuarantineRegistry) Config() QuarantineConfig {
	return r.cfg
}

// SetNow moves the module clock used for quarantine deadlines.
func (r *IdentifierQuarantineRegistry) SetNow(now time.Time) {
	r.mu.Lock()
	r.now = now
	r.mu.Unlock()
}

// Claim assigns one identifier to a holder when the identifier is free.
func (r *IdentifierQuarantineRegistry) Claim(identifier, holder string) (Ownership, error) {
	identifier, holder, key, err := validateIdentifierHolder(identifier, holder)
	if err != nil {
		return Ownership{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if ok {
		switch rec.state {
		case stateOwned:
			return Ownership{}, ErrIdentifierTaken
		case stateQuarantined:
			return Ownership{}, ErrQuarantined
		case stateFree:
			rec.state = stateOwned
			rec.holder = holder
			rec.grantedAt = r.now
			rec.quarantineUntil = time.Time{}
			rec.recoveryChannel = ""
			rec.recoveryGeneration = 0
			appendHolderHistory(rec, holder, r.cfg.MaxHistory)
			return ownershipOf(rec), nil
		default:
			return Ownership{}, ErrInvalidRequest
		}
	}

	rec = &identifierRecord{
		identifier: identifier,
		state:      stateOwned,
		holder:     holder,
		generation: 1,
		grantedAt:  r.now,
		history:    []string{holder},
	}
	r.records[key] = rec
	return ownershipOf(rec), nil
}

// Disable stops the current owner and starts the identifier quarantine.
func (r *IdentifierQuarantineRegistry) Disable(identifier string) error {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok || rec.state != stateOwned {
		return ErrNotOwned
	}
	rec.state = stateQuarantined
	rec.quarantineUntil = r.now.Add(r.cfg.QuarantinePeriod)
	return nil
}

// ExtendQuarantine moves the quarantine deadline of one identifier.
func (r *IdentifierQuarantineRegistry) ExtendQuarantine(identifier string, until time.Time) error {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok || rec.state != stateQuarantined {
		return ErrNotOwned
	}
	if until.After(rec.quarantineUntil) {
		rec.quarantineUntil = until
	}
	return nil
}

// Release ends an expired quarantine and advances the generation.
func (r *IdentifierQuarantineRegistry) Release(identifier string) (Ownership, error) {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return Ownership{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok || rec.state != stateQuarantined {
		return Ownership{}, ErrNotOwned
	}
	if r.now.Before(rec.quarantineUntil) {
		return Ownership{}, ErrQuarantineActive
	}

	rec.generation++
	rec.state = stateFree
	rec.holder = ""
	rec.grantedAt = r.now
	rec.quarantineUntil = time.Time{}
	rec.recoveryChannel = ""
	rec.recoveryGeneration = 0
	return Ownership{
		Identifier: rec.identifier,
		Generation: rec.generation,
		GrantedAt:  rec.grantedAt,
	}, nil
}

// Authenticate checks that a credential generation matches the current owner.
func (r *IdentifierQuarantineRegistry) Authenticate(identifier string, generation int) error {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return err
	}
	if generation <= 0 {
		return ErrInvalidRequest
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok {
		return ErrNotOwned
	}
	switch rec.state {
	case stateQuarantined:
		return ErrQuarantined
	case stateFree:
		return ErrNotOwned
	case stateOwned:
		if generation != rec.generation {
			return ErrGenerationStale
		}
		return nil
	default:
		return ErrNotOwned
	}
}

// BindRecovery binds a recovery channel to the current owner generation.
func (r *IdentifierQuarantineRegistry) BindRecovery(identifier, holder, channel string) error {
	identifier, holder, key, err := validateIdentifierHolder(identifier, holder)
	if err != nil {
		return err
	}
	channel = strings.TrimSpace(channel)

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok || rec.state != stateOwned || rec.holder != holder {
		return ErrNotOwned
	}
	if channel == "" {
		return ErrInvalidRequest
	}
	rec.recoveryChannel = channel
	rec.recoveryGeneration = rec.generation
	return nil
}

// Recover returns the recovery channel of the current owner generation.
func (r *IdentifierQuarantineRegistry) Recover(identifier string) (RecoveryChannel, error) {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return RecoveryChannel{}, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok {
		return RecoveryChannel{}, ErrNotOwned
	}
	switch rec.state {
	case stateQuarantined:
		return RecoveryChannel{}, ErrQuarantined
	case stateFree:
		return RecoveryChannel{}, ErrNotOwned
	case stateOwned:
		if rec.recoveryChannel == "" || rec.recoveryGeneration != rec.generation {
			return RecoveryChannel{}, ErrRecoveryUnavailable
		}
		r.recoveries++
		return RecoveryChannel{
			Identifier: rec.identifier,
			Generation: rec.generation,
			Channel:    rec.recoveryChannel,
		}, nil
	default:
		return RecoveryChannel{}, ErrNotOwned
	}
}

// State returns the current record of one identifier.
func (r *IdentifierQuarantineRegistry) State(identifier string) (IdentifierState, bool) {
	key, err := validateIdentifier(identifier)
	if err != nil {
		return IdentifierState{}, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rec, ok := r.records[key]
	if !ok {
		return IdentifierState{}, false
	}
	return IdentifierState{
		Identifier:      rec.identifier,
		State:           rec.state,
		Holder:          rec.holder,
		Generation:      rec.generation,
		QuarantineUntil: rec.quarantineUntil,
		RecoveryChannel: rec.recoveryChannel,
		History:         append([]string(nil), rec.history...),
	}, true
}

// Stats reports identifier states and recovery counters.
func (r *IdentifierQuarantineRegistry) Stats() RegistryStats {
	r.mu.Lock()
	defer r.mu.Unlock()

	stats := RegistryStats{
		Identifiers: len(r.records),
		Recoveries:  r.recoveries,
	}
	for _, rec := range r.records {
		switch rec.state {
		case stateOwned:
			stats.Owned++
		case stateQuarantined:
			stats.Quarantined++
		case stateFree:
			stats.Available++
		}
	}
	return stats
}

type snapshotRecord struct {
	Identifier         string    `json:"identifier"`
	State              string    `json:"state"`
	Holder             string    `json:"holder"`
	Generation         int       `json:"generation"`
	GrantedAt          time.Time `json:"granted_at"`
	QuarantineUntil    time.Time `json:"quarantine_until"`
	RecoveryChannel    string    `json:"recovery_channel"`
	RecoveryGeneration int       `json:"recovery_generation"`
	History            []string  `json:"history"`
}

type registrySnapshot struct {
	Version    int               `json:"version"`
	Now        *time.Time        `json:"now"`
	Records    *[]snapshotRecord `json:"records"`
	Recoveries *int              `json:"recoveries"`
}

// Snapshot exports ownership generations, quarantine records and recovery
// channels.
func (r *IdentifierQuarantineRegistry) Snapshot() ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	records := make([]snapshotRecord, 0, len(r.records))
	keys := make([]string, 0, len(r.records))
	for key := range r.records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		rec := r.records[key]
		records = append(records, snapshotRecord{
			Identifier:         rec.identifier,
			State:              rec.state,
			Holder:             rec.holder,
			Generation:         rec.generation,
			GrantedAt:          rec.grantedAt,
			QuarantineUntil:    rec.quarantineUntil,
			RecoveryChannel:    rec.recoveryChannel,
			RecoveryGeneration: rec.recoveryGeneration,
			History:            append([]string(nil), rec.history...),
		})
	}

	now := r.now
	recoveries := r.recoveries
	data, err := json.Marshal(registrySnapshot{
		Version:    snapshotVersion,
		Now:        &now,
		Records:    &records,
		Recoveries: &recoveries,
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot identifier registry: %w", err)
	}
	return data, nil
}

// Restore replaces the whole registry state from a snapshot.
func (r *IdentifierQuarantineRegistry) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snap registrySnapshot
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&snap); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.Now == nil || snap.Records == nil || snap.Recoveries == nil {
		return ErrBadSnapshot
	}
	if *snap.Recoveries < 0 {
		return ErrBadSnapshot
	}

	records, err := restoreRecords(*snap.Records)
	if err != nil {
		return err
	}

	r.mu.Lock()
	r.records = records
	r.recoveries = *snap.Recoveries
	r.now = *snap.Now
	r.mu.Unlock()
	return nil
}

func restoreRecords(input []snapshotRecord) (map[string]*identifierRecord, error) {
	records := make(map[string]*identifierRecord, len(input))
	for _, src := range input {
		identifier := strings.TrimSpace(src.Identifier)
		if identifier == "" {
			return nil, ErrBadSnapshot
		}
		key := normalizeIdentifier(identifier)
		if _, duplicate := records[key]; duplicate {
			return nil, ErrBadSnapshot
		}
		if src.Generation <= 0 {
			return nil, ErrBadSnapshot
		}

		history := append([]string(nil), src.History...)
		if len(history) == 0 {
			return nil, ErrBadSnapshot
		}
		for _, holder := range history {
			if strings.TrimSpace(holder) == "" {
				return nil, ErrBadSnapshot
			}
		}

		switch src.State {
		case stateOwned:
			if strings.TrimSpace(src.Holder) == "" || history[len(history)-1] != src.Holder {
				return nil, ErrBadSnapshot
			}
			if !src.QuarantineUntil.IsZero() {
				return nil, ErrBadSnapshot
			}
		case stateQuarantined:
			if strings.TrimSpace(src.Holder) == "" || history[len(history)-1] != src.Holder {
				return nil, ErrBadSnapshot
			}
			if src.QuarantineUntil.IsZero() {
				return nil, ErrBadSnapshot
			}
		case stateFree:
			if src.Holder != "" || !src.QuarantineUntil.IsZero() {
				return nil, ErrBadSnapshot
			}
		default:
			return nil, ErrBadSnapshot
		}

		if src.RecoveryChannel == "" {
			if src.RecoveryGeneration != 0 {
				return nil, ErrBadSnapshot
			}
		} else {
			if src.State == stateFree || src.RecoveryGeneration != src.Generation {
				return nil, ErrBadSnapshot
			}
		}

		records[key] = &identifierRecord{
			identifier:         identifier,
			state:              src.State,
			holder:             src.Holder,
			generation:         src.Generation,
			grantedAt:          src.GrantedAt,
			quarantineUntil:    src.QuarantineUntil,
			recoveryChannel:    src.RecoveryChannel,
			recoveryGeneration: src.RecoveryGeneration,
			history:            history,
		}
	}
	return records, nil
}

func validateIdentifier(identifier string) (string, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return "", ErrInvalidRequest
	}
	return normalizeIdentifier(identifier), nil
}

func validateIdentifierHolder(identifier, holder string) (string, string, string, error) {
	identifier = strings.TrimSpace(identifier)
	holder = strings.TrimSpace(holder)
	if identifier == "" || holder == "" {
		return "", "", "", ErrInvalidRequest
	}
	return identifier, holder, normalizeIdentifier(identifier), nil
}

func normalizeIdentifier(identifier string) string {
	var b strings.Builder
	b.Grow(len(identifier))
	for _, r := range identifier {
		switch {
		case r >= '\uFF01' && r <= '\uFF5E':
			r -= 0xFEE0
		case r == '\u3000':
			r = ' '
		}
		b.WriteRune(r)
	}
	return strings.ToLower(strings.TrimSpace(b.String()))
}

func appendHolderHistory(rec *identifierRecord, holder string, maxHistory int) {
	rec.history = append(rec.history, holder)
	if maxHistory > 0 && len(rec.history) > maxHistory {
		rec.history = append([]string(nil), rec.history[len(rec.history)-maxHistory:]...)
	}
}

func ownershipOf(rec *identifierRecord) Ownership {
	return Ownership{
		Identifier: rec.identifier,
		Holder:     rec.holder,
		Generation: rec.generation,
		GrantedAt:  rec.grantedAt,
	}
}
