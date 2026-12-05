package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// AuthzidProxyArbiter owns proxy grants and the sessions built from external
// authentication results.
type AuthzidProxyArbiter struct {
	cfg ProxyConfig
	now time.Time
	mu  sync.Mutex
}

// NewAuthzidProxyArbiter builds an empty arbiter with the given bounds.
func NewAuthzidProxyArbiter(cfg ProxyConfig) *AuthzidProxyArbiter {
	return &AuthzidProxyArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *AuthzidProxyArbiter) Config() ProxyConfig {
	return a.cfg
}

// SetNow moves the module clock used for grant and session validity.
func (a *AuthzidProxyArbiter) SetNow(now time.Time) {
	a.now = now
}

// GrantProxy records or refreshes one proxy grant.
func (a *AuthzidProxyArbiter) GrantProxy(grantor, grantee string, expiresAt time.Time) error {
	return errNotImplemented
}

// RevokeProxy removes one proxy grant.
func (a *AuthzidProxyArbiter) RevokeProxy(grantor, grantee string) error {
	return errNotImplemented
}

// Bind establishes one session from an external authentication result and the
// requested authorization identity.
func (a *AuthzidProxyArbiter) Bind(authnID, authzID, mechanism string, ttl time.Duration) (Session, error) {
	return Session{}, errNotImplemented
}

// Impersonate establishes a further session from an existing direct session.
func (a *AuthzidProxyArbiter) Impersonate(sessionID, targetAuthzID string) (Session, error) {
	return Session{}, errNotImplemented
}

// Write appends one record through a session after its current grant and
// session validity are checked.
func (a *AuthzidProxyArbiter) Write(sessionID, record string) error {
	return errNotImplemented
}

// RevokeSession retires one session immediately.
func (a *AuthzidProxyArbiter) RevokeSession(sessionID string) error {
	return errNotImplemented
}

// Session returns one session record by identifier.
func (a *AuthzidProxyArbiter) Session(sessionID string) (Session, bool) {
	return Session{}, false
}

// Stats reports sessions, proxy sessions, grants, revocations and writes.
func (a *AuthzidProxyArbiter) Stats() ProxyStats {
	return ProxyStats{}
}

// Snapshot exports grants, sessions and counters.
func (a *AuthzidProxyArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *AuthzidProxyArbiter) Restore(data []byte) error {
	return errNotImplemented
}
