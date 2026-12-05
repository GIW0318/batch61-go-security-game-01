package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating connections, evaluating bindings and
// following references.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrConnectionExists   = errors.New("connection already exists")
	ErrConnectionNotFound = errors.New("connection not found")
	ErrChannelUnavailable = errors.New("channel binding unavailable")
	ErrChannelMismatch    = errors.New("channel binding mismatch")
	ErrBindRejected       = errors.New("bind rejected by policy")
	ErrBindLimit          = errors.New("bind attempt limit reached")
	ErrAlreadyBound       = errors.New("connection already bound to another identity")
	ErrReferenceLimit     = errors.New("reference hop limit reached")
	ErrBadSnapshot        = errors.New("malformed ldap guard snapshot")
)

// LdapGuardConfig carries the per-connection bind attempt bound and the
// reference hop bound. Non-positive values mean no bound.
type LdapGuardConfig struct {
	MaxBindAttemptsPerConnection int
	MaxReferenceHops             int
}

// LdapPolicy is the binding policy of one directory generation.
type LdapPolicy struct {
	RequireSigned         bool
	RequireChannelBinding bool
}

// LdapConnection is one connection and the policy generation it was created
// under.
type LdapConnection struct {
	ID             string
	SecurityLayer  string
	ChannelBinding string
	Generation     int
	Exempt         bool
	BoundDN        string
	Attempts       int
	ReferenceHops  int
	Active         bool
}

// LdapBindRequest is one bind request received on a connection.
type LdapBindRequest struct {
	ConnectionID   string
	BindDN         string
	Password       string
	Anonymous      bool
	Signed         bool
	ChannelBinding string
}

// LdapBindResult is the session established by an accepted bind.
type LdapBindResult struct {
	ConnectionID string
	BindDN       string
	SessionID    string
	Generation   int
}

// LdapStats reports connections, bindings and counters.
type LdapStats struct {
	Connections       int
	Bindings          int
	Rejected          int
	References        int
	Generations       int
	ExemptConnections int
	AnonymousRejected int
}

// LdapBindChannelGuard owns connection state, policy generations and reference
// hops.
type LdapBindChannelGuard struct {
	cfg LdapGuardConfig
	mu  sync.Mutex
}

// NewLdapBindChannelGuard builds a guard with the given bounds and a permissive
// first policy generation.
func NewLdapBindChannelGuard(cfg LdapGuardConfig) *LdapBindChannelGuard {
	return &LdapBindChannelGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *LdapBindChannelGuard) Config() LdapGuardConfig {
	return g.cfg
}

// Policy returns the current directory policy.
func (g *LdapBindChannelGuard) Policy() LdapPolicy {
	return LdapPolicy{}
}

// SetPolicy installs a new policy generation and returns its number. Existing
// connections keep the generation they were created under.
func (g *LdapBindChannelGuard) SetPolicy(p LdapPolicy) int {
	return 0
}

// NewConnection registers one connection under the current policy generation.
func (g *LdapBindChannelGuard) NewConnection(connID, securityLayer string) error {
	return errNotImplemented
}

// SetChannelBinding records the endpoint channel binding of one protected
// connection.
func (g *LdapBindChannelGuard) SetChannelBinding(connID, value string) error {
	return errNotImplemented
}

// SetExempt marks one connection exempt from signature and channel binding
// requirements.
func (g *LdapBindChannelGuard) SetExempt(connID string, exempt bool) error {
	return errNotImplemented
}

// Bind evaluates one bind request against the connection generation policy and
// returns the established session.
func (g *LdapBindChannelGuard) Bind(req LdapBindRequest) (LdapBindResult, error) {
	return LdapBindResult{}, errNotImplemented
}

// FollowReference creates the target connection for a reference and applies the
// current policy generation to it.
func (g *LdapBindChannelGuard) FollowReference(sourceConnID, targetConnID string) error {
	return errNotImplemented
}

// LookupConnection returns one connection and the policy generation it keeps.
func (g *LdapBindChannelGuard) LookupConnection(connID string) (LdapConnection, bool) {
	return LdapConnection{}, false
}

// Stats reports connections, bindings and counters.
func (g *LdapBindChannelGuard) Stats() LdapStats {
	return LdapStats{}
}

// Snapshot exports policy generations, connections and counters.
func (g *LdapBindChannelGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the guard state from a snapshot.
func (g *LdapBindChannelGuard) Restore(data []byte) error {
	return errNotImplemented
}
