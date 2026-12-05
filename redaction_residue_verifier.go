package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating documents, redacting content, verifying
// residue and publishing generations.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrDocumentExists    = errors.New("document already exists")
	ErrDocumentNotFound  = errors.New("document not found")
	ErrDocumentLimit     = errors.New("document budget exhausted")
	ErrDocumentPublished = errors.New("document is already published")
	ErrStaleGeneration   = errors.New("base generation is stale")
	ErrGenerationLimit   = errors.New("generation budget exhausted")
	ErrSensitiveLimit    = errors.New("sensitive text budget exhausted")
	ErrNotRedacted       = errors.New("document has no redacted generation to verify")
	ErrNotVerified       = errors.New("document has no verified generation to publish")
	ErrAlreadyPublished  = errors.New("document is already published")
	ErrBadSnapshot       = errors.New("malformed redaction snapshot")
)

// Lifecycle states of one document generation.
const (
	GenerationDraft      = "draft"
	GenerationRedacted   = "redacted"
	GenerationVerified   = "verified"
	GenerationPublished  = "published"
	GenerationRolledBack = "rolled_back"
	GenerationRejected   = "rejected"
)

// Content layers scanned during residue verification.
const (
	LayerVisible  = "visible"
	LayerHidden   = "hidden"
	LayerMetadata = "metadata"
	LayerRevision = "revision"
	LayerImage    = "image"
)

// VerifierConfig carries the document, generation and sensitive text
// budgets. Non-positive integer budgets mean no bound.
type VerifierConfig struct {
	MaxDocuments         int
	MaxGenerationsPerDoc int
	MaxSensitiveTexts    int
}

// MetaEntry is one metadata key and value.
type MetaEntry struct {
	Key   string
	Value string
}

// Revision is one incremental revision attached to a document generation.
type Revision struct {
	ID      string
	Text    string
	Deleted bool
}

// DocumentContent is one generation of content across all layers.
type DocumentContent struct {
	Visible   []string
	Hidden    []string
	Metadata  []MetaEntry
	Revisions []Revision
	ImageText []string
}

// RedactRequest submits the next generation and the texts redacted in it.
type RedactRequest struct {
	BaseGeneration int
	Texts          []string
	Content        DocumentContent
}

// Generation is one stored generation of a document.
type Generation struct {
	Number    int
	Status    string
	Content   DocumentContent
	Sensitive []string
}

// ResidueFinding is one place where a redacted text is still present.
type ResidueFinding struct {
	Layer    string
	Location string
	Digest   string
}

// VerificationResult is the outcome of one residue verification.
type VerificationResult struct {
	Passed     bool
	Generation int
	RolledBack bool
	Findings   []ResidueFinding
}

// DocumentState is the current view of one document.
type DocumentState struct {
	DocID      string
	Generation int
	Status     string
	Sensitive  int
	Findings   int
}

// VerifierStats reports document, generation, verification and publish
// occupancy.
type VerifierStats struct {
	Documents     int
	Generations   int
	Verifications int
	Failures      int
	Published     int
}

// RedactionResidueVerifier owns documents, generations, sensitive text
// digests, verification findings and publish state.
type RedactionResidueVerifier struct {
	cfg VerifierConfig
}

// NewRedactionResidueVerifier builds an empty verifier with the given
// budgets.
func NewRedactionResidueVerifier(cfg VerifierConfig) *RedactionResidueVerifier {
	return &RedactionResidueVerifier{cfg: cfg}
}

// Config returns the budgets the verifier was built with.
func (v *RedactionResidueVerifier) Config() VerifierConfig {
	return v.cfg
}

// CreateDocument creates a document at its first draft generation.
func (v *RedactionResidueVerifier) CreateDocument(docID string, content DocumentContent) error {
	return errNotImplemented
}

// Redact stores the next generation together with the texts removed from it.
func (v *RedactionResidueVerifier) Redact(docID string, req RedactRequest) (Generation, error) {
	return Generation{}, errNotImplemented
}

// Verify scans every layer of the redacted generation for residue.
func (v *RedactionResidueVerifier) Verify(docID string) (VerificationResult, error) {
	return VerificationResult{}, errNotImplemented
}

// Publish promotes the verified generation to published.
func (v *RedactionResidueVerifier) Publish(docID string) (Generation, error) {
	return Generation{}, errNotImplemented
}

// Document returns the current state of one document.
func (v *RedactionResidueVerifier) Document(docID string) (DocumentState, bool) {
	return DocumentState{}, false
}

// Generation returns one stored generation of one document.
func (v *RedactionResidueVerifier) Generation(docID string, number int) (Generation, bool) {
	return Generation{}, false
}

// Findings returns the findings recorded by the last failed verification.
func (v *RedactionResidueVerifier) Findings(docID string) ([]ResidueFinding, bool) {
	return nil, false
}

// Stats reports document, generation, verification and publish occupancy.
func (v *RedactionResidueVerifier) Stats() VerifierStats {
	return VerifierStats{}
}

// Snapshot exports documents, generations, sensitive texts, findings and
// counters.
func (v *RedactionResidueVerifier) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole verifier state from a snapshot.
func (v *RedactionResidueVerifier) Restore(data []byte) error {
	return errNotImplemented
}
