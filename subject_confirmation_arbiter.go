package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while arbitrating subject confirmation candidates.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrDowngradeRisk    = errors.New("holder-of-key confirmation lacks key material")
	ErrKeyNotRegistered = errors.New("confirmation key not registered")
	ErrBadSnapshot      = errors.New("malformed subject confirmation snapshot")
)

// Confirmation methods recognized by the arbiter.
const (
	MethodHolderOfKey   = "holder-of-key"
	MethodSenderVouches = "sender-vouches"
	MethodBearer        = "bearer"
)

// Decision reasons reported on a confirmation decision.
const (
	ReasonConfirmed          = "confirmed"
	ReasonNoRecognizedMethod = "no_recognized_confirmation_method"
	ReasonNoUsableCandidate  = "no_usable_confirmation_candidate"
)

// ArbiterConfig carries the local assertion consumption point.
type ArbiterConfig struct {
	Recipient string
}

// SubjectConfirmation is one confirmation candidate carried by an assertion.
type SubjectConfirmation struct {
	Method       string
	Recipient    string
	NotBefore    time.Time
	NotOnOrAfter time.Time
	KeyID        string
}

// Assertion is one authentication assertion with its confirmation candidates.
type Assertion struct {
	AssertionID   string
	Issuer        string
	SubjectID     string
	Confirmations []SubjectConfirmation
}

// ConfirmationDecision is the outcome of arbitrating one assertion.
type ConfirmationDecision struct {
	Confirmed      bool
	Reason         string
	Method         string
	CandidateIndex int
	SubjectID      string
	KeyID          string
	ConfirmedAt    time.Time
}

// ArbiterStats reports evaluation counts, registered keys and method usage.
type ArbiterStats struct {
	Evaluations    int
	Confirmed      int
	Rejected       int
	RegisteredKeys int
	MethodUses     map[string]int
}

// SubjectConfirmationArbiter owns the local assertion consumption point and
// the registered confirmation keys.
type SubjectConfirmationArbiter struct {
	cfg ArbiterConfig
	now time.Time

	mu          sync.Mutex
	keys        map[string]struct{}
	evaluations int
	confirmed   int
	rejected    int
	methodUses  map[string]int
}

// NewSubjectConfirmationArbiter builds an arbiter for one consumption point.
func NewSubjectConfirmationArbiter(cfg ArbiterConfig) (*SubjectConfirmationArbiter, error) {
	if strings.TrimSpace(cfg.Recipient) == "" {
		return nil, ErrInvalidRequest
	}
	return &SubjectConfirmationArbiter{
		cfg:        cfg,
		now:        time.Now(),
		keys:       make(map[string]struct{}),
		methodUses: knownMethodUses(),
	}, nil
}

// Config returns the local assertion consumption point.
func (a *SubjectConfirmationArbiter) Config() ArbiterConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetNow moves the module clock used for candidate validity checks.
func (a *SubjectConfirmationArbiter) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// Rank returns the fixed strength of a confirmation method.
func (a *SubjectConfirmationArbiter) Rank(method string) (int, bool) {
	return rankMethod(method)
}

// RegisterKey registers one holder-of-key confirmation key.
func (a *SubjectConfirmationArbiter) RegisterKey(keyID string) error {
	if strings.TrimSpace(keyID) == "" {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.keys[keyID] = struct{}{}
	return nil
}

// RevokeKey removes one previously registered confirmation key.
func (a *SubjectConfirmationArbiter) RevokeKey(keyID string) error {
	if strings.TrimSpace(keyID) == "" {
		return ErrInvalidRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.keys[keyID]; !ok {
		return ErrKeyNotRegistered
	}
	delete(a.keys, keyID)
	return nil
}

// Confirm arbitrates all confirmation candidates of one assertion.
func (a *SubjectConfirmationArbiter) Confirm(assertion Assertion) (ConfirmationDecision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.evaluations++
	if !validAssertion(assertion) {
		a.rejected++
		return ConfirmationDecision{}, ErrInvalidRequest
	}

	missingHolderKey := false
	unregisteredHolderKey := false
	for _, candidate := range assertion.Confirmations {
		if candidate.Method != MethodHolderOfKey {
			continue
		}
		if strings.TrimSpace(candidate.KeyID) == "" {
			missingHolderKey = true
			continue
		}
		if _, ok := a.keys[candidate.KeyID]; !ok {
			unregisteredHolderKey = true
		}
	}
	if missingHolderKey {
		a.rejected++
		return ConfirmationDecision{}, ErrDowngradeRisk
	}
	if unregisteredHolderKey {
		a.rejected++
		return ConfirmationDecision{}, ErrKeyNotRegistered
	}

	recognized := 0
	haveBest := false
	bestIndex := 0
	bestRank := 0
	var best SubjectConfirmation
	for index, candidate := range assertion.Confirmations {
		rank, ok := rankMethod(candidate.Method)
		if !ok {
			continue
		}
		recognized++
		if candidate.Recipient != a.cfg.Recipient {
			continue
		}
		if !candidate.NotBefore.IsZero() && a.now.Before(candidate.NotBefore) {
			continue
		}
		if !candidate.NotOnOrAfter.IsZero() && !a.now.Before(candidate.NotOnOrAfter) {
			continue
		}
		if !haveBest || strongerCandidate(candidate, rank, best, bestRank) {
			best = candidate
			bestIndex = index
			bestRank = rank
			haveBest = true
		}
	}

	if recognized == 0 {
		a.rejected++
		return ConfirmationDecision{Reason: ReasonNoRecognizedMethod}, nil
	}
	if !haveBest {
		a.rejected++
		return ConfirmationDecision{Reason: ReasonNoUsableCandidate}, nil
	}

	a.confirmed++
	a.methodUses[best.Method]++
	return ConfirmationDecision{
		Confirmed:      true,
		Reason:         ReasonConfirmed,
		Method:         best.Method,
		CandidateIndex: bestIndex,
		SubjectID:      assertion.SubjectID,
		KeyID:          best.KeyID,
		ConfirmedAt:    a.now,
	}, nil
}

// KnownMethods returns the recognized confirmation methods.
func (a *SubjectConfirmationArbiter) KnownMethods() []string {
	return []string{MethodHolderOfKey, MethodSenderVouches, MethodBearer}
}

// Stats reports evaluation counts and method usage.
func (a *SubjectConfirmationArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	methodUses := knownMethodUses()
	for method, uses := range a.methodUses {
		methodUses[method] = uses
	}
	return ArbiterStats{
		Evaluations:    a.evaluations,
		Confirmed:      a.confirmed,
		Rejected:       a.rejected,
		RegisteredKeys: len(a.keys),
		MethodUses:     methodUses,
	}
}

// Snapshot exports the consumption point, registered keys and counters.
func (a *SubjectConfirmationArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	keys := make([]string, 0, len(a.keys))
	for keyID := range a.keys {
		keys = append(keys, keyID)
	}
	sort.Strings(keys)
	methodUses := knownMethodUses()
	for method, uses := range a.methodUses {
		methodUses[method] = uses
	}
	snapshot := arbiterSnapshot{
		Version:        1,
		Recipient:      a.cfg.Recipient,
		Keys:           keys,
		Evaluations:    a.evaluations,
		Confirmed:      a.confirmed,
		Rejected:       a.rejected,
		RegisteredKeys: len(a.keys),
		MethodUses:     methodUses,
	}
	checksum, err := snapshotChecksum(snapshot)
	if err != nil {
		return nil, err
	}
	snapshot.Checksum = checksum
	return json.Marshal(snapshot)
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *SubjectConfirmationArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snapshot arbiterSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	checksum, err := snapshotChecksum(snapshot)
	if err != nil || checksum != snapshot.Checksum {
		return ErrBadSnapshot
	}
	if snapshot.Version != 1 || strings.TrimSpace(snapshot.Recipient) == "" {
		return ErrBadSnapshot
	}
	if snapshot.Evaluations < 0 || snapshot.Confirmed < 0 || snapshot.Rejected < 0 || snapshot.RegisteredKeys < 0 {
		return ErrBadSnapshot
	}
	if snapshot.Evaluations != snapshot.Confirmed+snapshot.Rejected {
		return ErrBadSnapshot
	}
	if snapshot.RegisteredKeys != len(snapshot.Keys) {
		return ErrBadSnapshot
	}

	keys := make(map[string]struct{}, len(snapshot.Keys))
	for _, keyID := range snapshot.Keys {
		if strings.TrimSpace(keyID) == "" {
			return ErrBadSnapshot
		}
		if _, exists := keys[keyID]; exists {
			return ErrBadSnapshot
		}
		keys[keyID] = struct{}{}
	}

	methodUses := knownMethodUses()
	usesTotal := 0
	for method, uses := range snapshot.MethodUses {
		if _, ok := rankMethod(method); !ok || uses < 0 {
			return ErrBadSnapshot
		}
		methodUses[method] = uses
		usesTotal += uses
	}
	if usesTotal != snapshot.Confirmed {
		return ErrBadSnapshot
	}

	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg.Recipient = snapshot.Recipient
	a.keys = keys
	a.evaluations = snapshot.Evaluations
	a.confirmed = snapshot.Confirmed
	a.rejected = snapshot.Rejected
	a.methodUses = methodUses
	return nil
}

type arbiterSnapshot struct {
	Version        int            `json:"version"`
	Recipient      string         `json:"recipient"`
	Keys           []string       `json:"keys"`
	Evaluations    int            `json:"evaluations"`
	Confirmed      int            `json:"confirmed"`
	Rejected       int            `json:"rejected"`
	RegisteredKeys int            `json:"registered_keys"`
	MethodUses     map[string]int `json:"method_uses"`
	Checksum       string         `json:"checksum"`
}

func snapshotChecksum(snapshot arbiterSnapshot) (string, error) {
	snapshot.Checksum = ""
	data, err := json.Marshal(snapshot)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func rankMethod(method string) (int, bool) {
	switch method {
	case MethodHolderOfKey:
		return 3, true
	case MethodSenderVouches:
		return 2, true
	case MethodBearer:
		return 1, true
	default:
		return 0, false
	}
}

func knownMethodUses() map[string]int {
	return map[string]int{
		MethodHolderOfKey:   0,
		MethodSenderVouches: 0,
		MethodBearer:        0,
	}
}

func validAssertion(assertion Assertion) bool {
	return strings.TrimSpace(assertion.AssertionID) != "" &&
		strings.TrimSpace(assertion.Issuer) != "" &&
		strings.TrimSpace(assertion.SubjectID) != "" &&
		len(assertion.Confirmations) > 0
}

func strongerCandidate(candidate SubjectConfirmation, rank int, best SubjectConfirmation, bestRank int) bool {
	if rank != bestRank {
		return rank > bestRank
	}
	if !candidate.NotBefore.Equal(best.NotBefore) {
		return candidate.NotBefore.Before(best.NotBefore)
	}
	if !candidate.NotOnOrAfter.Equal(best.NotOnOrAfter) {
		return candidate.NotOnOrAfter.Before(best.NotOnOrAfter)
	}
	if candidate.KeyID != best.KeyID {
		return candidate.KeyID < best.KeyID
	}
	return candidate.Recipient < best.Recipient
}
