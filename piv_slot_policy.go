package task

import (
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// Errors reported while managing card presence, user verification and slot
// operations.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrCardPresent    = errors.New("card already present")
	ErrNoCard         = errors.New("card not present")
	ErrPINInvalid     = errors.New("pin invalid")
	ErrPINBlocked     = errors.New("pin blocked")
	ErrNotVerified    = errors.New("user not verified")
	ErrSlotUnknown    = errors.New("slot unknown")
	ErrSlotPurpose    = errors.New("slot purpose mismatch")
	ErrSlotBudget     = errors.New("slot operation budget exhausted")
	ErrBadSnapshot    = errors.New("malformed slot policy snapshot")
)

const (
	purposeAuthentication = "authentication"
	purposeSignature      = "signature"
	purposeKeyManagement  = "key-management"

	validPIN = "1234"
)

// SlotSpec describes one key slot and the operations it accepts.
type SlotSpec struct {
	Purpose             string
	RequireVerification bool
	MaxOperations       int
}

// SlotConfig carries the slot table, the PIN failure bound and the lifetime
// of a successful verification.
type SlotConfig struct {
	Slots          map[string]SlotSpec
	MaxPINAttempts int
	CacheTTL       time.Duration
}

// PINStatus reports the result of one user verification attempt.
type PINStatus struct {
	Verified  bool
	Remaining int
	Blocked   bool
}

// AuthResult describes one successful authentication operation.
type AuthResult struct {
	Slot       string
	CardID     string
	Operations int
	VerifiedAt time.Time
}

// Signature describes one successful signature operation.
type Signature struct {
	Slot       string
	Digest     string
	Value      string
	Operations int
}

// SlotState is the current operation view of one slot.
type SlotState struct {
	Slot       string
	Purpose    string
	Operations int
	Remaining  int
}

// SlotStats reports card presence and operation counters.
type SlotStats struct {
	CardPresent     bool
	Blocked         bool
	Insertions      int
	Verifications   int
	PINFailures     int
	Authentications int
	Signatures      int
	KeyOperations   int
}

// cardState keeps the per-card verification lifecycle. Failure and block
// state follow the physical card even while it is not seated.
type cardState struct {
	Failures   int
	Blocked    bool
	VerifiedAt time.Time
}

// PivSlotPolicy owns card presence, cached user verification and per-slot
// operation accounting.
type PivSlotPolicy struct {
	cfg SlotConfig
	now time.Time
	mu  sync.Mutex

	present  bool
	cardID   string
	inserted int
	cards    map[string]*cardState

	operations map[string]int
	verified   int
	pinFails   int
	auths      int
	sigs       int
	keyOps     int
}

// NewPivSlotPolicy builds an empty policy with the given slot table.
func NewPivSlotPolicy(cfg SlotConfig) *PivSlotPolicy {
	return &PivSlotPolicy{
		cfg:        cfg,
		cards:      make(map[string]*cardState),
		operations: make(map[string]int),
	}
}

// Config returns the slot table and limits the policy was built with.
func (p *PivSlotPolicy) Config() SlotConfig {
	return p.cfg
}

// SetNow moves the module clock used for verification cache validity.
func (p *PivSlotPolicy) SetNow(now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = now
}

// InsertCard records that one card is now present.
func (p *PivSlotPolicy) InsertCard(cardID string) error {
	if cardID == "" || cardID != trimSpace(cardID) {
		return ErrInvalidRequest
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.present {
		return ErrCardPresent
	}
	state, ok := p.cards[cardID]
	if !ok {
		state = &cardState{}
		p.cards[cardID] = state
	}
	// Re-seating a card must never resurrect a cached verification: the
	// cache is bound to one continuous presence interval.
	state.VerifiedAt = time.Time{}
	p.cardID = cardID
	p.present = true
	p.inserted++
	return nil
}

// RemoveCard records that the current card was removed.
func (p *PivSlotPolicy) RemoveCard() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.present {
		return ErrNoCard
	}
	if state, ok := p.cards[p.cardID]; ok {
		state.VerifiedAt = time.Time{}
	}
	p.cardID = ""
	p.present = false
	return nil
}

// VerifyPIN checks the user PIN and caches a successful verification.
func (p *PivSlotPolicy) VerifyPIN(pin string) (PINStatus, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.present {
		return PINStatus{}, ErrNoCard
	}
	state := p.cards[p.cardID]
	remaining := p.cfg.MaxPINAttempts - state.Failures
	if state.Blocked {
		return PINStatus{Verified: false, Remaining: 0, Blocked: true}, ErrPINBlocked
	}
	if pin != validPIN {
		state.Failures++
		p.pinFails++
		remaining = p.cfg.MaxPINAttempts - state.Failures
		if remaining <= 0 {
			state.Blocked = true
			state.VerifiedAt = time.Time{}
			return PINStatus{Verified: false, Remaining: 0, Blocked: true}, ErrPINBlocked
		}
		return PINStatus{Verified: false, Remaining: remaining, Blocked: false}, ErrPINInvalid
	}
	state.Failures = 0
	state.VerifiedAt = p.now
	p.verified++
	return PINStatus{Verified: true, Remaining: p.cfg.MaxPINAttempts, Blocked: false}, nil
}

// Authenticate performs one authentication operation on an authentication
// slot.
func (p *PivSlotPolicy) Authenticate(slot string) (AuthResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, spec, err := p.prepareSlot(slot, purposeAuthentication)
	if err != nil {
		return AuthResult{}, err
	}
	verifiedAt, err := p.consumeSlot(slot, spec)
	if err != nil {
		return AuthResult{}, err
	}
	p.auths++
	return AuthResult{Slot: slot, CardID: p.cardID, Operations: p.operations[slot], VerifiedAt: verifiedAt}, nil
}

// Sign performs one signature operation on a signature slot.
func (p *PivSlotPolicy) Sign(slot, digest string) (Signature, error) {
	if digest == "" || digest != trimSpace(digest) {
		return Signature{}, ErrInvalidRequest
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, _, err := p.prepareSlot(slot, purposeSignature); err != nil {
		return Signature{}, err
	}
	if _, err := p.consumeSlot(slot, p.cfg.Slots[slot]); err != nil {
		return Signature{}, err
	}
	p.sigs++
	return Signature{
		Slot:       slot,
		Digest:     digest,
		Value:      "sig:" + digest,
		Operations: p.operations[slot],
	}, nil
}

// ManageKey performs one key management action on a key management slot.
func (p *PivSlotPolicy) ManageKey(slot, action string) error {
	switch action {
	case "generate", "import", "delete":
	default:
		return ErrInvalidRequest
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, spec, err := p.prepareSlot(slot, purposeKeyManagement)
	if err != nil {
		return err
	}
	if _, err := p.consumeSlot(slot, spec); err != nil {
		return err
	}
	p.keyOps++
	return nil
}

// SlotStatus returns the current operation view of one slot.
func (p *PivSlotPolicy) SlotStatus(slot string) (SlotState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	spec, ok := p.cfg.Slots[slot]
	if !ok {
		return SlotState{}, ErrSlotUnknown
	}
	used := p.operations[slot]
	state := SlotState{Slot: slot, Purpose: spec.Purpose, Operations: used}
	if spec.MaxOperations > 0 {
		state.Remaining = spec.MaxOperations - used
	} else {
		state.Remaining = -1
	}
	return state, nil
}

// Stats reports presence, verification and operation counters.
func (p *PivSlotPolicy) Stats() SlotStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	stats := SlotStats{
		CardPresent:     p.present,
		Insertions:      p.inserted,
		Verifications:   p.verified,
		PINFailures:     p.pinFails,
		Authentications: p.auths,
		Signatures:      p.sigs,
		KeyOperations:   p.keyOps,
	}
	if p.present {
		if state, ok := p.cards[p.cardID]; ok {
			stats.Blocked = state.Blocked
		}
	}
	return stats
}

// prepareSlot enforces presence, verification, slot existence and purpose in
// that order. Purpose is checked before any key material or budget concern.
func (p *PivSlotPolicy) prepareSlot(slot, purpose string) (*cardState, SlotSpec, error) {
	if !p.present {
		return nil, SlotSpec{}, ErrNoCard
	}
	spec, ok := p.cfg.Slots[slot]
	if !ok {
		return nil, SlotSpec{}, ErrSlotUnknown
	}
	if spec.Purpose != purpose {
		return nil, SlotSpec{}, ErrSlotPurpose
	}
	state := p.cards[p.cardID]
	if spec.RequireVerification && !p.verificationFresh(state) {
		return nil, SlotSpec{}, ErrNotVerified
	}
	return state, spec, nil
}

// consumeSlot atomically checks the slot budget and increments the counter.
// The bound check and the increment happen under the same lock, so a rejected
// operation never occupies budget and concurrent operations never overshoot.
func (p *PivSlotPolicy) consumeSlot(slot string, spec SlotSpec) (time.Time, error) {
	used := p.operations[slot]
	if spec.MaxOperations > 0 && used >= spec.MaxOperations {
		return time.Time{}, ErrSlotBudget
	}
	p.operations[slot] = used + 1
	return p.cards[p.cardID].VerifiedAt, nil
}

func (p *PivSlotPolicy) verificationFresh(state *cardState) bool {
	if state.VerifiedAt.IsZero() {
		return false
	}
	return p.now.Sub(state.VerifiedAt) < p.cfg.CacheTTL
}

type snapshotCard struct {
	Failures   int       `json:"failures"`
	Blocked    bool      `json:"blocked"`
	VerifiedAt time.Time `json:"verified_at"`
}

type snapshotFormat struct {
	Version    int                     `json:"version"`
	Now        time.Time               `json:"now"`
	Present    bool                    `json:"present"`
	CardID     string                  `json:"card_id"`
	Inserted   int                     `json:"insertions"`
	Cards      map[string]snapshotCard `json:"cards"`
	Operations map[string]int          `json:"operations"`
	Verified   int                     `json:"verifications"`
	PINFails   int                     `json:"pin_failures"`
	Auths      int                     `json:"authentications"`
	Sigs       int                     `json:"signatures"`
	KeyOps     int                     `json:"key_operations"`
}

// Snapshot exports card presence, verification cache and slot counters.
func (p *PivSlotPolicy) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	snap := snapshotFormat{
		Version:    1,
		Now:        p.now,
		Present:    p.present,
		CardID:     p.cardID,
		Inserted:   p.inserted,
		Cards:      make(map[string]snapshotCard, len(p.cards)),
		Operations: make(map[string]int, len(p.operations)),
		Verified:   p.verified,
		PINFails:   p.pinFails,
		Auths:      p.auths,
		Sigs:       p.sigs,
		KeyOps:     p.keyOps,
	}
	for id, state := range p.cards {
		snap.Cards[id] = snapshotCard{
			Failures:   state.Failures,
			Blocked:    state.Blocked,
			VerifiedAt: state.VerifiedAt,
		}
	}
	for slot, count := range p.operations {
		snap.Operations[slot] = count
	}
	return json.Marshal(snap)
}

// Restore replaces the whole policy state from a snapshot. Invalid payloads
// are rejected before any state is touched.
func (p *PivSlotPolicy) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotFormat
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != 1 || snap.Cards == nil || snap.Operations == nil {
		return ErrBadSnapshot
	}
	if snap.Present {
		if snap.CardID == "" {
			return ErrBadSnapshot
		}
		if _, ok := snap.Cards[snap.CardID]; !ok {
			return ErrBadSnapshot
		}
	}
	for slot := range snap.Operations {
		if _, ok := p.cfg.Slots[slot]; !ok {
			return ErrBadSnapshot
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	cards := make(map[string]*cardState, len(snap.Cards))
	for id, stored := range snap.Cards {
		// An expired cache must not be revived by a round trip.
		verifiedAt := stored.VerifiedAt
		if !verifiedAt.IsZero() && snap.Now.Sub(verifiedAt) >= p.cfg.CacheTTL {
			verifiedAt = time.Time{}
		}
		cards[id] = &cardState{Failures: stored.Failures, Blocked: stored.Blocked, VerifiedAt: verifiedAt}
	}
	operations := make(map[string]int, len(snap.Operations))
	for slot, count := range snap.Operations {
		operations[slot] = count
	}
	p.now = snap.Now
	p.present = snap.Present
	p.cardID = snap.CardID
	p.inserted = snap.Inserted
	p.cards = cards
	p.operations = operations
	p.verified = snap.Verified
	p.pinFails = snap.PINFails
	p.auths = snap.Auths
	p.sigs = snap.Sigs
	p.keyOps = snap.KeyOps
	return nil
}

func trimSpace(s string) string {
	start := 0
	for start < len(s) && isSpace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	default:
		return false
	}
}
