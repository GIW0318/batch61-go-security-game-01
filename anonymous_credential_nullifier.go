package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering scopes, issuing credentials and
// registering one-time presentations.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrScopeExists         = errors.New("verifier scope already exists")
	ErrScopeNotFound       = errors.New("verifier scope not found")
	ErrScopeLimit          = errors.New("verifier scope budget exhausted")
	ErrScopeRetired        = errors.New("verifier scope is retired")
	ErrCredentialExists    = errors.New("credential already issued")
	ErrCredentialNotFound  = errors.New("credential not found")
	ErrCredentialRevoked   = errors.New("credential is revoked")
	ErrCredentialExpired   = errors.New("credential outside its presentation window")
	ErrAlreadyPresented    = errors.New("credential already presented to this scope")
	ErrAttemptBudget       = errors.New("presentation attempt budget exhausted")
	ErrScopeNullifierLimit = errors.New("nullifier budget for the scope is exhausted")
	ErrBadSnapshot         = errors.New("malformed nullifier snapshot")
)

// Lifecycle states of one verifier scope.
const (
	ScopeActive  = "active"
	ScopeRetired = "retired"
)

// Lifecycle states of one credential.
const (
	CredentialPresentable = "presentable"
	CredentialRevoked     = "revoked"
	CredentialExpired     = "expired"
)

// NullifierConfig carries the scope, attempt, nullifier and key window
// budgets. Non-positive integer budgets mean no bound.
type NullifierConfig struct {
	MaxScopes             int
	MaxAttemptsPerScope   int
	MaxNullifiersPerScope int
	WindowRounds          int
}

// Credential is one issued anonymous credential.
type Credential struct {
	ID              string
	Holder          string
	KeyGeneration   int
	IssuedRound     int
	Status          string
	PresentedScopes int
}

// Scope is one verifier scope.
type Scope struct {
	ID           string
	Status       string
	Attempts     int
	Nullifiers   int
	CreatedRound int
}

// Nullifier is the one-time presentation identifier of one credential in one
// scope.
type Nullifier struct {
	CredentialID string
	ScopeID      string
	Value        string
	Round        int
}

// NullifierStats reports scope, credential, presentation and round
// occupancy.
type NullifierStats struct {
	Scopes        int
	ActiveScopes  int
	Credentials   int
	Revoked       int
	Nullifiers    int
	Attempts      int
	Round         int
	KeyGeneration int
}

// AnonymousCredentialNullifier owns scopes, credentials, issuer key
// generations and the registered one-time presentations.
type AnonymousCredentialNullifier struct {
	cfg NullifierConfig
}

// NewAnonymousCredentialNullifier builds an empty gate with the given
// budgets.
func NewAnonymousCredentialNullifier(cfg NullifierConfig) *AnonymousCredentialNullifier {
	return &AnonymousCredentialNullifier{cfg: cfg}
}

// Config returns the budgets the gate was built with.
func (g *AnonymousCredentialNullifier) Config() NullifierConfig {
	return g.cfg
}

// CreateScope registers one verifier scope.
func (g *AnonymousCredentialNullifier) CreateScope(scopeID string) error {
	return errNotImplemented
}

// RetireScope retires one verifier scope. Retiring an already retired scope is
// accepted.
func (g *AnonymousCredentialNullifier) RetireScope(scopeID string) error {
	return errNotImplemented
}

// ScopeState returns the current state of one verifier scope.
func (g *AnonymousCredentialNullifier) ScopeState(scopeID string) (Scope, bool) {
	return Scope{}, false
}

// IssueCredential issues one credential under the current issuer key
// generation and round.
func (g *AnonymousCredentialNullifier) IssueCredential(credentialID, holder string) (Credential, error) {
	return Credential{}, errNotImplemented
}

// CredentialState returns the current state of one credential.
func (g *AnonymousCredentialNullifier) CredentialState(credentialID string) (Credential, bool) {
	return Credential{}, false
}

// RotateIssuerKey starts the next issuer key generation and returns it.
func (g *AnonymousCredentialNullifier) RotateIssuerKey() (int, error) {
	return 0, errNotImplemented
}

// AdvanceRound starts the next presentation round and returns it.
func (g *AnonymousCredentialNullifier) AdvanceRound() int {
	return 0
}

// RevokeCredential revokes one credential by identifier.
func (g *AnonymousCredentialNullifier) RevokeCredential(credentialID string) error {
	return errNotImplemented
}

// Present registers the one-time nullifier of one credential in one scope.
func (g *AnonymousCredentialNullifier) Present(credentialID, scopeID string) (Nullifier, error) {
	return Nullifier{}, errNotImplemented
}

// Presentation returns the registered nullifier of one credential in one
// scope.
func (g *AnonymousCredentialNullifier) Presentation(credentialID, scopeID string) (Nullifier, bool) {
	return Nullifier{}, false
}

// Stats reports scope, credential, presentation and round occupancy.
func (g *AnonymousCredentialNullifier) Stats() NullifierStats {
	return NullifierStats{}
}

// Snapshot exports scopes, credentials, nullifiers, revocations, rounds and
// key generations.
func (g *AnonymousCredentialNullifier) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *AnonymousCredentialNullifier) Restore(data []byte) error {
	return errNotImplemented
}
