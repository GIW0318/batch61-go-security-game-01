package task

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-09"
)

var uploadPNGMagic = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

func uploadNow() time.Time {
	return time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
}

func newUploadGate(cfg impl.GateConfig) *impl.UploadPolyglotGate {
	g := impl.NewUploadPolyglotGate(cfg)
	g.SetNow(uploadNow())
	return g
}

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func pngPolicy() impl.TypePolicy {
	return impl.TypePolicy{
		MediaType: "image/png",
		Extension: ".png",
		Magic:     uploadPNGMagic,
		Image:     true,
	}
}

func addPNGPolicy(t *testing.T, g *impl.UploadPolyglotGate) {
	t.Helper()
	if _, err := g.AddTypePolicy(pngPolicy()); err != nil {
		t.Fatalf("AddTypePolicy failed: %v", err)
	}
}

func mustUpload(t *testing.T, g *impl.UploadPolyglotGate, uploadID, scope, filename, mediaType string, content []byte) impl.UploadRecord {
	t.Helper()
	rec, err := g.Ingest(impl.UploadRequest{
		UploadID:     uploadID,
		Scope:        scope,
		Filename:     filename,
		DeclaredType: mediaType,
		Content:      content,
	})
	if err != nil {
		t.Fatalf("Ingest(%q) failed: %v", uploadID, err)
	}
	return rec
}

func mustInspect(t *testing.T, g *impl.UploadPolyglotGate, uploadID string) impl.UploadVerdict {
	t.Helper()
	verdict, err := g.Inspect(uploadID)
	if err != nil {
		t.Fatalf("Inspect(%q) failed: %v", uploadID, err)
	}
	return verdict
}

func TestConfigAndPolicyGeneration(t *testing.T) {
	g := impl.NewUploadPolyglotGate(impl.GateConfig{MaxBytes: 1 << 20, MaxPolicies: 2})
	if g.Config().MaxBytes != 1<<20 {
		t.Fatalf("Config().MaxBytes = %d, want %d", g.Config().MaxBytes, 1<<20)
	}
	if g.PolicyGeneration() != 0 {
		t.Fatalf("initial policy generation = %d, want 0", g.PolicyGeneration())
	}
	if _, err := g.AddTypePolicy(impl.TypePolicy{MediaType: " ", Extension: ".png", Magic: uploadPNGMagic}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank media type error = %v, want ErrInvalidRequest", err)
	}
	generation, err := g.AddTypePolicy(pngPolicy())
	if err != nil || generation != 1 {
		t.Fatalf("first policy = %d/%v, want generation 1", generation, err)
	}
	generation, err = g.AddTypePolicy(impl.TypePolicy{MediaType: "text/plain", Extension: ".txt", Magic: []byte("TXT")})
	if err != nil || generation != 2 {
		t.Fatalf("second policy = %d/%v, want generation 2", generation, err)
	}
	if g.PolicyGeneration() != 2 {
		t.Fatalf("policy generation = %d, want 2", g.PolicyGeneration())
	}
	if _, err := g.AddTypePolicy(impl.TypePolicy{MediaType: "application/pdf", Extension: ".pdf", Magic: []byte("%PDF")}); !errors.Is(err, impl.ErrPolicyLimit) {
		t.Fatalf("third policy error = %v, want ErrPolicyLimit", err)
	}
	if _, err := g.AddTypePolicy(pngPolicy()); !errors.Is(err, impl.ErrPolicyExists) {
		t.Fatalf("duplicate policy error = %v, want ErrPolicyExists", err)
	}
}

func TestIngestValidatesRequest(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 8, MaxQuarantinePerScope: 4})
	base := impl.UploadRequest{UploadID: "u1", Scope: "s1", Filename: "a.png", DeclaredType: "image/png", Content: []byte("12345678")}
	badID := base
	badID.UploadID = " "
	if _, err := g.Ingest(badID); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank upload id error = %v, want ErrInvalidRequest", err)
	}
	badScope := base
	badScope.Scope = ""
	if _, err := g.Ingest(badScope); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scope error = %v, want ErrInvalidRequest", err)
	}
	badName := base
	badName.Filename = "  "
	if _, err := g.Ingest(badName); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank filename error = %v, want ErrInvalidRequest", err)
	}
	badType := base
	badType.DeclaredType = ""
	if _, err := g.Ingest(badType); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank declared type error = %v, want ErrInvalidRequest", err)
	}
	noContent := base
	noContent.Content = nil
	if _, err := g.Ingest(noContent); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty content error = %v, want ErrInvalidRequest", err)
	}
	tooLarge := base
	tooLarge.Content = []byte("123456789")
	if _, err := g.Ingest(tooLarge); !errors.Is(err, impl.ErrTooLarge) {
		t.Fatalf("oversized content error = %v, want ErrTooLarge", err)
	}
	first := mustUpload(t, g, "u1", "s1", "a.png", "image/png", base.Content)
	if first.Status != impl.StatusQuarantined || first.Digest == "" {
		t.Fatalf("first record = %+v, want quarantined with a digest", first)
	}
	if _, err := g.Ingest(impl.UploadRequest{UploadID: "u1", Scope: "s1", Filename: "b.png", DeclaredType: "image/png", Content: []byte("other")}); !errors.Is(err, impl.ErrUploadIDConflict) {
		t.Fatalf("conflicting reuse error = %v, want ErrUploadIDConflict", err)
	}
}

func TestQuarantineIdempotentByDigest(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20, MaxQuarantinePerScope: 8})
	addPNGPolicy(t, g)
	content := pngBytes(t, 8, 8)
	first := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", content)
	if first.PolicyGeneration != 1 {
		t.Fatalf("policy generation = %d, want 1", first.PolicyGeneration)
	}
	again := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", content)
	if again.UploadID != first.UploadID || !again.CreatedAt.Equal(first.CreatedAt) {
		t.Fatalf("repeat ingest = %+v, want the original record", again)
	}
	other := mustUpload(t, g, "u2", "s1", "copy.png", "image/png", content)
	if other.Digest != first.Digest {
		t.Fatalf("duplicate digest = %q, want %q", other.Digest, first.Digest)
	}
	if other.UploadID != first.UploadID {
		t.Fatalf("duplicate content created record %q, want %q", other.UploadID, first.UploadID)
	}
	if stats := g.Stats(); stats.Quarantined != 1 {
		t.Fatalf("quarantined = %d, want 1", stats.Quarantined)
	}
	if rec, ok := g.Record("u1"); !ok || rec.Digest != first.Digest {
		t.Fatalf("Record(u1) = %+v/%v, want the original digest", rec, ok)
	}
}

func TestQuarantineCapPerScope(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20, MaxQuarantinePerScope: 1})
	addPNGPolicy(t, g)
	first := pngBytes(t, 8, 8)
	second := pngBytes(t, 9, 9)
	third := pngBytes(t, 10, 10)
	mustUpload(t, g, "u1", "s1", "a.png", "image/png", first)
	if _, err := g.Ingest(impl.UploadRequest{UploadID: "u2", Scope: "s1", Filename: "b.png", DeclaredType: "image/png", Content: second}); !errors.Is(err, impl.ErrQuarantineFull) {
		t.Fatalf("full scope error = %v, want ErrQuarantineFull", err)
	}
	mustUpload(t, g, "u3", "s2", "c.png", "image/png", second)
	if stats := g.Stats(); stats.Quarantined != 2 {
		t.Fatalf("quarantined = %d, want 2", stats.Quarantined)
	}
	if verdict := mustInspect(t, g, "u1"); verdict.Decision != impl.DecisionPass {
		t.Fatalf("inspect u1 decision = %q, want pass", verdict.Decision)
	}
	mustUpload(t, g, "u4", "s1", "d.png", "image/png", third)
	if stats := g.Stats(); stats.Quarantined != 2 || stats.Passed != 1 {
		t.Fatalf("stats after freeing a slot = %+v, want two quarantined and one passed", stats)
	}
}

func TestInspectRejectsUnknownType(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	content := pngBytes(t, 4, 4)
	rec := mustUpload(t, g, "u1", "s1", "a.png", "image/png", content)
	verdict := mustInspect(t, g, "u1")
	if verdict.Decision != impl.DecisionReject {
		t.Fatalf("verdict = %+v, want a rejection", verdict)
	}
	if stored, ok := g.Record(rec.UploadID); !ok || stored.Status != impl.StatusRejected {
		t.Fatalf("record after rejection = %+v/%v, want rejected", stored, ok)
	}
	if stats := g.Stats(); stats.Rejected != 1 || stats.Quarantined != 0 {
		t.Fatalf("stats = %+v, want one rejected and empty quarantine", stats)
	}
}

func TestInspectChecksExtensionAndMagic(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	content := pngBytes(t, 8, 8)
	mustUpload(t, g, "u1", "s1", "note.txt", "image/png", content)
	mustUpload(t, g, "u2", "s1", "note.png", "image/png", []byte("not an image"))
	mustUpload(t, g, "u3", "s1", "photo.png", "image/jpeg", content)
	for _, id := range []string{"u1", "u2", "u3"} {
		if verdict := mustInspect(t, g, id); verdict.Decision != impl.DecisionReject {
			t.Fatalf("inspect %s decision = %q, want reject", id, verdict.Decision)
		}
	}
	if stats := g.Stats(); stats.Rejected != 3 {
		t.Fatalf("rejected = %d, want 3", stats.Rejected)
	}
}

func TestInspectRejectsUndecodableAndOversizedImage(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20, MaxPixels: 4})
	addPNGPolicy(t, g)
	large := pngBytes(t, 8, 8)
	mustUpload(t, g, "u1", "s1", "large.png", "image/png", large)
	if verdict := mustInspect(t, g, "u1"); verdict.Decision != impl.DecisionReject {
		t.Fatalf("oversized pixel verdict = %+v, want rejection", verdict)
	}
	corrupt := append(append([]byte{}, uploadPNGMagic...), []byte("brokenbody")...)
	mustUpload(t, g, "u2", "s1", "broken.png", "image/png", corrupt)
	if verdict := mustInspect(t, g, "u2"); verdict.Decision != impl.DecisionReject {
		t.Fatalf("undecodable verdict = %+v, want rejection", verdict)
	}
	if stats := g.Stats(); stats.Rejected != 2 {
		t.Fatalf("rejected = %d, want 2", stats.Rejected)
	}
}

func TestInspectPassStoresByDigest(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	rec := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", pngBytes(t, 8, 8))
	verdict := mustInspect(t, g, "u1")
	if verdict.Decision != impl.DecisionPass {
		t.Fatalf("decision = %q, want pass (reason %q)", verdict.Decision, verdict.Reason)
	}
	wantPath := "objects/" + rec.Digest[:2] + "/" + rec.Digest
	if verdict.StoredPath != wantPath {
		t.Fatalf("stored path = %q, want %q", verdict.StoredPath, wantPath)
	}
	if strings.Contains(verdict.StoredPath, "shot") {
		t.Fatalf("stored path %q leaked the original filename", verdict.StoredPath)
	}
	if stored, ok := g.Record("u1"); !ok || stored.Status != impl.StatusPassed || stored.StoredPath != wantPath {
		t.Fatalf("record after pass = %+v/%v, want passed with %q", stored, ok, wantPath)
	}
	if cached, ok := g.Lookup(rec.Digest); !ok || cached != verdict {
		t.Fatalf("Lookup = %+v/%v, want the recorded verdict", cached, ok)
	}
	if stats := g.Stats(); stats.Passed != 1 || stats.Quarantined != 0 {
		t.Fatalf("stats = %+v, want one passed and empty quarantine", stats)
	}
}

func TestInspectIdempotentAndDuplicateContent(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	content := pngBytes(t, 8, 8)
	rec := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", content)
	first := mustInspect(t, g, "u1")
	second := mustInspect(t, g, "u1")
	if first != second {
		t.Fatalf("second inspection = %+v, want %+v", second, first)
	}
	if _, err := g.AddTypePolicy(impl.TypePolicy{MediaType: "text/plain", Extension: ".txt", Magic: []byte("TXT")}); err != nil {
		t.Fatalf("AddTypePolicy failed: %v", err)
	}
	third := mustInspect(t, g, "u1")
	if third != first {
		t.Fatalf("inspection after policy change = %+v, want %+v", third, first)
	}
	repeat := mustUpload(t, g, "u2", "s1", "again.png", "image/png", content)
	if repeat.Status != impl.StatusPassed || repeat.StoredPath != first.StoredPath {
		t.Fatalf("duplicate upload = %+v, want the original passed record", repeat)
	}
	if repeat.UploadID != rec.UploadID {
		t.Fatalf("duplicate upload id = %q, want %q", repeat.UploadID, rec.UploadID)
	}
	if stats := g.Stats(); stats.Passed != 1 || stats.Quarantined != 0 {
		t.Fatalf("stats = %+v, want one passed and empty quarantine", stats)
	}
}

func TestActiveContentForcesDownload(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	content := append(pngBytes(t, 8, 8), []byte("<script>alert(1)</script>")...)
	rec := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", content)
	verdict := mustInspect(t, g, "u1")
	if verdict.Decision != impl.DecisionDownload {
		t.Fatalf("active content verdict = %+v, want download", verdict)
	}
	wantPath := "downloads/" + rec.Digest[:2] + "/" + rec.Digest
	if verdict.StoredPath != wantPath {
		t.Fatalf("download path = %q, want %q", verdict.StoredPath, wantPath)
	}
	if stats := g.Stats(); stats.Downloads != 1 || stats.Passed != 0 {
		t.Fatalf("stats = %+v, want one download and no pass", stats)
	}
}

func TestTrailingResidueAfterImageEndRejected(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	content := append(pngBytes(t, 8, 8), []byte("TRAILING-RESIDUE")...)
	mustUpload(t, g, "u1", "s1", "shot.png", "image/png", content)
	verdict := mustInspect(t, g, "u1")
	if verdict.Decision != impl.DecisionReject {
		t.Fatalf("residue verdict = %+v, want rejection", verdict)
	}
	if stats := g.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected = %d, want 1", stats.Rejected)
	}
}

func TestExpireQuarantine(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20, QuarantineTTL: 10 * time.Minute})
	addPNGPolicy(t, g)
	mustUpload(t, g, "pending", "s1", "pending.png", "image/png", pngBytes(t, 8, 8))
	mustUpload(t, g, "passed", "s1", "passed.png", "image/png", pngBytes(t, 9, 9))
	if verdict := mustInspect(t, g, "passed"); verdict.Decision != impl.DecisionPass {
		t.Fatalf("inspect passed decision = %q, want pass", verdict.Decision)
	}
	g.SetNow(uploadNow().Add(11 * time.Minute))
	if removed := g.ExpireQuarantine(); removed != 1 {
		t.Fatalf("expired = %d, want 1", removed)
	}
	if _, ok := g.Record("pending"); ok {
		t.Fatal("expired upload is still recorded")
	}
	if rec, ok := g.Record("passed"); !ok || rec.Status != impl.StatusPassed {
		t.Fatalf("passed record = %+v/%v, want retained", rec, ok)
	}
	if stats := g.Stats(); stats.Quarantined != 0 || stats.Expired != 1 {
		t.Fatalf("stats = %+v, want empty quarantine and one expiry", stats)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	cfg := impl.GateConfig{MaxBytes: 1 << 20}
	g := newUploadGate(cfg)
	addPNGPolicy(t, g)
	passContent := pngBytes(t, 8, 8)
	passRec := mustUpload(t, g, "u1", "s1", "shot.png", "image/png", passContent)
	passVerdict := mustInspect(t, g, "u1")
	downloadContent := append(pngBytes(t, 9, 9), []byte("<iframe src=x>")...)
	downloadRec := mustUpload(t, g, "u2", "s1", "page.png", "image/png", downloadContent)
	downloadVerdict := mustInspect(t, g, "u2")
	mustUpload(t, g, "u3", "s1", "pending.png", "image/png", pngBytes(t, 10, 10))
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewUploadPolyglotGate(cfg)
	restored.SetNow(uploadNow().Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.PolicyGeneration() != 1 {
		t.Fatalf("restored policy generation = %d, want 1", restored.PolicyGeneration())
	}
	if verdict, ok := restored.Lookup(passRec.Digest); !ok || verdict != passVerdict {
		t.Fatalf("restored pass verdict = %+v/%v, want %+v", verdict, ok, passVerdict)
	}
	if verdict, ok := restored.Lookup(downloadRec.Digest); !ok || verdict != downloadVerdict {
		t.Fatalf("restored download verdict = %+v/%v, want %+v", verdict, ok, downloadVerdict)
	}
	if rec, ok := restored.Record("u3"); !ok || rec.Status != impl.StatusQuarantined {
		t.Fatalf("restored pending record = %+v/%v, want quarantined", rec, ok)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if verdict := mustInspect(t, restored, "u3"); verdict.Decision != impl.DecisionPass {
		t.Fatalf("inspect after restore decision = %q, want pass", verdict.Decision)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20})
	addPNGPolicy(t, g)
	mustUpload(t, g, "u1", "s1", "shot.png", "image/png", pngBytes(t, 8, 8))
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := g.Record("u1"); !ok {
		t.Fatal("record disappeared after a rejected restore")
	}
	if verdict := mustInspect(t, g, "u1"); verdict.Decision != impl.DecisionPass {
		t.Fatalf("inspect after rejected restore decision = %q, want pass", verdict.Decision)
	}
}

func TestConcurrentIngestSameContent(t *testing.T) {
	g := newUploadGate(impl.GateConfig{MaxBytes: 1 << 20, MaxQuarantinePerScope: 8})
	addPNGPolicy(t, g)
	content := pngBytes(t, 8, 8)
	const workers = 32
	var wg sync.WaitGroup
	records := make(chan impl.UploadRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			rec, err := g.Ingest(impl.UploadRequest{
				UploadID:     "u" + strconv.Itoa(index),
				Scope:        "s1",
				Filename:     "shot.png",
				DeclaredType: "image/png",
				Content:      content,
			})
			records <- rec
			errs <- err
		}(i)
	}
	wg.Wait()
	close(records)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent ingest error = %v, want nil", err)
		}
	}
	var digest string
	var uploadID string
	for rec := range records {
		if rec.Digest == "" {
			t.Fatal("concurrent ingest returned an empty digest")
		}
		if digest == "" {
			digest = rec.Digest
			uploadID = rec.UploadID
		}
		if rec.Digest != digest || rec.UploadID != uploadID {
			t.Fatalf("concurrent records diverged: %q/%q vs %q/%q", rec.UploadID, rec.Digest, uploadID, digest)
		}
	}
	if stats := g.Stats(); stats.Quarantined != 1 {
		t.Fatalf("quarantined = %d, want 1", stats.Quarantined)
	}
}
