package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Errors reported while building connectivity associations, electing a key
// server and receiving protected frames.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrCAExists           = errors.New("connectivity association already exists")
	ErrCANotFound         = errors.New("connectivity association not found")
	ErrPeerExists         = errors.New("peer already exists")
	ErrPeerLimit          = errors.New("peer limit reached")
	ErrSCIExists          = errors.New("secure channel identifier already used")
	ErrNoPeers            = errors.New("no peers configured")
	ErrNotKeyServer       = errors.New("peer is not the key server")
	ErrKeyNotFound        = errors.New("key not found")
	ErrKeyRetired         = errors.New("key retired or unknown")
	ErrReplay             = errors.New("frame sequence replayed")
	ErrCannotRetireActive = errors.New("active key cannot be retired")
	ErrNotHistorical      = errors.New("sequence is not historical")
	ErrBadSnapshot        = errors.New("malformed macsec snapshot")
)

const (
	macsecSnapshotMagic   = "gsb/batch61-go-safety-net-13/macsec-key-arbiter"
	macsecSnapshotVersion = 1
)

// MacsecConfig carries the per-association peer bound and the number of frames
// during which a replaced key may still receive. A non-positive overlap means a
// replaced key is retired immediately.
type MacsecConfig struct {
	MaxPeersPerCA int
	OverlapFrames int
}

// MacsecPeer is one participant of a connectivity association. Lower priority
// numbers win an election.
type MacsecPeer struct {
	ID       string
	Priority int
	SCI      string
}

// SecureAssociation is one numbered key installed in an association.
type SecureAssociation struct {
	KeyNumber        int
	ServerID         string
	Active           bool
	Retired          bool
	OverlapRemaining int
	HighWater        int64
}

// ConnectivityAssociation reports one association and its key-server state.
type ConnectivityAssociation struct {
	ID        string
	Peers     int
	KeyServer string
	Keys      int
	ActiveKey int
}

// HistoricalFrame is one frame recovered from a key after it stopped receiving.
type HistoricalFrame struct {
	KeyNumber int
	Sequence  int64
	Payload   string
}

// MacsecStats reports associations, peers and protection counters.
type MacsecStats struct {
	CAs                   int
	Peers                 int
	Elections             int
	Distributions         int
	Received              int
	Replays               int
	Retired               int
	HistoricalDecryptions int
}

type macsecCA struct {
	id            string
	peers         map[string]MacsecPeer
	sciOwners     map[string]string
	serverID      string
	nextKeyNumber int
	activeKey     int
	keys          map[int]*macsecKey
}

type macsecKey struct {
	state            SecureAssociation
	frames           []HistoricalFrame
	framesBySequence map[int64]string
}

type snapshotEnvelope struct {
	Magic   string       `json:"magic"`
	Version int          `json:"version"`
	Stats   MacsecStats  `json:"stats"`
	CAs     []snapshotCA `json:"cas"`
}

type snapshotCA struct {
	ID            string        `json:"id"`
	Peers         []MacsecPeer  `json:"peers"`
	ServerID      string        `json:"serverID"`
	NextKeyNumber int           `json:"nextKeyNumber"`
	ActiveKey     int           `json:"activeKey"`
	Keys          []snapshotKey `json:"keys"`
}

type snapshotKey struct {
	State  SecureAssociation `json:"state"`
	Frames []HistoricalFrame `json:"frames"`
}

// MacsecKeyArbiter owns connectivity associations, elected key servers and
// numbered secure association keys.
type MacsecKeyArbiter struct {
	cfg   MacsecConfig
	mu    sync.Mutex
	cas   map[string]*macsecCA
	stats MacsecStats
}

// NewMacsecKeyArbiter builds an empty arbiter with the given bounds.
func NewMacsecKeyArbiter(cfg MacsecConfig) *MacsecKeyArbiter {
	return &MacsecKeyArbiter{
		cfg: cfg,
		cas: make(map[string]*macsecCA),
	}
}

// Config returns the bounds the arbiter was built with.
func (a *MacsecKeyArbiter) Config() MacsecConfig {
	return a.cfg
}

// CreateCA registers one connectivity association.
func (a *MacsecKeyArbiter) CreateCA(caID string) error {
	if isBlankIdentifier(caID) {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	if _, exists := a.cas[caID]; exists {
		return ErrCAExists
	}

	a.cas[caID] = &macsecCA{
		id:        caID,
		peers:     make(map[string]MacsecPeer),
		sciOwners: make(map[string]string),
		keys:      make(map[int]*macsecKey),
	}
	a.stats.CAs++
	return nil
}

// AddPeer registers one participant with its priority and secure channel
// identifier.
func (a *MacsecKeyArbiter) AddPeer(caID, peerID string, priority int, sci string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return ErrCANotFound
	}
	if isBlankIdentifier(peerID) || priority < 0 || isBlankIdentifier(sci) {
		return ErrInvalidRequest
	}
	if _, exists := ca.peers[peerID]; exists {
		return ErrPeerExists
	}
	if _, exists := ca.sciOwners[sci]; exists {
		return ErrSCIExists
	}
	if len(ca.peers) >= a.cfg.MaxPeersPerCA {
		return ErrPeerLimit
	}

	ca.peers[peerID] = MacsecPeer{ID: peerID, Priority: priority, SCI: sci}
	ca.sciOwners[sci] = peerID
	a.stats.Peers++
	return nil
}

// ElectKeyServer elects the participant with the lowest priority, installing
// the initial key number one in the same step.
func (a *MacsecKeyArbiter) ElectKeyServer(caID string) (SecureAssociation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return SecureAssociation{}, ErrCANotFound
	}
	if len(ca.peers) == 0 {
		return SecureAssociation{}, ErrNoPeers
	}

	winner := electPeer(ca.peers)
	a.stats.Elections++

	if ca.activeKey != 0 {
		if current := ca.keys[ca.activeKey]; current != nil && current.state.Active {
			return current.state, nil
		}
	}

	key := &macsecKey{
		state: SecureAssociation{
			KeyNumber: 1,
			ServerID:  winner.ID,
			Active:    true,
		},
		framesBySequence: make(map[int64]string),
	}
	ca.keys[1] = key
	ca.serverID = winner.ID
	ca.activeKey = 1
	ca.nextKeyNumber = 2
	return key.state, nil
}

// DistributeKey lets the elected key server install the next numbered key and
// move the previous active key into its overlap window.
func (a *MacsecKeyArbiter) DistributeKey(caID, serverID string) (SecureAssociation, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return SecureAssociation{}, ErrCANotFound
	}
	if ca.serverID == "" || ca.activeKey == 0 || serverID != ca.serverID {
		return SecureAssociation{}, ErrNotKeyServer
	}

	previous := ca.keys[ca.activeKey]
	if previous == nil || !previous.state.Active {
		return SecureAssociation{}, ErrNotKeyServer
	}

	if a.cfg.OverlapFrames <= 0 {
		retireKeyLocked(previous)
		a.stats.Retired++
	} else {
		previous.state.Active = false
		previous.state.Retired = false
		previous.state.OverlapRemaining = a.cfg.OverlapFrames
	}

	keyNumber := ca.nextKeyNumber
	ca.nextKeyNumber++
	key := &macsecKey{
		state: SecureAssociation{
			KeyNumber: keyNumber,
			ServerID:  ca.serverID,
			Active:    true,
		},
		framesBySequence: make(map[int64]string),
	}
	ca.keys[keyNumber] = key
	ca.activeKey = keyNumber
	a.stats.Distributions++
	return key.state, nil
}

// RetireKey retires one non-active key early.
func (a *MacsecKeyArbiter) RetireKey(caID string, keyNumber int) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return ErrCANotFound
	}
	key, ok := ca.keys[keyNumber]
	if !ok {
		return ErrKeyNotFound
	}
	if key.state.Active {
		return ErrCannotRetireActive
	}
	if key.state.Retired {
		return nil
	}

	retireKeyLocked(key)
	a.stats.Retired++
	return nil
}

// Receive checks one frame against a key, its overlap budget and its replay
// high-water mark.
func (a *MacsecKeyArbiter) Receive(caID string, keyNumber int, sequence int64) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return ErrCANotFound
	}
	key, ok := ca.keys[keyNumber]
	if !ok || key.state.Retired {
		return ErrKeyRetired
	}

	if !key.state.Active && key.state.OverlapRemaining <= 0 {
		retireKeyLocked(key)
		a.stats.Retired++
		return ErrKeyRetired
	}

	if sequence <= key.state.HighWater {
		a.stats.Replays++
		return ErrReplay
	}

	payload := framePayload(ca.id, keyNumber, sequence)
	key.state.HighWater = sequence
	key.frames = append(key.frames, HistoricalFrame{
		KeyNumber: keyNumber,
		Sequence:  sequence,
		Payload:   payload,
	})
	key.framesBySequence[sequence] = payload
	a.stats.Received++

	if !key.state.Active {
		key.state.OverlapRemaining--
		if key.state.OverlapRemaining == 0 {
			retireKeyLocked(key)
			a.stats.Retired++
		}
	}
	return nil
}

// DecryptHistorical recovers one already received frame without advancing the
// receive counter or the high-water mark.
func (a *MacsecKeyArbiter) DecryptHistorical(caID string, keyNumber int, sequence int64) (HistoricalFrame, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return HistoricalFrame{}, ErrCANotFound
	}
	key, ok := ca.keys[keyNumber]
	if !ok {
		return HistoricalFrame{}, ErrKeyNotFound
	}
	payload, exists := key.framesBySequence[sequence]
	if !exists {
		return HistoricalFrame{}, ErrNotHistorical
	}

	a.stats.HistoricalDecryptions++
	return HistoricalFrame{
		KeyNumber: keyNumber,
		Sequence:  sequence,
		Payload:   payload,
	}, nil
}

// LookupCA returns one association and its current key-server state.
func (a *MacsecKeyArbiter) LookupCA(caID string) (ConnectivityAssociation, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return ConnectivityAssociation{}, false
	}
	return ConnectivityAssociation{
		ID:        ca.id,
		Peers:     len(ca.peers),
		KeyServer: ca.serverID,
		Keys:      len(ca.keys),
		ActiveKey: ca.activeKey,
	}, true
}

// KeyState returns one installed key of an association.
func (a *MacsecKeyArbiter) KeyState(caID string, keyNumber int) (SecureAssociation, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ca, ok := a.cas[caID]
	if !ok {
		return SecureAssociation{}, false
	}
	key, ok := ca.keys[keyNumber]
	if !ok {
		return SecureAssociation{}, false
	}
	return key.state, true
}

// Stats reports associations, peers and protection counters.
func (a *MacsecKeyArbiter) Stats() MacsecStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.stats
}

// Snapshot exports associations, peers, keys, overlap state, frame sequences
// and counters in a deterministic versioned envelope.
func (a *MacsecKeyArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	caIDs := make([]string, 0, len(a.cas))
	for caID := range a.cas {
		caIDs = append(caIDs, caID)
	}
	sort.Strings(caIDs)

	envelope := snapshotEnvelope{
		Magic:   macsecSnapshotMagic,
		Version: macsecSnapshotVersion,
		Stats:   a.stats,
		CAs:     make([]snapshotCA, 0, len(caIDs)),
	}
	for _, caID := range caIDs {
		ca := a.cas[caID]
		peerIDs := make([]string, 0, len(ca.peers))
		for peerID := range ca.peers {
			peerIDs = append(peerIDs, peerID)
		}
		sort.Strings(peerIDs)
		peers := make([]MacsecPeer, 0, len(peerIDs))
		for _, peerID := range peerIDs {
			peers = append(peers, ca.peers[peerID])
		}

		keyNumbers := make([]int, 0, len(ca.keys))
		for keyNumber := range ca.keys {
			keyNumbers = append(keyNumbers, keyNumber)
		}
		sort.Ints(keyNumbers)
		keys := make([]snapshotKey, 0, len(keyNumbers))
		for _, keyNumber := range keyNumbers {
			key := ca.keys[keyNumber]
			frames := append([]HistoricalFrame(nil), key.frames...)
			keys = append(keys, snapshotKey{State: key.state, Frames: frames})
		}

		envelope.CAs = append(envelope.CAs, snapshotCA{
			ID:            ca.id,
			Peers:         peers,
			ServerID:      ca.serverID,
			NextKeyNumber: ca.nextKeyNumber,
			ActiveKey:     ca.activeKey,
			Keys:          keys,
		})
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("encode macsec snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the arbiter state from a snapshot.
func (a *MacsecKeyArbiter) Restore(data []byte) error {
	restoredCAs, restoredStats, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cas = restoredCAs
	a.stats = restoredStats
	return nil
}

func isBlankIdentifier(value string) bool {
	return strings.TrimSpace(value) == ""
}

func electPeer(peers map[string]MacsecPeer) MacsecPeer {
	peerIDs := make([]string, 0, len(peers))
	for peerID := range peers {
		peerIDs = append(peerIDs, peerID)
	}
	sort.Strings(peerIDs)

	winner := peers[peerIDs[0]]
	for _, peerID := range peerIDs[1:] {
		candidate := peers[peerID]
		if peerWins(candidate, winner) {
			winner = candidate
		}
	}
	return winner
}

func peerWins(candidate, current MacsecPeer) bool {
	if candidate.Priority != current.Priority {
		return candidate.Priority < current.Priority
	}
	if candidate.SCI != current.SCI {
		return candidate.SCI < current.SCI
	}
	return candidate.ID < current.ID
}

func retireKeyLocked(key *macsecKey) {
	key.state.Active = false
	key.state.Retired = true
	key.state.OverlapRemaining = 0
}

func framePayload(caID string, keyNumber int, sequence int64) string {
	return fmt.Sprintf("macsec-frame:%s:key-%d:seq-%d", caID, keyNumber, sequence)
}

func decodeSnapshot(data []byte) (map[string]*macsecCA, MacsecStats, error) {
	if len(data) == 0 {
		return nil, MacsecStats{}, ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, MacsecStats{}, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Magic != macsecSnapshotMagic || envelope.Version != macsecSnapshotVersion {
		return nil, MacsecStats{}, fmt.Errorf("%w: unsupported payload", ErrBadSnapshot)
	}
	if !nonNegativeStats(envelope.Stats) {
		return nil, MacsecStats{}, fmt.Errorf("%w: negative counters", ErrBadSnapshot)
	}

	restoredCAs := make(map[string]*macsecCA, len(envelope.CAs))
	stats := envelope.Stats
	stats.CAs = 0
	stats.Peers = 0

	for _, caDTO := range envelope.CAs {
		if isBlankIdentifier(caDTO.ID) {
			return nil, MacsecStats{}, fmt.Errorf("%w: empty CA id", ErrBadSnapshot)
		}
		if _, exists := restoredCAs[caDTO.ID]; exists {
			return nil, MacsecStats{}, fmt.Errorf("%w: duplicate CA id", ErrBadSnapshot)
		}

		ca := &macsecCA{
			id:        caDTO.ID,
			peers:     make(map[string]MacsecPeer, len(caDTO.Peers)),
			sciOwners: make(map[string]string, len(caDTO.Peers)),
			keys:      make(map[int]*macsecKey, len(caDTO.Keys)),
		}
		for _, peer := range caDTO.Peers {
			if isBlankIdentifier(peer.ID) || isBlankIdentifier(peer.SCI) || peer.Priority < 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: invalid peer", ErrBadSnapshot)
			}
			if _, exists := ca.peers[peer.ID]; exists {
				return nil, MacsecStats{}, fmt.Errorf("%w: duplicate peer", ErrBadSnapshot)
			}
			if _, exists := ca.sciOwners[peer.SCI]; exists {
				return nil, MacsecStats{}, fmt.Errorf("%w: duplicate SCI", ErrBadSnapshot)
			}
			ca.peers[peer.ID] = peer
			ca.sciOwners[peer.SCI] = peer.ID
		}

		if caDTO.ServerID != "" {
			if _, exists := ca.peers[caDTO.ServerID]; !exists {
				return nil, MacsecStats{}, fmt.Errorf("%w: missing elected server", ErrBadSnapshot)
			}
			ca.serverID = caDTO.ServerID
		} else if caDTO.ActiveKey != 0 || len(caDTO.Keys) != 0 || caDTO.NextKeyNumber != 0 {
			return nil, MacsecStats{}, fmt.Errorf("%w: uninitialized CA has key state", ErrBadSnapshot)
		}

		activeCount := 0
		for _, keyDTO := range caDTO.Keys {
			state := keyDTO.State
			if state.KeyNumber <= 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: invalid key number", ErrBadSnapshot)
			}
			if _, exists := ca.keys[state.KeyNumber]; exists {
				return nil, MacsecStats{}, fmt.Errorf("%w: duplicate key number", ErrBadSnapshot)
			}
			if state.ServerID != ca.serverID {
				return nil, MacsecStats{}, fmt.Errorf("%w: key server mismatch", ErrBadSnapshot)
			}
			if state.Active && state.Retired {
				return nil, MacsecStats{}, fmt.Errorf("%w: key is both active and retired", ErrBadSnapshot)
			}
			if state.Active {
				activeCount++
				if caDTO.ActiveKey != state.KeyNumber {
					return nil, MacsecStats{}, fmt.Errorf("%w: active key mismatch", ErrBadSnapshot)
				}
			}
			if !state.Active && !state.Retired && state.OverlapRemaining <= 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: overlap key without budget", ErrBadSnapshot)
			}
			if state.Retired && state.OverlapRemaining != 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: retired key has overlap budget", ErrBadSnapshot)
			}
			if state.HighWater < 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: negative high water", ErrBadSnapshot)
			}

			key := &macsecKey{
				state:            state,
				frames:           append([]HistoricalFrame(nil), keyDTO.Frames...),
				framesBySequence: make(map[int64]string, len(keyDTO.Frames)),
			}
			var previousSequence int64
			for index, frame := range keyDTO.Frames {
				if frame.KeyNumber != state.KeyNumber || frame.Payload == "" {
					return nil, MacsecStats{}, fmt.Errorf("%w: invalid historical frame", ErrBadSnapshot)
				}
				if _, exists := key.framesBySequence[frame.Sequence]; exists {
					return nil, MacsecStats{}, fmt.Errorf("%w: duplicate historical sequence", ErrBadSnapshot)
				}
				if index > 0 && frame.Sequence <= previousSequence {
					return nil, MacsecStats{}, fmt.Errorf("%w: historical frame order", ErrBadSnapshot)
				}
				previousSequence = frame.Sequence
				key.framesBySequence[frame.Sequence] = frame.Payload
			}
			if len(keyDTO.Frames) > 0 {
				if state.HighWater != keyDTO.Frames[len(keyDTO.Frames)-1].Sequence {
					return nil, MacsecStats{}, fmt.Errorf("%w: high water does not match frames", ErrBadSnapshot)
				}
			} else if state.HighWater != 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: high water without frames", ErrBadSnapshot)
			}

			ca.keys[state.KeyNumber] = key
		}

		if len(caDTO.Keys) > 0 {
			if activeCount != 1 || caDTO.ActiveKey <= 0 {
				return nil, MacsecStats{}, fmt.Errorf("%w: exactly one active key required", ErrBadSnapshot)
			}
			for keyNumber := 1; keyNumber <= len(caDTO.Keys); keyNumber++ {
				if _, exists := ca.keys[keyNumber]; !exists {
					return nil, MacsecStats{}, fmt.Errorf("%w: non-contiguous key numbers", ErrBadSnapshot)
				}
			}
			if caDTO.NextKeyNumber != len(caDTO.Keys)+1 {
				return nil, MacsecStats{}, fmt.Errorf("%w: next key number mismatch", ErrBadSnapshot)
			}
		} else if caDTO.ServerID != "" {
			return nil, MacsecStats{}, fmt.Errorf("%w: elected CA without initial key", ErrBadSnapshot)
		}

		ca.serverID = caDTO.ServerID
		ca.activeKey = caDTO.ActiveKey
		ca.nextKeyNumber = caDTO.NextKeyNumber
		restoredCAs[caDTO.ID] = ca
		stats.CAs++
		stats.Peers += len(caDTO.Peers)
	}

	return restoredCAs, stats, nil
}

func nonNegativeStats(stats MacsecStats) bool {
	return stats.CAs >= 0 &&
		stats.Peers >= 0 &&
		stats.Elections >= 0 &&
		stats.Distributions >= 0 &&
		stats.Received >= 0 &&
		stats.Replays >= 0 &&
		stats.Retired >= 0 &&
		stats.HistoricalDecryptions >= 0
}
