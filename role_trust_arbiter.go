package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while drafting trust policies, assuming roles and checking
// issued credentials.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrRoleExists         = errors.New("role already exists")
	ErrRoleNotFound       = errors.New("role not found")
	ErrPolicyNotFound     = errors.New("policy version not found")
	ErrPolicyState        = errors.New("policy state does not allow the action")
	ErrStatementInvalid   = errors.New("trust statement is invalid")
	ErrPolicyLimit        = errors.New("policy statement or condition limit reached")
	ErrTrustDenied        = errors.New("role assumption denied")
	ErrCredentialNotFound = errors.New("credential not found")
	ErrCredentialExpired  = errors.New("credential expired")
	ErrCredentialRevoked  = errors.New("credential revoked")
	ErrBadSnapshot        = errors.New("malformed trust arbiter snapshot")
)

// TrustConfig carries the statement and condition bounds and the issued
// credential lifetime.
type TrustConfig struct {
	MaxStatements int
	MaxConditions int
	CredentialTTL time.Duration
}

// TrustStatement is one trust declaration. An empty condition field does not
// constrain the request.
type TrustStatement struct {
	Principal     string
	ExternalID    string
	SourceAccount string
	SourceOrg     string
}

// TrustPolicy is one immutable policy version.
type TrustPolicy struct {
	RoleID     string
	Version    int
	State      string
	Statements []TrustStatement
	CreatedAt  time.Time
}

// AssumeRequest is one role assumption request.
type AssumeRequest struct {
	RoleID        string
	Principal     string
	ExternalID    string
	SourceAccount string
	SourceOrg     string
	SessionName   string
}

// Credential is one issued role credential bound to the policy version that
// admitted it.
type Credential struct {
	ID            string
	RoleID        string
	Principal     string
	PolicyVersion int
	IssuedAt      time.Time
	ExpiresAt     time.Time
	Revoked       bool
}

// TrustStats reports role, policy, credential and decision counters.
type TrustStats struct {
	Roles             int
	Policies          int
	ActivePolicies    int
	Credentials       int
	ActiveCredentials int
	Assumptions       int
	Denials           int
	Revoked           int
}

// RoleTrustArbiter owns roles, policy versions and issued credentials.
type RoleTrustArbiter struct {
	cfg TrustConfig
	now time.Time
	mu  sync.Mutex
}

// NewRoleTrustArbiter builds an empty arbiter with the given bounds.
func NewRoleTrustArbiter(cfg TrustConfig) *RoleTrustArbiter {
	return &RoleTrustArbiter{cfg: cfg}
}

// Config returns the bounds the arbiter was built with.
func (a *RoleTrustArbiter) Config() TrustConfig {
	return a.cfg
}

// SetNow moves the module clock used for policy and credential timestamps.
func (a *RoleTrustArbiter) SetNow(now time.Time) {
	a.now = now
}

// CreateRole registers one trust role.
func (a *RoleTrustArbiter) CreateRole(roleID string) error {
	return errNotImplemented
}

// DraftPolicy appends one draft policy version to a role.
func (a *RoleTrustArbiter) DraftPolicy(roleID string, statements []TrustStatement) (TrustPolicy, error) {
	return TrustPolicy{}, errNotImplemented
}

// ActivatePolicy makes one draft version the active policy and retires the
// previously active version.
func (a *RoleTrustArbiter) ActivatePolicy(roleID string, version int) error {
	return errNotImplemented
}

// RetirePolicy retires one active policy version, leaving the role without an
// active policy.
func (a *RoleTrustArbiter) RetirePolicy(roleID string, version int) error {
	return errNotImplemented
}

// CurrentPolicy returns the active policy version of a role.
func (a *RoleTrustArbiter) CurrentPolicy(roleID string) (TrustPolicy, bool) {
	return TrustPolicy{}, false
}

// LookupPolicy returns one policy version of a role.
func (a *RoleTrustArbiter) LookupPolicy(roleID string, version int) (TrustPolicy, bool) {
	return TrustPolicy{}, false
}

// AssumeRole evaluates the active policy and issues a credential when a
// statement is fully satisfied.
func (a *RoleTrustArbiter) AssumeRole(req AssumeRequest) (Credential, error) {
	return Credential{}, errNotImplemented
}

// ValidateCredential checks revocation and expiry of one issued credential.
// It does not re-evaluate the current trust policy.
func (a *RoleTrustArbiter) ValidateCredential(credentialID string) error {
	return errNotImplemented
}

// RevokeCredential revokes one issued credential.
func (a *RoleTrustArbiter) RevokeCredential(credentialID string) error {
	return errNotImplemented
}

// LookupCredential returns one issued credential.
func (a *RoleTrustArbiter) LookupCredential(credentialID string) (Credential, bool) {
	return Credential{}, false
}

// Stats reports role, policy, credential and decision counters.
func (a *RoleTrustArbiter) Stats() TrustStats {
	return TrustStats{}
}

// Snapshot exports roles, policies, credentials and counters.
func (a *RoleTrustArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *RoleTrustArbiter) Restore(data []byte) error {
	return errNotImplemented
}
