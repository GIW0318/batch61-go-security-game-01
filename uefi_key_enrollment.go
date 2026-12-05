package task

import (
	"encoding/json"
	"errors"
	"sync"
	"time"
)

// Key database kinds accepted by the enrollment gate.
const (
	KindRoot      = "root"
	KindKEK       = "kek"
	KindAllowed   = "allowed"
	KindForbidden = "forbidden"

	snapshotMagic  = "gsb/batch61-go-safety-sys-13/uefi-key-enrollment"
	snapshotFormat = 1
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

type certDatabase struct {
	records map[string]CertRecord
	order   []string
}

type keyStoreState struct {
	Version   uint64
	LastAt    time.Time
	Accepted  int
	Rejected  int
	Databases map[string]*certDatabase
}

type snapshotEnvelope struct {
	Magic     string       `json:"magic"`
	Format    int          `json:"format"`
	Version   uint64       `json:"version"`
	LastAt    time.Time    `json:"last_at"`
	Accepted  int          `json:"accepted"`
	Rejected  int          `json:"rejected"`
	Roots     []CertRecord `json:"roots"`
	Keks      []CertRecord `json:"keks"`
	Allowed   []CertRecord `json:"allowed"`
	Forbidden []CertRecord `json:"forbidden"`
}

// UefiKeyEnrollment owns the root, key exchange, allowed and forbidden
// databases together with the monotonic update version.
type UefiKeyEnrollment struct {
	cfg   UefiConfig
	now   time.Time
	mu    sync.Mutex
	state *keyStoreState
}

// NewUefiKeyEnrollment builds an empty key store with the given bound.
func NewUefiKeyEnrollment(cfg UefiConfig) *UefiKeyEnrollment {
	return &UefiKeyEnrollment{
		cfg:   cfg,
		state: newKeyStoreState(),
	}
}

// Config returns the limits the store was built with.
func (s *UefiKeyEnrollment) Config() UefiConfig {
	return s.cfg
}

// SetNow moves the module clock used for certificate records.
func (s *UefiKeyEnrollment) SetNow(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now = now
}

// Bootstrap enrolls the first root certificate and sets the initial version.
func (s *UefiKeyEnrollment) Bootstrap(root string, version uint64, at time.Time) error {
	if root == "" || version == 0 || at.IsZero() {
		return ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	rootDB := s.state.Databases[KindRoot]
	if len(rootDB.order) != 0 {
		return ErrAlreadyBootstrapped
	}

	rootDB.records[root] = CertRecord{
		ID:      root,
		Kind:    KindRoot,
		AddedAt: at,
		Active:  true,
	}
	rootDB.order = append(rootDB.order, root)
	s.state.Version = version
	s.state.LastAt = at
	return nil
}

// Update validates and applies one signed update package atomically.
func (s *UefiKeyEnrollment) Update(pkg UpdatePackage) (UpdateResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	candidate, result, err := s.buildUpdate(pkg)
	if err != nil {
		s.state.Rejected++
		return UpdateResult{}, err
	}

	candidate.Accepted = s.state.Accepted + 1
	candidate.Rejected = s.state.Rejected
	s.state = candidate
	return result, nil
}

// Trusted reports whether a certificate chains to an active root without
// crossing a forbidden or removed certificate.
func (s *UefiKeyEnrollment) Trusted(cert string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Trusted(cert)
}

// Lookup returns the record of one certificate.
func (s *UefiKeyEnrollment) Lookup(cert string) (CertRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, kind := range []string{KindRoot, KindKEK, KindAllowed, KindForbidden} {
		if record, ok := s.state.Databases[kind].records[cert]; ok {
			return record, true
		}
	}
	return CertRecord{}, false
}

// Keys returns the active records of one database kind.
func (s *UefiKeyEnrollment) Keys(kind string) ([]CertRecord, error) {
	if !validKind(kind) {
		return nil, ErrInvalidRequest
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	db := s.state.Databases[kind]
	records := make([]CertRecord, 0, len(db.order))
	for _, id := range db.order {
		record := db.records[id]
		if record.Active {
			records = append(records, record)
		}
	}
	return records, nil
}

// KeyVersion returns the current accepted update version.
func (s *UefiKeyEnrollment) KeyVersion() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state.Version
}

// Stats reports per-database counts, the current version and update counters.
func (s *UefiKeyEnrollment) Stats() EnrollmentStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	return EnrollmentStats{
		Roots:     len(s.state.Databases[KindRoot].order),
		Keks:      len(s.state.Databases[KindKEK].order),
		Allowed:   len(s.state.Databases[KindAllowed].order),
		Forbidden: len(s.state.Databases[KindForbidden].order),
		Version:   s.state.Version,
		Accepted:  s.state.Accepted,
		Rejected:  s.state.Rejected,
	}
}

// Snapshot exports the four databases, the version and the last timestamp.
func (s *UefiKeyEnrollment) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return json.Marshal(s.state.snapshotEnvelope())
}

// Restore replaces the whole key store from a snapshot.
func (s *UefiKeyEnrollment) Restore(data []byte) error {
	state, err := decodeSnapshot(data)
	if err != nil {
		return ErrBadSnapshot
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
	return nil
}

func (s *UefiKeyEnrollment) recordTimeLocked() time.Time {
	if !s.now.IsZero() {
		return s.now
	}
	return time.Now().UTC()
}

func (s *UefiKeyEnrollment) buildUpdate(pkg UpdatePackage) (*keyStoreState, UpdateResult, error) {
	if !validKind(pkg.Kind) {
		return nil, UpdateResult{}, ErrInvalidRequest
	}

	current := s.state
	if pkg.Version <= current.Version {
		return nil, UpdateResult{}, ErrVersionStale
	}
	if pkg.Timestamp.Before(current.LastAt) {
		return nil, UpdateResult{}, ErrTimestampStale
	}

	candidate := current.clone()
	result := UpdateResult{Kind: pkg.Kind, Version: pkg.Version}
	recordedAt := s.recordTimeLocked()
	packageIDs := make(map[string]struct{}, len(pkg.Adds))
	target := candidate.Databases[pkg.Kind]

	switch pkg.Kind {
	case KindRoot:
		if err := requireSigner(current, pkg.Signer, KindRoot); err != nil {
			return nil, UpdateResult{}, err
		}
		if len(pkg.Removes) != 0 {
			return nil, UpdateResult{}, ErrRemoveNotAllowed
		}
		for _, entry := range pkg.Adds {
			if err := reservePackageID(packageIDs, entry.ID); err != nil {
				return nil, UpdateResult{}, err
			}
			if _, _, exists := candidate.trustRecord(entry.ID); exists {
				return nil, UpdateResult{}, ErrCertExists
			}
			if entry.Parent != "" {
				return nil, UpdateResult{}, ErrInvalidRequest
			}
			addRecord(target, CertRecord{
				ID:      entry.ID,
				Kind:    KindRoot,
				AddedAt: recordedAt,
				Active:  true,
			})
			result.Added++
		}

	case KindKEK:
		if err := requireSigner(current, pkg.Signer, KindRoot, KindKEK); err != nil {
			return nil, UpdateResult{}, err
		}
		if len(pkg.Removes) != 0 {
			return nil, UpdateResult{}, ErrRemoveNotAllowed
		}
		for _, entry := range pkg.Adds {
			if err := reservePackageID(packageIDs, entry.ID); err != nil {
				return nil, UpdateResult{}, err
			}
			if _, _, exists := candidate.trustRecord(entry.ID); exists {
				return nil, UpdateResult{}, ErrCertExists
			}
			if !candidate.activeRoot(entry.Parent) {
				return nil, UpdateResult{}, ErrParentUnknown
			}
			addRecord(target, CertRecord{
				ID:      entry.ID,
				Kind:    KindKEK,
				Parent:  entry.Parent,
				AddedAt: recordedAt,
				Active:  true,
			})
			result.Added++
		}

	case KindAllowed:
		if err := requireSigner(current, pkg.Signer, KindRoot, KindKEK); err != nil {
			return nil, UpdateResult{}, err
		}
		removed, err := removeAllowedCertificates(target, pkg.Removes)
		if err != nil {
			return nil, UpdateResult{}, err
		}
		result.Removed = removed

		for _, entry := range pkg.Adds {
			if err := reservePackageID(packageIDs, entry.ID); err != nil {
				return nil, UpdateResult{}, err
			}
			if _, _, exists := candidate.trustRecord(entry.ID); exists {
				return nil, UpdateResult{}, ErrCertExists
			}
			if _, _, exists := candidate.trustRecord(entry.Parent); !exists {
				return nil, UpdateResult{}, ErrParentUnknown
			}
			addRecord(target, CertRecord{
				ID:      entry.ID,
				Kind:    KindAllowed,
				Parent:  entry.Parent,
				AddedAt: recordedAt,
				Active:  true,
			})
			result.Added++
		}

	case KindForbidden:
		if err := requireSigner(current, pkg.Signer, KindRoot, KindKEK); err != nil {
			return nil, UpdateResult{}, err
		}
		if len(pkg.Removes) != 0 {
			return nil, UpdateResult{}, ErrForbiddenImmutable
		}
		for _, entry := range pkg.Adds {
			if err := reservePackageID(packageIDs, entry.ID); err != nil {
				return nil, UpdateResult{}, err
			}
			if _, exists := target.records[entry.ID]; exists {
				return nil, UpdateResult{}, ErrCertExists
			}
			addRecord(target, CertRecord{
				ID:      entry.ID,
				Kind:    KindForbidden,
				Parent:  entry.Parent,
				AddedAt: recordedAt,
				Active:  true,
			})
			result.Added++
		}
	}

	if s.cfg.MaxCertsPerDB > 0 && len(target.records) > s.cfg.MaxCertsPerDB {
		return nil, UpdateResult{}, ErrCertLimit
	}

	candidate.Version = pkg.Version
	candidate.LastAt = pkg.Timestamp
	return candidate, result, nil
}

func validKind(kind string) bool {
	switch kind {
	case KindRoot, KindKEK, KindAllowed, KindForbidden:
		return true
	default:
		return false
	}
}

func newCertDatabase() *certDatabase {
	return &certDatabase{records: make(map[string]CertRecord)}
}

func newKeyStoreState() *keyStoreState {
	return &keyStoreState{
		Databases: map[string]*certDatabase{
			KindRoot:      newCertDatabase(),
			KindKEK:       newCertDatabase(),
			KindAllowed:   newCertDatabase(),
			KindForbidden: newCertDatabase(),
		},
	}
}

func (db *certDatabase) clone() *certDatabase {
	cloned := newCertDatabase()
	cloned.order = append(cloned.order, db.order...)
	for id, record := range db.records {
		cloned.records[id] = record
	}
	return cloned
}

func (state *keyStoreState) clone() *keyStoreState {
	cloned := *state
	cloned.Databases = make(map[string]*certDatabase, len(state.Databases))
	for kind, db := range state.Databases {
		cloned.Databases[kind] = db.clone()
	}
	return &cloned
}

func (state *keyStoreState) snapshotEnvelope() snapshotEnvelope {
	return snapshotEnvelope{
		Magic:     snapshotMagic,
		Format:    snapshotFormat,
		Version:   state.Version,
		LastAt:    state.LastAt,
		Accepted:  state.Accepted,
		Rejected:  state.Rejected,
		Roots:     state.Databases[KindRoot].recordsSlice(),
		Keks:      state.Databases[KindKEK].recordsSlice(),
		Allowed:   state.Databases[KindAllowed].recordsSlice(),
		Forbidden: state.Databases[KindForbidden].recordsSlice(),
	}
}

func (db *certDatabase) recordsSlice() []CertRecord {
	records := make([]CertRecord, 0, len(db.order))
	for _, id := range db.order {
		records = append(records, db.records[id])
	}
	return records
}

func (state *keyStoreState) Trusted(cert string) bool {
	if cert == "" {
		return false
	}
	return state.chainTrusted(cert, make(map[string]struct{}))
}

func (state *keyStoreState) chainTrusted(cert string, visited map[string]struct{}) bool {
	if _, denied := state.Databases[KindForbidden].records[cert]; denied {
		return false
	}

	record, kind, exists := state.trustRecord(cert)
	if !exists {
		return false
	}
	if kind == KindRoot {
		return true
	}
	if _, seen := visited[cert]; seen {
		return false
	}
	visited[cert] = struct{}{}
	return state.chainTrusted(record.Parent, visited)
}

func (state *keyStoreState) trustRecord(id string) (CertRecord, string, bool) {
	for _, kind := range []string{KindRoot, KindKEK, KindAllowed} {
		if record, ok := state.Databases[kind].records[id]; ok && record.Active {
			return record, kind, true
		}
	}
	return CertRecord{}, "", false
}

func (state *keyStoreState) activeRoot(id string) bool {
	record, ok := state.Databases[KindRoot].records[id]
	if !ok || !record.Active {
		return false
	}
	_, forbidden := state.Databases[KindForbidden].records[id]
	return !forbidden
}

func requireSigner(state *keyStoreState, signer string, allowedKinds ...string) error {
	if signer == "" {
		return ErrSignerNotTrusted
	}
	for _, kind := range allowedKinds {
		record, ok := state.Databases[kind].records[signer]
		if ok && record.Active && state.Trusted(signer) {
			return nil
		}
	}
	return ErrSignerNotTrusted
}

func reservePackageID(packageIDs map[string]struct{}, id string) error {
	if id == "" {
		return ErrInvalidRequest
	}
	if _, duplicated := packageIDs[id]; duplicated {
		return ErrCertExists
	}
	packageIDs[id] = struct{}{}
	return nil
}

func addRecord(db *certDatabase, record CertRecord) {
	db.records[record.ID] = record
	db.order = append(db.order, record.ID)
}

func removeAllowedCertificates(db *certDatabase, removes []string) (int, error) {
	unique := make(map[string]struct{}, len(removes))
	removed := 0
	for _, id := range removes {
		if id == "" {
			return 0, ErrInvalidRequest
		}
		if _, duplicated := unique[id]; duplicated {
			continue
		}
		unique[id] = struct{}{}
		record, ok := db.records[id]
		if !ok || !record.Active {
			return 0, ErrCertUnknown
		}
		delete(db.records, id)
		db.order = removeIDFromOrder(db.order, id)
		removed++
	}
	return removed, nil
}

func removeIDFromOrder(order []string, id string) []string {
	remaining := make([]string, 0, len(order))
	for _, candidate := range order {
		if candidate != id {
			remaining = append(remaining, candidate)
		}
	}
	return remaining
}

func decodeSnapshot(data []byte) (*keyStoreState, error) {
	var envelope snapshotEnvelope
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	for _, field := range []string{
		"magic", "format", "version", "last_at", "accepted", "rejected",
		"roots", "keks", "allowed", "forbidden",
	} {
		if _, ok := fields[field]; !ok {
			return nil, errors.New("missing snapshot field")
		}
	}
	if err := json.Unmarshal(data, &envelope); err != nil {
		return nil, err
	}
	if envelope.Magic != snapshotMagic || envelope.Format != snapshotFormat {
		return nil, errors.New("unsupported key store snapshot")
	}
	if envelope.Accepted < 0 || envelope.Rejected < 0 {
		return nil, errors.New("invalid key store counters")
	}
	if envelope.Roots == nil || envelope.Keks == nil || envelope.Allowed == nil || envelope.Forbidden == nil {
		return nil, errors.New("missing key store database")
	}

	state := newKeyStoreState()
	if err := loadSnapshotRecords(state, KindRoot, envelope.Roots); err != nil {
		return nil, err
	}
	if err := loadSnapshotRecords(state, KindKEK, envelope.Keks); err != nil {
		return nil, err
	}
	if err := loadSnapshotRecords(state, KindAllowed, envelope.Allowed); err != nil {
		return nil, err
	}
	if err := loadSnapshotRecords(state, KindForbidden, envelope.Forbidden); err != nil {
		return nil, err
	}

	state.Version = envelope.Version
	state.LastAt = envelope.LastAt
	state.Accepted = envelope.Accepted
	state.Rejected = envelope.Rejected
	return state, nil
}

func loadSnapshotRecords(state *keyStoreState, kind string, records []CertRecord) error {
	db := state.Databases[kind]
	seen := make(map[string]struct{}, len(records))
	for _, record := range records {
		if record.ID == "" || record.Kind != kind {
			return errors.New("invalid key store record")
		}
		if _, duplicated := seen[record.ID]; duplicated {
			return errors.New("duplicate key store record")
		}
		seen[record.ID] = struct{}{}
		record.Kind = kind
		record.Active = true
		db.records[record.ID] = record
		db.order = append(db.order, record.ID)
	}
	return nil
}
