package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while issuing, consuming and revoking user verification
// token records.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrTokenNotFound        = errors.New("uv token not found")
	ErrPermissionDenied     = errors.New("permission denied")
	ErrRelyingPartyMismatch = errors.New("relying party mismatch")
	ErrTokenExpired         = errors.New("uv token expired")
	ErrTokenRevoked         = errors.New("uv token revoked")
	ErrTokenExhausted       = errors.New("uv token uses exhausted")
	ErrTokenBudget          = errors.New("uv token budget exhausted")
	ErrBadSnapshot          = errors.New("malformed uv token snapshot")
)

// TokenPermission is a bit set of the command families one user verification
// grant covers.
type TokenPermission uint8

const (
	// PermMakeCredential covers registration commands.
	PermMakeCredential TokenPermission = 1 << 0
	// PermGetAssertion covers assertion commands.
	PermGetAssertion TokenPermission = 1 << 1
)

// CommandKind names one authenticator command.
type CommandKind uint8

const (
	// CommandMakeCredential is a registration command.
	CommandMakeCredential CommandKind = 1
	// CommandGetAssertion is an assertion command.
	CommandGetAssertion CommandKind = 2
)

// TokenStatus is the live or terminal state of one token record.
type TokenStatus string

const (
	// TokenValid marks a token that may still authorize commands.
	TokenValid TokenStatus = "valid"
	// TokenExhausted marks a token whose remaining uses reached zero.
	TokenExhausted TokenStatus = "exhausted"
	// TokenExpired marks a token past its expiry step.
	TokenExpired TokenStatus = "expired"
	// TokenRevoked marks a token revoked explicitly or by a session event.
	TokenRevoked TokenStatus = "revoked"
)

// UvTokenConfig carries the bound on simultaneously valid token records.
type UvTokenConfig struct {
	MaxActiveTokens int
}

// UvTokenGrant is one issued user verification token record.
type UvTokenGrant struct {
	TokenID       string
	RPID          string
	Permissions   TokenPermission
	Remaining     int
	IssuedAtStep  uint64
	ExpiresAtStep uint64
	Generation    uint64
	Status        TokenStatus
}

// UvTokenStats reports the token store occupancy and the logical position.
type UvTokenStats struct {
	Active     int
	Exhausted  int
	Expired    int
	Revoked    int
	Total      int
	Step       uint64
	Generation uint64
}

// CtapPinUvToken owns the authenticator-side user verification token records.
type CtapPinUvToken struct {
	cfg  UvTokenConfig
	mu   sync.Mutex
	step uint64
}

// NewCtapPinUvToken builds an empty token store with the given bound.
func NewCtapPinUvToken(cfg UvTokenConfig) *CtapPinUvToken {
	return &CtapPinUvToken{cfg: cfg}
}

// Config returns the limits the store was built with.
func (t *CtapPinUvToken) Config() UvTokenConfig {
	return t.cfg
}

// SetStep moves the logical step used for expiry decisions.
func (t *CtapPinUvToken) SetStep(step uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.step = step
}

// Step returns the current logical step.
func (t *CtapPinUvToken) Step() uint64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.step
}

// BeginUserVerification issues a token bound to one relying party, limited to
// a subset of the permissions the user verification granted.
func (t *CtapPinUvToken) BeginUserVerification(rpID string, granted, requested TokenPermission, uses, ttlSteps int) (UvTokenGrant, error) {
	return UvTokenGrant{}, errNotImplemented
}

// SubmitCommand checks the token binding, permission bits and remaining uses,
// then consumes one use atomically.
func (t *CtapPinUvToken) SubmitCommand(tokenID, rpID string, cmd CommandKind) (UvTokenGrant, error) {
	return UvTokenGrant{}, errNotImplemented
}

// InspectToken returns one token record without consuming it.
func (t *CtapPinUvToken) InspectToken(tokenID string) (UvTokenGrant, bool) {
	return UvTokenGrant{}, false
}

// RevokeToken revokes one token record.
func (t *CtapPinUvToken) RevokeToken(tokenID string) error {
	return errNotImplemented
}

// RevokeRelyingParty revokes every valid token bound to one relying party and
// returns the number of revoked records.
func (t *CtapPinUvToken) RevokeRelyingParty(rpID string) int {
	return 0
}

// NoteUserVerificationFailure revokes every valid token after a failed user
// verification and returns the number of revoked records.
func (t *CtapPinUvToken) NoteUserVerificationFailure() int {
	return 0
}

// Reset clears all token records and advances the authenticator generation.
func (t *CtapPinUvToken) Reset() int {
	return 0
}

// Stats reports the token store occupancy.
func (t *CtapPinUvToken) Stats() UvTokenStats {
	return UvTokenStats{}
}

// Snapshot exports the configuration, logical step, generation and records.
func (t *CtapPinUvToken) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the token store state from a snapshot.
func (t *CtapPinUvToken) Restore(data []byte) error {
	return errNotImplemented
}
