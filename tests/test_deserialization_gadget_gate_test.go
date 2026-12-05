package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-vuln-01"
)

func mustClass(t *testing.T, g *impl.DeserializationGadgetGate, node impl.ClassNode) {
	t.Helper()
	if err := g.RegisterClass(node); err != nil {
		t.Fatalf("RegisterClass(%+v) failed: %v", node, err)
	}
}

func mustWhitelist(t *testing.T, g *impl.DeserializationGadgetGate, classes []string) int {
	t.Helper()
	generation := g.SetWhitelist(classes)
	if generation <= 0 {
		t.Fatalf("SetWhitelist(%v) returned generation %d, want a positive generation", classes, generation)
	}
	return generation
}

func TestConfigDefaultsAndClassRegistration(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	cfg := g.Config()
	if cfg.MaxDepth != 16 || cfg.MaxNodes != 256 {
		t.Fatalf("Config = %+v, want default bounds 16/256", cfg)
	}
	mustClass(t, g, impl.ClassNode{Name: "alpha"})
	node, ok := g.Class("alpha")
	if !ok || node.Name != "alpha" {
		t.Fatalf("Class = %+v/%v, want alpha", node, ok)
	}
	if stats := g.Stats(); stats.Classes != 1 || stats.Generation != 0 {
		t.Fatalf("stats = %+v, want one class and generation 0", stats)
	}
}

func TestRegisterClassValidatesGraphEntries(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	if err := g.RegisterClass(impl.ClassNode{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank class error = %v, want ErrInvalidRequest", err)
	}
	mustClass(t, g, impl.ClassNode{Name: "alpha"})
	if err := g.RegisterClass(impl.ClassNode{Name: "alpha"}); !errors.Is(err, impl.ErrClassExists) {
		t.Fatalf("duplicate class error = %v, want ErrClassExists", err)
	}
	if err := g.RegisterClass(impl.ClassNode{Name: "beta", Parents: []string{"alpha", "alpha"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate parent error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterClass(impl.ClassNode{Name: "gamma", Calls: []string{"alpha", ""}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank call error = %v, want ErrInvalidRequest", err)
	}
	if stats := g.Stats(); stats.Classes != 1 {
		t.Fatalf("classes = %d, want 1", stats.Classes)
	}
}

func TestEvaluateRejectsBlankAndUnknownEntry(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	if _, err := g.Evaluate(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Evaluate("ghost"); !errors.Is(err, impl.ErrClassUnknown) {
		t.Fatalf("unknown entry error = %v, want ErrClassUnknown", err)
	}
	if stats := g.Stats(); stats.Evaluations != 0 {
		t.Fatalf("evaluations = %d, want none for rejected lookups", stats.Evaluations)
	}
}

func TestEntryOutsideWhitelistIsRejected(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "alpha"})
	generation := mustWhitelist(t, g, nil)
	verdict, err := g.Evaluate("alpha")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Allowed {
		t.Fatalf("verdict = %+v, want rejection for an entry outside the whitelist", verdict)
	}
	if !reflect.DeepEqual(verdict.Path, []string{"alpha"}) {
		t.Fatalf("path = %v, want the entry only", verdict.Path)
	}
	if verdict.Generation != generation || verdict.Reason == "" {
		t.Fatalf("verdict = %+v, want generation %d and a reason", verdict, generation)
	}
}

func TestDirectSinkInsideWhitelistPasses(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "exec", Sink: true})
	mustWhitelist(t, g, []string{"exec"})
	verdict, err := g.Evaluate("exec")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Allowed {
		t.Fatalf("verdict = %+v, want the whitelisted sink to pass", verdict)
	}
	if !reflect.DeepEqual(verdict.Path, []string{"exec"}) {
		t.Fatalf("path = %v, want the sink only", verdict.Path)
	}
	if stats := g.Stats(); stats.Evaluations != 1 || stats.Allowed != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one allowed evaluation", stats)
	}
}

func TestTwoHopWhitelistedPathPasses(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "middle", Calls: []string{"sink"}})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"middle"}})
	mustWhitelist(t, g, []string{"entry", "middle", "sink"})
	verdict, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Allowed || !reflect.DeepEqual(verdict.Path, []string{"entry", "middle", "sink"}) {
		t.Fatalf("verdict = %+v, want the fully whitelisted path", verdict)
	}
}

func TestUnlistedIntermediateClassRejectsPath(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "middle", Calls: []string{"sink"}})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"middle"}})
	mustWhitelist(t, g, []string{"entry", "sink"})
	verdict, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Allowed {
		t.Fatalf("verdict = %+v, want rejection for the unlisted middle class", verdict)
	}
	if !reflect.DeepEqual(verdict.Path, []string{"entry", "middle", "sink"}) {
		t.Fatalf("path = %v, want the full gadget path", verdict.Path)
	}
	if verdict.Reason == "" {
		t.Fatal("rejection did not carry a reason")
	}
}

func TestShortestPathWinsOnMultipleGadgets(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink-b", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "sink-c", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"sink-c", "sink-b"}})
	mustWhitelist(t, g, []string{"entry", "sink-b", "sink-c"})
	verdict, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Allowed {
		t.Fatalf("verdict = %+v, want the fully whitelisted shortest path", verdict)
	}
	if !reflect.DeepEqual(verdict.Path, []string{"entry", "sink-b"}) {
		t.Fatalf("path = %v, want the lexicographically first shortest path", verdict.Path)
	}
}

func TestDanglingReferenceIsRejected(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"ghost"}})
	mustWhitelist(t, g, []string{"entry", "ghost"})
	verdict, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Allowed {
		t.Fatalf("verdict = %+v, want rejection for a dangling reference", verdict)
	}
	if !reflect.DeepEqual(verdict.Path, []string{"entry", "ghost"}) {
		t.Fatalf("path = %v, want entry and the missing class", verdict.Path)
	}
	if verdict.Reason != "unknown class" {
		t.Fatalf("reason = %q, want unknown class", verdict.Reason)
	}
}

func TestRemoveClassBreaksReferences(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"sink"}})
	mustWhitelist(t, g, []string{"entry", "sink"})
	if err := g.RemoveClass("sink"); err != nil {
		t.Fatalf("RemoveClass failed: %v", err)
	}
	if err := g.RemoveClass("sink"); !errors.Is(err, impl.ErrClassUnknown) {
		t.Fatalf("second remove error = %v, want ErrClassUnknown", err)
	}
	verdict, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate after removal failed: %v", err)
	}
	if verdict.Allowed || verdict.Reason != "unknown class" {
		t.Fatalf("verdict = %+v, want an unknown class rejection", verdict)
	}
	if _, err := g.Evaluate("sink"); !errors.Is(err, impl.ErrClassUnknown) {
		t.Fatalf("removed entry error = %v, want ErrClassUnknown", err)
	}
	if stats := g.Stats(); stats.Classes != 1 {
		t.Fatalf("classes = %d, want 1", stats.Classes)
	}
}

func TestWhitelistGenerationAdvancesOnReplacement(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "alpha"})
	mustClass(t, g, impl.ClassNode{Name: "beta"})
	first := mustWhitelist(t, g, []string{"alpha"})
	second := mustWhitelist(t, g, []string{"alpha", "beta"})
	third := mustWhitelist(t, g, []string{"beta"})
	if !(first == 1 && second == 2 && third == 3) {
		t.Fatalf("generations = %d/%d/%d, want 1/2/3", first, second, third)
	}
	if g.WhitelistGeneration() != 3 {
		t.Fatalf("WhitelistGeneration = %d, want 3", g.WhitelistGeneration())
	}
	rejected, err := g.Evaluate("alpha")
	if err != nil {
		t.Fatalf("Evaluate(alpha) failed: %v", err)
	}
	if rejected.Allowed || rejected.Generation != 3 {
		t.Fatalf("alpha verdict = %+v, want rejection at generation 3", rejected)
	}
	allowed, err := g.Evaluate("beta")
	if err != nil {
		t.Fatalf("Evaluate(beta) failed: %v", err)
	}
	if !allowed.Allowed || allowed.Generation != 3 {
		t.Fatalf("beta verdict = %+v, want pass at generation 3", allowed)
	}
}

func TestConcurrentEvaluationSeesWholeWhitelist(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "exec", Sink: true})
	mustWhitelist(t, g, []string{"exec"})
	const workers = 16
	var wg sync.WaitGroup
	verdicts := make(chan impl.Verdict, workers)
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		g.SetWhitelist(nil)
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			verdict, err := g.Evaluate("exec")
			if err != nil {
				errs <- err
				return
			}
			verdicts <- verdict
		}()
	}
	wg.Wait()
	close(errs)
	close(verdicts)
	for err := range errs {
		t.Fatalf("concurrent evaluation error = %v, want nil", err)
	}
	for verdict := range verdicts {
		switch verdict.Generation {
		case 1:
			if !verdict.Allowed {
				t.Fatalf("generation 1 verdict = %+v, want the whitelisted pass", verdict)
			}
		case 2:
			if verdict.Allowed {
				t.Fatalf("generation 2 verdict = %+v, want rejection after whitelist replacement", verdict)
			}
		default:
			t.Fatalf("verdict generation = %d, want 1 or 2", verdict.Generation)
		}
	}
	if g.WhitelistGeneration() != 2 {
		t.Fatalf("final generation = %d, want 2", g.WhitelistGeneration())
	}
}

func TestStatsReportEvaluations(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"sink"}})
	mustWhitelist(t, g, []string{"entry", "sink"})
	if _, err := g.Evaluate("entry"); err != nil {
		t.Fatalf("first Evaluate failed: %v", err)
	}
	mustWhitelist(t, g, []string{"entry"})
	if _, err := g.Evaluate("entry"); err != nil {
		t.Fatalf("second Evaluate failed: %v", err)
	}
	stats := g.Stats()
	if stats.Classes != 2 || stats.Evaluations != 2 || stats.Allowed != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want 2 classes, 2 evaluations, 1 allowed and 1 rejected", stats)
	}
	if stats.Generation != 2 {
		t.Fatalf("stats generation = %d, want 2", stats.Generation)
	}
}

func TestSnapshotRestorePreservesGraph(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "sink", Sink: true})
	mustClass(t, g, impl.ClassNode{Name: "entry", Calls: []string{"sink"}})
	mustWhitelist(t, g, []string{"entry", "sink"})
	before, err := g.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	if _, ok := restored.Class("sink"); !ok {
		t.Fatal("restored graph lost the sink class")
	}
	after, err := restored.Evaluate("entry")
	if err != nil {
		t.Fatalf("Evaluate after restore failed: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("verdict after restore = %+v, want %+v", after, before)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	g := impl.NewDeserializationGadgetGate(impl.GateConfig{})
	mustClass(t, g, impl.ClassNode{Name: "exec", Sink: true})
	mustWhitelist(t, g, []string{"exec"})
	before, err := g.Evaluate("exec")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if err := g.Restore([]byte("not-a-class-graph-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, err := g.Evaluate("exec")
	if err != nil {
		t.Fatalf("Evaluate after bad restore failed: %v", err)
	}
	if !reflect.DeepEqual(after, before) {
		t.Fatalf("verdict after bad restore = %+v, want %+v", after, before)
	}
	if g.Stats().Classes != 1 || g.WhitelistGeneration() != 1 {
		t.Fatalf("state after bad restore: %+v", g.Stats())
	}
}
