package task

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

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

const (
	snapshotMagic   = "gsb/batch61-go-safety-other-03:redaction-residue-verifier"
	snapshotVersion = 1
)

// documentRecord is the mutable state for one document and all of its
// retained generations.
type documentRecord struct {
	ID             string             `json:"id"`
	Current        int                `json:"current"`
	Status         string             `json:"status"`
	NextNumber     int                `json:"next_number"`
	BaseGeneration int                `json:"base_generation"`
	Sensitive      []string           `json:"sensitive"`
	Generations    map[int]Generation `json:"generations"`
	Findings       []ResidueFinding   `json:"findings"`
}

type snapshotEnvelope struct {
	Magic     string            `json:"magic"`
	Version   int               `json:"version"`
	Config    VerifierConfig    `json:"config"`
	Stats     VerifierStats     `json:"stats"`
	Documents []*documentRecord `json:"documents"`
}

// RedactionResidueVerifier owns documents, generations, sensitive text
// digests, verification findings and publish state.
type RedactionResidueVerifier struct {
	mu        sync.Mutex
	cfg       VerifierConfig
	documents map[string]*documentRecord
	stats     VerifierStats
}

// NewRedactionResidueVerifier builds an empty verifier with the given
// budgets. Non-positive budget values mean that budget is unbounded.
func NewRedactionResidueVerifier(cfg VerifierConfig) *RedactionResidueVerifier {
	return &RedactionResidueVerifier{
		cfg:       cfg,
		documents: make(map[string]*documentRecord),
	}
}

// Config returns the budgets the verifier was built with.
func (v *RedactionResidueVerifier) Config() VerifierConfig {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.cfg
}

// CreateDocument creates a document at its first draft generation.
func (v *RedactionResidueVerifier) CreateDocument(docID string, content DocumentContent) error {
	v.mu.Lock()
	defer v.mu.Unlock()

	if isBlankIdentifier(docID) {
		return ErrInvalidRequest
	}
	if _, exists := v.documents[docID]; exists {
		return ErrDocumentExists
	}
	if v.cfg.MaxDocuments > 0 && len(v.documents) >= v.cfg.MaxDocuments {
		return ErrDocumentLimit
	}

	first := Generation{
		Number:    1,
		Status:    GenerationDraft,
		Content:   cloneDocumentContent(content),
		Sensitive: []string{},
	}
	doc := &documentRecord{
		ID:             docID,
		Current:        1,
		Status:         GenerationDraft,
		NextNumber:     2,
		BaseGeneration: 1,
		Sensitive:      []string{},
		Generations:    map[int]Generation{1: first},
		Findings:       nil,
	}
	v.documents[docID] = doc
	v.stats.Documents = len(v.documents)
	v.stats.Generations++
	return nil
}

// Redact stores the next generation together with the texts removed from it.
func (v *RedactionResidueVerifier) Redact(docID string, req RedactRequest) (Generation, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists {
		return Generation{}, ErrDocumentNotFound
	}
	if err := validateRedactRequest(req); err != nil {
		return Generation{}, err
	}
	if doc.Status == GenerationPublished {
		return Generation{}, ErrDocumentPublished
	}
	if req.BaseGeneration != doc.Current {
		return Generation{}, ErrStaleGeneration
	}

	nextNumber := doc.NextNumber
	if v.cfg.MaxGenerationsPerDoc > 0 && nextNumber > v.cfg.MaxGenerationsPerDoc {
		return Generation{}, ErrGenerationLimit
	}

	registeredSensitive := make(map[string]struct{}, len(doc.Sensitive)+len(req.Texts))
	for _, text := range doc.Sensitive {
		registeredSensitive[text] = struct{}{}
	}
	newSensitiveTexts := make([]string, 0, len(req.Texts))
	for _, text := range req.Texts {
		if _, exists := registeredSensitive[text]; !exists {
			registeredSensitive[text] = struct{}{}
			newSensitiveTexts = append(newSensitiveTexts, text)
		}
	}
	if v.cfg.MaxSensitiveTexts > 0 && len(doc.Sensitive)+len(newSensitiveTexts) > v.cfg.MaxSensitiveTexts {
		return Generation{}, ErrSensitiveLimit
	}
	doc.Sensitive = append(doc.Sensitive, newSensitiveTexts...)

	generation := Generation{
		Number:    nextNumber,
		Status:    GenerationRedacted,
		Content:   cloneDocumentContent(req.Content),
		Sensitive: cloneStringList(req.Texts),
	}
	if doc.Generations == nil {
		doc.Generations = make(map[int]Generation)
	}
	doc.Generations[nextNumber] = generation
	doc.NextNumber = nextNumber + 1
	doc.BaseGeneration = req.BaseGeneration
	doc.Current = nextNumber
	doc.Status = GenerationRedacted
	doc.Findings = nil
	v.stats.Generations++

	return cloneGeneration(generation), nil
}

// Verify scans every layer of the redacted generation for residue.
func (v *RedactionResidueVerifier) Verify(docID string) (VerificationResult, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists {
		return VerificationResult{}, ErrDocumentNotFound
	}
	current, exists := doc.Generations[doc.Current]
	if !exists || doc.Status != GenerationRedacted || current.Status != GenerationRedacted {
		return VerificationResult{}, ErrNotRedacted
	}

	findings := scanResidue(current.Content, doc.Sensitive)
	v.stats.Verifications++

	if len(findings) > 0 {
		v.stats.Failures++
		doc.Findings = findings
		current.Status = GenerationRejected
		doc.Generations[doc.Current] = current
		doc.Current = doc.BaseGeneration
		doc.Status = GenerationRolledBack

		return VerificationResult{
			Passed:     false,
			Generation: current.Number,
			RolledBack: true,
			Findings:   cloneResidueFindings(findings),
		}, nil
	}

	doc.Findings = nil
	current.Status = GenerationVerified
	doc.Generations[doc.Current] = current
	doc.Status = GenerationVerified

	return VerificationResult{
		Passed:     true,
		Generation: current.Number,
		RolledBack: false,
		Findings:   []ResidueFinding{},
	}, nil
}

// Publish promotes the verified generation to published.
func (v *RedactionResidueVerifier) Publish(docID string) (Generation, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists {
		return Generation{}, ErrDocumentNotFound
	}
	current, exists := doc.Generations[doc.Current]
	if !exists {
		return Generation{}, ErrNotVerified
	}
	if doc.Status == GenerationPublished || current.Status == GenerationPublished {
		return Generation{}, ErrAlreadyPublished
	}
	if doc.Status != GenerationVerified || current.Status != GenerationVerified {
		return Generation{}, ErrNotVerified
	}

	current.Status = GenerationPublished
	doc.Generations[doc.Current] = current
	doc.Status = GenerationPublished
	v.stats.Published++

	return cloneGeneration(current), nil
}

// Document returns the current state of one document.
func (v *RedactionResidueVerifier) Document(docID string) (DocumentState, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists {
		return DocumentState{}, false
	}
	return DocumentState{
		DocID:      doc.ID,
		Generation: doc.Current,
		Status:     doc.Status,
		Sensitive:  len(doc.Sensitive),
		Findings:   len(doc.Findings),
	}, true
}

// Generation returns one stored generation of one document.
func (v *RedactionResidueVerifier) Generation(docID string, number int) (Generation, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists {
		return Generation{}, false
	}
	generation, exists := doc.Generations[number]
	if !exists {
		return Generation{}, false
	}
	return cloneGeneration(generation), true
}

// Findings returns the findings recorded by the last failed verification.
func (v *RedactionResidueVerifier) Findings(docID string) ([]ResidueFinding, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()

	doc, exists := v.documents[docID]
	if !exists || len(doc.Findings) == 0 {
		return nil, false
	}
	return cloneResidueFindings(doc.Findings), true
}

// Stats reports document, generation, verification and publish occupancy.
func (v *RedactionResidueVerifier) Stats() VerifierStats {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.stats
}

// Snapshot exports documents, generations, sensitive texts, findings and
// counters.
func (v *RedactionResidueVerifier) Snapshot() ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()

	documents := make([]*documentRecord, 0, len(v.documents))
	for _, doc := range v.documents {
		documents = append(documents, doc)
	}
	sort.Slice(documents, func(i, j int) bool {
		return documents[i].ID < documents[j].ID
	})

	envelope := snapshotEnvelope{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		Config:    v.cfg,
		Stats:     v.stats,
		Documents: documents,
	}
	return json.MarshalIndent(envelope, "", "  ")
}

// Restore replaces the whole verifier state from a snapshot.
func (v *RedactionResidueVerifier) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshotEnvelope(&envelope); err != nil {
		return ErrBadSnapshot
	}

	documents := make(map[string]*documentRecord, len(envelope.Documents))
	for _, doc := range envelope.Documents {
		if doc.Generations == nil {
			doc.Generations = make(map[int]Generation)
		}
		doc.Findings = cloneResidueFindings(doc.Findings)
		sortResidueFindings(doc.Findings)
		documents[doc.ID] = doc
	}

	v.mu.Lock()
	v.cfg = envelope.Config
	v.stats = envelope.Stats
	v.documents = documents
	v.mu.Unlock()
	return nil
}

func isBlankIdentifier(value string) bool {
	return strings.TrimSpace(value) == ""
}

func validateRedactRequest(req RedactRequest) error {
	if len(req.Texts) == 0 {
		return ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(req.Texts))
	for _, text := range req.Texts {
		if isBlankIdentifier(text) {
			return ErrInvalidRequest
		}
		if _, duplicate := seen[text]; duplicate {
			return ErrInvalidRequest
		}
		seen[text] = struct{}{}
	}
	return nil
}

func cloneStringList(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func cloneDocumentContent(content DocumentContent) DocumentContent {
	return DocumentContent{
		Visible:   cloneStringList(content.Visible),
		Hidden:    cloneStringList(content.Hidden),
		Metadata:  append([]MetaEntry(nil), content.Metadata...),
		Revisions: append([]Revision(nil), content.Revisions...),
		ImageText: cloneStringList(content.ImageText),
	}
}

func cloneGeneration(generation Generation) Generation {
	generation.Content = cloneDocumentContent(generation.Content)
	generation.Sensitive = cloneStringList(generation.Sensitive)
	return generation
}

func cloneResidueFindings(findings []ResidueFinding) []ResidueFinding {
	if findings == nil {
		return nil
	}
	return append([]ResidueFinding(nil), findings...)
}

type residueLocation struct {
	Layer    string
	Location string
	Text     string
}

func scanResidue(content DocumentContent, sensitiveTexts []string) []ResidueFinding {
	locations := make([]residueLocation, 0, len(content.Visible)+len(content.Hidden)+len(content.Metadata)+len(content.Revisions)+len(content.ImageText))

	for index, text := range content.Visible {
		locations = append(locations, residueLocation{
			Layer:    LayerVisible,
			Location: LayerVisible + "-" + strconv.Itoa(index+1),
			Text:     text,
		})
	}
	for index, text := range content.Hidden {
		locations = append(locations, residueLocation{
			Layer:    LayerHidden,
			Location: LayerHidden + "-" + strconv.Itoa(index+1),
			Text:     text,
		})
	}
	for _, entry := range content.Metadata {
		locations = append(locations, residueLocation{
			Layer:    LayerMetadata,
			Location: entry.Key,
			Text:     entry.Value,
		})
	}
	for _, revision := range content.Revisions {
		locations = append(locations, residueLocation{
			Layer:    LayerRevision,
			Location: revision.ID,
			Text:     revision.Text,
		})
	}
	for index, text := range content.ImageText {
		locations = append(locations, residueLocation{
			Layer:    LayerImage,
			Location: LayerImage + "-" + strconv.Itoa(index+1),
			Text:     text,
		})
	}

	normalizedSensitive := make([]string, len(sensitiveTexts))
	digests := make([]string, len(sensitiveTexts))
	for index, text := range sensitiveTexts {
		normalizedSensitive[index] = normalizeResidueText(text)
		digests[index] = residueDigest(text)
	}

	findings := make([]ResidueFinding, 0)
	emitted := make(map[string]struct{})
	for _, location := range locations {
		normalizedText := normalizeResidueText(location.Text)
		for index, needle := range normalizedSensitive {
			if needle == "" || !strings.Contains(normalizedText, needle) {
				continue
			}
			digest := digests[index]
			dedupeKey := location.Layer + "\x00" + location.Location + "\x00" + digest
			if _, exists := emitted[dedupeKey]; exists {
				continue
			}
			emitted[dedupeKey] = struct{}{}
			findings = append(findings, ResidueFinding{
				Layer:    location.Layer,
				Location: location.Location,
				Digest:   digest,
			})
		}
	}

	sortResidueFindings(findings)
	return findings
}

func sortResidueFindings(findings []ResidueFinding) {
	sort.SliceStable(findings, func(i, j int) bool {
		if findings[i].Layer != findings[j].Layer {
			return findings[i].Layer < findings[j].Layer
		}
		if findings[i].Location != findings[j].Location {
			return findings[i].Location < findings[j].Location
		}
		return findings[i].Digest < findings[j].Digest
	})
}

func residueDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

var homoglyphReplacements = map[rune]string{
	'а': "a", 'А': "a",
	'в': "b", 'В': "b",
	'е': "e", 'Е': "e",
	'к': "k", 'К': "k",
	'м': "m", 'М': "m",
	'н': "h", 'Н': "h",
	'о': "o", 'О': "o",
	'р': "p", 'Р': "p",
	'с': "c", 'С': "c",
	'т': "t", 'Т': "t",
	'х': "x", 'Х': "x",
	'у': "y", 'У': "y",
	'ѕ': "s", 'Ѕ': "s",
	'і': "i", 'І': "i",
	'ј': "j", 'Ј': "j",
	'α': "a", 'Α': "a",
	'β': "b", 'Β': "b",
	'ε': "e", 'Ε': "e",
	'ζ': "z", 'Ζ': "z",
	'η': "h", 'Η': "h",
	'ι': "i", 'Ι': "i",
	'κ': "k", 'Κ': "k",
	'μ': "m", 'Μ': "m",
	'ν': "n", 'Ν': "n",
	'ο': "o", 'Ο': "o",
	'ρ': "p", 'Ρ': "p",
	'τ': "t", 'Τ': "t",
	'υ': "y", 'Υ': "y",
	'χ': "x", 'Χ': "x",
}

var compatibilityReplacements = map[rune]string{
	'\u00A0': " ",
	'\u2000': " ", '\u2001': " ", '\u2002': " ", '\u2003': " ",
	'\u2004': " ", '\u2005': " ", '\u2006': " ", '\u2007': " ",
	'\u2008': " ", '\u2009': " ", '\u200A': " ", '\u202F': " ",
	'\u205F': " ", '\u3000': " ",
	'\u2010': "-", '\u2011': "-", '\u2012': "-", '\u2013': "-",
	'\u2014': "-", '\u2015': "-", '\u2212': "-",
	'\uFB00': "ff", '\uFB01': "fi", '\uFB02': "fl",
	'\uFB03': "ffi", '\uFB04': "ffl",
}

func normalizeResidueText(value string) string {
	var normalized strings.Builder
	normalized.Grow(len(value))

	for _, r := range value {
		switch r {
		case '\u200B', '\u200C', '\u200D', '\uFEFF':
			continue
		}

		if r >= 0xFF01 && r <= 0xFF5E {
			r = rune(int(r) - 0xFEE0)
			normalized.WriteRune(unicode.ToLower(r))
			continue
		}
		if replacement, ok := compatibilityReplacements[r]; ok {
			normalized.WriteString(replacement)
			continue
		}
		if replacement, ok := homoglyphReplacements[r]; ok {
			normalized.WriteString(replacement)
			continue
		}
		normalized.WriteRune(unicode.ToLower(r))
	}
	return normalized.String()
}

func validateSnapshotEnvelope(envelope *snapshotEnvelope) error {
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if envelope.Stats.Documents < 0 || envelope.Stats.Generations < 0 ||
		envelope.Stats.Verifications < 0 || envelope.Stats.Failures < 0 ||
		envelope.Stats.Published < 0 || envelope.Stats.Verifications < envelope.Stats.Failures {
		return ErrBadSnapshot
	}

	seenDocuments := make(map[string]struct{}, len(envelope.Documents))
	generationCount := 0
	publishedCount := 0
	for _, doc := range envelope.Documents {
		if doc == nil || isBlankIdentifier(doc.ID) {
			return ErrBadSnapshot
		}
		if _, duplicate := seenDocuments[doc.ID]; duplicate {
			return ErrBadSnapshot
		}
		seenDocuments[doc.ID] = struct{}{}

		if doc.Current <= 0 || doc.NextNumber <= 0 || len(doc.Generations) == 0 {
			return ErrBadSnapshot
		}
		current, exists := doc.Generations[doc.Current]
		if !exists || current.Number != doc.Current {
			return ErrBadSnapshot
		}
		if !isKnownDocumentStatus(doc.Status) {
			return ErrBadSnapshot
		}

		maxGeneration := 0
		for number, generation := range doc.Generations {
			if number <= 0 || generation.Number != number || !isKnownGenerationStatus(generation.Status) {
				return ErrBadSnapshot
			}
			if number > maxGeneration {
				maxGeneration = number
			}
			generationCount++
		}
		if doc.NextNumber != maxGeneration+1 {
			return ErrBadSnapshot
		}

		switch doc.Status {
		case GenerationDraft:
			if doc.Current != 1 || current.Status != GenerationDraft {
				return ErrBadSnapshot
			}
		case GenerationRedacted:
			if current.Status != GenerationRedacted {
				return ErrBadSnapshot
			}
		case GenerationVerified:
			if current.Status != GenerationVerified {
				return ErrBadSnapshot
			}
		case GenerationPublished:
			if current.Status != GenerationPublished {
				return ErrBadSnapshot
			}
			publishedCount++
		case GenerationRolledBack:
			if current.Status != GenerationDraft && current.Status != GenerationVerified {
				return ErrBadSnapshot
			}
		}

		for _, finding := range doc.Findings {
			if !isKnownLayer(finding.Layer) || finding.Digest == "" {
				return ErrBadSnapshot
			}
		}
	}

	if envelope.Stats.Documents != len(envelope.Documents) ||
		envelope.Stats.Generations != generationCount ||
		envelope.Stats.Published != publishedCount {
		return ErrBadSnapshot
	}
	return nil
}

func isKnownDocumentStatus(status string) bool {
	switch status {
	case GenerationDraft, GenerationRedacted, GenerationVerified,
		GenerationPublished, GenerationRolledBack:
		return true
	default:
		return false
	}
}

func isKnownGenerationStatus(status string) bool {
	return isKnownDocumentStatus(status) || status == GenerationRejected
}

func isKnownLayer(layer string) bool {
	switch layer {
	case LayerVisible, LayerHidden, LayerMetadata, LayerRevision, LayerImage:
		return true
	default:
		return false
	}
}
