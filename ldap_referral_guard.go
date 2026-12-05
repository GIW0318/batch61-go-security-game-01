package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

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

// Session states.
const (
	stateBound     = "bound"
	stateRebinding = "rebinding"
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

type session struct {
	id         string
	host       string
	credential string
	secure     bool
	hops       int
	visited    []string
	state      string
}

func (s *session) info() SessionInfo {
	visited := make([]string, len(s.visited))
	copy(visited, s.visited)
	return SessionInfo{
		ID:         s.id,
		Host:       s.host,
		Credential: s.credential,
		Secure:     s.secure,
		Hops:       s.hops,
		Visited:    visited,
		State:      s.state,
	}
}

func (s *session) hasVisited(host string) bool {
	for _, v := range s.visited {
		if v == host {
			return true
		}
	}
	return false
}

// LdapReferralGuard owns registered hosts, aliases and query sessions and
// guards each referral against the target list, transport rules and hop bound.
type LdapReferralGuard struct {
	cfg       ReferralConfig
	mu        sync.Mutex
	hosts     map[string]struct{}
	aliases   map[string]string
	sessions  map[string]*session
	referrals int
	followed  int
	rejected  int
}

// NewLdapReferralGuard builds an empty guard with the given hop bound.
func NewLdapReferralGuard(cfg ReferralConfig) *LdapReferralGuard {
	return &LdapReferralGuard{
		cfg:      cfg,
		hosts:    make(map[string]struct{}),
		aliases:  make(map[string]string),
		sessions: make(map[string]*session),
	}
}

// Config returns the limits the guard was built with.
func (g *LdapReferralGuard) Config() ReferralConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// normalizeHost lowercases a host name and strips any trailing dots.
func normalizeHost(host string) string {
	return strings.TrimRight(strings.ToLower(strings.TrimSpace(host)), ".")
}

// canonical resolves an alias to its registered host.
func (g *LdapReferralGuard) canonical(host string) string {
	if target, ok := g.aliases[host]; ok {
		return target
	}
	return host
}

// RegisterHost adds one directory host to the registered set.
func (g *LdapReferralGuard) RegisterHost(host string) error {
	host = normalizeHost(host)
	if host == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hosts[host] = struct{}{}
	return nil
}

// RegisterAlias maps one host alias to a registered canonical host.
func (g *LdapReferralGuard) RegisterAlias(alias, canonical string) error {
	alias = normalizeHost(alias)
	canonical = normalizeHost(canonical)
	if alias == "" || canonical == "" {
		return ErrInvalidRequest
	}
	if alias == canonical {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.hosts[alias]; ok {
		return ErrInvalidRequest
	}
	if _, ok := g.hosts[canonical]; !ok {
		return ErrUnknownHost
	}
	if existing, ok := g.aliases[alias]; ok {
		if existing == canonical {
			return nil
		}
		return ErrAliasConflict
	}
	g.aliases[alias] = canonical
	return nil
}

// IsRegistered reports whether a host or alias resolves to a registered host.
func (g *LdapReferralGuard) IsRegistered(host string) bool {
	host = normalizeHost(host)
	if host == "" {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.hosts[host]; ok {
		return true
	}
	_, ok := g.aliases[host]
	return ok
}

// Open starts one query session bound to a registered host.
func (g *LdapReferralGuard) Open(sessionID, host, credential string, secure bool) (SessionInfo, error) {
	host = normalizeHost(host)
	if strings.TrimSpace(sessionID) == "" || host == "" || strings.TrimSpace(credential) == "" {
		return SessionInfo{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	canonical := g.canonical(host)
	if _, ok := g.hosts[canonical]; !ok {
		return SessionInfo{}, ErrHostNotRegistered
	}
	if _, ok := g.sessions[sessionID]; ok {
		return SessionInfo{}, ErrSessionExists
	}
	s := &session{
		id:         sessionID,
		host:       canonical,
		credential: credential,
		secure:     secure,
		visited:    []string{canonical},
		state:      stateBound,
	}
	g.sessions[sessionID] = s
	return s.info(), nil
}

// Query records one query and reports the current host and hop count.
func (g *LdapReferralGuard) Query(sessionID, baseDN string) (QueryInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[sessionID]
	if !ok {
		return QueryInfo{}, ErrSessionNotFound
	}
	if s.state != stateBound {
		return QueryInfo{}, ErrRebindRequired
	}
	if strings.TrimSpace(baseDN) == "" {
		return QueryInfo{}, ErrInvalidRequest
	}
	return QueryInfo{
		SessionID: s.id,
		Host:      s.host,
		BaseDN:    baseDN,
		Hops:      s.hops,
	}, nil
}

// Refer evaluates and follows or rejects one referral.
func (g *LdapReferralGuard) Refer(sessionID string, ref Referral) (ReferralDecision, error) {
	target := normalizeHost(ref.TargetHost)
	if target == "" {
		return ReferralDecision{}, ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[sessionID]
	if !ok {
		return ReferralDecision{}, ErrSessionNotFound
	}
	if s.state != stateBound {
		g.referrals++
		g.rejected++
		return ReferralDecision{
			Follow:         false,
			TargetHost:     target,
			RebindRequired: true,
			Reason:         "session awaits rebind",
		}, ErrRebindRequired
	}
	canonical, registered := g.resolve(target)
	if !registered {
		g.referrals++
		g.rejected++
		return ReferralDecision{
			Follow:     false,
			TargetHost: target,
			Reason:     "target host is not registered",
		}, ErrUnregisteredTarget
	}
	if canonical == s.host {
		g.referrals++
		g.followed++
		return ReferralDecision{
			Follow:         true,
			TargetHost:     canonical,
			KeepCredential: true,
		}, nil
	}
	if g.cfg.MaxHops <= 0 || s.hops+1 > g.cfg.MaxHops {
		g.referrals++
		g.rejected++
		delete(g.sessions, sessionID)
		return ReferralDecision{
			Follow:     false,
			TargetHost: canonical,
			Reason:     "referral hop limit reached",
		}, ErrHopLimit
	}
	if s.hasVisited(canonical) {
		g.referrals++
		g.rejected++
		return ReferralDecision{
			Follow:     false,
			TargetHost: canonical,
			Reason:     "referral loops back to a visited host",
		}, ErrReferralLoop
	}
	if !s.secure || !ref.TLS {
		g.referrals++
		g.rejected++
		return ReferralDecision{
			Follow:     false,
			TargetHost: canonical,
			Reason:     "referral requires secure transport",
		}, ErrInsecureTarget
	}
	s.host = canonical
	s.credential = ""
	s.secure = ref.TLS
	s.hops++
	s.visited = append(s.visited, canonical)
	s.state = stateRebinding
	g.referrals++
	g.followed++
	return ReferralDecision{
		Follow:         true,
		TargetHost:     canonical,
		RebindRequired: true,
	}, nil
}

// resolve maps a referral target to its canonical registered host.
func (g *LdapReferralGuard) resolve(target string) (string, bool) {
	canonical := g.canonical(target)
	_, ok := g.hosts[canonical]
	return canonical, ok
}

// Rebind attaches a fresh credential after a cross-host referral.
func (g *LdapReferralGuard) Rebind(sessionID, credential string, secure bool) (SessionInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[sessionID]
	if !ok {
		return SessionInfo{}, ErrSessionNotFound
	}
	if s.state != stateRebinding {
		return SessionInfo{}, ErrInvalidState
	}
	if strings.TrimSpace(credential) == "" {
		return SessionInfo{}, ErrInvalidRequest
	}
	s.credential = credential
	s.secure = secure
	s.state = stateBound
	return s.info(), nil
}

// Session returns the observable state of one session.
func (g *LdapReferralGuard) Session(sessionID string) (SessionInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, ok := g.sessions[sessionID]
	if !ok {
		return SessionInfo{}, false
	}
	return s.info(), true
}

// Close terminates one query session.
func (g *LdapReferralGuard) Close(sessionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.sessions[sessionID]; !ok {
		return ErrSessionNotFound
	}
	delete(g.sessions, sessionID)
	return nil
}

// Stats reports open sessions and referral counters.
func (g *LdapReferralGuard) Stats() ReferralStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return ReferralStats{
		Sessions:  len(g.sessions),
		Referrals: g.referrals,
		Followed:  g.followed,
		Rejected:  g.rejected,
	}
}

const snapshotVersion = 1

type sessionSnapshot struct {
	ID         string   `json:"id"`
	Host       string   `json:"host"`
	Credential string   `json:"credential"`
	Secure     bool     `json:"secure"`
	Hops       int      `json:"hops"`
	Visited    []string `json:"visited"`
	State      string   `json:"state"`
}

type guardSnapshot struct {
	Version   int               `json:"version"`
	Config    ReferralConfig    `json:"config"`
	Hosts     []string          `json:"hosts"`
	Aliases   map[string]string `json:"aliases"`
	Sessions  []sessionSnapshot `json:"sessions"`
	Referrals int               `json:"referrals"`
	Followed  int               `json:"followed"`
	Rejected  int               `json:"rejected"`
}

// Snapshot exports hosts, aliases and sessions.
func (g *LdapReferralGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	snap := guardSnapshot{
		Version:   snapshotVersion,
		Config:    g.cfg,
		Hosts:     make([]string, 0, len(g.hosts)),
		Aliases:   make(map[string]string, len(g.aliases)),
		Sessions:  make([]sessionSnapshot, 0, len(g.sessions)),
		Referrals: g.referrals,
		Followed:  g.followed,
		Rejected:  g.rejected,
	}
	for host := range g.hosts {
		snap.Hosts = append(snap.Hosts, host)
	}
	for alias, canonical := range g.aliases {
		snap.Aliases[alias] = canonical
	}
	for _, s := range g.sessions {
		visited := make([]string, len(s.visited))
		copy(visited, s.visited)
		snap.Sessions = append(snap.Sessions, sessionSnapshot{
			ID:         s.id,
			Host:       s.host,
			Credential: s.credential,
			Secure:     s.secure,
			Hops:       s.hops,
			Visited:    visited,
			State:      s.state,
		})
	}
	return json.Marshal(snap)
}

// Restore replaces the whole guard state from a snapshot.
func (g *LdapReferralGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap guardSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	hosts := make(map[string]struct{}, len(snap.Hosts))
	for _, host := range snap.Hosts {
		if host == "" {
			return ErrBadSnapshot
		}
		hosts[host] = struct{}{}
	}
	aliases := make(map[string]string, len(snap.Aliases))
	for alias, canonical := range snap.Aliases {
		if alias == "" {
			return ErrBadSnapshot
		}
		if _, ok := hosts[canonical]; !ok {
			return ErrBadSnapshot
		}
		aliases[alias] = canonical
	}
	sessions := make(map[string]*session, len(snap.Sessions))
	for _, ss := range snap.Sessions {
		if ss.ID == "" || (ss.State != stateBound && ss.State != stateRebinding) {
			return ErrBadSnapshot
		}
		if _, ok := hosts[ss.Host]; !ok {
			return ErrBadSnapshot
		}
		if _, dup := sessions[ss.ID]; dup {
			return ErrBadSnapshot
		}
		visited := make([]string, len(ss.Visited))
		copy(visited, ss.Visited)
		sessions[ss.ID] = &session{
			id:         ss.ID,
			host:       ss.Host,
			credential: ss.Credential,
			secure:     ss.Secure,
			hops:       ss.Hops,
			visited:    visited,
			state:      ss.State,
		}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = snap.Config
	g.hosts = hosts
	g.aliases = aliases
	g.sessions = sessions
	g.referrals = snap.Referrals
	g.followed = snap.Followed
	g.rejected = snap.Rejected
	return nil
}
