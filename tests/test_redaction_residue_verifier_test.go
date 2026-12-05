package task

import (
	"errors"
	"strconv"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-other-03"
)

func newVerifier(cfg impl.VerifierConfig) *impl.RedactionResidueVerifier {
	return impl.NewRedactionResidueVerifier(cfg)
}

func docContent(visible, hidden []string) impl.DocumentContent {
	return impl.DocumentContent{Visible: visible, Hidden: hidden}
}

func mustDocument(t *testing.T, v *impl.RedactionResidueVerifier, docID string, content impl.DocumentContent) {
	t.Helper()
	if err := v.CreateDocument(docID, content); err != nil {
		t.Fatalf("CreateDocument(%q) failed: %v", docID, err)
	}
}

func mustRedact(t *testing.T, v *impl.RedactionResidueVerifier, docID string, base int, texts []string, content impl.DocumentContent) impl.Generation {
	t.Helper()
	gen, err := v.Redact(docID, impl.RedactRequest{BaseGeneration: base, Texts: texts, Content: content})
	if err != nil {
		t.Fatalf("Redact(%q) failed: %v", docID, err)
	}
	return gen
}

func TestCreateDocumentValidation(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{MaxDocuments: 1})
	if v.Config().MaxDocuments != 1 {
		t.Fatalf("Config().MaxDocuments = %d, want 1", v.Config().MaxDocuments)
	}
	if err := v.CreateDocument(" ", docContent([]string{"header"}, nil)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank document error = %v, want ErrInvalidRequest", err)
	}
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, nil))
	if err := v.CreateDocument("doc-1", docContent(nil, nil)); !errors.Is(err, impl.ErrDocumentExists) {
		t.Fatalf("duplicate document error = %v, want ErrDocumentExists", err)
	}
	if err := v.CreateDocument("doc-2", docContent(nil, nil)); !errors.Is(err, impl.ErrDocumentLimit) {
		t.Fatalf("document budget error = %v, want ErrDocumentLimit", err)
	}
	state, ok := v.Document("doc-1")
	if !ok || state.Generation != 1 || state.Status != impl.GenerationDraft {
		t.Fatalf("Document = %+v/%v, want a draft generation 1", state, ok)
	}
	if _, ok := v.Document("doc-missing"); ok {
		t.Fatal("unknown document unexpectedly found")
	}
}

func TestRedactValidation(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{MaxSensitiveTexts: 2})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, nil))
	if _, err := v.Redact("doc-missing", impl.RedactRequest{BaseGeneration: 1, Texts: []string{"a"}}); !errors.Is(err, impl.ErrDocumentNotFound) {
		t.Fatalf("unknown document error = %v, want ErrDocumentNotFound", err)
	}
	if _, err := v.Redact("doc-1", impl.RedactRequest{BaseGeneration: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty texts error = %v, want ErrInvalidRequest", err)
	}
	if _, err := v.Redact("doc-1", impl.RedactRequest{BaseGeneration: 1, Texts: []string{" "}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank text error = %v, want ErrInvalidRequest", err)
	}
	if _, err := v.Redact("doc-1", impl.RedactRequest{BaseGeneration: 1, Texts: []string{"a", "a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate text error = %v, want ErrInvalidRequest", err)
	}
	if _, err := v.Redact("doc-1", impl.RedactRequest{BaseGeneration: 2, Texts: []string{"a"}}); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale base error = %v, want ErrStaleGeneration", err)
	}
	if _, err := v.Redact("doc-1", impl.RedactRequest{BaseGeneration: 1, Texts: []string{"a", "b", "c"}}); !errors.Is(err, impl.ErrSensitiveLimit) {
		t.Fatalf("sensitive budget error = %v, want ErrSensitiveLimit", err)
	}
}

func TestRedactCreatesGeneration(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, []string{"meta"}))
	gen := mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, nil))
	if gen.Number != 2 || gen.Status != impl.GenerationRedacted || len(gen.Sensitive) != 1 {
		t.Fatalf("generation = %+v, want redacted generation 2 with one sensitive text", gen)
	}
	state, ok := v.Document("doc-1")
	if !ok || state.Generation != 2 || state.Status != impl.GenerationRedacted || state.Sensitive != 1 {
		t.Fatalf("Document = %+v/%v, want redacted generation 2", state, ok)
	}
	first, ok := v.Generation("doc-1", 1)
	if !ok || first.Status != impl.GenerationDraft {
		t.Fatalf("generation 1 = %+v/%v, want the draft generation", first, ok)
	}
	if _, ok := v.Generation("doc-1", 3); ok {
		t.Fatal("generation 3 should not exist yet")
	}
}

func TestVerifyCleanPassesAndPublishes(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"secret-code"}, nil))
	gen := mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"[removed]"}, nil))
	result, err := v.Verify("doc-1")
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if !result.Passed || result.RolledBack || result.Generation != gen.Number || len(result.Findings) != 0 {
		t.Fatalf("verification = %+v, want a clean pass at generation %d", result, gen.Number)
	}
	if state, _ := v.Document("doc-1"); state.Status != impl.GenerationVerified {
		t.Fatalf("document status = %q, want verified", state.Status)
	}
	published, err := v.Publish("doc-1")
	if err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	if published.Number != gen.Number || published.Status != impl.GenerationPublished {
		t.Fatalf("published generation = %+v, want generation %d published", published, gen.Number)
	}
	if state, _ := v.Document("doc-1"); state.Status != impl.GenerationPublished {
		t.Fatalf("document status = %q, want published", state.Status)
	}
	if _, err := v.Publish("doc-1"); !errors.Is(err, impl.ErrAlreadyPublished) {
		t.Fatalf("second publish error = %v, want ErrAlreadyPublished", err)
	}
	if stats := v.Stats(); stats.Published != 1 || stats.Verifications != 1 || stats.Failures != 0 {
		t.Fatalf("stats = %+v, want one published document and one verification", stats)
	}
}

func TestPublishRejectsUnverified(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, nil))
	if _, err := v.Verify("doc-1"); !errors.Is(err, impl.ErrNotRedacted) {
		t.Fatalf("verify draft error = %v, want ErrNotRedacted", err)
	}
	if _, err := v.Publish("doc-1"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("publish draft error = %v, want ErrNotVerified", err)
	}
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, nil))
	if _, err := v.Publish("doc-1"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("publish redacted error = %v, want ErrNotVerified", err)
	}
}

func TestVerifyHiddenResidueRollsBack(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, []string{"secret-code"}))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, []string{"secret-code"}))
	result, err := v.Verify("doc-1")
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if result.Passed || !result.RolledBack {
		t.Fatalf("verification = %+v, want a rollback of generation 2", result)
	}
	if len(result.Findings) == 0 || result.Findings[0].Layer != impl.LayerHidden {
		t.Fatalf("findings = %+v, want a hidden layer finding", result.Findings)
	}
	state, ok := v.Document("doc-1")
	if !ok || state.Generation != 1 || state.Status != impl.GenerationRolledBack || state.Findings != len(result.Findings) {
		t.Fatalf("Document = %+v/%v, want a rolled back document at generation 1", state, ok)
	}
	rejected, ok := v.Generation("doc-1", 2)
	if !ok || rejected.Status != impl.GenerationRejected {
		t.Fatalf("generation 2 = %+v/%v, want rejected", rejected, ok)
	}
}

func TestVerifyMetadataResidue(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	content := impl.DocumentContent{
		Visible:  []string{"header"},
		Metadata: []impl.MetaEntry{{Key: "subject", Value: "secret-code"}},
	}
	mustDocument(t, v, "doc-1", content)
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, content)
	result, err := v.Verify("doc-1")
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if result.Passed || !result.RolledBack {
		t.Fatalf("verification = %+v, want a rejected generation", result)
	}
	if len(result.Findings) == 0 || result.Findings[0].Layer != impl.LayerMetadata || result.Findings[0].Location != "subject" {
		t.Fatalf("findings = %+v, want the subject metadata finding", result.Findings)
	}
}

func TestVerifyVisibleResidue(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"secret-code"}, nil))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"secret-code"}, nil))
	result, err := v.Verify("doc-1")
	if err != nil {
		t.Fatalf("Verify failed: %v", err)
	}
	if result.Passed || !result.RolledBack {
		t.Fatalf("verification = %+v, want a rejected generation", result)
	}
	if len(result.Findings) == 0 || result.Findings[0].Layer != impl.LayerVisible || result.Findings[0].Location != "visible-1" {
		t.Fatalf("findings = %+v, want the first visible block", result.Findings)
	}
}

func TestVerifyAccumulatesSensitiveAcrossRedactions(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"alpha"}, nil))
	mustRedact(t, v, "doc-1", 1, []string{"alpha"}, docContent([]string{"[removed]"}, nil))
	if result, err := v.Verify("doc-1"); err != nil || !result.Passed {
		t.Fatalf("first verification = %+v/%v, want a clean pass", result, err)
	}
	mustRedact(t, v, "doc-1", 2, []string{"beta"}, docContent([]string{"[removed]"}, []string{"alpha"}))
	result, err := v.Verify("doc-1")
	if err != nil {
		t.Fatalf("second Verify failed: %v", err)
	}
	if result.Passed || !result.RolledBack {
		t.Fatalf("second verification = %+v, want a rollback", result)
	}
	if len(result.Findings) == 0 || result.Findings[0].Layer != impl.LayerHidden {
		t.Fatalf("findings = %+v, want the earlier sensitive text in the hidden layer", result.Findings)
	}
	if state, ok := v.Document("doc-1"); !ok || state.Sensitive != 2 || state.Generation != 2 {
		t.Fatalf("Document = %+v/%v, want two sensitive texts at generation 2", state, ok)
	}
}

func TestRolledBackDocumentRequiresNewRedaction(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, []string{"secret-code"}))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, []string{"secret-code"}))
	if result, err := v.Verify("doc-1"); err != nil || result.Passed {
		t.Fatalf("verification = %+v/%v, want a residue failure", result, err)
	}
	if _, err := v.Verify("doc-1"); !errors.Is(err, impl.ErrNotRedacted) {
		t.Fatalf("verify after rollback error = %v, want ErrNotRedacted", err)
	}
	if _, err := v.Publish("doc-1"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("publish after rollback error = %v, want ErrNotVerified", err)
	}
	retry := mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, nil))
	if retry.Number != 3 {
		t.Fatalf("retry generation = %d, want 3 after the rejected generation", retry.Number)
	}
	if result, err := v.Verify("doc-1"); err != nil || !result.Passed {
		t.Fatalf("retry verification = %+v/%v, want a clean pass", result, err)
	}
	if published, err := v.Publish("doc-1"); err != nil || published.Number != retry.Number {
		t.Fatalf("publish retry = %+v/%v, want generation %d", published, err, retry.Number)
	}
}

func TestGenerationHistoryRetainedAndLimit(t *testing.T) {
	limited := newVerifier(impl.VerifierConfig{MaxGenerationsPerDoc: 2})
	mustDocument(t, limited, "doc-1", docContent([]string{"header"}, nil))
	mustRedact(t, limited, "doc-1", 1, []string{"first"}, docContent([]string{"header"}, nil))
	if _, err := limited.Redact("doc-1", impl.RedactRequest{BaseGeneration: 2, Texts: []string{"second"}, Content: docContent([]string{"header"}, nil)}); !errors.Is(err, impl.ErrGenerationLimit) {
		t.Fatalf("generation limit error = %v, want ErrGenerationLimit", err)
	}
	history := newVerifier(impl.VerifierConfig{MaxGenerationsPerDoc: 3})
	mustDocument(t, history, "doc-2", docContent([]string{"header"}, []string{"secret-code"}))
	mustRedact(t, history, "doc-2", 1, []string{"secret-code"}, docContent([]string{"header"}, []string{"secret-code"}))
	if result, err := history.Verify("doc-2"); err != nil || result.Passed {
		t.Fatalf("verification = %+v/%v, want a residue failure", result, err)
	}
	if first, ok := history.Generation("doc-2", 1); !ok || first.Status != impl.GenerationDraft {
		t.Fatalf("generation 1 = %+v/%v, want draft", first, ok)
	}
	if second, ok := history.Generation("doc-2", 2); !ok || second.Status != impl.GenerationRejected {
		t.Fatalf("generation 2 = %+v/%v, want rejected", second, ok)
	}
	if _, ok := history.Generation("doc-2", 3); ok {
		t.Fatal("generation 3 should not exist after a rollback")
	}
}

func TestConcurrentRedactOnlyOneWins(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, nil))
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := v.Redact("doc-1", impl.RedactRequest{
				BaseGeneration: 1,
				Texts:          []string{"text-" + strconv.Itoa(index)},
				Content:        docContent([]string{"header"}, nil),
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
			continue
		}
		if !errors.Is(err, impl.ErrStaleGeneration) {
			t.Fatalf("concurrent redact error = %v, want ErrStaleGeneration", err)
		}
	}
	if successes != 1 {
		t.Fatalf("successful redactions = %d, want 1", successes)
	}
	if state, ok := v.Document("doc-1"); !ok || state.Generation != 2 {
		t.Fatalf("Document = %+v/%v, want generation 2", state, ok)
	}
	if _, ok := v.Generation("doc-1", 3); ok {
		t.Fatal("generation 3 should not exist after concurrent redactions")
	}
}

func TestSnapshotRestorePreservesDocumentState(t *testing.T) {
	cfg := impl.VerifierConfig{MaxDocuments: 4, MaxGenerationsPerDoc: 4, MaxSensitiveTexts: 4}
	v := newVerifier(cfg)
	mustDocument(t, v, "doc-1", docContent([]string{"secret-code"}, nil))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"[removed]"}, nil))
	if result, err := v.Verify("doc-1"); err != nil || !result.Passed {
		t.Fatalf("verification = %+v/%v, want a clean pass", result, err)
	}
	if _, err := v.Publish("doc-1"); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	data, err := v.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newVerifier(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, ok := restored.Document("doc-1")
	if !ok || state.Status != impl.GenerationPublished || state.Generation != 2 || state.Sensitive != 1 {
		t.Fatalf("restored document = %+v/%v, want published generation 2", state, ok)
	}
	if _, err := restored.Publish("doc-1"); !errors.Is(err, impl.ErrAlreadyPublished) {
		t.Fatalf("publish after restore error = %v, want ErrAlreadyPublished", err)
	}
	if _, err := restored.Redact("doc-1", impl.RedactRequest{BaseGeneration: 2, Texts: []string{"other"}, Content: docContent([]string{"header"}, nil)}); !errors.Is(err, impl.ErrDocumentPublished) {
		t.Fatalf("redact after restore error = %v, want ErrDocumentPublished", err)
	}
	if restored.Stats() != v.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), v.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"secret-code"}, nil))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"[removed]"}, nil))
	if err := v.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := v.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if state, ok := v.Document("doc-1"); !ok || state.Generation != 2 || state.Status != impl.GenerationRedacted {
		t.Fatalf("document after rejected restore = %+v/%v, want redacted generation 2", state, ok)
	}
	if result, err := v.Verify("doc-1"); err != nil || !result.Passed {
		t.Fatalf("verification after rejected restore = %+v/%v, want a clean pass", result, err)
	}
}

func TestStatsAndFindings(t *testing.T) {
	v := newVerifier(impl.VerifierConfig{})
	mustDocument(t, v, "doc-1", docContent([]string{"header"}, []string{"secret-code"}))
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, []string{"secret-code"}))
	if result, err := v.Verify("doc-1"); err != nil || result.Passed {
		t.Fatalf("verification = %+v/%v, want a residue failure", result, err)
	}
	stats := v.Stats()
	if stats.Documents != 1 || stats.Generations != 2 || stats.Verifications != 1 || stats.Failures != 1 || stats.Published != 0 {
		t.Fatalf("stats after failure = %+v, want one document and one failed verification", stats)
	}
	findings, ok := v.Findings("doc-1")
	if !ok || len(findings) == 0 || findings[0].Layer != impl.LayerHidden {
		t.Fatalf("Findings = %+v/%v, want the hidden residue finding", findings, ok)
	}
	mustRedact(t, v, "doc-1", 1, []string{"secret-code"}, docContent([]string{"header"}, nil))
	if findings, ok := v.Findings("doc-1"); ok || len(findings) != 0 {
		t.Fatalf("Findings after retry = %+v/%v, want cleared findings", findings, ok)
	}
	if result, err := v.Verify("doc-1"); err != nil || !result.Passed {
		t.Fatalf("retry verification = %+v/%v, want a clean pass", result, err)
	}
	if _, err := v.Publish("doc-1"); err != nil {
		t.Fatalf("Publish failed: %v", err)
	}
	final := v.Stats()
	if final.Generations != 3 || final.Verifications != 2 || final.Failures != 1 || final.Published != 1 {
		t.Fatalf("final stats = %+v, want three generations and one publish", final)
	}
}
