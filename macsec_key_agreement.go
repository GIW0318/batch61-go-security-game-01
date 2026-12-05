package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// MacsecKeyAgreement owns the participant set, the elected key server, the
// session key generations and the per-generation sequence windows.
type MacsecKeyAgreement struct {
	cfg MacsecConfig
	mu  sync.Mutex
}

// NewMacsecKeyAgreement builds an empty link security association.
func NewMacsecKeyAgreement(cfg MacsecConfig) *MacsecKeyAgreement {
	return &MacsecKeyAgreement{cfg: cfg}
}

// Config returns the settings the association was built with.
func (m *MacsecKeyAgreement) Config() MacsecConfig {
	return m.cfg
}

// Join adds one participant to the connectivity association.
func (m *MacsecKeyAgreement) Join(participantID, cakID string) error {
	return errNotImplemented
}

// Leave takes one participant offline. Repeated leave is accepted.
func (m *MacsecKeyAgreement) Leave(participantID string) error {
	return errNotImplemented
}

// ElectKeyServer returns the unique elected key server.
func (m *MacsecKeyAgreement) ElectKeyServer() (string, error) {
	return "", errNotImplemented
}

// DistributeSessionKey starts the next session key generation.
func (m *MacsecKeyAgreement) DistributeSessionKey(keyServerID string) (SessionKey, error) {
	return SessionKey{}, errNotImplemented
}

// Tick advances the logical clock used for session key overlap.
func (m *MacsecKeyAgreement) Tick(ticks int) (int, error) {
	return 0, errNotImplemented
}

// Verify checks one protected frame against its key generation and sequence
// window.
func (m *MacsecKeyAgreement) Verify(participantID string, generation int, seq uint32) (VerifyResult, error) {
	return VerifyResult{}, errNotImplemented
}

// Lookup returns one participant record.
func (m *MacsecKeyAgreement) Lookup(participantID string) (Participant, bool) {
	return Participant{}, false
}

// CurrentKey returns the currently active session key.
func (m *MacsecKeyAgreement) CurrentKey() (SessionKey, bool) {
	return SessionKey{}, false
}

// Stats reports participant, key generation and frame counters.
func (m *MacsecKeyAgreement) Stats() MacsecStats {
	return MacsecStats{}
}

// Snapshot exports participants, key generations, overlap state and sequence
// windows.
func (m *MacsecKeyAgreement) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the link security association from a snapshot.
func (m *MacsecKeyAgreement) Restore(data []byte) error {
	return errNotImplemented
}
