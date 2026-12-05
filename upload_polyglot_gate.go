package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering type policies, ingesting uploads and
// resolving inspections.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrTooLarge         = errors.New("upload exceeds the byte budget")
	ErrQuarantineFull   = errors.New("quarantine budget for the scope is full")
	ErrPolicyExists     = errors.New("media type policy already registered")
	ErrPolicyLimit      = errors.New("media type policy budget exhausted")
	ErrUploadIDConflict = errors.New("upload identifier reused for different content")
	ErrUnknownUpload    = errors.New("upload not found")
	ErrBadSnapshot      = errors.New("malformed upload snapshot")
)

// Decisions reported for one inspected upload.
const (
	DecisionPass     = "pass"
	DecisionReject   = "reject"
	DecisionDownload = "download"
)

// Lifecycle states of one upload record.
const (
	StatusQuarantined = "quarantined"
	StatusPassed      = "passed"
	StatusRejected    = "rejected"
	StatusDownload    = "download"
	StatusExpired     = "expired"
)

const (
	reasonPolicyNotRegistered = "policy_not_registered"
	reasonExtensionMismatch   = "extension_mismatch"
	reasonMagicMismatch       = "magic_mismatch"
	reasonActiveContent       = "active_content_detected"
	reasonDownloadOnlyPolicy  = "download_only_policy"
	reasonImageDecodeFailed   = "image_decode_failed"
	reasonPixelLimit          = "pixel_limit_exceeded"
	reasonReencodeFailed      = "image_reencode_failed"
	reasonPixelDigestMismatch = "pixel_digest_mismatch"
	reasonTrailingResidue     = "trailing_residue"
	reasonVerified            = "content_verified"
)

// GateConfig carries the budgets applied to every upload and to the policy
// table. Non-positive integer budgets mean no bound; a non-positive pixel
// budget disables the decoded pixel check.
type GateConfig struct {
	MaxBytes              int
	MaxPixels             int
	QuarantineTTL         time.Duration
	MaxQuarantinePerScope int
	MaxPolicies           int
}

// TypePolicy pins one declared media type to its expected extension, magic
// prefix and inspection mode.
type TypePolicy struct {
	MediaType    string
	Extension    string
	Magic        []byte
	Image        bool
	DownloadOnly bool
}

// UploadRequest is one submitted file.
type UploadRequest struct {
	UploadID     string
	Scope        string
	Filename     string
	DeclaredType string
	Content      []byte
}

// UploadRecord is the stored view of one submitted upload.
type UploadRecord struct {
	UploadID         string
	Scope            string
	Digest           string
	Filename         string
	DeclaredType     string
	Status           string
	PolicyGeneration int
	StoredPath       string
	CreatedAt        time.Time
}

// UploadVerdict is the outcome of inspecting one upload.
type UploadVerdict struct {
	UploadID   string
	Digest     string
	Decision   string
	Reason     string
	StoredPath string
}

// UploadStats reports the occupancy of the gate.
type UploadStats struct {
	Quarantined int
	Inspected   int
	Passed      int
	Rejected    int
	Downloads   int
	Expired     int
}

type policyVersion struct {
	policy     TypePolicy
	generation int
}

type uploadEntry struct {
	record  UploadRecord
	content []byte
	verdict *UploadVerdict
}

type contentClaim struct {
	digest       string
	declaredType string
}

// UploadPolyglotGate owns the quarantine area, the type policy table and the
// verdicts produced from content digests.
type UploadPolyglotGate struct {
	mu         sync.Mutex
	cfg        GateConfig
	now        time.Time
	generation int
	policies   map[string]policyVersion
	records    map[string]*uploadEntry
	claims     map[contentClaim]string
	verdicts   map[string]UploadVerdict
	counters   UploadStats
}

// NewUploadPolyglotGate builds an empty gate with the given budgets.
func NewUploadPolyglotGate(cfg GateConfig) *UploadPolyglotGate {
	return &UploadPolyglotGate{
		cfg:      cfg,
		now:      time.Now(),
		policies: make(map[string]policyVersion),
		records:  make(map[string]*uploadEntry),
		claims:   make(map[contentClaim]string),
		verdicts: make(map[string]UploadVerdict),
	}
}

// Config returns the budgets the gate was built with.
func (g *UploadPolyglotGate) Config() GateConfig {
	return g.cfg
}

// SetNow moves the logical clock used for quarantine expiry.
func (g *UploadPolyglotGate) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// PolicyGeneration reports the current type policy generation.
func (g *UploadPolyglotGate) PolicyGeneration() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.generation
}

// AddTypePolicy registers one media type policy and returns the generation it
// belongs to.
func (g *UploadPolyglotGate) AddTypePolicy(p TypePolicy) (int, error) {
	if strings.TrimSpace(p.MediaType) == "" ||
		strings.TrimSpace(p.Extension) == "" ||
		len(p.Magic) == 0 {
		return 0, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.policies[p.MediaType]; exists {
		return 0, ErrPolicyExists
	}
	if g.cfg.MaxPolicies > 0 && len(g.policies) >= g.cfg.MaxPolicies {
		return 0, ErrPolicyLimit
	}

	g.generation++
	g.policies[p.MediaType] = policyVersion{
		policy:     clonePolicy(p),
		generation: g.generation,
	}
	return g.generation, nil
}

// Ingest validates a submission and places it in the quarantine area.
func (g *UploadPolyglotGate) Ingest(req UploadRequest) (UploadRecord, error) {
	if err := validateUploadRequest(g.cfg, req); err != nil {
		return UploadRecord{}, err
	}

	digest := digestContent(req.Content)
	content := cloneBytes(req.Content)

	g.mu.Lock()
	defer g.mu.Unlock()

	if existing, ok := g.records[req.UploadID]; ok {
		if existing.record.Digest != digest {
			return UploadRecord{}, ErrUploadIDConflict
		}
		return existing.record, nil
	}

	claim := contentClaim{digest: digest, declaredType: req.DeclaredType}
	if canonicalID, ok := g.claims[claim]; ok {
		if canonical, exists := g.records[canonicalID]; exists {
			return canonical.record, nil
		}
	}

	quarantinedInScope := 0
	for _, entry := range g.records {
		record := entry.record
		if record.Scope == req.Scope &&
			record.Status == StatusQuarantined &&
			!g.isExpiredRecordLocked(record) {
			quarantinedInScope++
		}
	}
	if g.cfg.MaxQuarantinePerScope > 0 &&
		quarantinedInScope >= g.cfg.MaxQuarantinePerScope {
		return UploadRecord{}, ErrQuarantineFull
	}

	record := UploadRecord{
		UploadID:         req.UploadID,
		Scope:            req.Scope,
		Digest:           digest,
		Filename:         req.Filename,
		DeclaredType:     req.DeclaredType,
		Status:           StatusQuarantined,
		PolicyGeneration: g.generation,
		CreatedAt:        g.currentTimeLocked().UTC(),
	}
	entry := &uploadEntry{record: record, content: content}
	g.records[record.UploadID] = entry
	g.claims[claim] = record.UploadID
	return record, nil
}

// Inspect runs the type, magic, image and active content checks for one
// quarantined upload and records a sticky verdict.
func (g *UploadPolyglotGate) Inspect(uploadID string) (UploadVerdict, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.records[uploadID]
	if !ok {
		return UploadVerdict{}, ErrUnknownUpload
	}

	if entry.record.Status == StatusQuarantined && g.isExpiredRecordLocked(entry.record) {
		g.removeEntryLocked(entry)
		g.counters.Expired++
		return UploadVerdict{}, ErrUnknownUpload
	}

	if entry.verdict != nil {
		return *entry.verdict, nil
	}

	verdict := g.evaluateLocked(entry)
	entry.verdict = &verdict
	entry.record.Status = statusForDecision(verdict.Decision)
	entry.record.StoredPath = verdict.StoredPath
	if _, exists := g.verdicts[verdict.Digest]; !exists {
		g.verdicts[verdict.Digest] = verdict
	}
	g.counters.Inspected++
	switch verdict.Decision {
	case DecisionPass:
		g.counters.Passed++
	case DecisionReject:
		g.counters.Rejected++
	case DecisionDownload:
		g.counters.Downloads++
	}
	return verdict, nil
}

// Lookup returns the verdict recorded for a content digest.
func (g *UploadPolyglotGate) Lookup(digest string) (UploadVerdict, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	verdict, ok := g.verdicts[digest]
	return verdict, ok
}

// Record returns the stored record of one upload identifier.
func (g *UploadPolyglotGate) Record(uploadID string) (UploadRecord, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, ok := g.records[uploadID]
	if !ok {
		return UploadRecord{}, false
	}
	return entry.record, true
}

// ExpireQuarantine drops quarantined uploads whose lifetime has elapsed and
// returns how many were removed.
func (g *UploadPolyglotGate) ExpireQuarantine() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	removed := 0
	for _, entry := range g.records {
		if entry.record.Status != StatusQuarantined {
			continue
		}
		if !g.isExpiredRecordLocked(entry.record) {
			continue
		}
		g.removeEntryLocked(entry)
		removed++
	}
	g.counters.Expired += removed
	return removed
}

// Stats reports quarantine and verdict occupancy.
func (g *UploadPolyglotGate) Stats() UploadStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statsLocked()
}

// Snapshot exports policies, records, verdicts, digests and counters.
func (g *UploadPolyglotGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := snapshotFile{
		Version:    snapshotVersion,
		Generation: g.generation,
		Counters:   g.statsLocked(),
	}

	for _, version := range g.policies {
		snapshot.Policies = append(snapshot.Policies, snapshotPolicy{
			Generation: version.generation,
			Policy:     clonePolicy(version.policy),
		})
	}
	sort.Slice(snapshot.Policies, func(i, j int) bool {
		return snapshot.Policies[i].Generation < snapshot.Policies[j].Generation
	})

	for _, entry := range g.records {
		item := snapshotRecord{
			Record:  entry.record,
			Content: cloneBytes(entry.content),
		}
		if entry.verdict != nil {
			verdict := *entry.verdict
			item.Verdict = &verdict
		}
		snapshot.Records = append(snapshot.Records, item)
	}
	sort.Slice(snapshot.Records, func(i, j int) bool {
		return snapshot.Records[i].Record.UploadID < snapshot.Records[j].Record.UploadID
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode upload snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole gate state from a snapshot.
func (g *UploadPolyglotGate) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if err := validateSnapshot(snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	policies := make(map[string]policyVersion, len(snapshot.Policies))
	for _, item := range snapshot.Policies {
		policies[item.Policy.MediaType] = policyVersion{
			policy:     clonePolicy(item.Policy),
			generation: item.Generation,
		}
	}

	records := make(map[string]*uploadEntry, len(snapshot.Records))
	claims := make(map[contentClaim]string, len(snapshot.Records))
	verdicts := make(map[string]UploadVerdict, len(snapshot.Records))
	for _, item := range snapshot.Records {
		entry := &uploadEntry{
			record:  item.Record,
			content: cloneBytes(item.Content),
		}
		if item.Verdict != nil {
			verdict := *item.Verdict
			entry.verdict = &verdict
		}
		records[entry.record.UploadID] = entry
		claims[contentClaim{
			digest:       entry.record.Digest,
			declaredType: entry.record.DeclaredType,
		}] = entry.record.UploadID
		if entry.verdict != nil {
			if _, exists := verdicts[entry.record.Digest]; !exists {
				verdicts[entry.record.Digest] = *entry.verdict
			}
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.generation = snapshot.Generation
	g.policies = policies
	g.records = records
	g.claims = claims
	g.verdicts = verdicts
	g.counters = snapshot.Counters
	return nil
}

func (g *UploadPolyglotGate) currentTimeLocked() time.Time {
	if g.now.IsZero() {
		return time.Now()
	}
	return g.now
}

func (g *UploadPolyglotGate) isExpiredRecordLocked(record UploadRecord) bool {
	if g.cfg.QuarantineTTL <= 0 {
		return false
	}
	return g.currentTimeLocked().After(record.CreatedAt.Add(g.cfg.QuarantineTTL))
}

func (g *UploadPolyglotGate) removeEntryLocked(entry *uploadEntry) {
	delete(g.records, entry.record.UploadID)
	delete(g.claims, contentClaim{
		digest:       entry.record.Digest,
		declaredType: entry.record.DeclaredType,
	})
}

func (g *UploadPolyglotGate) statsLocked() UploadStats {
	stats := g.counters
	stats.Quarantined = 0
	for _, entry := range g.records {
		if entry.record.Status == StatusQuarantined {
			stats.Quarantined++
		}
	}
	return stats
}

func (g *UploadPolyglotGate) policyForRecordLocked(declaredType string, generation int) (TypePolicy, bool) {
	version, exists := g.policies[declaredType]
	if !exists || version.generation > generation {
		return TypePolicy{}, false
	}
	return version.policy, true
}

func (g *UploadPolyglotGate) evaluateLocked(entry *uploadEntry) UploadVerdict {
	record := entry.record
	verdict := UploadVerdict{
		UploadID: record.UploadID,
		Digest:   record.Digest,
	}

	policy, exists := g.policyForRecordLocked(record.DeclaredType, record.PolicyGeneration)
	if !exists {
		return rejectVerdict(verdict, reasonPolicyNotRegistered)
	}

	if strings.ToLower(filepath.Ext(record.Filename)) != strings.ToLower(policy.Extension) {
		return rejectVerdict(verdict, reasonExtensionMismatch)
	}

	if !bytes.HasPrefix(entry.content, policy.Magic) {
		return rejectVerdict(verdict, reasonMagicMismatch)
	}

	if containsActiveContent(entry.content) {
		verdict.Decision = DecisionDownload
		verdict.Reason = reasonActiveContent
		verdict.StoredPath = storagePath("downloads", record.Digest)
		return verdict
	}

	if policy.DownloadOnly {
		verdict.Decision = DecisionDownload
		verdict.Reason = reasonDownloadOnlyPolicy
		verdict.StoredPath = storagePath("downloads", record.Digest)
		return verdict
	}

	if policy.Image {
		if reason := checkImageContent(entry.content, g.cfg.MaxPixels); reason != "" {
			return rejectVerdict(verdict, reason)
		}
		if hasTrailingResidue(entry.content) {
			return rejectVerdict(verdict, reasonTrailingResidue)
		}
	}

	verdict.Decision = DecisionPass
	verdict.Reason = reasonVerified
	verdict.StoredPath = storagePath("objects", record.Digest)
	return verdict
}

func validateUploadRequest(cfg GateConfig, req UploadRequest) error {
	if strings.TrimSpace(req.UploadID) == "" ||
		strings.TrimSpace(req.Scope) == "" ||
		strings.TrimSpace(req.Filename) == "" ||
		strings.TrimSpace(req.DeclaredType) == "" ||
		len(req.Content) == 0 {
		return ErrInvalidRequest
	}
	if cfg.MaxBytes > 0 && len(req.Content) > cfg.MaxBytes {
		return ErrTooLarge
	}
	return nil
}

func clonePolicy(policy TypePolicy) TypePolicy {
	policy.Magic = cloneBytes(policy.Magic)
	return policy
}

func cloneBytes(input []byte) []byte {
	if len(input) == 0 {
		return nil
	}
	return append(make([]byte, 0, len(input)), input...)
}

func digestContent(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func storagePath(area, digest string) string {
	return area + "/" + digest[:2] + "/" + digest
}

func rejectVerdict(verdict UploadVerdict, reason string) UploadVerdict {
	verdict.Decision = DecisionReject
	verdict.Reason = reason
	verdict.StoredPath = ""
	return verdict
}

func statusForDecision(decision string) string {
	switch decision {
	case DecisionPass:
		return StatusPassed
	case DecisionDownload:
		return StatusDownload
	default:
		return StatusRejected
	}
}

func validDecision(decision string) bool {
	return decision == DecisionPass ||
		decision == DecisionReject ||
		decision == DecisionDownload
}

func validRecordStatus(status string) bool {
	return status == StatusQuarantined ||
		status == StatusPassed ||
		status == StatusRejected ||
		status == StatusDownload
}

func expectedVerdictPath(decision, digest string) string {
	switch decision {
	case DecisionPass:
		return storagePath("objects", digest)
	case DecisionDownload:
		return storagePath("downloads", digest)
	default:
		return ""
	}
}

var activeContentPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)<[[:space:]]*script(?:[[:space:]/>]|$)`),
	regexp.MustCompile(`(?i)</[[:space:]]*script`),
	regexp.MustCompile(`(?i)javascript[[:space:]]*:`),
	regexp.MustCompile(`(?i)<[[:space:]]*(?:iframe|frame|frameset|embed|object)(?:[[:space:]>/]|$)`),
	regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(?:on[a-z]{2,32})[[:space:]]*=`),
}

func containsActiveContent(content []byte) bool {
	for _, pattern := range activeContentPatterns {
		if pattern.Match(content) {
			return true
		}
	}
	return false
}

var (
	pngSignature = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}
	gif87aMagic  = []byte("GIF87a")
	gif89aMagic  = []byte("GIF89a")
)

func checkImageContent(content []byte, maxPixels int) string {
	config, _, err := image.DecodeConfig(bytes.NewReader(content))
	if err != nil {
		return reasonImageDecodeFailed
	}
	if maxPixels > 0 && pixelCountExceeds(config.Width, config.Height, maxPixels) {
		return reasonPixelLimit
	}

	frames, err := decodeImageFrames(content)
	if err != nil || len(frames) == 0 {
		return reasonImageDecodeFailed
	}
	for _, frame := range frames {
		bounds := frame.Bounds()
		if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
			return reasonImageDecodeFailed
		}
		if maxPixels > 0 && pixelCountExceeds(bounds.Dx(), bounds.Dy(), maxPixels) {
			return reasonPixelLimit
		}
	}

	firstDigest := pixelDigest(frames)
	reencodedFrames := make([]image.Image, 0, len(frames))
	for _, frame := range frames {
		var encoded bytes.Buffer
		if err := png.Encode(&encoded, frame); err != nil {
			return reasonReencodeFailed
		}
		decoded, err := png.Decode(bytes.NewReader(encoded.Bytes()))
		if err != nil {
			return reasonReencodeFailed
		}
		reencodedFrames = append(reencodedFrames, decoded)
	}
	if firstDigest != pixelDigest(reencodedFrames) {
		return reasonPixelDigestMismatch
	}
	return ""
}

func pixelCountExceeds(width, height, maxPixels int) bool {
	if width <= 0 || height <= 0 {
		return true
	}
	return uint64(width)*uint64(height) > uint64(maxPixels)
}

func decodeImageFrames(content []byte) ([]image.Image, error) {
	switch detectImageFormat(content) {
	case "gif":
		gifImage, err := gif.DecodeAll(bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		frames := make([]image.Image, 0, len(gifImage.Image))
		for _, frame := range gifImage.Image {
			if frame == nil {
				return nil, fmt.Errorf("nil GIF frame")
			}
			frames = append(frames, frame)
		}
		return frames, nil
	case "png":
		decoded, err := png.Decode(bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		return []image.Image{decoded}, nil
	case "jpeg":
		decoded, err := jpeg.Decode(bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		return []image.Image{decoded}, nil
	default:
		decoded, _, err := image.Decode(bytes.NewReader(content))
		if err != nil {
			return nil, err
		}
		return []image.Image{decoded}, nil
	}
}

func detectImageFormat(content []byte) string {
	switch {
	case bytes.HasPrefix(content, pngSignature):
		return "png"
	case len(content) >= 2 && content[0] == 0xff && content[1] == 0xd8:
		return "jpeg"
	case bytes.HasPrefix(content, gif87aMagic), bytes.HasPrefix(content, gif89aMagic):
		return "gif"
	default:
		return "unknown"
	}
}

func pixelDigest(frames []image.Image) string {
	hash := sha256.New()
	var header [12]byte
	binary.BigEndian.PutUint32(header[0:4], uint32(len(frames)))
	_, _ = hash.Write(header[:4])

	for index, frame := range frames {
		bounds := frame.Bounds()
		binary.BigEndian.PutUint32(header[0:4], uint32(index))
		binary.BigEndian.PutUint32(header[4:8], uint32(bounds.Dx()))
		binary.BigEndian.PutUint32(header[8:12], uint32(bounds.Dy()))
		_, _ = hash.Write(header[:])

		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				red, green, blue, alpha := frame.At(x, y).RGBA()
				var pixel [16]byte
				binary.BigEndian.PutUint32(pixel[0:4], red)
				binary.BigEndian.PutUint32(pixel[4:8], green)
				binary.BigEndian.PutUint32(pixel[8:12], blue)
				binary.BigEndian.PutUint32(pixel[12:16], alpha)
				_, _ = hash.Write(pixel[:])
			}
		}
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func hasTrailingResidue(content []byte) bool {
	end, found := imageEndOffset(content)
	if !found {
		return true
	}
	return end < len(content)
}

func imageEndOffset(content []byte) (int, bool) {
	switch detectImageFormat(content) {
	case "png":
		return pngEndOffset(content)
	case "jpeg":
		return jpegEndOffset(content)
	case "gif":
		return gifEndOffset(content)
	default:
		return 0, false
	}
}

func pngEndOffset(content []byte) (int, bool) {
	if len(content) < len(pngSignature) || !bytes.Equal(content[:len(pngSignature)], pngSignature) {
		return 0, false
	}

	offset := len(pngSignature)
	for offset+8 <= len(content) {
		length := int(binary.BigEndian.Uint32(content[offset : offset+4]))
		chunkType := string(content[offset+4 : offset+8])
		chunkEnd := offset + 8 + length + 4
		if chunkEnd > len(content) {
			return 0, false
		}
		if chunkType == "IEND" {
			if length != 0 {
				return 0, false
			}
			return chunkEnd, true
		}
		offset = chunkEnd
	}
	return 0, false
}

func jpegEndOffset(content []byte) (int, bool) {
	if len(content) < 2 || content[0] != 0xff || content[1] != 0xd8 {
		return 0, false
	}

	offset := 2
	for offset < len(content) {
		if content[offset] != 0xff {
			offset++
			continue
		}
		for offset < len(content) && content[offset] == 0xff {
			offset++
		}
		if offset >= len(content) {
			return 0, false
		}

		marker := content[offset]
		offset++
		switch marker {
		case 0xd9:
			return offset, true
		case 0x00, 0xff, 0xd8, 0x01:
			continue
		default:
			if marker >= 0xd0 && marker <= 0xd7 {
				continue
			}
			if offset+2 > len(content) {
				return 0, false
			}
			segmentLength := int(binary.BigEndian.Uint16(content[offset : offset+2]))
			if segmentLength < 2 || offset+segmentLength > len(content) {
				return 0, false
			}
			offset += segmentLength
		}
	}
	return 0, false
}

func gifEndOffset(content []byte) (int, bool) {
	if !bytes.HasPrefix(content, gif87aMagic) && !bytes.HasPrefix(content, gif89aMagic) {
		return 0, false
	}
	if len(content) < 13 {
		return 0, false
	}

	offset := 13
	packed := content[10]
	if packed&0x80 != 0 {
		colorTableSize := 3 * (1 << ((packed & 0x07) + 1))
		offset += colorTableSize
		if offset > len(content) {
			return 0, false
		}
	}

	for offset < len(content) {
		switch content[offset] {
		case 0x3b:
			return offset + 1, true
		case 0x21:
			offset += 2
			if offset > len(content) || !skipGIFSubBlocks(content, &offset) {
				return 0, false
			}
		case 0x2c:
			offset += 10
			if offset > len(content) {
				return 0, false
			}
			imagePacked := content[offset-1]
			if imagePacked&0x80 != 0 {
				localTableSize := 3 * (1 << ((imagePacked & 0x07) + 1))
				offset += localTableSize
				if offset > len(content) {
					return 0, false
				}
			}
			if offset >= len(content) {
				return 0, false
			}
			offset++
			if !skipGIFSubBlocks(content, &offset) {
				return 0, false
			}
		default:
			return 0, false
		}
	}
	return 0, false
}

func skipGIFSubBlocks(content []byte, offset *int) bool {
	for {
		if *offset >= len(content) {
			return false
		}
		blockSize := int(content[*offset])
		*offset++
		if blockSize == 0 {
			return true
		}
		if *offset+blockSize > len(content) {
			return false
		}
		*offset += blockSize
	}
}

const snapshotVersion = 1

type snapshotPolicy struct {
	Generation int        `json:"generation"`
	Policy     TypePolicy `json:"policy"`
}

type snapshotRecord struct {
	Record  UploadRecord   `json:"record"`
	Content []byte         `json:"content"`
	Verdict *UploadVerdict `json:"verdict,omitempty"`
}

type snapshotFile struct {
	Version    int              `json:"version"`
	Generation int              `json:"generation"`
	Policies   []snapshotPolicy `json:"policies"`
	Records    []snapshotRecord `json:"records"`
	Counters   UploadStats      `json:"counters"`
}

func validateSnapshot(snapshot snapshotFile) error {
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("unsupported snapshot version")
	}
	if snapshot.Generation < 0 || len(snapshot.Policies) != snapshot.Generation {
		return fmt.Errorf("invalid policy generation")
	}

	generations := make(map[int]bool, len(snapshot.Policies))
	mediaTypes := make(map[string]int, len(snapshot.Policies))
	for _, item := range snapshot.Policies {
		policy := item.Policy
		if strings.TrimSpace(policy.MediaType) == "" ||
			strings.TrimSpace(policy.Extension) == "" ||
			len(policy.Magic) == 0 {
			return fmt.Errorf("invalid policy")
		}
		if item.Generation <= 0 || item.Generation > snapshot.Generation || generations[item.Generation] {
			return fmt.Errorf("invalid policy generation")
		}
		if _, exists := mediaTypes[policy.MediaType]; exists {
			return fmt.Errorf("duplicate policy media type")
		}
		generations[item.Generation] = true
		mediaTypes[policy.MediaType] = item.Generation
	}

	recordsByID := make(map[string]UploadRecord, len(snapshot.Records))
	var inspected, passed, rejected, downloads int
	for _, item := range snapshot.Records {
		record := item.Record
		if strings.TrimSpace(record.UploadID) == "" ||
			strings.TrimSpace(record.Scope) == "" ||
			strings.TrimSpace(record.Filename) == "" ||
			strings.TrimSpace(record.DeclaredType) == "" ||
			len(item.Content) == 0 ||
			record.Digest == "" {
			return fmt.Errorf("invalid record")
		}
		if decoded, err := hex.DecodeString(record.Digest); err != nil || len(decoded) != sha256.Size {
			return fmt.Errorf("invalid digest")
		}
		if record.PolicyGeneration < 0 || record.PolicyGeneration > snapshot.Generation {
			return fmt.Errorf("invalid record policy generation")
		}
		if !validRecordStatus(record.Status) {
			return fmt.Errorf("invalid record status")
		}
		if _, exists := recordsByID[record.UploadID]; exists {
			return fmt.Errorf("duplicate upload identifier")
		}

		recordsByID[record.UploadID] = record

		if item.Verdict != nil {
			verdict := *item.Verdict
			if verdict.UploadID != record.UploadID || verdict.Digest != record.Digest {
				return fmt.Errorf("verdict record mismatch")
			}
			if !validDecision(verdict.Decision) {
				return fmt.Errorf("invalid verdict decision")
			}
			if verdict.StoredPath != expectedVerdictPath(verdict.Decision, record.Digest) {
				return fmt.Errorf("invalid verdict path")
			}
			if record.Status != statusForDecision(verdict.Decision) ||
				record.StoredPath != verdict.StoredPath {
				return fmt.Errorf("record verdict mismatch")
			}
			inspected++
			switch verdict.Decision {
			case DecisionPass:
				passed++
			case DecisionReject:
				rejected++
			case DecisionDownload:
				downloads++
			}
		} else if record.Status != StatusQuarantined || record.StoredPath != "" {
			return fmt.Errorf("unresolved record mismatch")
		}
	}

	counters := snapshot.Counters
	if counters.Quarantined < 0 || counters.Inspected < 0 || counters.Passed < 0 ||
		counters.Rejected < 0 || counters.Downloads < 0 || counters.Expired < 0 {
		return fmt.Errorf("negative counters")
	}

	var quarantined int
	for _, record := range recordsByID {
		if record.Status == StatusQuarantined {
			quarantined++
		}
	}
	if counters.Quarantined != quarantined ||
		counters.Inspected != inspected ||
		counters.Passed != passed ||
		counters.Rejected != rejected ||
		counters.Downloads != downloads {
		return fmt.Errorf("counter mismatch")
	}
	return nil
}
