package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Errors reported while maintaining browser session generations and the
// relying-party level handles derived from them.
var (
	ErrInvalidRequest           = errors.New("invalid request")
	ErrRelyingPartyExists       = errors.New("relying party already registered")
	ErrRelyingPartyNotFound     = errors.New("relying party not found")
	ErrRelyingPartyUnknown      = errors.New("relying party unknown")
	ErrSessionExists            = errors.New("session already active")
	ErrNoSession                = errors.New("no active browser session")
	ErrGenerationConflict       = errors.New("session generation conflict")
	ErrHandleUnknown            = errors.New("session state handle unknown")
	ErrHandleNotForRelyingParty = errors.New("session state handle belongs to another relying party")
	ErrBadSnapshot              = errors.New("malformed session state snapshot")
)

// HandleState is the state of one derived session state handle.
type HandleState string

const (
	// HandleValid marks a handle of the current session generation.
	HandleValid HandleState = "valid"
	// HandleChanged marks a handle of an older generation.
	HandleChanged HandleState = "changed"
	// HandleInvalid marks a handle invalidated by logout or party removal.
	HandleInvalid HandleState = "invalid"
)

// PropagatorConfig carries the bound on retained handle records.
type PropagatorConfig struct {
	MaxHandles int
}

// SessionHandle is one relying-party view of a browser session generation.
type SessionHandle struct {
	HandleID       string
	BrowserID      string
	RelyingPartyID string
	Generation     int
	State          HandleState
}

// PropagatorStats reports sessions, relying parties and handle states.
type PropagatorStats struct {
	Sessions       int
	RelyingParties int
	ValidHandles   int
	ChangedHandles int
	InvalidHandles int
	Evicted        int
}

const snapshotFormatVersion = 1

// handleKey is the deterministic identity slot of one derived handle.
type handleKey struct {
	browserID      string
	relyingPartyID string
	generation     int
}

// handleRecord is the retained internal state behind one SessionHandle.
type handleRecord struct {
	HandleID       string      `json:"handle_id"`
	BrowserID      string      `json:"browser_id"`
	RelyingPartyID string      `json:"relying_party_id"`
	Generation     int         `json:"generation"`
	State          HandleState `json:"state"`
}

// snapshotPayload is the full serializable propagator state.
type snapshotPayload struct {
	FormatVersion int            `json:"format_version"`
	MaxHandles    int            `json:"max_handles"`
	Parties       []string       `json:"parties"`
	Generations   map[string]int `json:"generations"`
	Sessions      []string       `json:"sessions"`
	Evicted       int            `json:"evicted"`
	Order         []string       `json:"order"`
	Handles       []handleRecord `json:"handles"`
}

// SessionStatePropagator owns browser session generations, the relying party
// registry and the derived session state handles.
type SessionStatePropagator struct {
	cfg PropagatorConfig
	mu  sync.Mutex

	parties     map[string]struct{}
	generations map[string]int
	sessions    map[string]struct{}

	handles  map[string]*handleRecord
	keyIndex map[handleKey]string
	order    []string

	evicted int
}

// NewSessionStatePropagator builds an empty propagator with the given bound.
func NewSessionStatePropagator(cfg PropagatorConfig) *SessionStatePropagator {
	return &SessionStatePropagator{
		cfg:         cfg,
		parties:     make(map[string]struct{}),
		generations: make(map[string]int),
		sessions:    make(map[string]struct{}),
		handles:     make(map[string]*handleRecord),
		keyIndex:    make(map[handleKey]string),
	}
}

// Config returns the limits the propagator was built with.
func (s *SessionStatePropagator) Config() PropagatorConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func isBlankIdentifier(id string) bool {
	return strings.TrimSpace(id) == ""
}

// deriveHandleID returns the stable identifier for the triple
// (browser, relying party, generation). The same triple always maps to the
// same identifier; changing any component changes the identifier.
func deriveHandleID(browserID, relyingPartyID string, generation int) string {
	material := "gsb/batch61-go-safety-auth-04\x00" +
		browserID + "\x00" +
		relyingPartyID + "\x00" +
		strconv.Itoa(generation)
	sum := sha256.Sum256([]byte(material))
	return "h-" + hex.EncodeToString(sum[:])
}

func (s *SessionStatePropagator) toHandle(record *handleRecord) SessionHandle {
	return SessionHandle{
		HandleID:       record.HandleID,
		BrowserID:      record.BrowserID,
		RelyingPartyID: record.RelyingPartyID,
		Generation:     record.Generation,
		State:          record.State,
	}
}

// evictOldestEnforced drops the oldest issuance records while the retained
// record count exceeds the configured budget. A non-positive MaxHandles means
// no limit. The caller must hold s.mu.
func (s *SessionStatePropagator) evictOldestEnforced() {
	if s.cfg.MaxHandles <= 0 {
		return
	}
	for len(s.order) > s.cfg.MaxHandles {
		oldestID := s.order[0]
		s.order = s.order[1:]

		if record := s.handles[oldestID]; record != nil {
			key := handleKey{
				browserID:      record.BrowserID,
				relyingPartyID: record.RelyingPartyID,
				generation:     record.Generation,
			}
			if s.keyIndex[key] == oldestID {
				delete(s.keyIndex, key)
			}
		}
		delete(s.handles, oldestID)
		s.evicted++
	}
}

// RegisterRelyingParty adds one relying party to the registry.
func (s *SessionStatePropagator) RegisterRelyingParty(rpID string) error {
	if isBlankIdentifier(rpID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.parties[rpID]; exists {
		return ErrRelyingPartyExists
	}
	s.parties[rpID] = struct{}{}
	return nil
}

// RemoveRelyingParty removes one relying party and invalidates its handles.
func (s *SessionStatePropagator) RemoveRelyingParty(rpID string) error {
	if isBlankIdentifier(rpID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.parties[rpID]; !exists {
		return ErrRelyingPartyNotFound
	}
	delete(s.parties, rpID)

	for _, record := range s.handles {
		if record.RelyingPartyID == rpID {
			record.State = HandleInvalid
		}
	}
	return nil
}

// Login starts a new browser session generation and returns it.
func (s *SessionStatePropagator) Login(browserID string) (int, error) {
	if isBlankIdentifier(browserID) {
		return 0, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, active := s.sessions[browserID]; active {
		return 0, ErrSessionExists
	}

	s.generations[browserID]++
	generation := s.generations[browserID]
	s.sessions[browserID] = struct{}{}
	return generation, nil
}

// Logout ends the browser session and invalidates its handles.
func (s *SessionStatePropagator) Logout(browserID string) error {
	if isBlankIdentifier(browserID) {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, active := s.sessions[browserID]; !active {
		return ErrNoSession
	}
	delete(s.sessions, browserID)

	for _, record := range s.handles {
		if record.BrowserID == browserID {
			record.State = HandleInvalid
		}
	}
	return nil
}

// Advance moves a browser generation to the next value when the caller still
// observes the expected generation. The check and increment are atomic under
// the propagator lock, so concurrent advances have exactly one winner.
func (s *SessionStatePropagator) Advance(browserID string, expectedGeneration int) (int, error) {
	if isBlankIdentifier(browserID) {
		return 0, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	current := s.generations[browserID]
	if current != expectedGeneration {
		return 0, ErrGenerationConflict
	}

	next := current + 1
	s.generations[browserID] = next

	for _, record := range s.handles {
		if record.BrowserID == browserID &&
			record.Generation == current &&
			record.State == HandleValid {
			record.State = HandleChanged
		}
	}
	return next, nil
}

// IssueHandle derives one relying-party level handle for the current browser
// session generation.
func (s *SessionStatePropagator) IssueHandle(browserID, rpID string) (SessionHandle, error) {
	if isBlankIdentifier(browserID) || isBlankIdentifier(rpID) {
		return SessionHandle{}, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, registered := s.parties[rpID]; !registered {
		return SessionHandle{}, ErrRelyingPartyUnknown
	}
	if _, active := s.sessions[browserID]; !active {
		return SessionHandle{}, ErrNoSession
	}

	generation := s.generations[browserID]
	key := handleKey{
		browserID:      browserID,
		relyingPartyID: rpID,
		generation:     generation,
	}
	if existingID, ok := s.keyIndex[key]; ok {
		if record := s.handles[existingID]; record != nil {
			return s.toHandle(record), nil
		}
	}

	handleID := deriveHandleID(browserID, rpID, generation)
	record := &handleRecord{
		HandleID:       handleID,
		BrowserID:      browserID,
		RelyingPartyID: rpID,
		Generation:     generation,
		State:          HandleValid,
	}

	s.handles[handleID] = record
	s.keyIndex[key] = handleID
	s.order = append(s.order, handleID)
	s.evictOldestEnforced()

	return s.toHandle(record), nil
}

// LookupHandle returns one handle as seen by the requesting relying party.
func (s *SessionStatePropagator) LookupHandle(rpID, handleID string) (SessionHandle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// An unregistered caller is always reported as an unknown relying party
	// so the response cannot reveal whether the handle exists or its owner.
	if _, registered := s.parties[rpID]; !registered {
		return SessionHandle{}, ErrRelyingPartyUnknown
	}

	record, exists := s.handles[handleID]
	if !exists {
		return SessionHandle{}, ErrHandleUnknown
	}
	if record.RelyingPartyID != rpID {
		return SessionHandle{}, ErrHandleNotForRelyingParty
	}
	return s.toHandle(record), nil
}

// Stats reports sessions, relying parties and handle states.
func (s *SessionStatePropagator) Stats() PropagatorStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := PropagatorStats{
		Sessions:       len(s.sessions),
		RelyingParties: len(s.parties),
		Evicted:        s.evicted,
	}
	for _, record := range s.handles {
		switch record.State {
		case HandleValid:
			stats.ValidHandles++
		case HandleChanged:
			stats.ChangedHandles++
		case HandleInvalid:
			stats.InvalidHandles++
		}
	}
	return stats
}

// Snapshot exports the configuration, generation counters, sessions, relying
// parties and handles.
func (s *SessionStatePropagator) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	payload := snapshotPayload{
		FormatVersion: snapshotFormatVersion,
		MaxHandles:    s.cfg.MaxHandles,
		Parties:       make([]string, 0, len(s.parties)),
		Generations:   make(map[string]int, len(s.generations)),
		Sessions:      make([]string, 0, len(s.sessions)),
		Evicted:       s.evicted,
		Order:         append([]string(nil), s.order...),
		Handles:       make([]handleRecord, 0, len(s.order)),
	}

	for rpID := range s.parties {
		payload.Parties = append(payload.Parties, rpID)
	}
	sort.Strings(payload.Parties)

	for browserID, generation := range s.generations {
		payload.Generations[browserID] = generation
	}

	for browserID := range s.sessions {
		payload.Sessions = append(payload.Sessions, browserID)
	}
	sort.Strings(payload.Sessions)

	for _, handleID := range s.order {
		if record := s.handles[handleID]; record != nil {
			payload.Handles = append(payload.Handles, *record)
		}
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the propagator state from a snapshot. A malformed or
// unrecognized payload leaves the current state untouched.
func (s *SessionStatePropagator) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.FormatVersion != snapshotFormatVersion ||
		payload.MaxHandles < 0 || payload.Evicted < 0 {
		return ErrBadSnapshot
	}

	parties := make(map[string]struct{}, len(payload.Parties))
	for _, rpID := range payload.Parties {
		if isBlankIdentifier(rpID) {
			return ErrBadSnapshot
		}
		if _, duplicate := parties[rpID]; duplicate {
			return ErrBadSnapshot
		}
		parties[rpID] = struct{}{}
	}

	generations := make(map[string]int, len(payload.Generations))
	for browserID, generation := range payload.Generations {
		if isBlankIdentifier(browserID) || generation <= 0 {
			return ErrBadSnapshot
		}
		generations[browserID] = generation
	}

	sessions := make(map[string]struct{}, len(payload.Sessions))
	for _, browserID := range payload.Sessions {
		if isBlankIdentifier(browserID) {
			return ErrBadSnapshot
		}
		if _, duplicate := sessions[browserID]; duplicate {
			return ErrBadSnapshot
		}
		sessions[browserID] = struct{}{}
	}

	handles := make(map[string]*handleRecord, len(payload.Handles))
	keyIndex := make(map[handleKey]string, len(payload.Handles))
	for index := range payload.Handles {
		candidate := payload.Handles[index]
		if candidate.HandleID == "" ||
			isBlankIdentifier(candidate.BrowserID) ||
			isBlankIdentifier(candidate.RelyingPartyID) ||
			candidate.Generation <= 0 {
			return ErrBadSnapshot
		}
		switch candidate.State {
		case HandleValid, HandleChanged, HandleInvalid:
		default:
			return ErrBadSnapshot
		}
		if _, duplicate := handles[candidate.HandleID]; duplicate {
			return ErrBadSnapshot
		}
		record := candidate
		handles[candidate.HandleID] = &record
		keyIndex[handleKey{
			browserID:      candidate.BrowserID,
			relyingPartyID: candidate.RelyingPartyID,
			generation:     candidate.Generation,
		}] = candidate.HandleID
	}

	order := make([]string, 0, len(payload.Order)+len(handles))
	seen := make(map[string]struct{}, len(handles))
	for _, handleID := range payload.Order {
		if _, exists := handles[handleID]; !exists {
			return ErrBadSnapshot
		}
		if _, duplicate := seen[handleID]; duplicate {
			return ErrBadSnapshot
		}
		seen[handleID] = struct{}{}
		order = append(order, handleID)
	}
	for handleID := range handles {
		if _, included := seen[handleID]; !included {
			order = append(order, handleID)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = PropagatorConfig{MaxHandles: payload.MaxHandles}
	s.parties = parties
	s.generations = generations
	s.sessions = sessions
	s.handles = handles
	s.keyIndex = keyIndex
	s.order = order
	s.evicted = payload.Evicted
	return nil
}
