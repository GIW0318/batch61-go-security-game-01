package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Errors reported while managing sessions, sources and request tokens.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrSessionExists       = errors.New("session already exists")
	ErrSessionNotFound     = errors.New("session not found")
	ErrSourceNotRegistered = errors.New("source not registered")
	ErrSourceNotFound      = errors.New("source not found")
	ErrTokenLimit          = errors.New("token limit reached")
	ErrTokenNotFound       = errors.New("token not found")
	ErrTokenExpired        = errors.New("token expired")
	ErrTokenConsumed       = errors.New("token already consumed")
	ErrActionMismatch      = errors.New("token action mismatch")
	ErrStaleGeneration     = errors.New("stale session generation")
	ErrTokenMismatch       = errors.New("token copies differ")
	ErrBadSnapshot         = errors.New("malformed token ledger snapshot")
)

// LedgerConfig carries the per-session active token bound and the token
// lifetime. A non-positive MaxTokensPerSession means no bound, and a
// non-positive TokenTTL means tokens never expire.
type LedgerConfig struct {
	MaxTokensPerSession int
	TokenTTL            time.Duration
}

// Token is one request token issued for a session and an action.
type Token struct {
	ID         string
	SessionID  string
	Action     string
	Generation int
	IssuedAt   time.Time
	ExpiresAt  time.Time
	Consumed   bool
}

// VerifyRequest is one inbound request whose token must be checked. A token
// may arrive as a form field, as a header, or in both places.
type VerifyRequest struct {
	SessionID   string
	Action      string
	Origin      string
	Method      string
	FormToken   string
	HeaderToken string
}

// LedgerStats reports current session, source, token and decision counters.
type LedgerStats struct {
	Sessions       int
	Sources        int
	ActiveTokens   int
	ConsumedTokens int
	ExpiredTokens  int
	Accepted       int
	Rejected       int
}

const (
	snapshotMagic   = "gsb/batch61-go-safety-vuln-04:csrf-token-ledger"
	snapshotVersion = 1
)

var tokenIDSequence atomic.Uint64

// sessionState is the mutable state of one registered session.
type sessionState struct {
	ID         string
	Generation int
	Sources    map[string]struct{}
	Tokens     map[string]*Token
}

// snapshotFile is the versioned, JSON-encoded durable state of the ledger.
type snapshotFile struct {
	Magic        string            `json:"magic"`
	Version      int               `json:"version"`
	Config       LedgerConfig      `json:"config"`
	Now          time.Time         `json:"now"`
	ExpiredCount int               `json:"expiredCount"`
	Accepted     int               `json:"accepted"`
	Rejected     int               `json:"rejected"`
	Sessions     []snapshotSession `json:"sessions"`
}

type snapshotSession struct {
	ID         string   `json:"id"`
	Generation int      `json:"generation"`
	Sources    []string `json:"sources"`
	Tokens     []Token  `json:"tokens"`
}

// CsrfTokenLedger owns sessions, registered sources and the tokens issued per
// session generation. Every state transition is serialized by mu so that a
// token can be redeemed by exactly one concurrent request.
type CsrfTokenLedger struct {
	cfg      LedgerConfig
	now      time.Time
	mu       sync.Mutex
	sessions map[string]*sessionState
	expired  int
	accepted int
	rejected int
}

// NewCsrfTokenLedger builds an empty ledger with the given bounds.
func NewCsrfTokenLedger(cfg LedgerConfig) *CsrfTokenLedger {
	return &CsrfTokenLedger{
		cfg:      cfg,
		now:      time.Now().UTC(),
		sessions: make(map[string]*sessionState),
	}
}

// Config returns the bounds the ledger was built with.
func (l *CsrfTokenLedger) Config() LedgerConfig {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.cfg
}

// SetNow moves the module clock used for issuance and expiry decisions.
func (l *CsrfTokenLedger) SetNow(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.now = now
}

// clockLocked returns the logical clock. The caller must hold l.mu.
func (l *CsrfTokenLedger) clockLocked() time.Time {
	if l.now.IsZero() {
		return time.Now().UTC()
	}
	return l.now
}

// CreateSession registers one session at generation one.
func (l *CsrfTokenLedger) CreateSession(sessionID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isBlank(sessionID) {
		return ErrInvalidRequest
	}
	if _, exists := l.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	l.sessions[sessionID] = &sessionState{
		ID:         sessionID,
		Generation: 1,
		Sources:    make(map[string]struct{}),
		Tokens:     make(map[string]*Token),
	}
	return nil
}

// RotateSession retires the current session generation and returns the next
// generation. Every token of the retired generation stops being usable.
func (l *CsrfTokenLedger) RotateSession(sessionID string) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isBlank(sessionID) {
		return 0, ErrInvalidRequest
	}
	session, ok := l.sessions[sessionID]
	if !ok {
		return 0, ErrSessionNotFound
	}
	session.Generation++
	return session.Generation, nil
}

// SessionGeneration returns the current generation of a session.
func (l *CsrfTokenLedger) SessionGeneration(sessionID string) (int, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	session, ok := l.sessions[sessionID]
	if !ok {
		return 0, false
	}
	return session.Generation, true
}

// RegisterSource adds one origin to the allowed source set of a session. The
// origin is compared after protocol and default-port normalization.
func (l *CsrfTokenLedger) RegisterSource(sessionID, origin string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isBlank(sessionID) {
		return ErrInvalidRequest
	}
	session, ok := l.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	normalized, ok := normalizeOrigin(origin)
	if !ok {
		return ErrInvalidRequest
	}
	session.Sources[normalized] = struct{}{}
	return nil
}

// RevokeSource removes one origin from the allowed source set of a session.
func (l *CsrfTokenLedger) RevokeSource(sessionID, origin string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isBlank(sessionID) {
		return ErrInvalidRequest
	}
	session, ok := l.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	normalized, ok := normalizeOrigin(origin)
	if !ok {
		return ErrInvalidRequest
	}
	if _, registered := session.Sources[normalized]; !registered {
		return ErrSourceNotFound
	}
	delete(session.Sources, normalized)
	return nil
}

// IssueToken issues one token bound to a session, its current generation and
// one action.
func (l *CsrfTokenLedger) IssueToken(sessionID, action string) (Token, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if isBlank(sessionID) {
		return Token{}, ErrInvalidRequest
	}
	session, ok := l.sessions[sessionID]
	if !ok {
		return Token{}, ErrSessionNotFound
	}
	now := l.clockLocked()
	active := 0
	for _, token := range session.Tokens {
		if tokenOccupiesQuota(token, now) {
			active++
		}
	}
	if l.cfg.MaxTokensPerSession > 0 && active >= l.cfg.MaxTokensPerSession {
		return Token{}, ErrTokenLimit
	}
	token := &Token{
		ID:         newTokenID(),
		SessionID:  sessionID,
		Action:     action,
		Generation: session.Generation,
		IssuedAt:   now,
	}
	if l.cfg.TokenTTL > 0 {
		token.ExpiresAt = now.Add(l.cfg.TokenTTL)
	}
	session.Tokens[token.ID] = token
	return *token, nil
}

// VerifyToken checks source, session generation, action, expiry and the
// consumed flag, and consumes the token when the request is unsafe.
func (l *CsrfTokenLedger) VerifyToken(req VerifyRequest) (out Token, retErr error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	defer func() {
		if retErr == nil {
			l.accepted++
		} else {
			l.rejected++
		}
	}()

	tokenID, err := resolveTokenID(req)
	if err != nil {
		return Token{}, err
	}
	if isBlank(req.SessionID) {
		return Token{}, ErrInvalidRequest
	}
	session, ok := l.sessions[req.SessionID]
	if !ok {
		return Token{}, ErrSessionNotFound
	}
	origin, ok := normalizeOrigin(req.Origin)
	if !ok {
		return Token{}, ErrSourceNotRegistered
	}
	if _, registered := session.Sources[origin]; !registered {
		return Token{}, ErrSourceNotRegistered
	}
	token, ok := session.Tokens[tokenID]
	if !ok {
		return Token{}, ErrTokenNotFound
	}
	if token.Generation != session.Generation {
		return Token{}, ErrStaleGeneration
	}
	if token.Action != req.Action {
		return Token{}, ErrActionMismatch
	}
	now := l.clockLocked()
	if tokenExpired(token, now) {
		return Token{}, ErrTokenExpired
	}
	if token.Consumed {
		return Token{}, ErrTokenConsumed
	}
	if !isSafeMethod(req.Method) {
		token.Consumed = true
	}
	return *token, nil
}

// LookupToken returns a token by session and token identifier.
func (l *CsrfTokenLedger) LookupToken(sessionID, tokenID string) (Token, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	session, ok := l.sessions[sessionID]
	if !ok {
		return Token{}, false
	}
	token, ok := session.Tokens[tokenID]
	if !ok {
		return Token{}, false
	}
	return *token, true
}

// PurgeExpired removes every expired token and reports how many were dropped.
func (l *CsrfTokenLedger) PurgeExpired() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clockLocked()
	removed := 0
	for _, session := range l.sessions {
		for tokenID, token := range session.Tokens {
			if tokenExpired(token, now) {
				delete(session.Tokens, tokenID)
				removed++
			}
		}
	}
	l.expired += removed
	return removed
}

// Stats reports sessions, sources, tokens and decision counters.
func (l *CsrfTokenLedger) Stats() LedgerStats {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clockLocked()
	stats := LedgerStats{
		ExpiredTokens: l.expired,
		Accepted:      l.accepted,
		Rejected:      l.rejected,
	}
	for _, session := range l.sessions {
		stats.Sessions++
		stats.Sources += len(session.Sources)
		for _, token := range session.Tokens {
			switch {
			case token.Consumed:
				stats.ConsumedTokens++
			case tokenExpired(token, now):
				// Expired records are not active; the cumulative expired
				// counter is advanced by PurgeExpired.
			default:
				stats.ActiveTokens++
			}
		}
	}
	return stats
}

// Snapshot exports sessions, sources, tokens and counters.
func (l *CsrfTokenLedger) Snapshot() ([]byte, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	snap := snapshotFile{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Config:       l.cfg,
		Now:          l.clockLocked(),
		ExpiredCount: l.expired,
		Accepted:     l.accepted,
		Rejected:     l.rejected,
		Sessions:     make([]snapshotSession, 0, len(l.sessions)),
	}
	for _, session := range l.sessions {
		item := snapshotSession{
			ID:         session.ID,
			Generation: session.Generation,
			Sources:    make([]string, 0, len(session.Sources)),
			Tokens:     make([]Token, 0, len(session.Tokens)),
		}
		for origin := range session.Sources {
			item.Sources = append(item.Sources, origin)
		}
		sort.Strings(item.Sources)
		for _, token := range session.Tokens {
			item.Tokens = append(item.Tokens, *token)
		}
		sort.Slice(item.Tokens, func(i, j int) bool {
			return item.Tokens[i].ID < item.Tokens[j].ID
		})
		snap.Sessions = append(snap.Sessions, item)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool {
		return snap.Sessions[i].ID < snap.Sessions[j].ID
	})
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole ledger state from a snapshot. Any payload that is
// empty or not a recognized ledger snapshot is rejected with ErrBadSnapshot
// and leaves the current state untouched.
func (l *CsrfTokenLedger) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	sessions := make(map[string]*sessionState, len(snap.Sessions))
	for _, item := range snap.Sessions {
		if isBlank(item.ID) {
			return ErrBadSnapshot
		}
		if _, duplicate := sessions[item.ID]; duplicate {
			return ErrBadSnapshot
		}
		session := &sessionState{
			ID:         item.ID,
			Generation: item.Generation,
			Sources:    make(map[string]struct{}, len(item.Sources)),
			Tokens:     make(map[string]*Token, len(item.Tokens)),
		}
		for _, origin := range item.Sources {
			if isBlank(origin) {
				return ErrBadSnapshot
			}
			session.Sources[origin] = struct{}{}
		}
		for index := range item.Tokens {
			token := item.Tokens[index]
			if token.ID == "" {
				return ErrBadSnapshot
			}
			if _, duplicate := session.Tokens[token.ID]; duplicate {
				return ErrBadSnapshot
			}
			token.SessionID = item.ID
			session.Tokens[token.ID] = &token
		}
		sessions[item.ID] = session
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.cfg = snap.Config
	l.now = snap.Now
	l.sessions = sessions
	l.expired = snap.ExpiredCount
	l.accepted = snap.Accepted
	l.rejected = snap.Rejected
	return nil
}

// resolveTokenID selects the token carried by the request. When both form and
// header copies are present they must be identical.
func resolveTokenID(req VerifyRequest) (string, error) {
	if req.FormToken != "" && req.HeaderToken != "" && req.FormToken != req.HeaderToken {
		return "", ErrTokenMismatch
	}
	if req.FormToken != "" {
		return req.FormToken, nil
	}
	return req.HeaderToken, nil
}

// normalizeOrigin canonicalizes an origin by lower-casing the scheme and host
// and dropping the default port for http (80) and https (443). Paths, queries
// and fragments are not part of an origin and are discarded.
func normalizeOrigin(origin string) (string, bool) {
	trimmed := strings.TrimSpace(origin)
	if trimmed == "" {
		return "", false
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", false
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	if scheme == "" || host == "" {
		return "", false
	}
	port := parsed.Port()
	switch scheme {
	case "http":
		if port == "80" {
			port = ""
		}
	case "https":
		if port == "443" {
			port = ""
		}
	}
	authority := host
	if port != "" {
		authority = net.JoinHostPort(host, port)
	}
	return scheme + "://" + authority, true
}

// tokenExpired reports whether the token has reached its expiry boundary at
// now; the expiry instant itself counts as expired. A zero ExpiresAt means the
// token never expires.
func tokenExpired(token *Token, now time.Time) bool {
	return !token.ExpiresAt.IsZero() && !now.Before(token.ExpiresAt)
}

// tokenOccupiesQuota reports whether a token counts against the per-session
// active token budget: consumed and expired tokens do not occupy a slot.
func tokenOccupiesQuota(token *Token, now time.Time) bool {
	return !token.Consumed && !tokenExpired(token, now)
}

// isSafeMethod reports HTTP methods that must not mutate token state.
func isSafeMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case "GET", "HEAD", "OPTIONS", "TRACE":
		return true
	default:
		return false
	}
}

// isBlank reports whether an identifier is empty or only whitespace.
func isBlank(value string) bool {
	return strings.TrimSpace(value) == ""
}

// newTokenID returns a collision-resistant token identifier.
func newTokenID() string {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("tok-fallback-%d", tokenIDSequence.Add(1))
	}
	return fmt.Sprintf("tok_%s_%d", hex.EncodeToString(raw[:]), tokenIDSequence.Add(1))
}
