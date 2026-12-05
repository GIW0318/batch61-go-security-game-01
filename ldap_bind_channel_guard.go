package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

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

const (
	layerPlaintext = "plaintext"
	layerTLS       = "tls"
)

// connState holds the mutable, per-connection bookkeeping that is not part of
// the public LdapConnection view.
type connState struct {
	ID             string `json:"id"`
	SecurityLayer  string `json:"security_layer"`
	ChannelBinding string `json:"channel_binding"`
	Generation     int    `json:"generation"`
	Exempt         bool   `json:"exempt"`
	BoundDN        string `json:"bound_dn"`
	BoundPassword  string `json:"bound_password"`
	SessionID      string `json:"session_id"`
	Attempts       int    `json:"attempts"`
	ReferenceHops  int    `json:"reference_hops"`
	Active         bool   `json:"active"`
}

func (c *connState) view() LdapConnection {
	return LdapConnection{
		ID:             c.ID,
		SecurityLayer:  c.SecurityLayer,
		ChannelBinding: c.ChannelBinding,
		Generation:     c.Generation,
		Exempt:         c.Exempt,
		BoundDN:        c.BoundDN,
		Attempts:       c.Attempts,
		ReferenceHops:  c.ReferenceHops,
		Active:         c.Active,
	}
}

// snapshotState is the serialized form of the whole guard.
type snapshotState struct {
	Marker            string       `json:"snapshot"`
	Generation        int          `json:"generation"`
	SessionSequence   int          `json:"session_sequence"`
	Policies          []LdapPolicy `json:"policies"`
	Connections       []*connState `json:"connections"`
	Bindings          int          `json:"bindings"`
	Rejected          int          `json:"rejected"`
	References        int          `json:"references"`
	AnonymousRejected int          `json:"anonymous_rejected"`
}

// LdapBindChannelGuard owns connection state, policy generations and reference
// hops. Every public operation takes the single mutex so the policy generation
// recorded at connection creation can never be rewritten by a later policy
// change.
type LdapBindChannelGuard struct {
	cfg               LdapGuardConfig
	mu                sync.Mutex
	generation        int
	sessionSequence   int
	policies          []LdapPolicy
	connections       map[string]*connState
	bindings          int
	rejected          int
	references        int
	anonymousRejected int
}

// NewLdapBindChannelGuard builds a guard with the given bounds and a permissive
// first policy generation.
func NewLdapBindChannelGuard(cfg LdapGuardConfig) *LdapBindChannelGuard {
	g := &LdapBindChannelGuard{
		cfg:         cfg,
		generation:  1,
		connections: make(map[string]*connState),
	}
	g.policies = []LdapPolicy{{}}
	return g
}

// Config returns the bounds the guard was built with.
func (g *LdapBindChannelGuard) Config() LdapGuardConfig {
	return g.cfg
}

// Policy returns the current directory policy.
func (g *LdapBindChannelGuard) Policy() LdapPolicy {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.policies[g.generation-1]
}

// SetPolicy installs a new policy generation and returns its number. Existing
// connections keep the generation they were created under.
func (g *LdapBindChannelGuard) SetPolicy(p LdapPolicy) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation++
	g.policies = append(g.policies, p)
	return g.generation
}

// NewConnection registers one connection under the current policy generation.
func (g *LdapBindChannelGuard) NewConnection(connID, securityLayer string) error {
	if strings.TrimSpace(connID) == "" || (securityLayer != layerPlaintext && securityLayer != layerTLS) {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.connections[connID]; exists {
		return ErrConnectionExists
	}
	g.connections[connID] = &connState{
		ID:            connID,
		SecurityLayer: securityLayer,
		Generation:    g.generation,
		Active:        true,
	}
	return nil
}

// SetChannelBinding records the endpoint channel binding of one protected
// connection.
func (g *LdapBindChannelGuard) SetChannelBinding(connID, value string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.connections[connID]
	if !ok {
		return ErrConnectionNotFound
	}
	if conn.SecurityLayer != layerTLS {
		return ErrChannelUnavailable
	}
	if strings.TrimSpace(value) == "" {
		return ErrInvalidRequest
	}
	if conn.ChannelBinding == "" {
		conn.ChannelBinding = value
		return nil
	}
	if conn.ChannelBinding != value {
		return ErrChannelMismatch
	}
	return nil
}

// SetExempt marks one connection exempt from signature and channel binding
// requirements.
func (g *LdapBindChannelGuard) SetExempt(connID string, exempt bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.connections[connID]
	if !ok {
		return ErrConnectionNotFound
	}
	conn.Exempt = exempt
	return nil
}

// Bind evaluates one bind request against the connection generation policy and
// returns the established session.
func (g *LdapBindChannelGuard) Bind(req LdapBindRequest) (LdapBindResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.connections[req.ConnectionID]
	if !ok {
		return LdapBindResult{}, ErrConnectionNotFound
	}
	if g.cfg.MaxBindAttemptsPerConnection > 0 && conn.Attempts >= g.cfg.MaxBindAttemptsPerConnection {
		return LdapBindResult{}, ErrBindLimit
	}
	// Every request that passes the gate consumes one attempt, including the
	// ones later rejected by policy or validation.
	conn.Attempts++

	if conn.BoundDN != "" {
		if !req.Anonymous && req.BindDN == conn.BoundDN && req.Password == conn.BoundPassword {
			return g.sessionResult(conn), nil
		}
		return LdapBindResult{}, ErrAlreadyBound
	}

	policy := g.policies[conn.Generation-1]

	if req.Anonymous {
		if policy.RequireSigned {
			g.rejected++
			g.anonymousRejected++
			return LdapBindResult{}, ErrBindRejected
		}
		return LdapBindResult{}, ErrInvalidRequest
	}

	if strings.TrimSpace(req.BindDN) == "" || req.Password == "" {
		return LdapBindResult{}, ErrInvalidRequest
	}

	if !conn.Exempt {
		if policy.RequireSigned && !req.Signed {
			g.rejected++
			return LdapBindResult{}, ErrBindRejected
		}
		if policy.RequireChannelBinding {
			if conn.ChannelBinding == "" || req.ChannelBinding != conn.ChannelBinding {
				g.rejected++
				return LdapBindResult{}, ErrBindRejected
			}
		}
	}

	conn.BoundDN = req.BindDN
	conn.BoundPassword = req.Password
	g.sessionSequence++
	conn.SessionID = fmt.Sprintf("session-%d", g.sessionSequence)
	g.bindings++
	return g.sessionResult(conn), nil
}

func (g *LdapBindChannelGuard) sessionResult(conn *connState) LdapBindResult {
	return LdapBindResult{
		ConnectionID: conn.ID,
		BindDN:       conn.BoundDN,
		SessionID:    conn.SessionID,
		Generation:   conn.Generation,
	}
}

// FollowReference creates the target connection for a reference and applies the
// current policy generation to it.
func (g *LdapBindChannelGuard) FollowReference(sourceConnID, targetConnID string) error {
	if strings.TrimSpace(targetConnID) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	source, ok := g.connections[sourceConnID]
	if !ok {
		return ErrConnectionNotFound
	}
	if _, exists := g.connections[targetConnID]; exists {
		return ErrConnectionExists
	}
	hops := source.ReferenceHops + 1
	if g.cfg.MaxReferenceHops > 0 && hops > g.cfg.MaxReferenceHops {
		return ErrReferenceLimit
	}
	g.connections[targetConnID] = &connState{
		ID:            targetConnID,
		SecurityLayer: source.SecurityLayer,
		Generation:    g.generation,
		ReferenceHops: hops,
		Active:        true,
	}
	g.references++
	return nil
}

// LookupConnection returns one connection and the policy generation it keeps.
func (g *LdapBindChannelGuard) LookupConnection(connID string) (LdapConnection, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	conn, ok := g.connections[connID]
	if !ok {
		return LdapConnection{}, false
	}
	return conn.view(), true
}

// Stats reports connections, bindings and counters.
func (g *LdapBindChannelGuard) Stats() LdapStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := LdapStats{
		Connections:       len(g.connections),
		Bindings:          g.bindings,
		Rejected:          g.rejected,
		References:        g.references,
		Generations:       g.generation,
		AnonymousRejected: g.anonymousRejected,
	}
	for _, conn := range g.connections {
		if conn.Exempt {
			stats.ExemptConnections++
		}
	}
	return stats
}

// Snapshot exports policy generations, connections and counters.
func (g *LdapBindChannelGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := snapshotState{
		Marker:            "ldap-bind-channel-guard-v1",
		Generation:        g.generation,
		SessionSequence:   g.sessionSequence,
		Policies:          append([]LdapPolicy(nil), g.policies...),
		Connections:       make([]*connState, 0, len(g.connections)),
		Bindings:          g.bindings,
		Rejected:          g.rejected,
		References:        g.references,
		AnonymousRejected: g.anonymousRejected,
	}
	for _, conn := range g.connections {
		copyConn := *conn
		snap.Connections = append(snap.Connections, &copyConn)
	}
	data, err := json.Marshal(&snap)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the guard state from a snapshot. A malformed or empty
// payload returns ErrBadSnapshot and leaves the existing state untouched.
func (g *LdapBindChannelGuard) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotState
	decoder := json.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Marker != "ldap-bind-channel-guard-v1" ||
		snap.Generation < 1 ||
		len(snap.Policies) != snap.Generation ||
		len(snap.Connections) == 0 && snap.Bindings > 0 {
		return ErrBadSnapshot
	}

	restored := make(map[string]*connState, len(snap.Connections))
	for _, conn := range snap.Connections {
		if conn == nil || strings.TrimSpace(conn.ID) == "" ||
			(conn.SecurityLayer != layerPlaintext && conn.SecurityLayer != layerTLS) ||
			conn.Generation < 1 || conn.Generation > snap.Generation {
			return ErrBadSnapshot
		}
		if _, duplicate := restored[conn.ID]; duplicate {
			return ErrBadSnapshot
		}
		copyConn := *conn
		restored[conn.ID] = &copyConn
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation = snap.Generation
	g.sessionSequence = snap.SessionSequence
	g.policies = append([]LdapPolicy(nil), snap.Policies...)
	g.connections = restored
	g.bindings = snap.Bindings
	g.rejected = snap.Rejected
	g.references = snap.References
	g.anonymousRejected = snap.AnonymousRejected
	return nil
}
