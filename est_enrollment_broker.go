package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while issuing passcodes, submitting enrollment requests and
// managing issued device certificates.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrIssuerUnknown      = errors.New("issuer not registered")
	ErrPasscodeInvalid    = errors.New("passcode invalid")
	ErrPasscodeSpent      = errors.New("passcode already spent")
	ErrPasscodeExists     = errors.New("passcode already issued")
	ErrDeviceUnknown      = errors.New("device unknown")
	ErrCertUnknown        = errors.New("certificate unknown")
	ErrCertRevoked        = errors.New("certificate revoked")
	ErrCertReplaced       = errors.New("certificate already replaced")
	ErrOldCertMismatch    = errors.New("old certificate does not match request")
	ErrSANPolicy          = errors.New("subject alternative name outside policy")
	ErrEnrollmentSuspend  = errors.New("enrollment suspended")
	ErrGenerationRollback = errors.New("generation rollback rejected")
	ErrBadSnapshot        = errors.New("malformed enrollment snapshot")
)

// EstConfig carries issuer material, certificate lifetime and enrollment
// policy for one broker.
type EstConfig struct {
	IssuerName         string
	RootName           string
	CertValidity       time.Duration
	PasscodeValidity   time.Duration
	SuspendTTL         time.Duration
	AllowedSANPrefixes []string
}

// CertRecord is one issued device certificate and its current lifecycle state.
type CertRecord struct {
	Serial     string
	DeviceID   string
	Subject    string
	Issuer     string
	Chain      []string
	SANs       []string
	Generation int
	NotBefore  time.Time
	NotAfter   time.Time
	Status     string
}

// EnrollmentRequest is one first-time or re-enrollment submission.
type EnrollmentRequest struct {
	DeviceID  string
	Subject   string
	SANs      []string
	Passcode  string
	OldSerial string
}

// EnrollmentResult describes a certificate issued for one device.
type EnrollmentResult struct {
	DeviceID   string
	Serial     string
	Subject    string
	Issuer     string
	Chain      []string
	Generation int
	NotBefore  time.Time
	NotAfter   time.Time
}

// EnrollmentRecord is the current enrollment view of one device.
type EnrollmentRecord struct {
	DeviceID     string
	State        string
	ActiveSerial string
	Generation   int
	Reason       string
}

// EnrollmentStats reports enrollment activity across the broker.
type EnrollmentStats struct {
	Devices         int
	Issued          int
	Suspended       int
	Rejected        int
	PasscodesIssued int
	PasscodesSpent  int
}

// EstEnrollmentBroker owns device enrollment state, passcodes and issued
// certificate records.
type EstEnrollmentBroker struct {
	cfg EstConfig
	now time.Time
	mu  sync.Mutex
}

// NewEstEnrollmentBroker builds an empty broker with the given policy.
func NewEstEnrollmentBroker(cfg EstConfig) *EstEnrollmentBroker {
	return &EstEnrollmentBroker{cfg: cfg}
}

// Config returns the policy the broker was built with.
func (b *EstEnrollmentBroker) Config() EstConfig {
	return b.cfg
}

// SetNow moves the module clock used for certificate and passcode validity.
func (b *EstEnrollmentBroker) SetNow(now time.Time) {
	b.now = now
}

// RegisterIssuer records one issuer name as locally trusted.
func (b *EstEnrollmentBroker) RegisterIssuer(name string) error {
	return errNotImplemented
}

// IssuePasscode registers one one-time passcode for a device.
func (b *EstEnrollmentBroker) IssuePasscode(deviceID, passcode string, expiresAt time.Time) error {
	return errNotImplemented
}

// Submit processes one enrollment request and issues a certificate when the
// request is admissible.
func (b *EstEnrollmentBroker) Submit(req EnrollmentRequest) (EnrollmentResult, error) {
	return EnrollmentResult{}, errNotImplemented
}

// Status returns the current enrollment record of one device.
func (b *EstEnrollmentBroker) Status(deviceID string) (EnrollmentRecord, bool) {
	return EnrollmentRecord{}, false
}

// Cert returns one certificate record by serial.
func (b *EstEnrollmentBroker) Cert(serial string) (CertRecord, bool) {
	return CertRecord{}, false
}

// Revoke retires one certificate so it cannot be used for re-enrollment.
func (b *EstEnrollmentBroker) Revoke(serial string) error {
	return errNotImplemented
}

// Rollback requests reactivation of one historical certificate generation.
func (b *EstEnrollmentBroker) Rollback(deviceID, serial string) error {
	return errNotImplemented
}

// Stats reports device, issue, suspension and passcode counters.
func (b *EstEnrollmentBroker) Stats() EnrollmentStats {
	return EnrollmentStats{}
}

// Snapshot exports issuers, passcodes, devices and certificate records.
func (b *EstEnrollmentBroker) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole broker state from a snapshot.
func (b *EstEnrollmentBroker) Restore(data []byte) error {
	return errNotImplemented
}
