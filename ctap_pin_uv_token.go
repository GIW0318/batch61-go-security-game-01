package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

const (
	uvTokenSnapshotVersion = 1
	uvTokenIDPrefix        = "uv-token-"
)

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

type uvTokenRecord struct {
	grant UvTokenGrant
}

type uvTokenSnapshot struct {
	Version     int            `json:"version"`
	Config      UvTokenConfig  `json:"config"`
	Step        uint64         `json:"step"`
	Generation  uint64         `json:"generation"`
	IssuedCount uint64         `json:"issued_count"`
	Tokens      []UvTokenGrant `json:"tokens"`
}

// CtapPinUvToken owns the authenticator-side user verification token records.
type CtapPinUvToken struct {
	cfg         UvTokenConfig
	mu          sync.Mutex
	step        uint64
	generation  uint64
	issuedCount uint64
	tokens      map[string]*uvTokenRecord
}

// NewCtapPinUvToken builds an empty token store with the given bound.
func NewCtapPinUvToken(cfg UvTokenConfig) *CtapPinUvToken {
	return &CtapPinUvToken{
		cfg:        cfg,
		generation: 1,
		tokens:     make(map[string]*uvTokenRecord),
	}
}

func (t *CtapPinUvToken) ensureLocked() {
	if t.tokens == nil {
		t.tokens = make(map[string]*uvTokenRecord)
	}
	if t.generation == 0 {
		t.generation = 1
	}
}

// Config returns the limits the store was built with.
func (t *CtapPinUvToken) Config() UvTokenConfig {
	t.mu.Lock()
	defer t.mu.Unlock()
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

func commandPermission(cmd CommandKind) (TokenPermission, bool) {
	switch cmd {
	case CommandMakeCredential:
		return PermMakeCredential, true
	case CommandGetAssertion:
		return PermGetAssertion, true
	default:
		return 0, false
	}
}

func advanceExpiryStep(issuedAtStep uint64, ttlSteps int) uint64 {
	add := uint64(ttlSteps)
	if issuedAtStep > ^uint64(0)-add {
		return ^uint64(0)
	}
	return issuedAtStep + add
}

func (t *CtapPinUvToken) reconcileRecordExpiryLocked(record *uvTokenRecord) {
	if record.grant.Status == TokenValid && t.step >= record.grant.ExpiresAtStep {
		record.grant.Status = TokenExpired
	}
}

func (t *CtapPinUvToken) reconcileExpiryLocked() {
	for _, record := range t.tokens {
		t.reconcileRecordExpiryLocked(record)
	}
}

// BeginUserVerification issues a token bound to one relying party, limited to
// a subset of the permissions the user verification granted.
func (t *CtapPinUvToken) BeginUserVerification(rpID string, granted, requested TokenPermission, uses, ttlSteps int) (UvTokenGrant, error) {
	rpID = strings.TrimSpace(rpID)
	if rpID == "" || uses <= 0 || ttlSteps <= 0 {
		return UvTokenGrant{}, ErrInvalidRequest
	}
	if granted == 0 || requested == 0 || requested&^granted != 0 {
		return UvTokenGrant{}, ErrPermissionDenied
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()
	t.reconcileExpiryLocked()

	activeTokens := 0
	for _, record := range t.tokens {
		if record.grant.Status == TokenValid {
			activeTokens++
		}
	}
	if t.cfg.MaxActiveTokens > 0 && activeTokens >= t.cfg.MaxActiveTokens {
		return UvTokenGrant{}, ErrTokenBudget
	}

	t.issuedCount++
	grant := UvTokenGrant{
		TokenID:       fmt.Sprintf("%s%d-%d", uvTokenIDPrefix, t.generation, t.issuedCount),
		RPID:          rpID,
		Permissions:   requested,
		Remaining:     uses,
		IssuedAtStep:  t.step,
		ExpiresAtStep: advanceExpiryStep(t.step, ttlSteps),
		Generation:    t.generation,
		Status:        TokenValid,
	}
	t.tokens[grant.TokenID] = &uvTokenRecord{grant: grant}
	return grant, nil
}

// SubmitCommand checks the token binding, permission bits and remaining uses,
// then consumes one use atomically.
func (t *CtapPinUvToken) SubmitCommand(tokenID, rpID string, cmd CommandKind) (UvTokenGrant, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()

	record, ok := t.tokens[tokenID]
	if !ok {
		return UvTokenGrant{}, ErrTokenNotFound
	}

	requiredPermission, knownCommand := commandPermission(cmd)
	if !knownCommand {
		return record.grant, ErrInvalidRequest
	}

	if record.grant.RPID != strings.TrimSpace(rpID) {
		return record.grant, ErrRelyingPartyMismatch
	}

	t.reconcileRecordExpiryLocked(record)
	switch record.grant.Status {
	case TokenRevoked:
		return record.grant, ErrTokenRevoked
	case TokenExhausted:
		return record.grant, ErrTokenExhausted
	case TokenExpired:
		return record.grant, ErrTokenExpired
	case TokenValid:
		if record.grant.Remaining <= 0 {
			record.grant.Status = TokenExhausted
			return record.grant, ErrTokenExhausted
		}
		if record.grant.Permissions&requiredPermission != requiredPermission {
			return record.grant, ErrPermissionDenied
		}

		record.grant.Remaining--
		if record.grant.Remaining == 0 {
			record.grant.Status = TokenExhausted
		}
		return record.grant, nil
	default:
		record.grant.Status = TokenRevoked
		return record.grant, ErrTokenRevoked
	}
}

// InspectToken returns one token record without consuming it.
func (t *CtapPinUvToken) InspectToken(tokenID string) (UvTokenGrant, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()

	record, ok := t.tokens[tokenID]
	if !ok {
		return UvTokenGrant{}, false
	}
	t.reconcileRecordExpiryLocked(record)
	return record.grant, true
}

// RevokeToken revokes one valid token record. Revoking a non-valid or missing
// identifier reports ErrTokenNotFound.
func (t *CtapPinUvToken) RevokeToken(tokenID string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()

	record, ok := t.tokens[tokenID]
	if !ok {
		return ErrTokenNotFound
	}
	t.reconcileRecordExpiryLocked(record)
	if record.grant.Status != TokenValid {
		return ErrTokenNotFound
	}

	record.grant.Status = TokenRevoked
	return nil
}

// RevokeRelyingParty revokes every valid token bound to one relying party and
// returns the number of revoked records.
func (t *CtapPinUvToken) RevokeRelyingParty(rpID string) int {
	rpID = strings.TrimSpace(rpID)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()
	t.reconcileExpiryLocked()

	revoked := 0
	for _, record := range t.tokens {
		if record.grant.Status == TokenValid && record.grant.RPID == rpID {
			record.grant.Status = TokenRevoked
			revoked++
		}
	}
	return revoked
}

// NoteUserVerificationFailure revokes every valid token after a failed user
// verification and returns the number of revoked records.
func (t *CtapPinUvToken) NoteUserVerificationFailure() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()
	t.reconcileExpiryLocked()

	revoked := 0
	for _, record := range t.tokens {
		if record.grant.Status == TokenValid {
			record.grant.Status = TokenRevoked
			revoked++
		}
	}
	return revoked
}

// Reset clears all token records and advances the authenticator generation.
func (t *CtapPinUvToken) Reset() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()

	cleared := len(t.tokens)
	t.tokens = make(map[string]*uvTokenRecord)
	t.generation++
	return cleared
}

// Stats reports the token store occupancy.
func (t *CtapPinUvToken) Stats() UvTokenStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()
	t.reconcileExpiryLocked()

	stats := UvTokenStats{
		Total:      len(t.tokens),
		Step:       t.step,
		Generation: t.generation,
	}
	for _, record := range t.tokens {
		switch record.grant.Status {
		case TokenValid:
			stats.Active++
		case TokenExhausted:
			stats.Exhausted++
		case TokenExpired:
			stats.Expired++
		case TokenRevoked:
			stats.Revoked++
		}
	}
	return stats
}

// Snapshot exports the configuration, logical step, generation and records.
func (t *CtapPinUvToken) Snapshot() ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()
	t.reconcileExpiryLocked()

	tokenIDs := make([]string, 0, len(t.tokens))
	for tokenID := range t.tokens {
		tokenIDs = append(tokenIDs, tokenID)
	}
	sort.Strings(tokenIDs)

	tokens := make([]UvTokenGrant, 0, len(tokenIDs))
	for _, tokenID := range tokenIDs {
		tokens = append(tokens, t.tokens[tokenID].grant)
	}
	snapshot := uvTokenSnapshot{
		Version:     uvTokenSnapshotVersion,
		Config:      t.cfg,
		Step:        t.step,
		Generation:  t.generation,
		IssuedCount: t.issuedCount,
		Tokens:      tokens,
	}
	return json.Marshal(snapshot)
}

func validUvTokenSnapshot(snapshot uvTokenSnapshot) bool {
	if snapshot.Version != uvTokenSnapshotVersion || snapshot.Generation == 0 {
		return false
	}

	seenTokenIDs := make(map[string]struct{}, len(snapshot.Tokens))
	for _, grant := range snapshot.Tokens {
		if grant.TokenID == "" || strings.TrimSpace(grant.TokenID) == "" ||
			grant.RPID == "" || strings.TrimSpace(grant.RPID) != grant.RPID ||
			grant.Generation == 0 || grant.Permissions == 0 ||
			grant.Remaining < 0 || grant.IssuedAtStep > grant.ExpiresAtStep {
			return false
		}
		if _, exists := seenTokenIDs[grant.TokenID]; exists {
			return false
		}
		seenTokenIDs[grant.TokenID] = struct{}{}

		switch grant.Status {
		case TokenValid:
			if grant.Remaining <= 0 {
				return false
			}
		case TokenExhausted:
			if grant.Remaining != 0 {
				return false
			}
		case TokenExpired:
			if grant.Remaining <= 0 {
				return false
			}
		case TokenRevoked:
		default:
			return false
		}
	}
	return true
}

// Restore replaces the token store state from a snapshot.
func (t *CtapPinUvToken) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var snapshot uvTokenSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil || !validUvTokenSnapshot(snapshot) {
		return ErrBadSnapshot
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	t.ensureLocked()

	records := make(map[string]*uvTokenRecord, len(snapshot.Tokens))
	for i := range snapshot.Tokens {
		grant := snapshot.Tokens[i]
		records[grant.TokenID] = &uvTokenRecord{grant: grant}
	}

	t.cfg = snapshot.Config
	t.step = snapshot.Step
	t.generation = snapshot.Generation
	t.issuedCount = snapshot.IssuedCount
	t.tokens = records
	t.reconcileExpiryLocked()
	return nil
}
