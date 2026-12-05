package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering associations and while issuing and
// redeeming one-time NTS cookies.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrAssociationExists   = errors.New("association already exists")
	ErrAssociationNotFound = errors.New("association not found")
	ErrKeyMismatch         = errors.New("association key mismatch")
	ErrCookieNotFound      = errors.New("cookie not found")
	ErrCookieUsed          = errors.New("cookie already redeemed")
	ErrCookieExpired       = errors.New("cookie expired")
	ErrCookieBudget        = errors.New("cookie budget exhausted")
	ErrBadSnapshot         = errors.New("malformed cookie snapshot")
)

// CookieConfig carries the per-generation cookie budget, the lifetime of one
// cookie and the grace granted to the previous generation after a rotation.
type CookieConfig struct {
	PoolSize        int
	CookieTTL       time.Duration
	GenerationGrace time.Duration
}

// Cookie is one one-time cookie handed to a peer.
type Cookie struct {
	CookieID      string
	AssociationID string
	Generation    int
	IssuedAt      time.Time
	ExpiresAt     time.Time
	Used          bool
}

// RedeemResult describes one successful cookie redemption.
type RedeemResult struct {
	CookieID      string
	AssociationID string
	Generation    int
	RedeemedAt    time.Time
}

// CookieStats reports association and cookie counters.
type CookieStats struct {
	Associations int
	Issued       int
	Redeemed     int
	Active       int
	Rotations    int
}

// NtsCookieExchange owns associations, cookie generations and the one-time
// cookies issued for each association.
type NtsCookieExchange struct {
	cfg CookieConfig
	now time.Time
	mu  sync.Mutex
}

// NewNtsCookieExchange builds an empty exchange with the given budget and
// lifetime settings.
func NewNtsCookieExchange(cfg CookieConfig) *NtsCookieExchange {
	return &NtsCookieExchange{cfg: cfg}
}

// Config returns the settings the exchange was built with.
func (e *NtsCookieExchange) Config() CookieConfig {
	return e.cfg
}

// SetNow moves the module clock used for issuance and redemption records.
func (e *NtsCookieExchange) SetNow(now time.Time) {
	e.now = now
}

// Associate registers one association with the negotiated server key
// identifier. Repeating the same pair is accepted; another key is rejected.
func (e *NtsCookieExchange) Associate(associationID, serverKeyID string) error {
	return errNotImplemented
}

// IssueCookies issues count one-time cookies from the current generation of
// one association, rejecting the whole request when the budget is not enough.
func (e *NtsCookieExchange) IssueCookies(associationID string, count int) ([]Cookie, error) {
	return nil, errNotImplemented
}

// Redeem consumes one cookie exactly once for its owning association.
func (e *NtsCookieExchange) Redeem(associationID, cookieID string) (RedeemResult, error) {
	return RedeemResult{}, errNotImplemented
}

// RotateGeneration retires the current generation and starts the next one,
// granting the configured grace to the retired generation.
func (e *NtsCookieExchange) RotateGeneration(associationID string) (int, error) {
	return 0, errNotImplemented
}

// Lookup returns one cookie record by identifier.
func (e *NtsCookieExchange) Lookup(cookieID string) (Cookie, bool) {
	return Cookie{}, false
}

// Stats reports association, issuance, redemption and rotation counters.
func (e *NtsCookieExchange) Stats() CookieStats {
	return CookieStats{}
}

// Snapshot exports associations, generation budgets, cookies and the logical
// clock.
func (e *NtsCookieExchange) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the exchange state from a snapshot.
func (e *NtsCookieExchange) Restore(data []byte) error {
	return errNotImplemented
}
