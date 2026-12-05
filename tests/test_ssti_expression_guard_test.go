package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-safety-vuln-05"
)

func newGuard(maxNodes, maxDepth int) *impl.SstiExpressionGuard {
	return impl.NewSstiExpressionGuard(impl.GuardConfig{MaxNodes: maxNodes, MaxDepth: maxDepth})
}

func mustCompileTemplate(t *testing.T, g *impl.SstiExpressionGuard, templateID, source string) impl.TemplateInfo {
	t.Helper()
	info, err := g.CompileTemplate(templateID, source)
	if err != nil {
		t.Fatalf("CompileTemplate(%q) failed: %v", templateID, err)
	}
	return info
}

func TestCompileTemplateValidatesAndRejectsDuplicates(t *testing.T) {
	g := newGuard(100, 10)
	if _, err := g.CompileTemplate(" ", "hello"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank template id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CompileTemplate("t", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CompileTemplate("t", "{{ name "); !errors.Is(err, impl.ErrBadTemplate) {
		t.Fatalf("unclosed expression error = %v, want ErrBadTemplate", err)
	}
	if _, err := g.CompileTemplate("t", "{{ }}"); !errors.Is(err, impl.ErrBadTemplate) {
		t.Fatalf("empty expression error = %v, want ErrBadTemplate", err)
	}
	info := mustCompileTemplate(t, g, "t", "hello {{ name }}")
	if info.ID != "t" || info.Source != "hello {{ name }}" {
		t.Fatalf("compiled template = %+v, want id t and the original source", info)
	}
	if _, err := g.CompileTemplate("t", "again"); !errors.Is(err, impl.ErrTemplateExists) {
		t.Fatalf("duplicate template error = %v, want ErrTemplateExists", err)
	}
	if got, ok := g.LookupTemplate("t"); !ok || got.Source != info.Source {
		t.Fatalf("LookupTemplate = %+v/%v, want the compiled template", got, ok)
	}
	if _, ok := g.LookupTemplate("missing"); ok {
		t.Fatal("LookupTemplate reported an unknown template")
	}
	if err := g.RemoveTemplate("missing"); !errors.Is(err, impl.ErrTemplateNotFound) {
		t.Fatalf("unknown remove error = %v, want ErrTemplateNotFound", err)
	}
	if err := g.RemoveTemplate("t"); err != nil {
		t.Fatalf("RemoveTemplate failed: %v", err)
	}
	if _, ok := g.LookupTemplate("t"); ok {
		t.Fatal("removed template is still reported by LookupTemplate")
	}
}

func TestCompileCountsNodes(t *testing.T) {
	g := newGuard(100, 10)
	first := mustCompileTemplate(t, g, "filtered", "{{ user.name | upper }}")
	if first.NodeCount != 3 || first.MaxDepth != 2 {
		t.Fatalf("filtered template = %+v, want three nodes and depth two", first)
	}
	second := mustCompileTemplate(t, g, "mixed", "hello {{ a }} world {{ b.c }}")
	if second.NodeCount != 3 || second.MaxDepth != 2 {
		t.Fatalf("mixed template = %+v, want three nodes and depth two", second)
	}
}

func TestCompileEnforcesNodeBudget(t *testing.T) {
	g := newGuard(2, 10)
	if _, err := g.CompileTemplate("big", "{{ a.b.c }}"); !errors.Is(err, impl.ErrNodeBudget) {
		t.Fatalf("oversized template error = %v, want ErrNodeBudget", err)
	}
	if stats := g.Stats(); stats.RejectedTemplates != 1 || stats.Templates != 0 {
		t.Fatalf("stats after node budget rejection = %+v, want one rejected template and none stored", stats)
	}
	info := mustCompileTemplate(t, g, "ok", "{{ a.b }}")
	if info.NodeCount != 2 {
		t.Fatalf("boundary template nodes = %d, want 2", info.NodeCount)
	}
}

func TestCompileEnforcesDepthBudget(t *testing.T) {
	g := newGuard(100, 2)
	if _, err := g.CompileTemplate("deep", "{{ a.b.c }}"); !errors.Is(err, impl.ErrDepthBudget) {
		t.Fatalf("deep template error = %v, want ErrDepthBudget", err)
	}
	info := mustCompileTemplate(t, g, "ok", "{{ a.b }}")
	if info.MaxDepth != 2 {
		t.Fatalf("boundary template depth = %d, want 2", info.MaxDepth)
	}
}

func TestRenderPlainTextAndVariable(t *testing.T) {
	g := newGuard(100, 10)
	mustCompileTemplate(t, g, "plain", "no placeholders here")
	result, err := g.Render("plain", nil)
	if err != nil {
		t.Fatalf("Render plain failed: %v", err)
	}
	if result.Output != "no placeholders here" || result.TemplateID != "plain" {
		t.Fatalf("plain render = %+v, want the source text unchanged", result)
	}
	mustCompileTemplate(t, g, "greet", "Hello {{ name }}, welcome.")
	result, err = g.Render("greet", map[string]string{"name": "Ada"})
	if err != nil {
		t.Fatalf("Render variable failed: %v", err)
	}
	if result.Output != "Hello Ada, welcome." {
		t.Fatalf("render output = %q, want %q", result.Output, "Hello Ada, welcome.")
	}
	if result.PolicyGeneration != 1 {
		t.Fatalf("policy generation = %d, want 1", result.PolicyGeneration)
	}
}

func TestRenderAppliesAllowedFilters(t *testing.T) {
	g := newGuard(100, 10)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "t", "{{ name | upper }}")
	result, err := g.Render("t", map[string]string{"name": "ada"})
	if err != nil {
		t.Fatalf("Render filter failed: %v", err)
	}
	if result.Output != "ADA" {
		t.Fatalf("filtered output = %q, want %q", result.Output, "ADA")
	}
}

func TestRenderRejectsUnknownVariable(t *testing.T) {
	g := newGuard(100, 10)
	mustCompileTemplate(t, g, "t", "{{ missing }}")
	result, err := g.Render("t", map[string]string{"name": "ada"})
	if !errors.Is(err, impl.ErrUnknownVariable) {
		t.Fatalf("unknown variable error = %v, want ErrUnknownVariable", err)
	}
	if result.Output != "" {
		t.Fatalf("failed render output = %q, want empty", result.Output)
	}
	rejections := g.Rejections()
	if len(rejections) != 1 || rejections[0].NodePath != "0.0" || rejections[0].TemplateID != "t" {
		t.Fatalf("rejections = %+v, want one rejection at path 0.0", rejections)
	}
}

func TestRenderRejectsDeniedMemberWithPath(t *testing.T) {
	g := newGuard(100, 10)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "t", "{{ user.secret }}")
	_, err := g.Render("t", map[string]string{"user.secret": "classified"})
	if !errors.Is(err, impl.ErrDeniedMember) {
		t.Fatalf("denied member error = %v, want ErrDeniedMember", err)
	}
	rejections := g.Rejections()
	if len(rejections) != 1 {
		t.Fatalf("rejections = %+v, want exactly one", rejections)
	}
	if rejections[0].TemplateID != "t" || rejections[0].NodePath != "0.1" || rejections[0].Code == "" {
		t.Fatalf("rejection = %+v, want template t, path 0.1 and a code", rejections[0])
	}
}

func TestRenderAppliesAllowedFunction(t *testing.T) {
	g := newGuard(100, 10)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "t", "{{ upper(name) }}")
	result, err := g.Render("t", map[string]string{"name": "ada"})
	if err != nil {
		t.Fatalf("Render function failed: %v", err)
	}
	if result.Output != "ADA" {
		t.Fatalf("function output = %q, want %q", result.Output, "ADA")
	}
}

func TestRenderRejectsFunctionOutsidePolicy(t *testing.T) {
	g := newGuard(100, 10)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "t", "{{ trim(name) }}")
	_, err := g.Render("t", map[string]string{"name": " ada "})
	if !errors.Is(err, impl.ErrFunctionDenied) {
		t.Fatalf("denied function error = %v, want ErrFunctionDenied", err)
	}
	if stats := g.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected renders = %d, want 1", stats.Rejected)
	}
}

func TestRenderRejectsFilterOutsidePolicy(t *testing.T) {
	g := newGuard(100, 10)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "t", "{{ name | escape }}")
	_, err := g.Render("t", map[string]string{"name": "<b>"})
	if !errors.Is(err, impl.ErrFilterDenied) {
		t.Fatalf("denied filter error = %v, want ErrFilterDenied", err)
	}
}

func TestSetPolicyTakesEffectOnLaterRenders(t *testing.T) {
	g := newGuard(100, 10)
	generation := g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	if generation != 2 {
		t.Fatalf("first SetPolicy generation = %d, want 2", generation)
	}
	mustCompileTemplate(t, g, "upper", "{{ name | upper }}")
	mustCompileTemplate(t, g, "lower", "{{ name | lower }}")
	if result, err := g.Render("upper", map[string]string{"name": "Ada"}); err != nil || result.Output != "ADA" {
		t.Fatalf("upper render before policy change = %+v/%v", result, err)
	}
	generation = g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{},
		AllowedFilters:   []string{"lower"},
		DeniedMembers:    []string{"secret"},
	})
	if generation != 3 {
		t.Fatalf("second SetPolicy generation = %d, want 3", generation)
	}
	if _, err := g.Render("upper", map[string]string{"name": "Ada"}); !errors.Is(err, impl.ErrFilterDenied) {
		t.Fatalf("upper render after policy change error = %v, want ErrFilterDenied", err)
	}
	result, err := g.Render("lower", map[string]string{"name": "Ada"})
	if err != nil || result.Output != "ada" {
		t.Fatalf("lower render after policy change = %+v/%v", result, err)
	}
	if policy := g.CurrentPolicy(); policy.Generation != 3 {
		t.Fatalf("current policy generation = %d, want 3", policy.Generation)
	}
}

func TestStatsAndRejectionLog(t *testing.T) {
	g := newGuard(100, 10)
	mustCompileTemplate(t, g, "good", "{{ name }}")
	mustCompileTemplate(t, g, "bad", "{{ trim(name) }}")
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	if _, err := g.Render("good", map[string]string{"name": "Ada"}); err != nil {
		t.Fatalf("good render failed: %v", err)
	}
	if _, err := g.Render("bad", map[string]string{"name": " Ada "}); !errors.Is(err, impl.ErrFunctionDenied) {
		t.Fatalf("bad render error = %v, want ErrFunctionDenied", err)
	}
	stats := g.Stats()
	if stats.Templates != 2 || stats.Rendered != 1 || stats.Rejected != 1 || stats.PolicyGeneration != 2 {
		t.Fatalf("stats = %+v, want two templates, one render and one rejection", stats)
	}
	rejections := g.Rejections()
	if len(rejections) != 1 || rejections[0].TemplateID != "bad" || rejections[0].NodePath == "" {
		t.Fatalf("rejections = %+v, want one rejection for template bad", rejections)
	}
}

func TestSnapshotRestorePreservesTemplatesAndPolicy(t *testing.T) {
	g := newGuard(20, 5)
	g.SetPolicy(impl.EvalPolicy{
		AllowedFunctions: []string{"upper"},
		AllowedFilters:   []string{"upper"},
		DeniedMembers:    []string{"secret"},
	})
	mustCompileTemplate(t, g, "greet", "Hi {{ name | upper }}")
	if _, err := g.Render("greet", map[string]string{"name": "ada"}); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(20, 5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if got, want := restored.CurrentPolicy(), g.CurrentPolicy(); !reflect.DeepEqual(got, want) {
		t.Fatalf("restored policy = %+v, want %+v", got, want)
	}
	if got, ok := restored.LookupTemplate("greet"); !ok || got.Source != "Hi {{ name | upper }}" {
		t.Fatalf("restored template = %+v/%v", got, ok)
	}
	result, err := restored.Render("greet", map[string]string{"name": "ada"})
	if err != nil || result.Output != "Hi ADA" {
		t.Fatalf("render after restore = %+v/%v, want Hi ADA", result, err)
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGuard(100, 10)
	mustCompileTemplate(t, g, "t", "{{ name }}")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got, ok := g.LookupTemplate("t"); !ok || got.Source != "{{ name }}" {
		t.Fatalf("template after bad restore = %+v/%v", got, ok)
	}
	result, err := g.Render("t", map[string]string{"name": "Ada"})
	if err != nil || result.Output != "Ada" {
		t.Fatalf("render after bad restore = %+v/%v", result, err)
	}
}
