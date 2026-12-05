package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while forming the link security association, electing the
// key server and verifying protected frames.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrParticipantExists   = errors.New("participant already joined")
	ErrParticipantNotFound = errors.New("participant not found")
	ErrParticipantOffline  = errors.New("participant offline")
	ErrParticipantBudget   = errors.New("participant budget exhausted")
	ErrCakMismatch         = errors.New("connectivity association key mismatch")
	ErrNoParticipants      = errors.New("no online participants")
	ErrNotKeyServer        = errors.New("participant is not the key server")
	ErrNoSessionKey        = errors.New("no session key")
	ErrKeyUnknown          = errors.New("unknown session key generation")
	ErrKeyExpired          = errors.New("session key generation expired")
	ErrReplay              = errors.New("frame outside the sequence window")
	ErrBadSnapshot         = errors.New("malformed link security snapshot")
)

// MacsecConfig carries the participant budget, the replay window size and the
// overlap granted to a retiring session key.
type MacsecConfig struct {
	MaxParticipants int
	SequenceWindow  uint32
	OverlapTicks    int
}

// Participant is one member of the link security association.
type Participant struct {
	ParticipantID string
	CAKID         string
	Online        bool
}

// SessionKey is one generation of the group session key.
type SessionKey struct {
	Generation int
	KeyID      string
	KeyServer  string
	Active     bool
}

// VerifyResult describes one accepted protected frame.
type VerifyResult struct {
	ParticipantID string
	Generation    int
	Sequence      uint32
	Accepted      bool
}

// MacsecStats reports participant, key generation and frame counters.
type MacsecStats struct {
	Participants int
	Online       int
	Generation   int
	KeyServer    string
	Accepted     int
	Rejected     int
	Rotations    int
}

type sequenceWindow struct {
	hasMax bool
	max    uint32
	seen   map[uint32]struct{}
}

func (w *sequenceWindow) accept(seq uint32, size uint32) bool {
	if w.seen == nil {
		w.seen = make(map[uint32]struct{})
	}
	if _, ok := w.seen[seq]; ok {
		return false
	}
	if w.hasMax && seq < w.max && w.max-seq >= size {
		return false
	}
	w.seen[seq] = struct{}{}
	if !w.hasMax || seq > w.max {
		w.max = seq
		w.hasMax = true
		w.prune(size)
	}
	return true
}

func (w *sequenceWindow) prune(size uint32) {
	if !w.hasMax {
		return
	}
	for seq := range w.seen {
		if seq < w.max && w.max-seq >= size {
			delete(w.seen, seq)
		}
	}
}

type keyState struct {
	key       SessionKey
	retired   bool
	retireAt  int
	seqWindow sequenceWindow
}

// MacsecKeyAgreement owns the participant set, the elected key server, the
// session key generations and the per-generation sequence windows.
type MacsecKeyAgreement struct {
	mu sync.Mutex

	cfg          MacsecConfig
	participants map[string]Participant
	cakID        string
	keyServer    string

	generation int
	keys       map[int]*keyState
	clock      int

	accepted  int
	rejected  int
	rotations int
}

// NewMacsecKeyAgreement builds an empty link security association.
func NewMacsecKeyAgreement(cfg MacsecConfig) *MacsecKeyAgreement {
	return &MacsecKeyAgreement{
		cfg:          cfg,
		participants: make(map[string]Participant),
		keys:         make(map[int]*keyState),
	}
}

func (m *MacsecKeyAgreement) initLocked() {
	if m.participants == nil {
		m.participants = make(map[string]Participant)
	}
	if m.keys == nil {
		m.keys = make(map[int]*keyState)
	}
}

// Config returns the settings the association was built with.
func (m *MacsecKeyAgreement) Config() MacsecConfig {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg
}

// Join adds one participant to the connectivity association.
func (m *MacsecKeyAgreement) Join(participantID, cakID string) error {
	if strings.TrimSpace(participantID) == "" || strings.TrimSpace(cakID) == "" {
		return ErrInvalidRequest
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	if _, ok := m.participants[participantID]; ok {
		return ErrParticipantExists
	}
	if m.cakID != "" && m.cakID != cakID {
		return ErrCakMismatch
	}
	if m.cfg.MaxParticipants > 0 && len(m.participants) >= m.cfg.MaxParticipants {
		return ErrParticipantBudget
	}

	if m.cakID == "" {
		m.cakID = cakID
	}
	m.participants[participantID] = Participant{
		ParticipantID: participantID,
		CAKID:         cakID,
		Online:        true,
	}
	m.keyServer = m.electedServerLocked()
	return nil
}

// Leave takes one participant offline. Repeated leave is accepted.
func (m *MacsecKeyAgreement) Leave(participantID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	participant, ok := m.participants[participantID]
	if !ok {
		return ErrParticipantNotFound
	}
	if !participant.Online {
		return nil
	}
	participant.Online = false
	m.participants[participantID] = participant
	m.keyServer = m.electedServerLocked()
	return nil
}

func (m *MacsecKeyAgreement) electedServerLocked() string {
	server := ""
	for id, participant := range m.participants {
		if !participant.Online {
			continue
		}
		if server == "" || id < server {
			server = id
		}
	}
	return server
}

// ElectKeyServer returns the unique elected key server.
func (m *MacsecKeyAgreement) ElectKeyServer() (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	server := m.electedServerLocked()
	if server == "" {
		m.keyServer = ""
		return "", ErrNoParticipants
	}
	m.keyServer = server
	return server, nil
}

// DistributeSessionKey starts the next session key generation.
func (m *MacsecKeyAgreement) DistributeSessionKey(keyServerID string) (SessionKey, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	server := m.electedServerLocked()
	if server == "" {
		m.keyServer = ""
		return SessionKey{}, ErrNoParticipants
	}
	if keyServerID != server {
		return SessionKey{}, ErrNotKeyServer
	}

	if previous, ok := m.keys[m.generation]; ok && previous.key.Active {
		previous.key.Active = false
		previous.retired = true
		overlap := m.cfg.OverlapTicks
		if overlap < 0 {
			overlap = 0
		}
		previous.retireAt = m.clock + overlap
	}

	m.generation++
	key := SessionKey{
		Generation: m.generation,
		KeyID:      fmt.Sprintf("session-key-%d", m.generation),
		KeyServer:  keyServerID,
		Active:     true,
	}
	m.keys[m.generation] = &keyState{key: key, retireAt: -1}
	m.keyServer = keyServerID
	m.rotations++
	return key, nil
}

// Tick advances the logical clock used for session key overlap.
func (m *MacsecKeyAgreement) Tick(ticks int) (int, error) {
	if ticks < 0 {
		return 0, ErrInvalidRequest
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.clock += ticks
	return m.clock, nil
}

// Verify checks one protected frame against its key generation and sequence
// window.
func (m *MacsecKeyAgreement) Verify(participantID string, generation int, seq uint32) (VerifyResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	participant, ok := m.participants[participantID]
	if !ok {
		m.rejected++
		return VerifyResult{}, ErrParticipantNotFound
	}
	if !participant.Online {
		m.rejected++
		return VerifyResult{}, ErrParticipantOffline
	}

	if m.generation == 0 {
		m.rejected++
		return VerifyResult{}, ErrNoSessionKey
	}
	if generation <= 0 || generation > m.generation {
		m.rejected++
		return VerifyResult{}, ErrKeyUnknown
	}

	state, ok := m.keys[generation]
	if !ok {
		m.rejected++
		return VerifyResult{}, ErrKeyUnknown
	}

	if generation != m.generation && state.retired && m.clock >= state.retireAt {
		m.rejected++
		return VerifyResult{}, ErrKeyExpired
	}

	if !state.seqWindow.accept(seq, m.cfg.SequenceWindow) {
		m.rejected++
		return VerifyResult{}, ErrReplay
	}

	m.accepted++
	return VerifyResult{
		ParticipantID: participantID,
		Generation:    generation,
		Sequence:      seq,
		Accepted:      true,
	}, nil
}

// Lookup returns one participant record.
func (m *MacsecKeyAgreement) Lookup(participantID string) (Participant, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	participant, ok := m.participants[participantID]
	return participant, ok
}

// CurrentKey returns the currently active session key.
func (m *MacsecKeyAgreement) CurrentKey() (SessionKey, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	state, ok := m.keys[m.generation]
	if !ok {
		return SessionKey{}, false
	}
	return state.key, true
}

// Stats reports participant, key generation and frame counters.
func (m *MacsecKeyAgreement) Stats() MacsecStats {
	m.mu.Lock()
	defer m.mu.Unlock()

	online := 0
	for _, participant := range m.participants {
		if participant.Online {
			online++
		}
	}
	return MacsecStats{
		Participants: len(m.participants),
		Online:       online,
		Generation:   m.generation,
		KeyServer:    m.keyServer,
		Accepted:     m.accepted,
		Rejected:     m.rejected,
		Rotations:    m.rotations,
	}
}

const (
	snapshotMagic   = "gsb/macsec-key-agreement/v1"
	snapshotVersion = 1
)

type snapshotParticipant struct {
	ParticipantID string `json:"participant_id"`
	CAKID         string `json:"cak_id"`
	Online        bool   `json:"online"`
}

type snapshotWindow struct {
	HasMax bool     `json:"has_max"`
	Max    uint32   `json:"max"`
	Seen   []uint32 `json:"seen"`
}

type snapshotKey struct {
	Generation int            `json:"generation"`
	KeyID      string         `json:"key_id"`
	KeyServer  string         `json:"key_server"`
	Active     bool           `json:"active"`
	Retired    bool           `json:"retired"`
	RetireAt   int            `json:"retire_at"`
	Window     snapshotWindow `json:"window"`
}

type snapshotData struct {
	Magic        string                `json:"magic"`
	Version      int                   `json:"version"`
	Config       MacsecConfig          `json:"config"`
	CAKID        string                `json:"cak_id"`
	Participants []snapshotParticipant `json:"participants"`
	KeyServer    string                `json:"key_server"`
	Generation   int                   `json:"generation"`
	Clock        int                   `json:"clock"`
	Keys         []snapshotKey         `json:"keys"`
	Accepted     int                   `json:"accepted"`
	Rejected     int                   `json:"rejected"`
	Rotations    int                   `json:"rotations"`
}

// Snapshot exports participants, key generations, overlap state and sequence
// windows.
func (m *MacsecKeyAgreement) Snapshot() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.initLocked()

	participants := make([]snapshotParticipant, 0, len(m.participants))
	for _, participant := range m.participants {
		participants = append(participants, snapshotParticipant{
			ParticipantID: participant.ParticipantID,
			CAKID:         participant.CAKID,
			Online:        participant.Online,
		})
	}
	sort.Slice(participants, func(i, j int) bool {
		return participants[i].ParticipantID < participants[j].ParticipantID
	})

	keys := make([]snapshotKey, 0, len(m.keys))
	for generation, state := range m.keys {
		seen := make([]uint32, 0, len(state.seqWindow.seen))
		for seq := range state.seqWindow.seen {
			seen = append(seen, seq)
		}
		sort.Slice(seen, func(i, j int) bool { return seen[i] < seen[j] })
		keys = append(keys, snapshotKey{
			Generation: generation,
			KeyID:      state.key.KeyID,
			KeyServer:  state.key.KeyServer,
			Active:     state.key.Active,
			Retired:    state.retired,
			RetireAt:   state.retireAt,
			Window: snapshotWindow{
				HasMax: state.seqWindow.hasMax,
				Max:    state.seqWindow.max,
				Seen:   seen,
			},
		})
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].Generation < keys[j].Generation })

	return json.Marshal(snapshotData{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Config:       m.cfg,
		CAKID:        m.cakID,
		Participants: participants,
		KeyServer:    m.keyServer,
		Generation:   m.generation,
		Clock:        m.clock,
		Keys:         keys,
		Accepted:     m.accepted,
		Rejected:     m.rejected,
		Rotations:    m.rotations,
	})
}

// Restore replaces the link security association from a snapshot.
func (m *MacsecKeyAgreement) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Generation < 0 || snapshot.Clock < 0 || snapshot.Accepted < 0 ||
		snapshot.Rejected < 0 || snapshot.Rotations < 0 {
		return ErrBadSnapshot
	}

	participants := make(map[string]Participant, len(snapshot.Participants))
	groupCAK := ""
	for _, entry := range snapshot.Participants {
		if strings.TrimSpace(entry.ParticipantID) == "" || strings.TrimSpace(entry.CAKID) == "" {
			return ErrBadSnapshot
		}
		if _, ok := participants[entry.ParticipantID]; ok {
			return ErrBadSnapshot
		}
		if groupCAK == "" {
			groupCAK = entry.CAKID
		} else if groupCAK != entry.CAKID {
			return ErrBadSnapshot
		}
		participants[entry.ParticipantID] = Participant{
			ParticipantID: entry.ParticipantID,
			CAKID:         entry.CAKID,
			Online:        entry.Online,
		}
	}
	if len(participants) > 0 && snapshot.CAKID != groupCAK {
		return ErrBadSnapshot
	}
	if len(participants) == 0 && snapshot.CAKID != "" {
		return ErrBadSnapshot
	}

	keys := make(map[int]*keyState, len(snapshot.Keys))
	for _, entry := range snapshot.Keys {
		if entry.Generation <= 0 || entry.Generation > snapshot.Generation {
			return ErrBadSnapshot
		}
		if _, ok := keys[entry.Generation]; ok {
			return ErrBadSnapshot
		}
		if entry.KeyID == "" || entry.KeyServer == "" {
			return ErrBadSnapshot
		}
		if entry.RetireAt < -1 {
			return ErrBadSnapshot
		}

		seen := make(map[uint32]struct{}, len(entry.Window.Seen))
		for _, seq := range entry.Window.Seen {
			if entry.Window.HasMax && seq > entry.Window.Max {
				return ErrBadSnapshot
			}
			if _, ok := seen[seq]; ok {
				return ErrBadSnapshot
			}
			seen[seq] = struct{}{}
		}
		keys[entry.Generation] = &keyState{
			key: SessionKey{
				Generation: entry.Generation,
				KeyID:      entry.KeyID,
				KeyServer:  entry.KeyServer,
				Active:     entry.Active,
			},
			retired:  entry.Retired,
			retireAt: entry.RetireAt,
			seqWindow: sequenceWindow{
				hasMax: entry.Window.HasMax,
				max:    entry.Window.Max,
				seen:   seen,
			},
		}
	}
	for generation := 1; generation <= snapshot.Generation; generation++ {
		if _, ok := keys[generation]; !ok {
			return ErrBadSnapshot
		}
	}
	for generation, state := range keys {
		if generation == snapshot.Generation {
			if !state.key.Active || state.retired {
				return ErrBadSnapshot
			}
			continue
		}
		if state.key.Active || !state.retired {
			return ErrBadSnapshot
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.cfg = snapshot.Config
	m.participants = participants
	m.cakID = snapshot.CAKID
	m.keyServer = snapshot.KeyServer
	m.generation = snapshot.Generation
	m.keys = keys
	m.clock = snapshot.Clock
	m.accepted = snapshot.Accepted
	m.rejected = snapshot.Rejected
	m.rotations = snapshot.Rotations
	return nil
}
