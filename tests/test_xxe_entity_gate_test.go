package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-safety-vuln-10"
)

func newXxeGate(cfg impl.XxeConfig) *impl.XxeEntityGate {
	return impl.NewXxeEntityGate(cfg)
}

func allowExample(t *testing.T, g *impl.XxeEntityGate) {
	t.Helper()
	if err := g.AddAllowedScheme("https"); err != nil {
		t.Fatalf("AddAllowedScheme failed: %v", err)
	}
	if err := g.AddAllowedHost("files.example.com"); err != nil {
		t.Fatalf("AddAllowedHost failed: %v", err)
	}
}

func evaluate(t *testing.T, g *impl.XxeEntityGate, docID, payload string, external ...impl.ExternalResolution) impl.Document {
	t.Helper()
	doc, err := g.Evaluate(impl.XxeRequest{DocID: docID, Payload: []byte(payload), External: external})
	if err != nil {
		t.Fatalf("Evaluate(%q) failed: %v", docID, err)
	}
	return doc
}

const internalPayload = `<!DOCTYPE note [
<!ENTITY a "hello">
<!ENTITY b "&a; world">
]>
<note>&b;</note>`

func TestConfigAndAllowlistValidation(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 1024, MaxExpandedBytes: 512, MaxEntityDepth: 4, MaxEntities: 4})
	if g.Config().MaxDocumentBytes != 1024 || g.Config().MaxEntityDepth != 4 {
		t.Fatalf("Config = %+v, want the construction budgets", g.Config())
	}
	if err := g.AddAllowedScheme(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank scheme error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddAllowedHost(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddAllowedScheme("https"); err != nil {
		t.Fatalf("AddAllowedScheme failed: %v", err)
	}
	if err := g.AddAllowedScheme("HTTPS"); err != nil {
		t.Fatalf("duplicate scheme failed: %v", err)
	}
	if err := g.AddAllowedHost("files.example.com"); err != nil {
		t.Fatalf("AddAllowedHost failed: %v", err)
	}
	if err := g.AddAllowedHost("FILES.EXAMPLE.COM"); err != nil {
		t.Fatalf("duplicate host failed: %v", err)
	}
}

func TestParseEntitiesCollectsDeclarations(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxEntities: 8})
	payload := `<!DOCTYPE note [
<!ENTITY a "alpha">
<!ENTITY ext SYSTEM "https://files.example.com/ext.txt">
<!ENTITY % pe "beta">
]>
<note>&a;</note>`
	graph, err := g.ParseEntities([]byte(payload))
	if err != nil {
		t.Fatalf("ParseEntities failed: %v", err)
	}
	if len(graph.Declarations) != 3 || graph.External != 1 || graph.Parameter != 1 {
		t.Fatalf("graph = %+v, want three declarations with one external and one parameter", graph)
	}
	if graph.Declarations[0].Name != "a" || graph.Declarations[0].Kind != impl.EntityInternal || graph.Declarations[0].Value != "alpha" {
		t.Fatalf("first declaration = %+v, want internal a", graph.Declarations[0])
	}
	if graph.Declarations[1].Kind != impl.EntityExternal || graph.Declarations[1].URI != "https://files.example.com/ext.txt" {
		t.Fatalf("second declaration = %+v, want the external entity", graph.Declarations[1])
	}
	if graph.Declarations[2].Kind != impl.EntityParameter {
		t.Fatalf("third declaration = %+v, want a parameter entity", graph.Declarations[2])
	}
	if decl, ok := g.Entity("a"); !ok || decl.Value != "alpha" {
		t.Fatalf("Entity(a) = %+v/%v, want alpha", decl, ok)
	}
	if _, ok := g.Entity("missing"); ok {
		t.Fatal("Entity(missing) unexpectedly found")
	}
}

func TestParseEntitiesRejectsMalformed(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096})
	if _, err := g.ParseEntities([]byte(`<!DOCTYPE note [<!ENTITY a "x"><note>&a;</note>`)); !errors.Is(err, impl.ErrMalformedEntity) {
		t.Fatalf("unterminated subset error = %v, want ErrMalformedEntity", err)
	}
	if _, err := g.ParseEntities([]byte(`<!DOCTYPE note [<!ENTITY a>]><note/>`)); !errors.Is(err, impl.ErrMalformedEntity) {
		t.Fatalf("empty declaration error = %v, want ErrMalformedEntity", err)
	}
}

func TestEvaluateExpandsInternalEntities(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	doc := evaluate(t, g, "doc-1", internalPayload)
	if doc.Body != "<note>hello world</note>" {
		t.Fatalf("body = %q, want expanded internal entities", doc.Body)
	}
	if doc.EntityCount != 2 || doc.Depth != 2 {
		t.Fatalf("document = %+v, want two entities at depth two", doc)
	}
	if doc.ExpandedBytes != int64(len(doc.Body)) {
		t.Fatalf("expanded bytes = %d, want %d", doc.ExpandedBytes, len(doc.Body))
	}
	if stored, ok := g.Lookup("doc-1"); !ok || stored != doc {
		t.Fatalf("Lookup = %+v/%v, want %+v", stored, ok, doc)
	}
}

func TestEvaluateRejectsDocumentTooLarge(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 8, MaxExpandedBytes: 64, MaxEntityDepth: 4, MaxEntities: 4})
	payload := `<d>this document is far too large</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrDocumentTooLarge) {
		t.Fatalf("oversized document error = %v, want ErrDocumentTooLarge", err)
	}
	if _, ok := g.Lookup("doc-1"); ok {
		t.Fatal("rejected document was stored")
	}
}

func TestEvaluateEntityLimit(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 2})
	payload := `<!DOCTYPE d [
<!ENTITY a "1">
<!ENTITY b "2">
<!ENTITY c "3">
]>
<d>&a;&b;&c;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrEntityLimit) {
		t.Fatalf("entity limit error = %v, want ErrEntityLimit", err)
	}
}

func TestEvaluateDepthBudget(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 2, MaxEntities: 8})
	payload := `<!DOCTYPE d [
<!ENTITY a "x">
<!ENTITY b "&a;">
<!ENTITY c "&b;">
]>
<d>&c;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("depth budget error = %v, want ErrDepthBudget", err)
	}
}

func TestEvaluateExpandedByteBudget(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 8, MaxEntityDepth: 8, MaxEntities: 8})
	payload := `<!DOCTYPE d [
<!ENTITY big "123456789">
]>
<d>&big;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrExpandedBudget) {
		t.Fatalf("byte budget error = %v, want ErrExpandedBudget", err)
	}
	if stats := g.Stats(); stats.ExpandedBytes != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after byte rejection = %+v, want no expansion and one rejection", stats)
	}
}

func TestEvaluateCycleRejectedWithoutBudget(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	payload := `<!DOCTYPE d [
<!ENTITY a "&b;">
<!ENTITY b "&a;">
]>
<d>&a;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrEntityCycle) {
		t.Fatalf("cycle error = %v, want ErrEntityCycle", err)
	}
	if _, ok := g.Lookup("doc-1"); ok {
		t.Fatal("cyclic document was stored")
	}
	if stats := g.Stats(); stats.ExpandedBytes != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after cycle = %+v, want no expansion and one rejection", stats)
	}
}

func TestEvaluateExternalEntityAllowed(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	allowExample(t, g)
	payload := `<!DOCTYPE d [
<!ENTITY ext SYSTEM "https://files.example.com/ext.txt">
]>
<d>&ext;</d>`
	doc := evaluate(t, g, "doc-1", payload, impl.ExternalResolution{
		Name:     "ext",
		FinalURI: "https://files.example.com/ext.txt",
		Content:  []byte("remote-data"),
	})
	if doc.Body != "<d>remote-data</d>" {
		t.Fatalf("body = %q, want the external content inserted", doc.Body)
	}
	if stats := g.Stats(); stats.ExternalFetches != 1 || stats.Documents != 1 {
		t.Fatalf("stats = %+v, want one document and one external fetch", stats)
	}
}

func TestEvaluateExternalEntityDenied(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	allowExample(t, g)
	payload := `<!DOCTYPE d [
<!ENTITY ext SYSTEM "https://evil.example.net/data.txt">
]>
<d>&ext;</d>`
	_, err := g.Evaluate(impl.XxeRequest{
		DocID:   "doc-1",
		Payload: []byte(payload),
		External: []impl.ExternalResolution{{
			Name:     "ext",
			FinalURI: "https://evil.example.net/data.txt",
			Content:  []byte("remote-data"),
		}},
	})
	if !errors.Is(err, impl.ErrExternalDenied) {
		t.Fatalf("denied external error = %v, want ErrExternalDenied", err)
	}
}

func TestEvaluateExternalEntityUnresolved(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	allowExample(t, g)
	payload := `<!DOCTYPE d [
<!ENTITY ext SYSTEM "https://files.example.com/ext.txt">
]>
<d>&ext;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrExternalUnresolved) {
		t.Fatalf("unresolved external error = %v, want ErrExternalUnresolved", err)
	}
}

func TestEvaluateParameterReferenceRejected(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	payload := `<!DOCTYPE d [
<!ENTITY % pe "beta">
]>
<d>%pe;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(payload)}); !errors.Is(err, impl.ErrParameterReference) {
		t.Fatalf("parameter reference error = %v, want ErrParameterReference", err)
	}
}

func TestEvaluateIdempotentByDocID(t *testing.T) {
	g := newXxeGate(impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8})
	first := evaluate(t, g, "doc-1", internalPayload)
	second := evaluate(t, g, "doc-1", internalPayload)
	if second != first {
		t.Fatalf("second evaluation = %+v, want %+v", second, first)
	}
	if stats := g.Stats(); stats.Documents != 1 || stats.ExpandedBytes != first.ExpandedBytes {
		t.Fatalf("stats after repeat = %+v, want one document", stats)
	}
	other := `<!DOCTYPE d [<!ENTITY a "changed">]><d>&a;</d>`
	if _, err := g.Evaluate(impl.XxeRequest{DocID: "doc-1", Payload: []byte(other)}); !errors.Is(err, impl.ErrDocConflict) {
		t.Fatalf("conflicting payload error = %v, want ErrDocConflict", err)
	}
	if stored, ok := g.Lookup("doc-1"); !ok || stored != first {
		t.Fatalf("Lookup after conflict = %+v/%v, want the original document", stored, ok)
	}
}

func TestSnapshotRestoreAndMalformed(t *testing.T) {
	cfg := impl.XxeConfig{MaxDocumentBytes: 4096, MaxExpandedBytes: 4096, MaxEntityDepth: 8, MaxEntities: 8}
	g := newXxeGate(cfg)
	allowExample(t, g)
	payload := `<!DOCTYPE d [
<!ENTITY ext SYSTEM "https://files.example.com/ext.txt">
]>
<d>&ext;</d>`
	doc := evaluate(t, g, "doc-1", payload, impl.ExternalResolution{
		Name:     "ext",
		FinalURI: "https://files.example.com/ext.txt",
		Content:  []byte("remote-data"),
	})
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newXxeGate(cfg)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if stored, ok := restored.Lookup("doc-1"); !ok || stored != doc {
		t.Fatalf("restored document = %+v/%v, want %+v", stored, ok, doc)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	denied := `<!DOCTYPE d [<!ENTITY ext SYSTEM "https://evil.example.net/x">]><d>&ext;</d>`
	if _, err := restored.Evaluate(impl.XxeRequest{DocID: "doc-2", Payload: []byte(denied)}); !errors.Is(err, impl.ErrExternalDenied) {
		t.Fatalf("restored allowlist error = %v, want ErrExternalDenied", err)
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if stored, ok := restored.Lookup("doc-1"); !ok || stored != doc {
		t.Fatalf("document after rejected restore = %+v/%v, want %+v", stored, ok, doc)
	}
}
