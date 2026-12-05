package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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

const (
	// Signing policies recorded on a negotiated session.
	SigningPolicyRequired = "required"
	SigningPolicyAllowed  = "allowed"
	SigningPolicyDisabled = "disabled"

	// Marked carries a queryable note for accepted but unsigned packets.
	markUnsigned = "unsigned"

	snapshotFormat = "smb-signing-negotiation/v1"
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

// negotiationSnapshot is the on-disk shape of a Snapshot.
type negotiationSnapshot struct {
	Format       string
	Config       SmbConfig
	Sessions     []SessionNegotiation
	Accepted     int
	Rejected     int
	KeyRotations int
}

// SmbSigningNegotiation owns negotiated sessions and judges packets against
// the negotiated signing and encryption requirements.
type SmbSigningNegotiation struct {
	cfg          SmbConfig
	mu           sync.Mutex
	sessions     map[string]*SessionNegotiation
	accepted     int
	rejected     int
	keyRotations int
}

// NewSmbSigningNegotiation builds an empty negotiation table.
func NewSmbSigningNegotiation(cfg SmbConfig) *SmbSigningNegotiation {
	return &SmbSigningNegotiation{
		cfg:      cfg,
		sessions: make(map[string]*SessionNegotiation),
	}
}

// Config returns the settings the negotiation table was built with.
func (n *SmbSigningNegotiation) Config() SmbConfig {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.cfg
}

// Negotiate selects a dialect and merges the signing and encryption
// requirements into one session state.
func (n *SmbSigningNegotiation) Negotiate(caps PeerCapabilities) (SessionNegotiation, error) {
	if strings.TrimSpace(caps.SessionID) == "" || len(caps.Dialects) == 0 {
		return SessionNegotiation{}, ErrInvalidRequest
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	if _, exists := n.sessions[caps.SessionID]; exists {
		return SessionNegotiation{}, ErrSessionExists
	}
	if n.cfg.MaxSessions > 0 && len(n.sessions) >= n.cfg.MaxSessions {
		return SessionNegotiation{}, ErrSessionBudget
	}

	dialect, ok := selectDialect(n.cfg.ServerDialects, caps.Dialects)
	if !ok {
		return SessionNegotiation{}, ErrNoCommonDialect
	}

	// Signing and encryption are enforced independently: dialect fallback
	// must never weaken either requirement, and a failure leaves no
	// half-created session behind.
	if n.cfg.RequireSigning && !caps.SupportsSigning {
		return SessionNegotiation{}, ErrSigningRequired
	}
	if n.cfg.RequireEncryption && !caps.SupportsEncryption {
		return SessionNegotiation{}, ErrEncryptionRequired
	}

	policy := SigningPolicyDisabled
	if n.cfg.RequireSigning {
		policy = SigningPolicyRequired
	} else if caps.SupportsSigning {
		policy = SigningPolicyAllowed
	}

	session := &SessionNegotiation{
		SessionID:          caps.SessionID,
		Dialect:            dialect,
		SigningPolicy:      policy,
		SigningRequired:    n.cfg.RequireSigning,
		EncryptionRequired: n.cfg.RequireEncryption,
		SigningSupported:   caps.SupportsSigning,
		KeyGeneration:      1,
		Active:             true,
	}
	n.sessions[session.SessionID] = session
	return *session, nil
}

// selectDialect returns the first server dialect the peer also offers, so
// the result always belongs to the intersection while preserving server
// preference order.
func selectDialect(serverDialects, peerDialects []string) (string, bool) {
	peerSet := make(map[string]struct{}, len(peerDialects))
	for _, dialect := range peerDialects {
		peerSet[dialect] = struct{}{}
	}
	for _, dialect := range serverDialects {
		if _, ok := peerSet[dialect]; ok {
			return dialect, true
		}
	}
	return "", false
}

// AcceptPacket judges one packet for one session and key generation.
func (n *SmbSigningNegotiation) AcceptPacket(sessionID string, keyGeneration int, signed, encrypted bool) (PacketVerdict, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	session, ok := n.sessions[sessionID]
	if !ok {
		return PacketVerdict{}, ErrSessionNotFound
	}
	if !session.Active {
		return PacketVerdict{}, ErrSessionClosed
	}

	// Key generation is checked before any policy judgment: a generation
	// lower or higher than the current one is stale and never judged.
	if keyGeneration != session.KeyGeneration {
		n.rejected++
		return PacketVerdict{Accepted: false, Reason: ErrStaleKey.Error()}, ErrStaleKey
	}

	// Encryption is independent of signing: a signature can never satisfy
	// an encryption requirement. This refusal affects the packet only and
	// does not terminate the session.
	if session.EncryptionRequired && !encrypted {
		n.rejected++
		return PacketVerdict{Accepted: false, Reason: ErrEncryptionRequired.Error()}, ErrEncryptionRequired
	}

	// Signing enforcement fails closed: an unsigned packet under a
	// required policy terminates the session.
	if session.SigningRequired && !signed {
		session.Active = false
		n.rejected++
		return PacketVerdict{Accepted: false, Reason: ErrSigningRequired.Error()}, ErrSigningRequired
	}

	verdict := PacketVerdict{Accepted: true}
	if !signed {
		// Under an allowed (or disabled) policy unsigned packets are still
		// accepted but carry a queryable unsigned mark.
		verdict.Marked = markUnsigned
	}
	n.accepted++
	return verdict, nil
}

// RotateSessionKey advances the session key generation.
func (n *SmbSigningNegotiation) RotateSessionKey(sessionID string) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	session, ok := n.sessions[sessionID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	if !session.Active {
		return 0, ErrSessionClosed
	}

	session.KeyGeneration++
	n.keyRotations++
	return session.KeyGeneration, nil
}

// CloseSession closes one session. Repeated closing is accepted.
func (n *SmbSigningNegotiation) CloseSession(sessionID string) error {
	n.mu.Lock()
	defer n.mu.Unlock()

	session, ok := n.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	session.Active = false
	return nil
}

// LookupSession returns one negotiated session.
func (n *SmbSigningNegotiation) LookupSession(sessionID string) (SessionNegotiation, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()

	session, ok := n.sessions[sessionID]
	if !ok {
		return SessionNegotiation{}, false
	}
	return *session, true
}

// Sessions returns all sessions ordered by session identifier.
func (n *SmbSigningNegotiation) Sessions() []SessionNegotiation {
	n.mu.Lock()
	defer n.mu.Unlock()

	sessions := make([]SessionNegotiation, 0, len(n.sessions))
	for _, session := range n.sessions {
		sessions = append(sessions, *session)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].SessionID < sessions[j].SessionID
	})
	return sessions
}

// Stats reports negotiation and packet counters.
func (n *SmbSigningNegotiation) Stats() SmbStats {
	n.mu.Lock()
	defer n.mu.Unlock()

	stats := SmbStats{
		Sessions:     len(n.sessions),
		Accepted:     n.accepted,
		Rejected:     n.rejected,
		KeyRotations: n.keyRotations,
	}
	for _, session := range n.sessions {
		if session.Active {
			stats.Active++
		}
		if session.SigningRequired {
			stats.SigningRequired++
		}
		if session.EncryptionRequired {
			stats.EncryptionRequired++
		}
	}
	return stats
}

// Snapshot exports sessions and counters.
func (n *SmbSigningNegotiation) Snapshot() ([]byte, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	snap := negotiationSnapshot{
		Format:       snapshotFormat,
		Config:       n.cfg,
		Sessions:     make([]SessionNegotiation, 0, len(n.sessions)),
		Accepted:     n.accepted,
		Rejected:     n.rejected,
		KeyRotations: n.keyRotations,
	}
	for _, session := range n.sessions {
		snap.Sessions = append(snap.Sessions, *session)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool {
		return snap.Sessions[i].SessionID < snap.Sessions[j].SessionID
	})
	return json.Marshal(snap)
}

// Restore replaces the negotiation state from a snapshot.
func (n *SmbSigningNegotiation) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap negotiationSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Format != snapshotFormat {
		return ErrBadSnapshot
	}
	if snap.Accepted < 0 || snap.Rejected < 0 || snap.KeyRotations < 0 {
		return ErrBadSnapshot
	}

	sessions := make(map[string]*SessionNegotiation, len(snap.Sessions))
	for i := range snap.Sessions {
		session := snap.Sessions[i]
		if strings.TrimSpace(session.SessionID) == "" || session.KeyGeneration < 1 {
			return ErrBadSnapshot
		}
		if _, duplicate := sessions[session.SessionID]; duplicate {
			return ErrBadSnapshot
		}
		sessions[session.SessionID] = &session
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	n.cfg = snap.Config
	n.sessions = sessions
	n.accepted = snap.Accepted
	n.rejected = snap.Rejected
	n.keyRotations = snap.KeyRotations
	return nil
}
