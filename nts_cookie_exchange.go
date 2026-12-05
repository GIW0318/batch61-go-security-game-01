package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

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

const (
	cookieSnapshotMagic   = "nts-cookie-exchange"
	cookieSnapshotVersion = 1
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

type generationState struct {
	Generation  int       `json:"generation"`
	Issued      int       `json:"issued"`
	Retired     bool      `json:"retired"`
	RetiredAt   time.Time `json:"retired_at"`
	GraceEndsAt time.Time `json:"grace_ends_at"`
}

type associationState struct {
	ServerKeyID string                   `json:"server_key_id"`
	Generation  int                      `json:"generation"`
	Rotations   int                      `json:"rotations"`
	Generations map[int]*generationState `json:"generations"`
}

type cookieRecord struct {
	Cookie
	RedeemedAt time.Time `json:"redeemed_at"`
}

type cookieSnapshot struct {
	Magic        string                       `json:"magic"`
	Version      int                          `json:"version"`
	Now          time.Time                    `json:"now"`
	NextSequence uint64                       `json:"next_sequence"`
	Associations map[string]*associationState `json:"associations"`
	Cookies      map[string]*cookieRecord     `json:"cookies"`
}

// NtsCookieExchange owns associations, cookie generations and the one-time
// cookies issued for each association.
type NtsCookieExchange struct {
	cfg CookieConfig

	mu           sync.Mutex
	now          time.Time
	nextSequence uint64
	associations map[string]*associationState
	cookies      map[string]*cookieRecord
}

// NewNtsCookieExchange builds an empty exchange with the given budget and
// lifetime settings.
func NewNtsCookieExchange(cfg CookieConfig) *NtsCookieExchange {
	return &NtsCookieExchange{
		cfg:          cfg,
		associations: make(map[string]*associationState),
		cookies:      make(map[string]*cookieRecord),
	}
}

// Config returns the settings the exchange was built with.
func (e *NtsCookieExchange) Config() CookieConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.cfg
}

// SetNow moves the module clock used for issuance and redemption records.
func (e *NtsCookieExchange) SetNow(now time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = now
}

func blank(value string) bool {
	return strings.TrimSpace(value) == ""
}

func (e *NtsCookieExchange) ensureMaps() {
	if e.associations == nil {
		e.associations = make(map[string]*associationState)
	}
	if e.cookies == nil {
		e.cookies = make(map[string]*cookieRecord)
	}
}

// Associate registers one association with the negotiated server key
// identifier. Repeating the same pair is accepted; another key is rejected.
func (e *NtsCookieExchange) Associate(associationID, serverKeyID string) error {
	if blank(associationID) || blank(serverKeyID) {
		return ErrInvalidRequest
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureMaps()

	if association, ok := e.associations[associationID]; ok {
		if association.ServerKeyID != serverKeyID {
			return ErrKeyMismatch
		}
		return nil
	}

	e.associations[associationID] = &associationState{
		ServerKeyID: serverKeyID,
		Generation:  1,
		Generations: map[int]*generationState{
			1: {Generation: 1},
		},
	}
	return nil
}

// IssueCookies issues count one-time cookies from the current generation of
// one association, rejecting the whole request when the budget is not enough.
func (e *NtsCookieExchange) IssueCookies(associationID string, count int) ([]Cookie, error) {
	if blank(associationID) || count <= 0 {
		return nil, ErrInvalidRequest
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureMaps()

	association, ok := e.associations[associationID]
	if !ok {
		return nil, ErrAssociationNotFound
	}
	if association.Generation < 1 {
		association.Generation = 1
	}
	if association.Generations == nil {
		association.Generations = make(map[int]*generationState)
	}
	generation := association.Generations[association.Generation]
	if generation == nil {
		generation = &generationState{Generation: association.Generation}
		association.Generations[association.Generation] = generation
	}
	if generation.Issued > e.cfg.PoolSize || count > e.cfg.PoolSize-generation.Issued {
		return nil, ErrCookieBudget
	}

	issuedAt := e.now
	cookies := make([]Cookie, 0, count)
	for i := 0; i < count; i++ {
		cookieID := e.allocateCookieID()
		cookie := Cookie{
			CookieID:      cookieID,
			AssociationID: associationID,
			Generation:    association.Generation,
			IssuedAt:      issuedAt,
			ExpiresAt:     issuedAt.Add(e.cfg.CookieTTL),
		}
		e.cookies[cookieID] = &cookieRecord{Cookie: cookie}
		cookies = append(cookies, cookie)
	}
	generation.Issued += count
	return cookies, nil
}

func (e *NtsCookieExchange) allocateCookieID() string {
	for {
		e.nextSequence++
		cookieID := fmt.Sprintf("cookie-%d", e.nextSequence)
		if _, exists := e.cookies[cookieID]; !exists {
			return cookieID
		}
	}
}

// Redeem consumes one cookie exactly once for its owning association.
func (e *NtsCookieExchange) Redeem(associationID, cookieID string) (RedeemResult, error) {
	if blank(associationID) || blank(cookieID) {
		return RedeemResult{}, ErrInvalidRequest
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureMaps()

	association, ok := e.associations[associationID]
	if !ok {
		return RedeemResult{}, ErrAssociationNotFound
	}
	record, ok := e.cookies[cookieID]
	if !ok || record.AssociationID != associationID {
		return RedeemResult{}, ErrCookieNotFound
	}
	if record.Used {
		return RedeemResult{}, ErrCookieUsed
	}

	now := e.now
	if !now.Before(record.ExpiresAt) {
		return RedeemResult{}, ErrCookieExpired
	}
	generation, ok := association.Generations[record.Generation]
	if !ok || generation == nil {
		return RedeemResult{}, ErrCookieExpired
	}
	if record.Generation != association.Generation {
		if !generation.Retired || !now.Before(generation.GraceEndsAt) {
			return RedeemResult{}, ErrCookieExpired
		}
	}

	record.Used = true
	record.RedeemedAt = now
	return RedeemResult{
		CookieID:      record.CookieID,
		AssociationID: record.AssociationID,
		Generation:    record.Generation,
		RedeemedAt:    now,
	}, nil
}

// RotateGeneration retires the current generation and starts the next one,
// granting the configured grace to the retired generation.
func (e *NtsCookieExchange) RotateGeneration(associationID string) (int, error) {
	if blank(associationID) {
		return 0, ErrInvalidRequest
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureMaps()

	association, ok := e.associations[associationID]
	if !ok {
		return 0, ErrAssociationNotFound
	}
	if association.Generation < 1 {
		association.Generation = 1
	}
	if association.Generations == nil {
		association.Generations = make(map[int]*generationState)
	}

	generation := association.Generations[association.Generation]
	if generation == nil {
		generation = &generationState{Generation: association.Generation}
		association.Generations[association.Generation] = generation
	}
	rotatedAt := e.now
	generation.Retired = true
	generation.RetiredAt = rotatedAt
	generation.GraceEndsAt = rotatedAt.Add(e.cfg.GenerationGrace)

	association.Generation++
	association.Rotations++
	association.Generations[association.Generation] = &generationState{
		Generation: association.Generation,
	}
	return association.Generation, nil
}

// Lookup returns one cookie record by identifier.
func (e *NtsCookieExchange) Lookup(cookieID string) (Cookie, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()

	record, ok := e.cookies[cookieID]
	if !ok || record == nil {
		return Cookie{}, false
	}
	return record.Cookie, true
}

// Stats reports association, issuance, redemption and rotation counters.
func (e *NtsCookieExchange) Stats() CookieStats {
	e.mu.Lock()
	defer e.mu.Unlock()

	stats := CookieStats{Associations: len(e.associations)}
	for _, record := range e.cookies {
		if record == nil {
			continue
		}
		stats.Issued++
		if record.Used {
			stats.Redeemed++
		} else {
			stats.Active++
		}
	}
	for _, association := range e.associations {
		if association != nil {
			stats.Rotations += association.Rotations
		}
	}
	return stats
}

// Snapshot exports associations, generation budgets, cookies and the logical
// clock.
func (e *NtsCookieExchange) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.ensureMaps()

	state := cookieSnapshot{
		Magic:        cookieSnapshotMagic,
		Version:      cookieSnapshotVersion,
		Now:          e.now,
		NextSequence: e.nextSequence,
		Associations: e.associations,
		Cookies:      e.cookies,
	}
	return json.Marshal(state)
}

// Restore replaces the exchange state from a snapshot.
func (e *NtsCookieExchange) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var state cookieSnapshot
	if err := json.Unmarshal(data, &state); err != nil {
		return ErrBadSnapshot
	}
	if state.Magic != cookieSnapshotMagic || state.Version != cookieSnapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateCookieSnapshot(state); err != nil {
		return ErrBadSnapshot
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.now = state.Now
	e.nextSequence = state.NextSequence
	e.associations = state.Associations
	e.cookies = state.Cookies
	return nil
}

func validateCookieSnapshot(state cookieSnapshot) error {
	if state.Associations == nil || state.Cookies == nil {
		return ErrBadSnapshot
	}
	for associationID, association := range state.Associations {
		if blank(associationID) || association == nil || blank(association.ServerKeyID) {
			return ErrBadSnapshot
		}
		if association.Generation < 1 || association.Rotations < 0 || association.Generations == nil {
			return ErrBadSnapshot
		}
		for generation := 1; generation <= association.Generation; generation++ {
			if association.Generations[generation] == nil {
				return ErrBadSnapshot
			}
		}
		for generationNumber, generation := range association.Generations {
			if generation == nil || generation.Generation != generationNumber || generation.Issued < 0 {
				return ErrBadSnapshot
			}
			if generationNumber < 1 || generationNumber > association.Generation {
				return ErrBadSnapshot
			}
			if generationNumber != association.Generation && !generation.Retired {
				return ErrBadSnapshot
			}
		}
	}

	issuedByGeneration := make(map[string]map[int]int)
	for cookieID, record := range state.Cookies {
		if blank(cookieID) || record == nil || record.CookieID != cookieID || blank(record.AssociationID) {
			return ErrBadSnapshot
		}
		association, ok := state.Associations[record.AssociationID]
		if !ok {
			return ErrBadSnapshot
		}
		if record.Generation < 1 || record.Generation > association.Generation {
			return ErrBadSnapshot
		}
		if association.Generations[record.Generation] == nil {
			return ErrBadSnapshot
		}
		if issuedByGeneration[record.AssociationID] == nil {
			issuedByGeneration[record.AssociationID] = make(map[int]int)
		}
		issuedByGeneration[record.AssociationID][record.Generation]++
	}
	for associationID, counts := range issuedByGeneration {
		association := state.Associations[associationID]
		for generation, count := range counts {
			generationState := association.Generations[generation]
			if count > generationState.Issued {
				return ErrBadSnapshot
			}
		}
	}
	return nil
}
