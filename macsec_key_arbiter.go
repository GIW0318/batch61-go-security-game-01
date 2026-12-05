package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// MacsecKeyArbiter owns connectivity associations, elected key servers and
// numbered secure association keys.
type MacsecKeyArbiter struct {
	cfg MacsecConfig
	mu  sync.Mutex
}

// NewMacsecKeyArbiter builds an empty arbiter with the given bounds.
func NewMacsecKeyArbiter(cfg MacsecConfig) *MacsecKeyArbiter {
	return &MacsecKeyArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *MacsecKeyArbiter) Config() MacsecConfig {
	return a.cfg
}

// CreateCA registers one connectivity association.
func (a *MacsecKeyArbiter) CreateCA(caID string) error {
	return errNotImplemented
}

// AddPeer registers one participant with its priority and secure channel
// identifier.
func (a *MacsecKeyArbiter) AddPeer(caID, peerID string, priority int, sci string) error {
	return errNotImplemented
}

// ElectKeyServer elects the participant with the highest priority, installing
// the initial key number one in the same step.
func (a *MacsecKeyArbiter) ElectKeyServer(caID string) (SecureAssociation, error) {
	return SecureAssociation{}, errNotImplemented
}

// DistributeKey lets the elected key server install the next numbered key and
// move the previous active key into its overlap window.
func (a *MacsecKeyArbiter) DistributeKey(caID, serverID string) (SecureAssociation, error) {
	return SecureAssociation{}, errNotImplemented
}

// RetireKey retires one non-active key early.
func (a *MacsecKeyArbiter) RetireKey(caID string, keyNumber int) error {
	return errNotImplemented
}

// Receive checks one frame against a key, its overlap budget and its replay
// high-water mark.
func (a *MacsecKeyArbiter) Receive(caID string, keyNumber int, sequence int64) error {
	return errNotImplemented
}

// DecryptHistorical recovers one already received frame without advancing the
// receive counter or the high-water mark.
func (a *MacsecKeyArbiter) DecryptHistorical(caID string, keyNumber int, sequence int64) (HistoricalFrame, error) {
	return HistoricalFrame{}, errNotImplemented
}

// LookupCA returns one association and its current key-server state.
func (a *MacsecKeyArbiter) LookupCA(caID string) (ConnectivityAssociation, bool) {
	return ConnectivityAssociation{}, false
}

// KeyState returns one installed key of an association.
func (a *MacsecKeyArbiter) KeyState(caID string, keyNumber int) (SecureAssociation, bool) {
	return SecureAssociation{}, false
}

// Stats reports associations, peers and protection counters.
func (a *MacsecKeyArbiter) Stats() MacsecStats {
	return MacsecStats{}
}

// Snapshot exports associations, peers, keys and counters.
func (a *MacsecKeyArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *MacsecKeyArbiter) Restore(data []byte) error {
	return errNotImplemented
}
