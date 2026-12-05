package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Errors reported while granting proxy use, binding sessions and writing
// through them.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrInvalidGrant    = errors.New("invalid proxy grant")
	ErrGrantUnknown    = errors.New("proxy grant unknown")
	ErrGrantBudget     = errors.New("proxy grant budget exhausted")
	ErrProxyNotGranted = errors.New("proxy use not granted")
	ErrNestedProxy     = errors.New("nested proxy rejected")
	ErrSessionUnknown  = errors.New("session unknown")
	ErrSessionRevoked  = errors.New("session revoked")
	ErrSessionExpired  = errors.New("session expired")
	ErrSessionBudget   = errors.New("session budget exhausted")
	ErrReadOnly        = errors.New("session is read only")
	ErrBadSnapshot     = errors.New("malformed proxy snapshot")
)

// ProxyConfig carries the bounds on live sessions and grants per grantor.
// A non-positive MaxSessions or MaxGrantsPerGrantor means no bound.
type ProxyConfig struct {
	MaxSessions         int
	MaxGrantsPerGrantor int
}

// ProxyGrant allows one authenticated identity to act as another
// authorization identity until the given moment.
type ProxyGrant struct {
	Grantor   string
	Grantee   string
	ExpiresAt time.Time
}

// Session is one established external authentication session.
type Session struct {
	SessionID       string
	AuthenticatedAs string
	AuthorizedAs    string
	Mechanism       string
	IssuedAt        time.Time
	ExpiresAt       time.Time
	Proxy           bool
	Revoked         bool
}

// ProxyStats reports session, grant and write activity.
type ProxyStats struct {
	Sessions        int
	ProxySessions   int
	Grants          int
	RevokedSessions int
	Writes          int
}

const proxySnapshotVersion = 1

type proxyGrantKey struct {
	grantor string
	grantee string
}

type proxySnapshotPayload struct {
	Version  int          `json:"version"`
	Sequence uint64       `json:"sequence"`
	Writes   int          `json:"writes"`
	Grants   []ProxyGrant `json:"grants"`
	Sessions []Session    `json:"sessions"`
}

// AuthzidProxyArbiter owns proxy grants and the sessions built from external
// authentication results. Every state transition and every check-then-act
// sequence runs under mu so that revocation, grant changes and writes are
// linearizable and never observe a half-updated state.
type AuthzidProxyArbiter struct {
	cfg ProxyConfig
	now time.Time
	mu  sync.Mutex

	grants   map[proxyGrantKey]ProxyGrant
	sessions map[string]Session
	sequence uint64
	writes   int
}

// NewAuthzidProxyArbiter builds an empty arbiter with the given bounds.
func NewAuthzidProxyArbiter(cfg ProxyConfig) *AuthzidProxyArbiter {
	return &AuthzidProxyArbiter{
		cfg:      cfg,
		grants:   make(map[proxyGrantKey]ProxyGrant),
		sessions: make(map[string]Session),
	}
}

// Config returns the bounds the arbiter was built with.
func (a *AuthzidProxyArbiter) Config() ProxyConfig {
	return a.cfg
}

// SetNow moves the module clock used for grant and session validity.
func (a *AuthzidProxyArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// currentTime returns the configured clock moment and falls back to the wall
// clock when SetNow has never been called. The caller must hold a.mu.
func (a *AuthzidProxyArbiter) currentTime() time.Time {
	if a.now.IsZero() {
		return time.Now()
	}
	return a.now
}

func normalizeIdentity(value string) string {
	return strings.TrimSpace(value)
}

// grantIsLive reports whether the (grantor, grantee) pair currently holds an
// unexpired grant. Time boundaries are fail-closed: the expiry instant
// itself is already expired. The caller must hold a.mu.
func (a *AuthzidProxyArbiter) grantIsLive(grantor, grantee string, now time.Time) bool {
	grant, ok := a.grants[proxyGrantKey{grantor: grantor, grantee: grantee}]
	if !ok {
		return false
	}
	return now.Before(grant.ExpiresAt)
}

// nextSessionID returns a process-unique identifier. The caller must hold
// a.mu. The sequence is persisted by snapshots so restored state cannot
// collide with freshly issued identifiers.
func (a *AuthzidProxyArbiter) nextSessionID() string {
	a.sequence++
	return fmt.Sprintf("proxy-session-%d", a.sequence)
}

// GrantProxy records or refreshes one proxy grant. A repeat grant for the
// same pair only extends the deadline and does not consume another budget
// slot. The whole validation and update is atomic under a.mu.
func (a *AuthzidProxyArbiter) GrantProxy(grantor, grantee string, expiresAt time.Time) error {
	grantor = normalizeIdentity(grantor)
	grantee = normalizeIdentity(grantee)
	if grantor == "" || grantee == "" || grantor == grantee {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.currentTime()
	if !expiresAt.After(now) {
		return ErrInvalidGrant
	}

	key := proxyGrantKey{grantor: grantor, grantee: grantee}
	if _, exists := a.grants[key]; !exists && a.cfg.MaxGrantsPerGrantor > 0 {
		used := 0
		for existing := range a.grants {
			if existing.grantor == grantor {
				used++
			}
		}
		if used >= a.cfg.MaxGrantsPerGrantor {
			return ErrGrantBudget
		}
	}

	a.grants[key] = ProxyGrant{Grantor: grantor, Grantee: grantee, ExpiresAt: expiresAt}
	return nil
}

// RevokeProxy deletes one proxy grant pair. Revocation is atomic with
// respect to concurrent refreshes, binds and writes.
func (a *AuthzidProxyArbiter) RevokeProxy(grantor, grantee string) error {
	grantor = normalizeIdentity(grantor)
	grantee = normalizeIdentity(grantee)

	a.mu.Lock()
	defer a.mu.Unlock()

	key := proxyGrantKey{grantor: grantor, grantee: grantee}
	if _, ok := a.grants[key]; !ok {
		return ErrGrantUnknown
	}
	delete(a.grants, key)
	return nil
}

// Bind establishes one session from an external authentication result and the
// requested authorization identity. Equal (or empty) authorization identity
// yields a direct session; a differing authorization identity requires a
// live proxy grant.
func (a *AuthzidProxyArbiter) Bind(authnID, authzID, mechanism string, ttl time.Duration) (Session, error) {
	authnID = normalizeIdentity(authnID)
	authzID = normalizeIdentity(authzID)
	mechanism = normalizeIdentity(mechanism)
	if authnID == "" || mechanism == "" || ttl <= 0 {
		return Session{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	now := a.currentTime()
	if authzID == "" {
		authzID = authnID
	}
	proxy := authzID != authnID
	if proxy && !a.grantIsLive(authnID, authzID, now) {
		return Session{}, ErrProxyNotGranted
	}

	if a.cfg.MaxSessions > 0 && len(a.sessions) >= a.cfg.MaxSessions {
		return Session{}, ErrSessionBudget
	}

	session := Session{
		SessionID:       a.nextSessionID(),
		AuthenticatedAs: authnID,
		AuthorizedAs:    authzID,
		Mechanism:       mechanism,
		IssuedAt:        now,
		ExpiresAt:       now.Add(ttl),
		Proxy:           proxy,
	}
	a.sessions[session.SessionID] = session
	return session, nil
}

// Impersonate derives a proxy session from a live direct session. Proxy
// sessions cannot be impersonated again, so delegation is never transitive.
func (a *AuthzidProxyArbiter) Impersonate(sessionID, targetAuthzID string) (Session, error) {
	target := normalizeIdentity(targetAuthzID)
	if target == "" {
		return Session{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	source, ok := a.sessions[sessionID]
	if !ok {
		return Session{}, ErrSessionUnknown
	}
	if source.Proxy {
		return Session{}, ErrNestedProxy
	}
	if source.Revoked {
		return Session{}, ErrSessionRevoked
	}
	now := a.currentTime()
	if !now.Before(source.ExpiresAt) {
		return Session{}, ErrSessionExpired
	}
	if !a.grantIsLive(source.AuthenticatedAs, target, now) {
		return Session{}, ErrProxyNotGranted
	}

	session := Session{
		SessionID:       a.nextSessionID(),
		AuthenticatedAs: source.AuthenticatedAs,
		AuthorizedAs:    target,
		Mechanism:       source.Mechanism,
		IssuedAt:        now,
		ExpiresAt:       source.ExpiresAt,
		Proxy:           true,
	}
	a.sessions[session.SessionID] = session
	return session, nil
}

// Write validates the session and its current proxy grant and records one
// successful write. Revoked sessions are rejected first; expired sessions
// then fail with ErrSessionExpired; proxy sessions whose grant expired or was
// revoked degrade to read-only. Rejected writes are not counted.
func (a *AuthzidProxyArbiter) Write(sessionID, record string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionUnknown
	}
	if session.Revoked {
		return ErrSessionRevoked
	}

	now := a.currentTime()
	if !now.Before(session.ExpiresAt) {
		return ErrSessionExpired
	}
	if session.Proxy && !a.grantIsLive(session.AuthenticatedAs, session.AuthorizedAs, now) {
		return ErrReadOnly
	}

	a.writes++
	return nil
}

// RevokeSession retires one session immediately. The revocation flag is kept
// so the session remains queryable with its revoked marker.
func (a *AuthzidProxyArbiter) RevokeSession(sessionID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	session, ok := a.sessions[sessionID]
	if !ok {
		return ErrSessionUnknown
	}
	if session.Revoked {
		return ErrSessionRevoked
	}

	session.Revoked = true
	a.sessions[sessionID] = session
	return nil
}

// Session returns one session record by identifier. Revoked sessions remain
// available with their Revoked marker set.
func (a *AuthzidProxyArbiter) Session(sessionID string) (Session, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	session, ok := a.sessions[sessionID]
	return session, ok
}

// Stats reports sessions, proxy sessions, grants, revocations and writes.
func (a *AuthzidProxyArbiter) Stats() ProxyStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := ProxyStats{
		Sessions: len(a.sessions),
		Grants:   len(a.grants),
		Writes:   a.writes,
	}
	for _, session := range a.sessions {
		if session.Proxy {
			stats.ProxySessions++
		}
		if session.Revoked {
			stats.RevokedSessions++
		}
	}
	return stats
}

// Snapshot exports grants, sessions, revocation markers, deadlines and the
// write counter as a self-describing JSON payload.
func (a *AuthzidProxyArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	payload := proxySnapshotPayload{
		Version:  proxySnapshotVersion,
		Sequence: a.sequence,
		Writes:   a.writes,
		Grants:   make([]ProxyGrant, 0, len(a.grants)),
		Sessions: make([]Session, 0, len(a.sessions)),
	}
	for _, grant := range a.grants {
		payload.Grants = append(payload.Grants, grant)
	}
	for _, session := range a.sessions {
		payload.Sessions = append(payload.Sessions, session)
	}
	return json.Marshal(payload)
}

// Restore replaces the whole arbiter state from a snapshot. Empty or
// malformed payloads return ErrBadSnapshot without mutating the current
// state. Expired grants stay expired because their absolute deadlines are
// restored verbatim.
func (a *AuthzidProxyArbiter) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var payload proxySnapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if err := payload.validate(); err != nil {
		return ErrBadSnapshot
	}

	grants := make(map[proxyGrantKey]ProxyGrant, len(payload.Grants))
	for _, grant := range payload.Grants {
		grants[proxyGrantKey{grantor: grant.Grantor, grantee: grant.Grantee}] = grant
	}
	sessions := make(map[string]Session, len(payload.Sessions))
	for _, session := range payload.Sessions {
		sessions[session.SessionID] = session
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.grants = grants
	a.sessions = sessions
	a.sequence = payload.Sequence
	a.writes = payload.Writes
	return nil
}

func (p proxySnapshotPayload) validate() error {
	if p.Version != proxySnapshotVersion {
		return ErrBadSnapshot
	}
	for _, grant := range p.Grants {
		if grant.Grantor == "" || grant.Grantee == "" || grant.Grantor == grant.Grantee {
			return ErrBadSnapshot
		}
	}
	seenSessions := make(map[string]struct{}, len(p.Sessions))
	for _, session := range p.Sessions {
		if session.SessionID == "" || session.AuthenticatedAs == "" || session.Mechanism == "" {
			return ErrBadSnapshot
		}
		if _, duplicate := seenSessions[session.SessionID]; duplicate {
			return ErrBadSnapshot
		}
		seenSessions[session.SessionID] = struct{}{}
	}
	return nil
}
