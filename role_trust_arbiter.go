package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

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

	roles            map[string]*roleState
	credentials      map[string]Credential
	nextCredentialID uint64
	assumptions      int
	denials          int
	revoked          int
}

const (
	policyStateDraft   = "draft"
	policyStateActive  = "active"
	policyStateRetired = "retired"

	snapshotFormat = "gsb/role-trust-arbiter"
	snapshotSchema = 1
)

type roleState struct {
	roleID            string
	nextPolicyVersion int
	activeVersion     int
	policies          map[int]TrustPolicy
}

// NewRoleTrustArbiter builds an empty arbiter with the given bounds.
func NewRoleTrustArbiter(cfg TrustConfig) *RoleTrustArbiter {
	return &RoleTrustArbiter{
		cfg:              cfg,
		roles:            make(map[string]*roleState),
		credentials:      make(map[string]Credential),
		nextCredentialID: 1,
	}
}

// Config returns the bounds the arbiter was built with.
func (a *RoleTrustArbiter) Config() TrustConfig {
	return a.cfg
}

// SetNow moves the module clock used for policy and credential timestamps.
func (a *RoleTrustArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// CreateRole registers one trust role.
func (a *RoleTrustArbiter) CreateRole(roleID string) error {
	if strings.TrimSpace(roleID) == "" {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	a.ensureMaps()
	if _, ok := a.roles[roleID]; ok {
		return ErrRoleExists
	}
	a.roles[roleID] = &roleState{
		roleID:            roleID,
		nextPolicyVersion: 1,
		policies:          make(map[int]TrustPolicy),
	}
	return nil
}

// DraftPolicy appends one draft policy version to a role.
func (a *RoleTrustArbiter) DraftPolicy(roleID string, statements []TrustStatement) (TrustPolicy, error) {
	if strings.TrimSpace(roleID) == "" {
		return TrustPolicy{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[roleID]
	if !ok {
		return TrustPolicy{}, ErrRoleNotFound
	}
	if len(statements) == 0 {
		return TrustPolicy{}, ErrStatementInvalid
	}
	for _, statement := range statements {
		if strings.TrimSpace(statement.Principal) == "" {
			return TrustPolicy{}, ErrStatementInvalid
		}
	}

	conditionCount := 0
	for _, statement := range statements {
		if hasCondition(statement.ExternalID) {
			conditionCount++
		}
		if hasCondition(statement.SourceAccount) {
			conditionCount++
		}
		if hasCondition(statement.SourceOrg) {
			conditionCount++
		}
	}
	if len(statements) > a.cfg.MaxStatements || conditionCount > a.cfg.MaxConditions {
		return TrustPolicy{}, ErrPolicyLimit
	}

	version := role.nextPolicyVersion
	policy := TrustPolicy{
		RoleID:     roleID,
		Version:    version,
		State:      policyStateDraft,
		Statements: cloneStatements(statements),
		CreatedAt:  a.now,
	}
	role.policies[version] = policy
	role.nextPolicyVersion++
	return clonePolicy(policy), nil
}

// ActivatePolicy makes one draft version the active policy and retires the
// previously active version.
func (a *RoleTrustArbiter) ActivatePolicy(roleID string, version int) error {
	if strings.TrimSpace(roleID) == "" {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	policy, ok := role.policies[version]
	if !ok {
		return ErrPolicyNotFound
	}
	if policy.State != policyStateDraft {
		return ErrPolicyState
	}

	if role.activeVersion != 0 {
		if previous, exists := role.policies[role.activeVersion]; exists {
			previous.State = policyStateRetired
			role.policies[role.activeVersion] = previous
		}
	}

	policy.State = policyStateActive
	role.policies[version] = policy
	role.activeVersion = version
	return nil
}

// RetirePolicy retires one active policy version, leaving the role without an
// active policy.
func (a *RoleTrustArbiter) RetirePolicy(roleID string, version int) error {
	if strings.TrimSpace(roleID) == "" {
		return ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[roleID]
	if !ok {
		return ErrRoleNotFound
	}
	policy, ok := role.policies[version]
	if !ok {
		return ErrPolicyNotFound
	}
	if role.activeVersion != version || policy.State != policyStateActive {
		return ErrPolicyState
	}

	policy.State = policyStateRetired
	role.policies[version] = policy
	role.activeVersion = 0
	return nil
}

// CurrentPolicy returns the active policy version of a role.
func (a *RoleTrustArbiter) CurrentPolicy(roleID string) (TrustPolicy, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[roleID]
	if !ok || role.activeVersion == 0 {
		return TrustPolicy{}, false
	}
	policy, ok := role.policies[role.activeVersion]
	if !ok || policy.State != policyStateActive {
		return TrustPolicy{}, false
	}
	return clonePolicy(policy), true
}

// LookupPolicy returns one policy version of a role.
func (a *RoleTrustArbiter) LookupPolicy(roleID string, version int) (TrustPolicy, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[roleID]
	if !ok {
		return TrustPolicy{}, false
	}
	policy, ok := role.policies[version]
	if !ok {
		return TrustPolicy{}, false
	}
	return clonePolicy(policy), true
}

// AssumeRole evaluates the active policy and issues a credential when a
// statement is fully satisfied.
func (a *RoleTrustArbiter) AssumeRole(req AssumeRequest) (Credential, error) {
	if strings.TrimSpace(req.RoleID) == "" || strings.TrimSpace(req.Principal) == "" {
		return Credential{}, ErrInvalidRequest
	}

	a.mu.Lock()
	defer a.mu.Unlock()

	role, ok := a.roles[req.RoleID]
	if !ok {
		return Credential{}, ErrRoleNotFound
	}
	if role.activeVersion == 0 {
		a.denials++
		return Credential{}, ErrTrustDenied
	}
	policy, ok := role.policies[role.activeVersion]
	if !ok || policy.State != policyStateActive {
		a.denials++
		return Credential{}, ErrTrustDenied
	}

	admitted := false
	for _, statement := range policy.Statements {
		if statementMatches(statement, req) {
			admitted = true
			break
		}
	}
	if !admitted {
		a.denials++
		return Credential{}, ErrTrustDenied
	}

	a.ensureMaps()
	if a.nextCredentialID == 0 {
		a.nextCredentialID = 1
	}
	var credentialID string
	for {
		credentialID = fmt.Sprintf("credential-%d", a.nextCredentialID)
		a.nextCredentialID++
		if _, exists := a.credentials[credentialID]; !exists {
			break
		}
	}

	issuedAt := a.now
	credential := Credential{
		ID:            credentialID,
		RoleID:        req.RoleID,
		Principal:     req.Principal,
		PolicyVersion: policy.Version,
		IssuedAt:      issuedAt,
		ExpiresAt:     issuedAt.Add(a.cfg.CredentialTTL),
	}
	a.credentials[credentialID] = credential
	a.assumptions++
	return credential, nil
}

// ValidateCredential checks revocation and expiry of one issued credential.
// It does not re-evaluate the current trust policy.
func (a *RoleTrustArbiter) ValidateCredential(credentialID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	credential, ok := a.credentials[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	if credential.Revoked {
		return ErrCredentialRevoked
	}
	if !a.now.Before(credential.ExpiresAt) {
		return ErrCredentialExpired
	}
	return nil
}

// RevokeCredential revokes one issued credential.
func (a *RoleTrustArbiter) RevokeCredential(credentialID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	credential, ok := a.credentials[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	if credential.Revoked {
		return nil
	}
	credential.Revoked = true
	a.credentials[credentialID] = credential
	a.revoked++
	return nil
}

// LookupCredential returns one issued credential.
func (a *RoleTrustArbiter) LookupCredential(credentialID string) (Credential, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	credential, ok := a.credentials[credentialID]
	if !ok {
		return Credential{}, false
	}
	return credential, true
}

// Stats reports role, policy, credential and decision counters.
func (a *RoleTrustArbiter) Stats() TrustStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := TrustStats{
		Roles:       len(a.roles),
		Credentials: len(a.credentials),
		Assumptions: a.assumptions,
		Denials:     a.denials,
		Revoked:     a.revoked,
	}
	for _, role := range a.roles {
		stats.Policies += len(role.policies)
		if role.activeVersion != 0 {
			if policy, ok := role.policies[role.activeVersion]; ok && policy.State == policyStateActive {
				stats.ActivePolicies++
			}
		}
	}
	for _, credential := range a.credentials {
		if !credential.Revoked && a.now.Before(credential.ExpiresAt) {
			stats.ActiveCredentials++
		}
	}
	return stats
}

// Snapshot exports roles, policies, credentials and counters.
func (a *RoleTrustArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	a.ensureMaps()
	snapshot := trustSnapshot{
		Format:           snapshotFormat,
		Schema:           snapshotSchema,
		NextCredentialID: a.nextCredentialID,
		Assumptions:      a.assumptions,
		Denials:          a.denials,
		Revoked:          a.revoked,
	}
	for _, role := range a.roles {
		snapshot.Roles = append(snapshot.Roles, roleSnapshot{
			RoleID:            role.roleID,
			NextPolicyVersion: role.nextPolicyVersion,
			ActiveVersion:     role.activeVersion,
		})
		for _, policy := range role.policies {
			snapshot.Policies = append(snapshot.Policies, clonePolicy(policy))
		}
	}
	for _, credential := range a.credentials {
		snapshot.Credentials = append(snapshot.Credentials, credential)
	}
	a.mu.Unlock()

	sort.Slice(snapshot.Roles, func(i, j int) bool {
		return snapshot.Roles[i].RoleID < snapshot.Roles[j].RoleID
	})
	sort.Slice(snapshot.Policies, func(i, j int) bool {
		if snapshot.Policies[i].RoleID == snapshot.Policies[j].RoleID {
			return snapshot.Policies[i].Version < snapshot.Policies[j].Version
		}
		return snapshot.Policies[i].RoleID < snapshot.Policies[j].RoleID
	})
	sort.Slice(snapshot.Credentials, func(i, j int) bool {
		return snapshot.Credentials[i].ID < snapshot.Credentials[j].ID
	})

	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *RoleTrustArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot trustSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Schema != snapshotSchema {
		return ErrBadSnapshot
	}

	roles, credentials, nextCredentialID, revoked, err := restoreState(snapshot)
	if err != nil {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.roles = roles
	a.credentials = credentials
	a.nextCredentialID = nextCredentialID
	a.assumptions = snapshot.Assumptions
	a.denials = snapshot.Denials
	a.revoked = revoked
	return nil
}

type trustSnapshot struct {
	Format           string         `json:"format"`
	Schema           int            `json:"schema"`
	Roles            []roleSnapshot `json:"roles"`
	Policies         []TrustPolicy  `json:"policies"`
	Credentials      []Credential   `json:"credentials"`
	NextCredentialID uint64         `json:"nextCredentialId"`
	Assumptions      int            `json:"assumptions"`
	Denials          int            `json:"denials"`
	Revoked          int            `json:"revoked"`
}

type roleSnapshot struct {
	RoleID            string `json:"roleId"`
	NextPolicyVersion int    `json:"nextPolicyVersion"`
	ActiveVersion     int    `json:"activeVersion"`
}

func (a *RoleTrustArbiter) ensureMaps() {
	if a.roles == nil {
		a.roles = make(map[string]*roleState)
	}
	if a.credentials == nil {
		a.credentials = make(map[string]Credential)
	}
	if a.nextCredentialID == 0 {
		a.nextCredentialID = 1
	}
}

func clonePolicy(policy TrustPolicy) TrustPolicy {
	policy.Statements = cloneStatements(policy.Statements)
	return policy
}

func cloneStatements(statements []TrustStatement) []TrustStatement {
	if statements == nil {
		return nil
	}
	return append([]TrustStatement(nil), statements...)
}

func hasCondition(value string) bool {
	return value != ""
}

func statementMatches(statement TrustStatement, req AssumeRequest) bool {
	if strings.TrimSpace(statement.Principal) == "*" {
		if !hasCondition(statement.ExternalID) ||
			(!hasCondition(statement.SourceAccount) && !hasCondition(statement.SourceOrg)) {
			return false
		}
		if req.ExternalID != statement.ExternalID {
			return false
		}
	} else if req.Principal != statement.Principal {
		return false
	}

	if hasCondition(statement.ExternalID) && req.ExternalID != statement.ExternalID {
		return false
	}
	if hasCondition(statement.SourceAccount) && req.SourceAccount != statement.SourceAccount {
		return false
	}
	if hasCondition(statement.SourceOrg) && !matchOrganization(statement.SourceOrg, req.SourceOrg) {
		return false
	}
	return true
}

func matchOrganization(condition, organization string) bool {
	if strings.HasSuffix(condition, "/*") {
		return strings.HasPrefix(organization, condition[:len(condition)-1])
	}
	return organization == condition
}

func restoreState(snapshot trustSnapshot) (map[string]*roleState, map[string]Credential, uint64, int, error) {
	if snapshot.Assumptions < 0 || snapshot.Denials < 0 || snapshot.Revoked < 0 {
		return nil, nil, 0, 0, ErrBadSnapshot
	}

	roles := make(map[string]*roleState, len(snapshot.Roles))
	for _, roleSnapshot := range snapshot.Roles {
		if strings.TrimSpace(roleSnapshot.RoleID) == "" || roleSnapshot.NextPolicyVersion < 1 || roleSnapshot.ActiveVersion < 0 {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if _, exists := roles[roleSnapshot.RoleID]; exists {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		roles[roleSnapshot.RoleID] = &roleState{
			roleID:            roleSnapshot.RoleID,
			nextPolicyVersion: roleSnapshot.NextPolicyVersion,
			activeVersion:     roleSnapshot.ActiveVersion,
			policies:          make(map[int]TrustPolicy),
		}
	}

	policyCounts := make(map[string]int)
	for _, policy := range snapshot.Policies {
		role, exists := roles[policy.RoleID]
		if !exists || policy.Version < 1 {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if _, exists := role.policies[policy.Version]; exists {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if policy.State != policyStateDraft && policy.State != policyStateActive && policy.State != policyStateRetired {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if len(policy.Statements) == 0 {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		for _, statement := range policy.Statements {
			if strings.TrimSpace(statement.Principal) == "" {
				return nil, nil, 0, 0, ErrBadSnapshot
			}
		}
		role.policies[policy.Version] = clonePolicy(policy)
		policyCounts[policy.RoleID]++
	}

	for roleID, role := range roles {
		maxVersion := 0
		for version := range role.policies {
			if version > maxVersion {
				maxVersion = version
			}
		}
		if role.nextPolicyVersion != maxVersion+1 || len(role.policies) != maxVersion {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if role.activeVersion != 0 {
			policy, exists := role.policies[role.activeVersion]
			if !exists || policy.State != policyStateActive {
				return nil, nil, 0, 0, ErrBadSnapshot
			}
		}
		for _, policy := range role.policies {
			if policy.State == policyStateActive && policy.Version != role.activeVersion {
				return nil, nil, 0, 0, ErrBadSnapshot
			}
		}
		if policyCounts[roleID] != len(role.policies) {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
	}

	credentials := make(map[string]Credential, len(snapshot.Credentials))
	revoked := 0
	for _, credential := range snapshot.Credentials {
		role, exists := roles[credential.RoleID]
		if !exists || strings.TrimSpace(credential.ID) == "" || strings.TrimSpace(credential.Principal) == "" {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if _, exists := credentials[credential.ID]; exists {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if _, exists := role.policies[credential.PolicyVersion]; !exists {
			return nil, nil, 0, 0, ErrBadSnapshot
		}
		if credential.Revoked {
			revoked++
		}
		credentials[credential.ID] = credential
	}
	if snapshot.Revoked != revoked || snapshot.NextCredentialID < 1 {
		return nil, nil, 0, 0, ErrBadSnapshot
	}

	return roles, credentials, snapshot.NextCredentialID, revoked, nil
}
