package task

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
)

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
	mu sync.Mutex

	cfg NullifierConfig

	scopes        map[string]*Scope
	credentials   map[string]*Credential
	presentations map[string]map[string]Nullifier

	round         int
	keyGeneration int

	// keyRotations records, for a superseded key generation, the round in
	// which the key was rotated away from it.
	keyRotations map[int]int
}

// NewAnonymousCredentialNullifier builds an empty gate with the given
// budgets.
func NewAnonymousCredentialNullifier(cfg NullifierConfig) *AnonymousCredentialNullifier {
	return &AnonymousCredentialNullifier{
		cfg:           cfg,
		scopes:        make(map[string]*Scope),
		credentials:   make(map[string]*Credential),
		presentations: make(map[string]map[string]Nullifier),
		round:         1,
		keyGeneration: 1,
		keyRotations:  make(map[int]int),
	}
}

// Config returns the budgets the gate was built with.
func (g *AnonymousCredentialNullifier) Config() NullifierConfig {
	return g.cfg
}

// CreateScope registers one verifier scope.
func (g *AnonymousCredentialNullifier) CreateScope(scopeID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if strings.TrimSpace(scopeID) == "" {
		return ErrInvalidRequest
	}
	if _, ok := g.scopes[scopeID]; ok {
		return ErrScopeExists
	}
	if g.cfg.MaxScopes > 0 && len(g.scopes) >= g.cfg.MaxScopes {
		return ErrScopeLimit
	}
	g.scopes[scopeID] = &Scope{
		ID:           scopeID,
		Status:       ScopeActive,
		CreatedRound: g.round,
	}
	return nil
}

// RetireScope retires one verifier scope. Retiring an already retired scope is
// accepted.
func (g *AnonymousCredentialNullifier) RetireScope(scopeID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	scope, ok := g.scopes[scopeID]
	if !ok {
		return ErrScopeNotFound
	}
	scope.Status = ScopeRetired
	return nil
}

// ScopeState returns the current state of one verifier scope.
func (g *AnonymousCredentialNullifier) ScopeState(scopeID string) (Scope, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	scope, ok := g.scopes[scopeID]
	if !ok {
		return Scope{}, false
	}
	return *scope, true
}

// IssueCredential issues one credential under the current issuer key
// generation and round.
func (g *AnonymousCredentialNullifier) IssueCredential(credentialID, holder string) (Credential, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	if strings.TrimSpace(credentialID) == "" || strings.TrimSpace(holder) == "" {
		return Credential{}, ErrInvalidRequest
	}
	if _, ok := g.credentials[credentialID]; ok {
		return Credential{}, ErrCredentialExists
	}
	cred := &Credential{
		ID:            credentialID,
		Holder:        holder,
		KeyGeneration: g.keyGeneration,
		IssuedRound:   g.round,
		Status:        CredentialPresentable,
	}
	g.credentials[credentialID] = cred
	return *cred, nil
}

// CredentialState returns the current state of one credential.
func (g *AnonymousCredentialNullifier) CredentialState(credentialID string) (Credential, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cred, ok := g.credentials[credentialID]
	if !ok {
		return Credential{}, false
	}
	state := *cred
	if state.Status == CredentialPresentable && g.expired(cred) {
		state.Status = CredentialExpired
	}
	return state, true
}

// RotateIssuerKey starts the next issuer key generation and returns it.
func (g *AnonymousCredentialNullifier) RotateIssuerKey() (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.keyRotations[g.keyGeneration] = g.round
	g.keyGeneration++
	return g.keyGeneration, nil
}

// AdvanceRound starts the next presentation round and returns it.
func (g *AnonymousCredentialNullifier) AdvanceRound() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.round++
	return g.round
}

// RevokeCredential revokes one credential by identifier.
func (g *AnonymousCredentialNullifier) RevokeCredential(credentialID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	cred, ok := g.credentials[credentialID]
	if !ok {
		return ErrCredentialNotFound
	}
	cred.Status = CredentialRevoked
	return nil
}

// Present registers the one-time nullifier of one credential in one scope.
func (g *AnonymousCredentialNullifier) Present(credentialID, scopeID string) (Nullifier, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	cred, ok := g.credentials[credentialID]
	if !ok {
		return Nullifier{}, ErrCredentialNotFound
	}
	scope, ok := g.scopes[scopeID]
	if !ok {
		return Nullifier{}, ErrScopeNotFound
	}
	if scope.Status == ScopeRetired {
		return Nullifier{}, ErrScopeRetired
	}

	// A presentation attempt is only charged against a live scope. Replays
	// and rejected presentations consume budget too; once the budget is
	// exhausted nothing further is evaluated.
	if g.cfg.MaxAttemptsPerScope > 0 && scope.Attempts >= g.cfg.MaxAttemptsPerScope {
		return Nullifier{}, ErrAttemptBudget
	}
	scope.Attempts++

	if _, ok := g.registered(scopeID, credentialID); ok {
		return Nullifier{}, ErrAlreadyPresented
	}
	if cred.Status == CredentialRevoked {
		return Nullifier{}, ErrCredentialRevoked
	}
	if cred.Status == CredentialExpired || g.expired(cred) {
		if cred.Status == CredentialPresentable {
			cred.Status = CredentialExpired
		}
		return Nullifier{}, ErrCredentialExpired
	}
	if g.cfg.MaxNullifiersPerScope > 0 && len(g.presentations[scopeID]) >= g.cfg.MaxNullifiersPerScope {
		return Nullifier{}, ErrScopeNullifierLimit
	}

	nullifier := Nullifier{
		CredentialID: credentialID,
		ScopeID:      scopeID,
		Value:        nullifierValue(credentialID, scopeID),
		Round:        g.round,
	}
	if g.presentations[scopeID] == nil {
		g.presentations[scopeID] = make(map[string]Nullifier)
	}
	g.presentations[scopeID][credentialID] = nullifier
	scope.Nullifiers = len(g.presentations[scopeID])
	cred.PresentedScopes++
	return nullifier, nil
}

// Presentation returns the registered nullifier of one credential in one
// scope.
func (g *AnonymousCredentialNullifier) Presentation(credentialID, scopeID string) (Nullifier, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	return g.registered(scopeID, credentialID)
}

// Stats reports scope, credential, presentation and round occupancy.
func (g *AnonymousCredentialNullifier) Stats() NullifierStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := NullifierStats{
		Scopes:        len(g.scopes),
		Credentials:   len(g.credentials),
		Round:         g.round,
		KeyGeneration: g.keyGeneration,
	}
	for _, scope := range g.scopes {
		if scope.Status == ScopeActive {
			stats.ActiveScopes++
		}
		stats.Attempts += scope.Attempts
		stats.Nullifiers += scope.Nullifiers
	}
	for _, cred := range g.credentials {
		if cred.Status == CredentialRevoked {
			stats.Revoked++
		}
	}
	return stats
}

const (
	nullifierSnapshotMagic   = "gsb/batch61-go-safety-other-01/anonymous-credential-nullifier"
	nullifierSnapshotVersion = 1
)

type rotationSnapshot struct {
	Generation int `json:"generation"`
	Round      int `json:"round"`
}

type nullifierSnapshot struct {
	Magic         string             `json:"magic"`
	Version       int                `json:"version"`
	Scopes        []Scope            `json:"scopes"`
	Credentials   []Credential       `json:"credentials"`
	Nullifiers    []Nullifier        `json:"nullifiers"`
	Revocations   []string           `json:"revocations"`
	Rotations     []rotationSnapshot `json:"rotations"`
	Round         int                `json:"round"`
	KeyGeneration int                `json:"keyGeneration"`
}

// Snapshot exports scopes, credentials, nullifiers, revocations, rounds and
// key generations.
func (g *AnonymousCredentialNullifier) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := nullifierSnapshot{
		Magic:         nullifierSnapshotMagic,
		Version:       nullifierSnapshotVersion,
		Round:         g.round,
		KeyGeneration: g.keyGeneration,
	}

	scopeIDs := make([]string, 0, len(g.scopes))
	for id := range g.scopes {
		scopeIDs = append(scopeIDs, id)
	}
	sort.Strings(scopeIDs)
	for _, id := range scopeIDs {
		snap.Scopes = append(snap.Scopes, *g.scopes[id])
	}

	credentialIDs := make([]string, 0, len(g.credentials))
	for id := range g.credentials {
		credentialIDs = append(credentialIDs, id)
	}
	sort.Strings(credentialIDs)
	for _, id := range credentialIDs {
		cred := *g.credentials[id]
		snap.Credentials = append(snap.Credentials, cred)
		if cred.Status == CredentialRevoked {
			snap.Revocations = append(snap.Revocations, id)
		}
	}

	presentationScopeIDs := make([]string, 0, len(g.presentations))
	for id := range g.presentations {
		presentationScopeIDs = append(presentationScopeIDs, id)
	}
	sort.Strings(presentationScopeIDs)
	for _, scopeID := range presentationScopeIDs {
		credentialIDs := make([]string, 0, len(g.presentations[scopeID]))
		for credentialID := range g.presentations[scopeID] {
			credentialIDs = append(credentialIDs, credentialID)
		}
		sort.Strings(credentialIDs)
		for _, credentialID := range credentialIDs {
			snap.Nullifiers = append(snap.Nullifiers, g.presentations[scopeID][credentialID])
		}
	}

	generations := make([]int, 0, len(g.keyRotations))
	for generation := range g.keyRotations {
		generations = append(generations, generation)
	}
	sort.Ints(generations)
	for _, generation := range generations {
		snap.Rotations = append(snap.Rotations, rotationSnapshot{
			Generation: generation,
			Round:      g.keyRotations[generation],
		})
	}

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole gate state from a snapshot. The configured
// budgets are retained; only the exported state is replaced.
func (g *AnonymousCredentialNullifier) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap nullifierSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != nullifierSnapshotMagic || snap.Version != nullifierSnapshotVersion {
		return ErrBadSnapshot
	}
	if snap.Round < 1 || snap.KeyGeneration < 1 {
		return ErrBadSnapshot
	}

	scopes := make(map[string]*Scope, len(snap.Scopes))
	for _, scope := range snap.Scopes {
		if strings.TrimSpace(scope.ID) == "" || scope.Status != ScopeActive && scope.Status != ScopeRetired {
			return ErrBadSnapshot
		}
		if _, exists := scopes[scope.ID]; exists {
			return ErrBadSnapshot
		}
		if scope.Attempts < 0 || scope.Nullifiers < 0 || scope.CreatedRound < 1 {
			return ErrBadSnapshot
		}
		copied := scope
		copied.Nullifiers = 0
		scopes[scope.ID] = &copied
	}

	credentials := make(map[string]*Credential, len(snap.Credentials))
	for _, cred := range snap.Credentials {
		if strings.TrimSpace(cred.ID) == "" || strings.TrimSpace(cred.Holder) == "" {
			return ErrBadSnapshot
		}
		if cred.Status != CredentialPresentable && cred.Status != CredentialRevoked && cred.Status != CredentialExpired {
			return ErrBadSnapshot
		}
		if _, exists := credentials[cred.ID]; exists {
			return ErrBadSnapshot
		}
		if cred.KeyGeneration < 1 || cred.IssuedRound < 1 || cred.PresentedScopes < 0 {
			return ErrBadSnapshot
		}
		copied := cred
		copied.PresentedScopes = 0
		credentials[cred.ID] = &copied
	}

	for _, id := range snap.Revocations {
		if _, ok := credentials[id]; !ok {
			return ErrBadSnapshot
		}
		credentials[id].Status = CredentialRevoked
	}

	presentations := make(map[string]map[string]Nullifier)
	for _, nullifier := range snap.Nullifiers {
		if nullifier.CredentialID == "" || nullifier.ScopeID == "" || nullifier.Value == "" || nullifier.Round < 1 {
			return ErrBadSnapshot
		}
		scope, ok := scopes[nullifier.ScopeID]
		if !ok {
			return ErrBadSnapshot
		}
		cred, ok := credentials[nullifier.CredentialID]
		if !ok {
			return ErrBadSnapshot
		}
		if nullifier.Round > snap.Round {
			return ErrBadSnapshot
		}
		if presentations[nullifier.ScopeID] == nil {
			presentations[nullifier.ScopeID] = make(map[string]Nullifier)
		}
		if _, exists := presentations[nullifier.ScopeID][nullifier.CredentialID]; exists {
			return ErrBadSnapshot
		}
		presentations[nullifier.ScopeID][nullifier.CredentialID] = nullifier
		scope.Nullifiers++
		cred.PresentedScopes++
	}

	rotations := make(map[int]int, len(snap.Rotations))
	for _, rotation := range snap.Rotations {
		if rotation.Generation < 1 || rotation.Round < 1 {
			return ErrBadSnapshot
		}
		if _, exists := rotations[rotation.Generation]; exists {
			return ErrBadSnapshot
		}
		rotations[rotation.Generation] = rotation.Round
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.scopes = scopes
	g.credentials = credentials
	g.presentations = presentations
	g.round = snap.Round
	g.keyGeneration = snap.KeyGeneration
	g.keyRotations = rotations
	return nil
}

// registered returns the nullifier registered for a credential in a scope.
func (g *AnonymousCredentialNullifier) registered(scopeID, credentialID string) (Nullifier, bool) {
	byCredential, ok := g.presentations[scopeID]
	if !ok {
		return Nullifier{}, false
	}
	nullifier, ok := byCredential[credentialID]
	return nullifier, ok
}

// expired reports whether the credential's issuer generation has fallen out
// of its presentation window.
func (g *AnonymousCredentialNullifier) expired(cred *Credential) bool {
	if g.cfg.WindowRounds <= 0 {
		return false
	}
	rotatedAt, ok := g.keyRotations[cred.KeyGeneration]
	if !ok {
		return false
	}
	return g.round > rotatedAt+g.cfg.WindowRounds
}

// nullifierValue derives the stable, scope-dependent presentation identifier
// from the credential identifier and the verifier scope identifier.
func nullifierValue(credentialID, scopeID string) string {
	hash := sha256.New()
	_, _ = hash.Write([]byte("anonymous-credential-nullifier:v1"))
	var size [8]byte
	binary.BigEndian.PutUint64(size[:], uint64(len(credentialID)))
	_, _ = hash.Write(size[:])
	_, _ = hash.Write([]byte(credentialID))
	binary.BigEndian.PutUint64(size[:], uint64(len(scopeID)))
	_, _ = hash.Write(size[:])
	_, _ = hash.Write([]byte(scopeID))
	return hex.EncodeToString(hash.Sum(nil))
}
