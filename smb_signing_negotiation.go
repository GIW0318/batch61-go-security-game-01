package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while negotiating SMB sessions and while judging packets.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrSessionExists      = errors.New("session already exists")
	ErrSessionNotFound    = errors.New("session not found")
	ErrSessionClosed      = errors.New("session closed")
	ErrNoCommonDialect    = errors.New("no common dialect")
	ErrSigningRequired    = errors.New("signing required")
	ErrEncryptionRequired = errors.New("encryption required")
	ErrSessionBudget      = errors.New("session budget exhausted")
	ErrStaleKey           = errors.New("stale session key generation")
	ErrBadSnapshot        = errors.New("malformed negotiation snapshot")
)

// SmbConfig carries the server dialects and the signing, encryption and
// session limits.
type SmbConfig struct {
	ServerDialects    []string
	RequireSigning    bool
	RequireEncryption bool
	MaxSessions       int
}

// PeerCapabilities describes one peer negotiation attempt.
type PeerCapabilities struct {
	SessionID          string
	Dialects           []string
	SupportsSigning    bool
	SupportsEncryption bool
}

// SessionNegotiation is the negotiated security state of one session.
type SessionNegotiation struct {
	SessionID          string
	Dialect            string
	SigningPolicy      string
	SigningRequired    bool
	EncryptionRequired bool
	SigningSupported   bool
	KeyGeneration      int
	Active             bool
}

// PacketVerdict is the result of judging one packet against its session.
type PacketVerdict struct {
	Accepted bool
	Marked   string
	Reason   string
}

// SmbStats reports session, packet and key generation counters.
type SmbStats struct {
	Sessions           int
	Active             int
	SigningRequired    int
	EncryptionRequired int
	Accepted           int
	Rejected           int
	KeyRotations       int
}

// SmbSigningNegotiation owns negotiated sessions and judges packets against
// the negotiated signing and encryption requirements.
type SmbSigningNegotiation struct {
	cfg SmbConfig
	mu  sync.Mutex
}

// NewSmbSigningNegotiation builds an empty negotiation table.
func NewSmbSigningNegotiation(cfg SmbConfig) *SmbSigningNegotiation {
	return &SmbSigningNegotiation{cfg: cfg}
}

// Config returns the settings the negotiation table was built with.
func (n *SmbSigningNegotiation) Config() SmbConfig {
	return n.cfg
}

// Negotiate selects a dialect and merges the signing and encryption
// requirements into one session state.
func (n *SmbSigningNegotiation) Negotiate(caps PeerCapabilities) (SessionNegotiation, error) {
	return SessionNegotiation{}, errNotImplemented
}

// AcceptPacket judges one packet for one session and key generation.
func (n *SmbSigningNegotiation) AcceptPacket(sessionID string, keyGeneration int, signed, encrypted bool) (PacketVerdict, error) {
	return PacketVerdict{}, errNotImplemented
}

// RotateSessionKey advances the session key generation.
func (n *SmbSigningNegotiation) RotateSessionKey(sessionID string) (int, error) {
	return 0, errNotImplemented
}

// CloseSession closes one session. Repeated closing is accepted.
func (n *SmbSigningNegotiation) CloseSession(sessionID string) error {
	return errNotImplemented
}

// LookupSession returns one negotiated session.
func (n *SmbSigningNegotiation) LookupSession(sessionID string) (SessionNegotiation, bool) {
	return SessionNegotiation{}, false
}

// Sessions returns all sessions ordered by session identifier.
func (n *SmbSigningNegotiation) Sessions() []SessionNegotiation {
	return nil
}

// Stats reports negotiation and packet counters.
func (n *SmbSigningNegotiation) Stats() SmbStats {
	return SmbStats{}
}

// Snapshot exports sessions and counters.
func (n *SmbSigningNegotiation) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the negotiation state from a snapshot.
func (n *SmbSigningNegotiation) Restore(data []byte) error {
	return errNotImplemented
}
