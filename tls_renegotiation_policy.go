package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

// Errors reported while establishing sessions and while deciding in-connection
// renegotiation requests.
var (
	ErrInvalidRequest          = errors.New("invalid request")
	ErrSessionExists           = errors.New("session already exists")
	ErrSessionNotFound         = errors.New("session not found")
	ErrSessionTerminated       = errors.New("session terminated")
	ErrPeerRenegotiationDenied = errors.New("peer initiated renegotiation denied")
	ErrBindingMismatch         = errors.New("renegotiation binding mismatch")
	ErrRenegotiationLimit      = errors.New("renegotiation limit reached")
	ErrNoReauthPending         = errors.New("no reauthentication pending")
	ErrBadSnapshot             = errors.New("malformed renegotiation snapshot")
)

// RenegotiationConfig carries the renegotiation budget and whether peers may
// initiate renegotiation.
type RenegotiationConfig struct {
	MaxRenegotiations  int
	AllowPeerInitiated bool
}

// RenegotiationResult describes the outcome of one renegotiation request.
type RenegotiationResult struct {
	SessionID      string
	Generation     int
	ReauthRequired bool
}

// SessionState is the stored state of one established connection.
type SessionState struct {
	SessionID      string
	Subject        string
	Issuer         string
	Binding        string
	Generation     int
	Renegotiations int
	Active         bool
	Terminated     bool
	AuthRequired   bool
}

// RenegotiationStats reports session and renegotiation counters.
type RenegotiationStats struct {
	Sessions       int
	Active         int
	Terminated     int
	PendingReauth  int
	Renegotiations int
	DeniedPeer     int
}

// session is the internal, mutable record for one established connection.
// PendingSubject/PendingIssuer hold the identity presented by a renegotiation
// that is waiting for reauthentication; Subject/Issuer stay on the last fully
// authenticated identity until Reauthenticate succeeds.
type session struct {
	SessionID      string `json:"session_id"`
	Subject        string `json:"subject"`
	Issuer         string `json:"issuer"`
	Binding        string `json:"binding"`
	PendingSubject string `json:"pending_subject,omitempty"`
	PendingIssuer  string `json:"pending_issuer,omitempty"`
	Generation     int    `json:"generation"`
	Renegotiations int    `json:"renegotiations"`
	Active         bool   `json:"active"`
	Terminated     bool   `json:"terminated"`
	AuthRequired   bool   `json:"auth_required"`
}

// snapshotData is the on-wire shape of Snapshot/Restore.
type snapshotData struct {
	Config     RenegotiationConfig `json:"config"`
	DeniedPeer int                 `json:"denied_peer"`
	Sessions   map[string]*session `json:"sessions"`
}

// TlsRenegotiationPolicy owns established sessions and applies the
// renegotiation policy to each request. Every state transition runs under mu,
// so concurrent requests for one session are serialized and only one request
// is ever applied at a time.
type TlsRenegotiationPolicy struct {
	cfg        RenegotiationConfig
	mu         sync.Mutex
	sessions   map[string]*session
	deniedPeer int
}

// NewTlsRenegotiationPolicy builds an empty policy with the given settings.
func NewTlsRenegotiationPolicy(cfg RenegotiationConfig) *TlsRenegotiationPolicy {
	return &TlsRenegotiationPolicy{
		cfg:      cfg,
		sessions: make(map[string]*session),
	}
}

// Config returns the settings the policy was built with.
func (p *TlsRenegotiationPolicy) Config() RenegotiationConfig {
	return p.cfg
}

// Establish records the initial handshake identity, issuer and binding value.
func (p *TlsRenegotiationPolicy) Establish(sessionID, subject, issuer, binding string) error {
	if isBlank(sessionID) || isBlank(subject) || isBlank(issuer) || isBlank(binding) {
		return ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, ok := p.sessions[sessionID]; ok {
		return ErrSessionExists
	}

	p.sessions[sessionID] = &session{
		SessionID:  sessionID,
		Subject:    subject,
		Issuer:     issuer,
		Binding:    binding,
		Generation: 1,
		Active:     true,
	}
	return nil
}

// RequestRenegotiation applies the policy to one renegotiation request.
func (p *TlsRenegotiationPolicy) RequestRenegotiation(sessionID, initiator, binding, subject, issuer string) (RenegotiationResult, error) {
	if (initiator != "peer" && initiator != "server") || isBlank(binding) || isBlank(subject) || isBlank(issuer) {
		return RenegotiationResult{}, ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[sessionID]
	if !ok {
		return RenegotiationResult{}, ErrSessionNotFound
	}
	if s.Terminated {
		return RenegotiationResult{}, ErrSessionTerminated
	}

	result := RenegotiationResult{SessionID: sessionID, Generation: s.Generation}

	// While reauthentication is pending the connection carries no traffic and
	// cannot take another renegotiation until Reauthenticate completes.
	if s.AuthRequired {
		result.ReauthRequired = true
		return result, nil
	}

	// Budget exhausted: fail closed and terminate before touching the request.
	if p.cfg.MaxRenegotiations > 0 && s.Renegotiations >= p.cfg.MaxRenegotiations {
		terminate(s)
		return RenegotiationResult{}, ErrRenegotiationLimit
	}

	// Peers may only initiate renegotiation when the policy allows it; a
	// rejected request terminates the connection instead of being ignored.
	if initiator == "peer" && !p.cfg.AllowPeerInitiated {
		p.deniedPeer++
		terminate(s)
		return RenegotiationResult{}, ErrPeerRenegotiationDenied
	}

	// The channel binding must match the first handshake. A mismatch is fatal.
	if binding != s.Binding {
		terminate(s)
		return RenegotiationResult{}, ErrBindingMismatch
	}

	// A new certificate identity cannot reuse the old permissions: the session
	// stays inactive until the new identity is reauthenticated.
	if subject != s.Subject || issuer != s.Issuer {
		s.AuthRequired = true
		s.Active = false
		s.PendingSubject = subject
		s.PendingIssuer = issuer
		result.ReauthRequired = true
		return result, nil
	}

	s.Generation++
	s.Renegotiations++
	result.Generation = s.Generation
	return result, nil
}

// Reauthenticate completes a pending reauthentication for one session.
func (p *TlsRenegotiationPolicy) Reauthenticate(sessionID, credential string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if !s.AuthRequired {
		return ErrNoReauthPending
	}
	if isBlank(credential) {
		return ErrInvalidRequest
	}

	s.Subject = s.PendingSubject
	s.Issuer = s.PendingIssuer
	s.PendingSubject = ""
	s.PendingIssuer = ""
	s.AuthRequired = false
	s.Active = true
	s.Generation++
	s.Renegotiations++
	return nil
}

// Terminate closes one session. Repeated termination is accepted.
func (p *TlsRenegotiationPolicy) Terminate(sessionID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	terminate(s)
	return nil
}

// Lookup returns one session state.
func (p *TlsRenegotiationPolicy) Lookup(sessionID string) (SessionState, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	s, ok := p.sessions[sessionID]
	if !ok {
		return SessionState{}, false
	}
	return toState(s), true
}

// Sessions returns all stored sessions ordered by session identifier.
func (p *TlsRenegotiationPolicy) Sessions() []SessionState {
	p.mu.Lock()
	defer p.mu.Unlock()

	ids := make([]string, 0, len(p.sessions))
	for id := range p.sessions {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]SessionState, 0, len(ids))
	for _, id := range ids {
		out = append(out, toState(p.sessions[id]))
	}
	return out
}

// Stats reports session and renegotiation counters.
func (p *TlsRenegotiationPolicy) Stats() RenegotiationStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	stats := RenegotiationStats{
		Sessions:   len(p.sessions),
		DeniedPeer: p.deniedPeer,
	}
	for _, s := range p.sessions {
		if s.Active {
			stats.Active++
		}
		if s.Terminated {
			stats.Terminated++
		}
		if s.AuthRequired {
			stats.PendingReauth++
		}
		stats.Renegotiations += s.Renegotiations
	}
	return stats
}

// Snapshot exports sessions and counters.
func (p *TlsRenegotiationPolicy) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	sessions := make(map[string]*session, len(p.sessions))
	for id, s := range p.sessions {
		copy := *s
		sessions[id] = &copy
	}

	data, err := json.Marshal(snapshotData{
		Config:     p.cfg,
		DeniedPeer: p.deniedPeer,
		Sessions:   sessions,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the policy state from a snapshot. Malformed or empty
// payloads are rejected without disturbing the current state.
func (p *TlsRenegotiationPolicy) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil || snap.Sessions == nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	sessions := make(map[string]*session, len(snap.Sessions))
	for id, s := range snap.Sessions {
		if s == nil {
			return ErrBadSnapshot
		}
		if isBlank(s.SessionID) {
			s.SessionID = id
		}
		copy := *s
		sessions[id] = &copy
	}

	p.cfg = snap.Config
	p.deniedPeer = snap.DeniedPeer
	p.sessions = sessions
	return nil
}

// terminate marks a session closed while retaining its binding and generation
// for audit. Terminating an already terminated session changes nothing.
func terminate(s *session) {
	s.Active = false
	s.Terminated = true
}

func toState(s *session) SessionState {
	return SessionState{
		SessionID:      s.SessionID,
		Subject:        s.Subject,
		Issuer:         s.Issuer,
		Binding:        s.Binding,
		Generation:     s.Generation,
		Renegotiations: s.Renegotiations,
		Active:         s.Active,
		Terminated:     s.Terminated,
		AuthRequired:   s.AuthRequired,
	}
}

func isBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}
