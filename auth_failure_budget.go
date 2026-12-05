package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while recording and evaluating authentication failures.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrAccountLocked     = errors.New("account locked")
	ErrCredentialLocked  = errors.New("credential locked")
	ErrTenantThrottled   = errors.New("tenant throttled")
	ErrRecoveryNotNeeded = errors.New("account is not locked")
	ErrBadSnapshot       = errors.New("malformed budget snapshot")
)

// Decision reasons reported by Evaluate and RecordFailure.
const (
	ReasonAllowed          = "allowed"
	ReasonAccountLocked    = "account_locked"
	ReasonCredentialLocked = "credential_locked"
	ReasonTenantThrottled  = "tenant_throttled"
)

// LockStage is the monotonic lock stage of one account.
type LockStage int

// Account lock stages. The stage only moves forward until recovery releases it.
const (
	StageClear LockStage = iota
	StageWarn
	StageAccountLocked
)

// BudgetConfig sets the failure thresholds. A non-positive threshold disables
// the corresponding layer.
type BudgetConfig struct {
	AccountWarn    int
	AccountLock    int
	CredentialLock int
	TenantLock     int
}

// Decision is the outcome of one evaluation or failure record.
type Decision struct {
	Allowed            bool
	Reason             string
	Stage              LockStage
	AccountFailures    int
	CredentialFailures int
	TenantFailures     int
}

// FailureState is the stored budget state for one credential.
type FailureState struct {
	TenantID           string
	AccountID          string
	CredentialID       string
	AccountFailures    int
	CredentialFailures int
	TenantFailures     int
	Stage              LockStage
	AccountLocked      bool
	CredentialLocked   bool
	LastFailureAt      time.Time
}

// BudgetStats summarizes the tracked subjects.
type BudgetStats struct {
	Tenants           int
	Accounts          int
	Credentials       int
	LockedAccounts    int
	LockedCredentials int
	ThrottledTenants  int
	RecoveredAccounts int
	TotalFailures     int
	TotalSuccesses    int
}

// budgetTenant holds the tenant-level failure budget.
type budgetTenant struct {
	failures      int
	throttled     bool
	lastFailureAt time.Time
	accounts      map[string]*budgetAccount
}

// budgetAccount holds the account-level failure budget and monotonic stage.
type budgetAccount struct {
	failures      int
	stage         LockStage
	locked        bool
	lastFailureAt time.Time
	credentials   map[string]*budgetCredential
}

// budgetCredential holds the credential-level failure budget.
type budgetCredential struct {
	failures      int
	locked        bool
	lastFailureAt time.Time
}

// AuthFailureBudget records failures for accounts, credentials and tenants.
//
// Every mutation is guarded by a single mutex so the three layer counters of
// one failure commit atomically: concurrent failures can never land on only
// one layer or lose a count.
type AuthFailureBudget struct {
	cfg BudgetConfig
	now time.Time
	mu  sync.Mutex

	tenants           map[string]*budgetTenant
	recoveredAccounts int
	totalFailures     int
	totalSuccesses    int
}

// NewAuthFailureBudget builds an empty budget with the given thresholds.
func NewAuthFailureBudget(cfg BudgetConfig) *AuthFailureBudget {
	return &AuthFailureBudget{
		cfg:     cfg,
		tenants: make(map[string]*budgetTenant),
	}
}

// Config returns the configured thresholds. The configuration is fixed at
// construction and never changed by Restore.
func (b *AuthFailureBudget) Config() BudgetConfig {
	return b.cfg
}

// SetNow sets the module clock used for failure records.
func (b *AuthFailureBudget) SetNow(now time.Time) {
	b.mu.Lock()
	b.now = now
	b.mu.Unlock()
}

func blankIdentifier(id string) bool {
	return strings.TrimSpace(id) == ""
}

// currentTimeLocked returns the injected clock, falling back to the wall clock
// when no clock was configured.
func (b *AuthFailureBudget) currentTimeLocked() time.Time {
	if b.now.IsZero() {
		return time.Now()
	}
	return b.now
}

// advanceStage moves the account stage forward according to its failure count.
// The stage is monotonic: repeated failures after a lock never move it back.
func (b *AuthFailureBudget) advanceStage(account *budgetAccount) {
	if b.cfg.AccountLock > 0 && account.failures >= b.cfg.AccountLock {
		account.locked = true
		if account.stage < StageAccountLocked {
			account.stage = StageAccountLocked
		}
		return
	}
	if b.cfg.AccountWarn > 0 && account.failures >= b.cfg.AccountWarn && account.stage < StageWarn {
		account.stage = StageWarn
	}
}

func accountIsLocked(account *budgetAccount) bool {
	return account != nil && (account.locked || account.stage == StageAccountLocked)
}

func credentialIsLocked(credential *budgetCredential, cfg BudgetConfig) bool {
	return credential != nil && (credential.locked ||
		(cfg.CredentialLock > 0 && credential.failures >= cfg.CredentialLock))
}

func tenantIsThrottled(tenant *budgetTenant, cfg BudgetConfig) bool {
	return tenant != nil && (tenant.throttled ||
		(cfg.TenantLock > 0 && tenant.failures >= cfg.TenantLock))
}

// evaluate builds the decision for the given layers. A nil layer represents an
// untracked subject with zero counters. Lock priority is tenant throttle,
// then account lock, then credential lock.
func (b *AuthFailureBudget) evaluate(tenant *budgetTenant, account *budgetAccount, credential *budgetCredential) Decision {
	decision := Decision{Allowed: true, Reason: ReasonAllowed, Stage: StageClear}
	if account != nil {
		decision.Stage = account.stage
		decision.AccountFailures = account.failures
	}
	if credential != nil {
		decision.CredentialFailures = credential.failures
	}
	if tenant != nil {
		decision.TenantFailures = tenant.failures
	}

	switch {
	case tenantIsThrottled(tenant, b.cfg):
		decision.Allowed = false
		decision.Reason = ReasonTenantThrottled
	case accountIsLocked(account):
		decision.Allowed = false
		decision.Reason = ReasonAccountLocked
	case credentialIsLocked(credential, b.cfg):
		decision.Allowed = false
		decision.Reason = ReasonCredentialLocked
	}
	return decision
}

// lookup returns the stored layers for the identifiers without creating them.
func (b *AuthFailureBudget) lookup(tenantID, accountID, credentialID string) (*budgetTenant, *budgetAccount, *budgetCredential) {
	tenant := b.tenants[tenantID]
	if tenant == nil {
		return nil, nil, nil
	}
	account := tenant.accounts[accountID]
	if account == nil {
		return tenant, nil, nil
	}
	return tenant, account, account.credentials[credentialID]
}

// RecordFailure records one failed authentication across the credential,
// account and tenant layers together in one atomic critical section.
func (b *AuthFailureBudget) RecordFailure(tenantID, accountID, credentialID string) (Decision, error) {
	if blankIdentifier(tenantID) || blankIdentifier(accountID) || blankIdentifier(credentialID) {
		return Decision{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.currentTimeLocked()

	tenant := b.tenants[tenantID]
	if tenant == nil {
		tenant = &budgetTenant{accounts: make(map[string]*budgetAccount)}
		b.tenants[tenantID] = tenant
	}
	account := tenant.accounts[accountID]
	if account == nil {
		account = &budgetAccount{credentials: make(map[string]*budgetCredential)}
		tenant.accounts[accountID] = account
	}
	credential := account.credentials[credentialID]
	if credential == nil {
		credential = &budgetCredential{}
		account.credentials[credentialID] = credential
	}

	// All three counters are committed in the same lock-held section; there is
	// no observable intermediate state where only one layer was incremented.
	credential.failures++
	credential.lastFailureAt = now
	account.failures++
	account.lastFailureAt = now
	tenant.failures++
	tenant.lastFailureAt = now
	b.totalFailures++

	b.advanceStage(account)
	if b.cfg.CredentialLock > 0 && credential.failures >= b.cfg.CredentialLock {
		credential.locked = true
	}
	if b.cfg.TenantLock > 0 && tenant.failures >= b.cfg.TenantLock {
		tenant.throttled = true
	}

	return b.evaluate(tenant, account, credential), nil
}

// RecordSuccess clears the presented credential's failure count only. It is
// rejected while any layer is locked or throttled, so a correct credential
// can never bypass an active account or tenant block.
func (b *AuthFailureBudget) RecordSuccess(tenantID, accountID, credentialID string) (Decision, error) {
	if blankIdentifier(tenantID) || blankIdentifier(accountID) || blankIdentifier(credentialID) {
		return Decision{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	tenant, account, credential := b.lookup(tenantID, accountID, credentialID)
	decision := b.evaluate(tenant, account, credential)
	if !decision.Allowed {
		switch decision.Reason {
		case ReasonTenantThrottled:
			return decision, ErrTenantThrottled
		case ReasonAccountLocked:
			return decision, ErrAccountLocked
		case ReasonCredentialLocked:
			return decision, ErrCredentialLocked
		default:
			return decision, ErrAccountLocked
		}
	}

	// Ownership isolation: only this credential's counter is reset. The
	// account and tenant counters, the account stage and sibling credentials
	// remain exactly as they were.
	if credential != nil {
		credential.failures = 0
		credential.locked = false
	}
	b.totalSuccesses++

	return b.evaluate(tenant, account, credential), nil
}

// Evaluate reports whether the presented credential may authenticate. Unknown
// subjects are allowed with zero counters and are not tracked.
func (b *AuthFailureBudget) Evaluate(tenantID, accountID, credentialID string) (Decision, error) {
	if blankIdentifier(tenantID) || blankIdentifier(accountID) || blankIdentifier(credentialID) {
		return Decision{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	tenant, account, credential := b.lookup(tenantID, accountID, credentialID)
	return b.evaluate(tenant, account, credential), nil
}

// RecoverAccount releases an account lock through the explicit recovery path.
// It clears the account counter/stage and every credential counter under the
// account; the tenant counter is never modified. Unknown or unlocked accounts
// return ErrRecoveryNotNeeded.
func (b *AuthFailureBudget) RecoverAccount(tenantID, accountID string) error {
	if blankIdentifier(tenantID) || blankIdentifier(accountID) {
		return ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	tenant := b.tenants[tenantID]
	if tenant == nil {
		return ErrRecoveryNotNeeded
	}
	account := tenant.accounts[accountID]
	if !accountIsLocked(account) {
		return ErrRecoveryNotNeeded
	}

	account.stage = StageClear
	account.locked = false
	account.failures = 0
	for _, credential := range account.credentials {
		credential.failures = 0
		credential.locked = false
	}
	b.recoveredAccounts++
	return nil
}

// State returns the stored budget state for one credential.
func (b *AuthFailureBudget) State(tenantID, accountID, credentialID string) (FailureState, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	tenant, account, credential := b.lookup(tenantID, accountID, credentialID)
	if tenant == nil || account == nil || credential == nil {
		return FailureState{}, false
	}

	return FailureState{
		TenantID:           tenantID,
		AccountID:          accountID,
		CredentialID:       credentialID,
		AccountFailures:    account.failures,
		CredentialFailures: credential.failures,
		TenantFailures:     tenant.failures,
		Stage:              account.stage,
		AccountLocked:      account.locked,
		CredentialLocked:   credential.locked,
		LastFailureAt:      credential.lastFailureAt,
	}, true
}

// Stats reports the tracked subjects and lock counts.
func (b *AuthFailureBudget) Stats() BudgetStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := BudgetStats{
		RecoveredAccounts: b.recoveredAccounts,
		TotalFailures:     b.totalFailures,
		TotalSuccesses:    b.totalSuccesses,
	}
	for _, tenant := range b.tenants {
		stats.Tenants++
		if tenantIsThrottled(tenant, b.cfg) {
			stats.ThrottledTenants++
		}
		for _, account := range tenant.accounts {
			stats.Accounts++
			if accountIsLocked(account) {
				stats.LockedAccounts++
			}
			for _, credential := range account.credentials {
				stats.Credentials++
				if credentialIsLocked(credential, b.cfg) {
					stats.LockedCredentials++
				}
			}
		}
	}
	return stats
}

const (
	snapshotKind    = "gsb/batch61-go-safety-auth-16/auth-failure-budget"
	snapshotVersion = 1
)

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Kind              string           `json:"kind"`
	Version           int              `json:"version"`
	RecoveredAccounts int              `json:"recovered_accounts"`
	TotalFailures     int              `json:"total_failures"`
	TotalSuccesses    int              `json:"total_successes"`
	Tenants           []snapshotTenant `json:"tenants"`
}

type snapshotTenant struct {
	ID            string            `json:"id"`
	Failures      int               `json:"failures"`
	Throttled     bool              `json:"throttled"`
	LastFailureAt time.Time         `json:"last_failure_at"`
	Accounts      []snapshotAccount `json:"accounts"`
}

type snapshotAccount struct {
	ID            string               `json:"id"`
	Failures      int                  `json:"failures"`
	Stage         LockStage            `json:"stage"`
	Locked        bool                 `json:"locked"`
	LastFailureAt time.Time            `json:"last_failure_at"`
	Credentials   []snapshotCredential `json:"credentials"`
}

type snapshotCredential struct {
	ID            string    `json:"id"`
	Failures      int       `json:"failures"`
	Locked        bool      `json:"locked"`
	LastFailureAt time.Time `json:"last_failure_at"`
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// Snapshot exports all three counters, stages, lock marks, recovery count,
// cumulative totals and the most recent failure times. Map keys are emitted in
// sorted order so equal states always produce identical bytes.
func (b *AuthFailureBudget) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	envelope := snapshotEnvelope{
		Kind:              snapshotKind,
		Version:           snapshotVersion,
		RecoveredAccounts: b.recoveredAccounts,
		TotalFailures:     b.totalFailures,
		TotalSuccesses:    b.totalSuccesses,
	}

	for _, tenantID := range sortedKeys(b.tenants) {
		tenant := b.tenants[tenantID]
		snapTenant := snapshotTenant{
			ID:            tenantID,
			Failures:      tenant.failures,
			Throttled:     tenant.throttled,
			LastFailureAt: tenant.lastFailureAt,
		}
		for _, accountID := range sortedKeys(tenant.accounts) {
			account := tenant.accounts[accountID]
			snapAccount := snapshotAccount{
				ID:            accountID,
				Failures:      account.failures,
				Stage:         account.stage,
				Locked:        account.locked,
				LastFailureAt: account.lastFailureAt,
			}
			for _, credentialID := range sortedKeys(account.credentials) {
				credential := account.credentials[credentialID]
				snapAccount.Credentials = append(snapAccount.Credentials, snapshotCredential{
					ID:            credentialID,
					Failures:      credential.failures,
					Locked:        credential.locked,
					LastFailureAt: credential.lastFailureAt,
				})
			}
			snapTenant.Accounts = append(snapTenant.Accounts, snapAccount)
		}
		envelope.Tenants = append(envelope.Tenants, snapTenant)
	}

	return json.Marshal(envelope)
}

// Restore replaces the budget state from a Snapshot payload. Empty or
// unrecognized payloads return ErrBadSnapshot and leave the current state
// untouched. The construction-time configuration is never replaced.
func (b *AuthFailureBudget) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Kind != snapshotKind || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if envelope.RecoveredAccounts < 0 || envelope.TotalFailures < 0 || envelope.TotalSuccesses < 0 {
		return ErrBadSnapshot
	}

	tenants := make(map[string]*budgetTenant, len(envelope.Tenants))
	for _, snapTenant := range envelope.Tenants {
		if blankIdentifier(snapTenant.ID) || snapTenant.Failures < 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := tenants[snapTenant.ID]; duplicate {
			return ErrBadSnapshot
		}
		tenant := &budgetTenant{
			failures:      snapTenant.Failures,
			throttled:     snapTenant.Throttled,
			lastFailureAt: snapTenant.LastFailureAt,
			accounts:      make(map[string]*budgetAccount),
		}
		accountIDs := make(map[string]struct{}, len(snapTenant.Accounts))
		for _, snapAccount := range snapTenant.Accounts {
			if blankIdentifier(snapAccount.ID) || snapAccount.Failures < 0 ||
				snapAccount.Stage < StageClear || snapAccount.Stage > StageAccountLocked {
				return ErrBadSnapshot
			}
			if _, duplicate := accountIDs[snapAccount.ID]; duplicate {
				return ErrBadSnapshot
			}
			accountIDs[snapAccount.ID] = struct{}{}

			account := &budgetAccount{
				failures:      snapAccount.Failures,
				stage:         snapAccount.Stage,
				locked:        snapAccount.Locked,
				lastFailureAt: snapAccount.LastFailureAt,
				credentials:   make(map[string]*budgetCredential),
			}
			credentialIDs := make(map[string]struct{}, len(snapAccount.Credentials))
			for _, snapCredential := range snapAccount.Credentials {
				if blankIdentifier(snapCredential.ID) || snapCredential.Failures < 0 {
					return ErrBadSnapshot
				}
				if _, duplicate := credentialIDs[snapCredential.ID]; duplicate {
					return ErrBadSnapshot
				}
				credentialIDs[snapCredential.ID] = struct{}{}
				account.credentials[snapCredential.ID] = &budgetCredential{
					failures:      snapCredential.Failures,
					locked:        snapCredential.Locked,
					lastFailureAt: snapCredential.LastFailureAt,
				}
			}
			tenant.accounts[snapAccount.ID] = account
		}
		tenants[snapTenant.ID] = tenant
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	b.tenants = tenants
	b.recoveredAccounts = envelope.RecoveredAccounts
	b.totalFailures = envelope.TotalFailures
	b.totalSuccesses = envelope.TotalSuccesses
	return nil
}
