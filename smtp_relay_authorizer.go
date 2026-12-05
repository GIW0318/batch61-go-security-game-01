package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while authorizing mail submission sessions.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrInvalidState     = errors.New("invalid session state")
	ErrSessionExists    = errors.New("session already exists")
	ErrSessionNotFound  = errors.New("session not found")
	ErrSenderAlreadySet = errors.New("sender already declared")
	ErrRecipientBudget  = errors.New("recipient budget exhausted")
	ErrNoRecipients     = errors.New("no accepted recipients")
	ErrBadSnapshot      = errors.New("malformed relay snapshot")
)

// RelayConfig bounds the number of distinct recipients kept per session. A
// non-positive value means no bound.
type RelayConfig struct {
	MaxRecipientsPerSession int
}

// SenderVerdict reports the declared sender and whether its domain is local.
type SenderVerdict struct {
	SessionID string
	Sender    string
	Domain    string
	Local     bool
}

// AuthState reports whether a submission session is authenticated.
type AuthState struct {
	SessionID     string
	Authenticated bool
}

// RecipientVerdict is the per-recipient relay decision.
type RecipientVerdict struct {
	SessionID string
	Recipient string
	Domain    string
	Accepted  bool
	Duplicate bool
	Reason    string
}

// SessionState is the observable state of one submission session.
type SessionState struct {
	ID            string
	Client        string
	Sender        string
	Authenticated bool
	Recipients    []string
	Accepted      []string
	Phase         string
	DataPermitted bool
}

// DataPermit lists the accepted recipients of one session entering the data
// phase.
type DataPermit struct {
	SessionID  string
	Recipients []string
}

// RelayStats counts sessions and per-recipient decisions.
type RelayStats struct {
	Sessions      int
	Authenticated int
	Accepted      int
	Rejected      int
	Duplicates    int
}

// SmtpRelayAuthorizer owns local domains and mail submission sessions and
// decides relay permission for each recipient.
type SmtpRelayAuthorizer struct {
	cfg RelayConfig
	mu  sync.Mutex
}

// NewSmtpRelayAuthorizer builds an empty authorizer with the given bound.
func NewSmtpRelayAuthorizer(cfg RelayConfig) *SmtpRelayAuthorizer {
	return &SmtpRelayAuthorizer{cfg: cfg}
}

// Config returns the limits the authorizer was built with.
func (a *SmtpRelayAuthorizer) Config() RelayConfig {
	return a.cfg
}

// AddLocalDomain registers one domain as local for delivery.
func (a *SmtpRelayAuthorizer) AddLocalDomain(domain string) error {
	return errNotImplemented
}

// LocalDomains returns the local domains in lexical order.
func (a *SmtpRelayAuthorizer) LocalDomains() []string {
	return nil
}

// OpenSession starts one submission session.
func (a *SmtpRelayAuthorizer) OpenSession(sessionID, clientID string) (SessionState, error) {
	return SessionState{}, errNotImplemented
}

// DeclareSender records the sender of one submission session.
func (a *SmtpRelayAuthorizer) DeclareSender(sessionID, sender string) (SenderVerdict, error) {
	return SenderVerdict{}, errNotImplemented
}

// Authenticate marks one session authenticated from the given assertion.
func (a *SmtpRelayAuthorizer) Authenticate(sessionID, assertion string) (AuthState, error) {
	return AuthState{}, errNotImplemented
}

// AddRecipient decides whether one recipient may receive the message.
func (a *SmtpRelayAuthorizer) AddRecipient(sessionID, recipient string) (RecipientVerdict, error) {
	return RecipientVerdict{}, errNotImplemented
}

// Recipients returns every distinct recipient considered in one session.
func (a *SmtpRelayAuthorizer) Recipients(sessionID string) ([]string, error) {
	return nil, errNotImplemented
}

// BeginData admits one session with accepted recipients to the data phase.
func (a *SmtpRelayAuthorizer) BeginData(sessionID string) (DataPermit, error) {
	return DataPermit{}, errNotImplemented
}

// CloseSession terminates one submission session.
func (a *SmtpRelayAuthorizer) CloseSession(sessionID string) error {
	return errNotImplemented
}

// Session returns the observable state of one session.
func (a *SmtpRelayAuthorizer) Session(sessionID string) (SessionState, bool) {
	return SessionState{}, false
}

// Stats reports open sessions and decision counters.
func (a *SmtpRelayAuthorizer) Stats() RelayStats {
	return RelayStats{}
}

// Snapshot exports local domains and every session.
func (a *SmtpRelayAuthorizer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole authorizer state from a snapshot.
func (a *SmtpRelayAuthorizer) Restore(data []byte) error {
	return errNotImplemented
}
