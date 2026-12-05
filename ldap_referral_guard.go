package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering hosts and following referrals.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrInvalidState       = errors.New("invalid session state")
	ErrUnknownHost        = errors.New("unknown host")
	ErrHostNotRegistered  = errors.New("host not registered")
	ErrSessionExists      = errors.New("session already exists")
	ErrSessionNotFound    = errors.New("session not found")
	ErrRebindRequired     = errors.New("session requires rebind")
	ErrUnregisteredTarget = errors.New("referral target not registered")
	ErrInsecureTarget     = errors.New("referral target cannot use secure transport")
	ErrReferralLoop       = errors.New("referral loops back to a visited host")
	ErrHopLimit           = errors.New("referral hop limit reached")
	ErrAliasConflict      = errors.New("host alias already mapped")
	ErrBadSnapshot        = errors.New("malformed referral snapshot")
)

// ReferralConfig bounds the number of followed referrals. A non-positive
// value means no referral may be followed.
type ReferralConfig struct {
	MaxHops int
}

// Referral is one directory reference returned to a query session.
type Referral struct {
	TargetHost string
	BaseDN     string
	TLS        bool
}

// SessionInfo is the observable state of one directory query session.
type SessionInfo struct {
	ID         string
	Host       string
	Credential string
	Secure     bool
	Hops       int
	Visited    []string
	State      string
}

// QueryInfo reports the host and hop count attached to one query.
type QueryInfo struct {
	SessionID string
	Host      string
	BaseDN    string
	Hops      int
}

// ReferralDecision reports whether a referral was followed and how the
// credential was handled.
type ReferralDecision struct {
	Follow              bool
	TargetHost          string
	KeepCredential      bool
	CredentialForwarded bool
	RebindRequired      bool
	Reason              string
}

// ReferralStats counts sessions, referrals, follows and rejections.
type ReferralStats struct {
	Sessions  int
	Referrals int
	Followed  int
	Rejected  int
}

// LdapReferralGuard owns registered hosts, aliases and query sessions and
// guards each referral against the target list, transport rules and hop bound.
type LdapReferralGuard struct {
	cfg ReferralConfig
	mu  sync.Mutex
}

// NewLdapReferralGuard builds an empty guard with the given hop bound.
func NewLdapReferralGuard(cfg ReferralConfig) *LdapReferralGuard {
	return &LdapReferralGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *LdapReferralGuard) Config() ReferralConfig {
	return g.cfg
}

// RegisterHost adds one directory host to the registered set.
func (g *LdapReferralGuard) RegisterHost(host string) error {
	return errNotImplemented
}

// RegisterAlias maps one host alias to a registered canonical host.
func (g *LdapReferralGuard) RegisterAlias(alias, canonical string) error {
	return errNotImplemented
}

// IsRegistered reports whether a host or alias resolves to a registered host.
func (g *LdapReferralGuard) IsRegistered(host string) bool {
	return false
}

// Open starts one query session bound to a registered host.
func (g *LdapReferralGuard) Open(sessionID, host, credential string, secure bool) (SessionInfo, error) {
	return SessionInfo{}, errNotImplemented
}

// Query records one query and reports the current host and hop count.
func (g *LdapReferralGuard) Query(sessionID, baseDN string) (QueryInfo, error) {
	return QueryInfo{}, errNotImplemented
}

// Refer evaluates and follows or rejects one referral.
func (g *LdapReferralGuard) Refer(sessionID string, ref Referral) (ReferralDecision, error) {
	return ReferralDecision{}, errNotImplemented
}

// Rebind attaches a fresh credential after a cross-host referral.
func (g *LdapReferralGuard) Rebind(sessionID, credential string, secure bool) (SessionInfo, error) {
	return SessionInfo{}, errNotImplemented
}

// Session returns the observable state of one session.
func (g *LdapReferralGuard) Session(sessionID string) (SessionInfo, bool) {
	return SessionInfo{}, false
}

// Close terminates one query session.
func (g *LdapReferralGuard) Close(sessionID string) error {
	return errNotImplemented
}

// Stats reports open sessions and referral counters.
func (g *LdapReferralGuard) Stats() ReferralStats {
	return ReferralStats{}
}

// Snapshot exports hosts, aliases and sessions.
func (g *LdapReferralGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *LdapReferralGuard) Restore(data []byte) error {
	return errNotImplemented
}
