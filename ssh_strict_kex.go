package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while driving the transport session.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrInvalidState      = errors.New("invalid session state")
	ErrNoCommonAlgorithm = errors.New("no common algorithm")
	ErrRekeyBudget       = errors.New("rekey budget exhausted")
	ErrBadPermit         = errors.New("invalid rekey permit")
	ErrUnknownDirection  = errors.New("unknown sequence direction")
	ErrBadSnapshot       = errors.New("malformed transport snapshot")
)

// StrictKexConfig bounds the number of rekeys allowed on one transport
// session. A non-positive value means no bound.
type StrictKexConfig struct {
	MaxRekeys int
}

// Negotiated reports the algorithm chosen by the negotiation and the indexes
// it occupied in the local and peer lists.
type Negotiated struct {
	Algorithm  string
	LocalIndex int
	PeerIndex  int
}

// StrictStatus reports whether strict rekey handling is in effect.
type StrictStatus struct {
	Strict   bool
	Weakened bool
	Reason   string
}

// PacketRecord is one sequence assignment made for a sent or received packet.
type PacketRecord struct {
	Direction  string
	Sequence   uint64
	Generation int
	Size       int
}

// RekeyPermit authorizes one in-flight rekey for the generation it targets.
type RekeyPermit struct {
	TargetGeneration int
}

// RekeyResult reports the generation reached by a completed rekey and the
// sequence numbers the session starts from afterwards.
type RekeyResult struct {
	Generation    int
	SequenceReset bool
	OutSequence   uint64
	InSequence    uint64
}

// SessionStatus is the observable state of the transport session.
type SessionStatus struct {
	VersionDone bool
	Negotiated  bool
	Algorithm   string
	Strict      bool
	Weakened    bool
	Phase       string
	Generation  int
	OutSequence uint64
	InSequence  uint64
}

// StrictKexStats counts packets, bytes and rekeys handled by the session.
type StrictKexStats struct {
	PacketsOut int
	PacketsIn  int
	BytesOut   int
	BytesIn    int
	Rekeys     int
}

// SshStrictKex models one SSH transport session from version exchange through
// algorithm negotiation, strict mode confirmation, rekeying and data transfer.
type SshStrictKex struct {
	cfg StrictKexConfig
	mu  sync.Mutex
}

// NewSshStrictKex builds a session in its initial phase with the given bound.
func NewSshStrictKex(cfg StrictKexConfig) *SshStrictKex {
	return &SshStrictKex{cfg: cfg}
}

// Config returns the limits the session was built with.
func (s *SshStrictKex) Config() StrictKexConfig {
	return s.cfg
}

// StartVersion records the local and peer version strings.
func (s *SshStrictKex) StartVersion(local, peer string) error {
	return errNotImplemented
}

// Negotiate picks the first locally preferred algorithm the peer also lists.
func (s *SshStrictKex) Negotiate(local, peer []string) (Negotiated, error) {
	return Negotiated{}, errNotImplemented
}

// SetStrictSupport confirms whether the peer supports strict rekey handling.
func (s *SshStrictKex) SetStrictSupport(peerSupports bool) (StrictStatus, error) {
	return StrictStatus{}, errNotImplemented
}

// BeginRekey opens the in-flight rekey and returns its permit.
func (s *SshStrictKex) BeginRekey() (RekeyPermit, error) {
	return RekeyPermit{}, errNotImplemented
}

// FinishRekey completes the in-flight rekey when the permit still matches.
func (s *SshStrictKex) FinishRekey(permit RekeyPermit) (RekeyResult, error) {
	return RekeyResult{}, errNotImplemented
}

// SendPacket assigns the next outgoing sequence number to a packet.
func (s *SshStrictKex) SendPacket(size int) (PacketRecord, error) {
	return PacketRecord{}, errNotImplemented
}

// ReceivePacket assigns the next incoming sequence number to a packet.
func (s *SshStrictKex) ReceivePacket(size int) (PacketRecord, error) {
	return PacketRecord{}, errNotImplemented
}

// Sequence returns the next sequence number for one direction.
func (s *SshStrictKex) Sequence(direction string) (uint64, error) {
	return 0, errNotImplemented
}

// Status returns the observable session state.
func (s *SshStrictKex) Status() SessionStatus {
	return SessionStatus{}
}

// Stats returns packet, byte and rekey counters.
func (s *SshStrictKex) Stats() StrictKexStats {
	return StrictKexStats{}
}

// Snapshot exports the whole session state.
func (s *SshStrictKex) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole session state from a snapshot.
func (s *SshStrictKex) Restore(data []byte) error {
	return errNotImplemented
}
