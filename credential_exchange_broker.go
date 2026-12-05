package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while exporting and importing credential packages.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrManagerExists       = errors.New("manager already registered")
	ErrManagerUnknown      = errors.New("manager not registered")
	ErrCredentialExists    = errors.New("credential already exists")
	ErrCredentialBudget    = errors.New("credential budget exhausted")
	ErrNothingToExport     = errors.New("nothing to export")
	ErrExchangeUnknown     = errors.New("exchange not found")
	ErrExportItemUnknown   = errors.New("export item not found")
	ErrExportIncomplete    = errors.New("export confirmation incomplete")
	ErrExchangeNotSealed   = errors.New("exchange is not sealed")
	ErrIdentityMismatch    = errors.New("exchange bound to another target")
	ErrExchangeUsed        = errors.New("exchange already sealed or imported")
	ErrCredentialConflict  = errors.New("credential conflict")
	ErrExchangeNotImported = errors.New("exchange not imported")
	ErrProtectedCredential = errors.New("credential protected by local policy")
	ErrSourceRevokePending = errors.New("source revoke pending")
	ErrBadSnapshot         = errors.New("malformed exchange snapshot")
)

// ExchangeConfig carries the per-manager credential bound.
type ExchangeConfig struct {
	MaxCredentialsPerManager int
}

// CredentialRecord is one credential held by a manager.
type CredentialRecord struct {
	CredentialID   string
	RelyingParty   string
	Material       string
	BackupEligible bool
	Protected      bool
	Revoked        bool
}

// ExportConfirm is one export item and its confirmation mark.
type ExportConfirm struct {
	CredentialID string
	RelyingParty string
	Confirmed    bool
}

// ExchangePackage is one export package bound to a source and target.
type ExchangePackage struct {
	ID            string
	SourceID      string
	TargetID      string
	Items         []ExportConfirm
	Sealed        bool
	Imported      bool
	PendingRevoke bool
	CreatedAt     time.Time
}

// ImportResult reports one import outcome.
type ImportResult struct {
	Added         int
	Skipped       int
	SourceRevoked bool
}

// ExchangeStats summarizes managers, credentials and packages.
type ExchangeStats struct {
	Managers      int
	Credentials   int
	Exchanges     int
	Sealed        int
	Imported      int
	Revoked       int
	PendingRevoke int
	TotalAdded    int
	TotalSkipped  int
}

// CredentialExchangeBroker moves credentials between managers through
// explicitly confirmed export packages.
type CredentialExchangeBroker struct {
	cfg ExchangeConfig
	now time.Time
	mu  sync.Mutex
}

// NewCredentialExchangeBroker builds an empty broker with the given bound.
func NewCredentialExchangeBroker(cfg ExchangeConfig) *CredentialExchangeBroker {
	return &CredentialExchangeBroker{cfg: cfg}
}

// Config returns the configured per-manager bound.
func (b *CredentialExchangeBroker) Config() ExchangeConfig {
	return b.cfg
}

// SetNow sets the module clock used for package records.
func (b *CredentialExchangeBroker) SetNow(now time.Time) {
	b.now = now
}

// RegisterManager registers one credential manager.
func (b *CredentialExchangeBroker) RegisterManager(managerID string) error {
	return errNotImplemented
}

// AddCredential adds one credential to a manager.
func (b *CredentialExchangeBroker) AddCredential(managerID string, rec CredentialRecord) error {
	return errNotImplemented
}

// BeginExport starts one export from a source manager to a target manager.
func (b *CredentialExchangeBroker) BeginExport(sourceID, targetID string) (ExchangePackage, error) {
	return ExchangePackage{}, errNotImplemented
}

// ConfirmExport confirms one export item.
func (b *CredentialExchangeBroker) ConfirmExport(exchangeID, credentialID, relyingParty string) error {
	return errNotImplemented
}

// SealExchange seals one fully confirmed export package.
func (b *CredentialExchangeBroker) SealExchange(exchangeID string) error {
	return errNotImplemented
}

// Import applies one sealed export package to its bound target.
func (b *CredentialExchangeBroker) Import(exchangeID, targetID string) (ImportResult, error) {
	return ImportResult{}, errNotImplemented
}

// RevokeSource marks the exported source credentials revoked.
func (b *CredentialExchangeBroker) RevokeSource(exchangeID string) error {
	return errNotImplemented
}

// LookupCredential returns one credential of one manager.
func (b *CredentialExchangeBroker) LookupCredential(managerID, relyingParty, credentialID string) (CredentialRecord, bool) {
	return CredentialRecord{}, false
}

// InspectPackage returns a copy of one export package.
func (b *CredentialExchangeBroker) InspectPackage(exchangeID string) (ExchangePackage, bool) {
	return ExchangePackage{}, false
}

// Stats reports managers, credentials and package counters.
func (b *CredentialExchangeBroker) Stats() ExchangeStats {
	return ExchangeStats{}
}

// Snapshot exports managers, credentials and exchange packages.
func (b *CredentialExchangeBroker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the broker state from a snapshot.
func (b *CredentialExchangeBroker) Restore(data []byte) error {
	return errNotImplemented
}
