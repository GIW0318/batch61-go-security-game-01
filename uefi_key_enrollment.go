package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Key database kinds accepted by the enrollment gate.
const (
	KindRoot      = "root"
	KindKEK       = "kek"
	KindAllowed   = "allowed"
	KindForbidden = "forbidden"
)

// Errors reported while enrolling keys and applying signed update packages.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrAlreadyBootstrapped = errors.New("key store already bootstrapped")
	ErrVersionStale        = errors.New("update version not greater than current version")
	ErrTimestampStale      = errors.New("update timestamp earlier than current timestamp")
	ErrSignerNotTrusted    = errors.New("update signer not trusted")
	ErrParentUnknown       = errors.New("certificate issuer unknown")
	ErrCertExists          = errors.New("certificate already exists")
	ErrCertUnknown         = errors.New("certificate unknown")
	ErrForbiddenImmutable  = errors.New("forbidden database is append only")
	ErrRemoveNotAllowed    = errors.New("removal not allowed for this database")
	ErrCertLimit           = errors.New("key database certificate limit reached")
	ErrBadSnapshot         = errors.New("malformed key store snapshot")
)

// UefiConfig carries the per-database certificate bound.
type UefiConfig struct {
	MaxCertsPerDB int
}

// CertEntry is one certificate to enroll together with its issuer.
type CertEntry struct {
	ID     string
	Parent string
}

// UpdatePackage is one signed update for one key database.
type UpdatePackage struct {
	Kind      string
	Version   uint64
	Timestamp time.Time
	Adds      []CertEntry
	Removes   []string
	Signer    string
}

// UpdateResult reports what one applied update changed.
type UpdateResult struct {
	Kind    string
	Version uint64
	Added   int
	Removed int
}

// CertRecord is the state kept for one enrolled certificate.
type CertRecord struct {
	ID      string
	Kind    string
	Parent  string
	AddedAt time.Time
	Active  bool
}

// EnrollmentStats reports the occupancy of the four key databases.
type EnrollmentStats struct {
	Roots     int
	Keks      int
	Allowed   int
	Forbidden int
	Version   uint64
	Accepted  int
	Rejected  int
}

// UefiKeyEnrollment owns the root, key exchange, allowed and forbidden
// databases together with the monotonic update version.
type UefiKeyEnrollment struct {
	cfg UefiConfig
	now time.Time
	mu  sync.Mutex
}

// NewUefiKeyEnrollment builds an empty key store with the given bound.
func NewUefiKeyEnrollment(cfg UefiConfig) *UefiKeyEnrollment {
	return &UefiKeyEnrollment{cfg: cfg}
}

// Config returns the limits the store was built with.
func (s *UefiKeyEnrollment) Config() UefiConfig {
	return s.cfg
}

// SetNow moves the module clock used for certificate records.
func (s *UefiKeyEnrollment) SetNow(now time.Time) {
	s.now = now
}

// Bootstrap enrolls the first root certificate and sets the initial version.
func (s *UefiKeyEnrollment) Bootstrap(root string, version uint64, at time.Time) error {
	return errNotImplemented
}

// Update validates and applies one signed update package atomically.
func (s *UefiKeyEnrollment) Update(pkg UpdatePackage) (UpdateResult, error) {
	return UpdateResult{}, errNotImplemented
}

// Trusted reports whether a certificate chains to an active root without
// crossing a forbidden or removed certificate.
func (s *UefiKeyEnrollment) Trusted(cert string) bool {
	return false
}

// Lookup returns the record of one certificate.
func (s *UefiKeyEnrollment) Lookup(cert string) (CertRecord, bool) {
	return CertRecord{}, false
}

// Keys returns the active records of one database kind.
func (s *UefiKeyEnrollment) Keys(kind string) ([]CertRecord, error) {
	return nil, errNotImplemented
}

// KeyVersion returns the current accepted update version.
func (s *UefiKeyEnrollment) KeyVersion() uint64 {
	return 0
}

// Stats reports per-database counts, the current version and update counters.
func (s *UefiKeyEnrollment) Stats() EnrollmentStats {
	return EnrollmentStats{}
}

// Snapshot exports the four databases, the version and the last timestamp.
func (s *UefiKeyEnrollment) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole key store from a snapshot.
func (s *UefiKeyEnrollment) Restore(data []byte) error {
	return errNotImplemented
}
