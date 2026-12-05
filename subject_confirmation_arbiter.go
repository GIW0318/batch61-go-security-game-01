package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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
	mu  sync.Mutex
}

// NewSubjectConfirmationArbiter builds an arbiter for one consumption point.
func NewSubjectConfirmationArbiter(cfg ArbiterConfig) (*SubjectConfirmationArbiter, error) {
	return &SubjectConfirmationArbiter{cfg: cfg}, nil
}

// Config returns the local assertion consumption point.
func (a *SubjectConfirmationArbiter) Config() ArbiterConfig {
	return a.cfg
}

// SetNow moves the module clock used for candidate validity checks.
func (a *SubjectConfirmationArbiter) SetNow(now time.Time) {
	a.now = now
}

// Rank returns the fixed strength of a confirmation method.
func (a *SubjectConfirmationArbiter) Rank(method string) (int, bool) {
	return 0, false
}

// RegisterKey registers one holder-of-key confirmation key.
func (a *SubjectConfirmationArbiter) RegisterKey(keyID string) error {
	return errNotImplemented
}

// RevokeKey removes one previously registered confirmation key.
func (a *SubjectConfirmationArbiter) RevokeKey(keyID string) error {
	return errNotImplemented
}

// Confirm arbitrates all confirmation candidates of one assertion.
func (a *SubjectConfirmationArbiter) Confirm(assertion Assertion) (ConfirmationDecision, error) {
	return ConfirmationDecision{}, errNotImplemented
}

// KnownMethods returns the recognized confirmation methods.
func (a *SubjectConfirmationArbiter) KnownMethods() []string {
	return nil
}

// Stats reports evaluation counts and method usage.
func (a *SubjectConfirmationArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports the consumption point, registered keys and counters.
func (a *SubjectConfirmationArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot.
func (a *SubjectConfirmationArbiter) Restore(data []byte) error {
	return errNotImplemented
}
