package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-safety-vuln-06"
)

func newGraph(maxVisited, maxPaths int) *impl.ClusterRoleEscalationGraph {
	return impl.NewClusterRoleEscalationGraph(impl.GraphConfig{MaxVisited: maxVisited, MaxPaths: maxPaths})
}

func mustRole(t *testing.T, g *impl.ClusterRoleEscalationGraph, roleID string) {
	t.Helper()
	if err := g.CreateRole(roleID); err != nil {
		t.Fatalf("CreateRole(%q) failed: %v", roleID, err)
	}
}

func mustActiveRole(t *testing.T, g *impl.ClusterRoleEscalationGraph, roleID string) {
	t.Helper()
	mustRole(t, g, roleID)
	if err := g.ActivateRole(roleID); err != nil {
		t.Fatalf("ActivateRole(%q) failed: %v", roleID, err)
	}
}

func mustBindRole(t *testing.T, g *impl.ClusterRoleEscalationGraph, subjectID, roleID string) {
	t.Helper()
	if err := g.Bind(subjectID, roleID); err != nil {
		t.Fatalf("Bind(%q, %q) failed: %v", subjectID, roleID, err)
	}
}

func mustAddRule(t *testing.T, g *impl.ClusterRoleEscalationGraph, roleID string, rule impl.Rule) {
	t.Helper()
	if err := g.AddRule(roleID, rule); err != nil {
		t.Fatalf("AddRule(%q) failed: %v", roleID, err)
	}
}

func governanceRule(verb string) impl.Rule {
	return impl.Rule{Verbs: []string{verb}, Resources: []string{"*"}}
}

func TestCreateRoleValidatesAndRejectsDuplicates(t *testing.T) {
	g := newGraph(100, 10)
	if err := g.CreateRole(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank role error = %v, want ErrInvalidRequest", err)
	}
	mustRole(t, g, "role-a")
	if err := g.CreateRole("role-a"); !errors.Is(err, impl.ErrRoleExists) {
		t.Fatalf("duplicate role error = %v, want ErrRoleExists", err)
	}
	if err := g.ActivateRole("role-missing"); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown activation error = %v, want ErrRoleNotFound", err)
	}
	role, ok := g.LookupRole("role-a")
	if !ok || role.ID != "role-a" || role.State != "draft" || role.Revision != 1 {
		t.Fatalf("draft role = %+v/%v, want role-a draft at revision 1", role, ok)
	}
	if _, ok := g.LookupRole("role-missing"); ok {
		t.Fatal("LookupRole reported an unknown role")
	}
}

func TestRoleLifecycleTransitions(t *testing.T) {
	g := newGraph(100, 10)
	mustRole(t, g, "role-a")
	mustRole(t, g, "role-b")
	if err := g.ActivateRole("role-a"); err != nil {
		t.Fatalf("ActivateRole failed: %v", err)
	}
	if err := g.ActivateRole("role-a"); !errors.Is(err, impl.ErrRoleNotDraft) {
		t.Fatalf("second activation error = %v, want ErrRoleNotDraft", err)
	}
	if err := g.Bind("alice", "role-a"); err != nil {
		t.Fatalf("Bind active role failed: %v", err)
	}
	if err := g.RetireRole("role-b"); !errors.Is(err, impl.ErrRoleNotActive) {
		t.Fatalf("retire draft error = %v, want ErrRoleNotActive", err)
	}
	if err := g.RetireRole("role-a"); err != nil {
		t.Fatalf("RetireRole failed: %v", err)
	}
	if err := g.RetireRole("role-a"); !errors.Is(err, impl.ErrRoleRetired) {
		t.Fatalf("second retire error = %v, want ErrRoleRetired", err)
	}
	if err := g.ActivateRole("role-a"); !errors.Is(err, impl.ErrRoleRetired) {
		t.Fatalf("activate retired error = %v, want ErrRoleRetired", err)
	}
	if err := g.Bind("bob", "role-a"); !errors.Is(err, impl.ErrRoleNotActive) {
		t.Fatalf("bind retired error = %v, want ErrRoleNotActive", err)
	}
	role, ok := g.LookupRole("role-a")
	if !ok || role.State != "retired" {
		t.Fatalf("retired role = %+v/%v, want retired", role, ok)
	}
	if stats := g.Stats(); stats.Roles != 2 || stats.ActiveRoles != 0 {
		t.Fatalf("stats after retirement = %+v, want two roles and none active", stats)
	}
}

func TestAddRuleValidates(t *testing.T) {
	g := newGraph(100, 10)
	if err := g.AddRule("role-missing", governanceRule("escalate")); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown role rule error = %v, want ErrRoleNotFound", err)
	}
	mustActiveRole(t, g, "role-a")
	if err := g.AddRule("role-a", impl.Rule{Resources: []string{"*"}}); !errors.Is(err, impl.ErrRuleInvalid) {
		t.Fatalf("empty verbs error = %v, want ErrRuleInvalid", err)
	}
	if err := g.AddRule("role-a", impl.Rule{Verbs: []string{"get"}}); !errors.Is(err, impl.ErrRuleInvalid) {
		t.Fatalf("empty resources error = %v, want ErrRuleInvalid", err)
	}
	mustAddRule(t, g, "role-a", impl.Rule{Verbs: []string{"get"}, Resources: []string{"pods"}})
	role, ok := g.LookupRole("role-a")
	if !ok || len(role.Rules) != 1 || role.Revision != 2 {
		t.Fatalf("role after rule = %+v/%v, want one rule at revision 2", role, ok)
	}
}

func TestBindAndUnbind(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	if err := g.Bind(" ", "role-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if err := g.Bind("alice", "role-missing"); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown role bind error = %v, want ErrRoleNotFound", err)
	}
	mustBindRole(t, g, "alice", "role-a")
	if err := g.Bind("alice", "role-a"); err != nil {
		t.Fatalf("duplicate bind failed: %v", err)
	}
	if stats := g.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings = %d, want 1", stats.Bindings)
	}
	if err := g.Unbind("alice", "role-missing"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("unbind unknown role error = %v, want ErrBindingNotFound", err)
	}
	if err := g.Unbind("alice", "role-a"); err != nil {
		t.Fatalf("Unbind failed: %v", err)
	}
	if err := g.Unbind("alice", "role-a"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("second unbind error = %v, want ErrBindingNotFound", err)
	}
}

func TestEvaluatePrivilegedDirect(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	mustAddRule(t, g, "role-a", governanceRule("escalate"))
	mustBindRole(t, g, "alice", "role-a")
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Privileged || len(verdict.Paths) != 1 {
		t.Fatalf("verdict = %+v, want one escalation path", verdict)
	}
	path := verdict.Paths[0]
	if path.SubjectID != "alice" || path.Verb != "escalate" || path.Resource != "*" || !reflect.DeepEqual(path.Roles, []string{"role-a"}) {
		t.Fatalf("path = %+v, want alice through role-a with escalate on star", path)
	}
	if verdict.GraphRevision <= 0 {
		t.Fatalf("graph revision = %d, want a positive revision", verdict.GraphRevision)
	}
	if stats := g.Stats(); stats.Evaluations != 1 || stats.Privileged != 1 {
		t.Fatalf("stats = %+v, want one privileged evaluation", stats)
	}
}

func TestEvaluateReadOnlyWildcardIsNotPrivileged(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	mustAddRule(t, g, "role-a", impl.Rule{Verbs: []string{"get", "list", "watch"}, Resources: []string{"*"}})
	mustBindRole(t, g, "alice", "role-a")
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Privileged || len(verdict.Paths) != 0 {
		t.Fatalf("verdict = %+v, want no escalation for read only grants", verdict)
	}
	if stats := g.Stats(); stats.Privileged != 0 {
		t.Fatalf("privileged evaluations = %d, want 0", stats.Privileged)
	}
}

func TestEvaluateNonGovernanceResourceIsNotPrivileged(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	mustAddRule(t, g, "role-a", impl.Rule{Verbs: []string{"bind"}, Resources: []string{"pods"}})
	mustBindRole(t, g, "alice", "role-a")
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Privileged || len(verdict.Paths) != 0 {
		t.Fatalf("verdict = %+v, want a bind grant on pods to stay non privileged", verdict)
	}
}

func TestAggregationPullsRulesFromLabeledRole(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-parent")
	mustActiveRole(t, g, "role-child")
	mustAddRule(t, g, "role-child", governanceRule("impersonate"))
	if err := g.LabelRole("role-child", []string{"agg", "prod"}); err != nil {
		t.Fatalf("LabelRole failed: %v", err)
	}
	if err := g.SetAggregation("role-parent", []string{"agg", "prod"}); err != nil {
		t.Fatalf("SetAggregation failed: %v", err)
	}
	mustBindRole(t, g, "alice", "role-parent")
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Privileged || len(verdict.Paths) != 1 {
		t.Fatalf("verdict = %+v, want one aggregated path", verdict)
	}
	if !reflect.DeepEqual(verdict.Paths[0].Roles, []string{"role-parent", "role-child"}) {
		t.Fatalf("aggregated path = %+v, want parent then child", verdict.Paths[0])
	}
}

func TestAggregationRequiresEveryLabel(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-parent")
	mustActiveRole(t, g, "role-child")
	mustAddRule(t, g, "role-child", governanceRule("escalate"))
	if err := g.LabelRole("role-child", []string{"agg"}); err != nil {
		t.Fatalf("LabelRole failed: %v", err)
	}
	if err := g.SetAggregation("role-parent", []string{"agg", "prod"}); err != nil {
		t.Fatalf("SetAggregation failed: %v", err)
	}
	mustBindRole(t, g, "alice", "role-parent")
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if verdict.Privileged || len(verdict.Paths) != 0 {
		t.Fatalf("verdict = %+v, want no path when a selector label is missing", verdict)
	}
}

func TestRevisionAdvancesAndInvalidatesCache(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	mustBindRole(t, g, "alice", "role-a")
	first, err := g.Evaluate("alice")
	if err != nil || first.Privileged {
		t.Fatalf("first verdict = %+v/%v, want a non privileged result", first, err)
	}
	mustAddRule(t, g, "role-a", governanceRule("bind"))
	second, err := g.Evaluate("alice")
	if err != nil || !second.Privileged {
		t.Fatalf("second verdict = %+v/%v, want the new rule to be visible", second, err)
	}
	if second.GraphRevision == first.GraphRevision {
		t.Fatalf("graph revision stayed at %d after a rule change", second.GraphRevision)
	}
	third, err := g.Evaluate("alice")
	if err != nil || !third.Privileged {
		t.Fatalf("third verdict = %+v/%v, want a cached privileged result", third, err)
	}
	if third.GraphRevision != second.GraphRevision {
		t.Fatalf("cached verdict revision = %d, want %d", third.GraphRevision, second.GraphRevision)
	}
	role, _ := g.LookupRole("role-a")
	revision, err := g.ReviseRole("role-a")
	if err != nil || revision != role.Revision+1 {
		t.Fatalf("ReviseRole = %d/%v, want %d", revision, err, role.Revision+1)
	}
	if stats := g.Stats(); stats.CacheHits != 1 {
		t.Fatalf("cache hits = %d, want 1", stats.CacheHits)
	}
}

func TestPathCapTruncatesDeterministically(t *testing.T) {
	g := newGraph(100, 2)
	for _, roleID := range []string{"role-a", "role-b", "role-c"} {
		mustActiveRole(t, g, roleID)
		mustAddRule(t, g, roleID, governanceRule("escalate"))
		mustBindRole(t, g, "alice", roleID)
	}
	verdict, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !verdict.Privileged || len(verdict.Paths) != 2 || !verdict.Truncated {
		t.Fatalf("verdict = %+v, want two paths and a truncation flag", verdict)
	}
	if !reflect.DeepEqual(verdict.Paths[0].Roles, []string{"role-a"}) || !reflect.DeepEqual(verdict.Paths[1].Roles, []string{"role-b"}) {
		t.Fatalf("truncated paths = %+v, want role-a then role-b", verdict.Paths)
	}
}

func TestNodeBudgetFailsClosed(t *testing.T) {
	g := newGraph(1, 10)
	mustActiveRole(t, g, "role-parent")
	mustActiveRole(t, g, "role-child-a")
	mustActiveRole(t, g, "role-child-b")
	mustAddRule(t, g, "role-child-a", governanceRule("escalate"))
	mustAddRule(t, g, "role-child-b", governanceRule("escalate"))
	if err := g.LabelRole("role-child-a", []string{"agg"}); err != nil {
		t.Fatalf("LabelRole child-a failed: %v", err)
	}
	if err := g.LabelRole("role-child-b", []string{"agg"}); err != nil {
		t.Fatalf("LabelRole child-b failed: %v", err)
	}
	if err := g.SetAggregation("role-parent", []string{"agg"}); err != nil {
		t.Fatalf("SetAggregation failed: %v", err)
	}
	mustBindRole(t, g, "alice", "role-parent")
	if _, err := g.Evaluate("alice"); !errors.Is(err, impl.ErrGraphBudget) {
		t.Fatalf("node budget error = %v, want ErrGraphBudget", err)
	}
}

func TestEffectiveRulesAggregatesReachableRoles(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-parent")
	mustActiveRole(t, g, "role-child")
	mustAddRule(t, g, "role-parent", impl.Rule{Verbs: []string{"get"}, Resources: []string{"pods"}})
	mustAddRule(t, g, "role-child", governanceRule("escalate"))
	if err := g.LabelRole("role-child", []string{"agg"}); err != nil {
		t.Fatalf("LabelRole failed: %v", err)
	}
	if err := g.SetAggregation("role-parent", []string{"agg"}); err != nil {
		t.Fatalf("SetAggregation failed: %v", err)
	}
	mustBindRole(t, g, "alice", "role-parent")
	rules, err := g.EffectiveRules("alice")
	if err != nil {
		t.Fatalf("EffectiveRules failed: %v", err)
	}
	if len(rules) != 2 {
		t.Fatalf("effective rules = %+v, want two rules", rules)
	}
	if !reflect.DeepEqual(rules[0].Verbs, []string{"get"}) || !reflect.DeepEqual(rules[1].Verbs, []string{"escalate"}) {
		t.Fatalf("effective rules = %+v, want the parent rule before the aggregated rule", rules)
	}
}

func TestSnapshotRestorePreservesGraph(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-parent")
	mustActiveRole(t, g, "role-child")
	mustAddRule(t, g, "role-child", governanceRule("escalate"))
	if err := g.LabelRole("role-child", []string{"agg"}); err != nil {
		t.Fatalf("LabelRole failed: %v", err)
	}
	if err := g.SetAggregation("role-parent", []string{"agg"}); err != nil {
		t.Fatalf("SetAggregation failed: %v", err)
	}
	mustBindRole(t, g, "alice", "role-parent")
	before, err := g.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGraph(100, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	role, ok := restored.LookupRole("role-child")
	if !ok || role.State != "active" || len(role.Rules) != 1 {
		t.Fatalf("restored role = %+v/%v, want an active role with one rule", role, ok)
	}
	after, err := restored.Evaluate("alice")
	if err != nil {
		t.Fatalf("Evaluate after restore failed: %v", err)
	}
	if after.Privileged != before.Privileged || !reflect.DeepEqual(after.Paths, before.Paths) {
		t.Fatalf("verdict after restore = %+v, want %+v", after, before)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGraph(100, 10)
	mustActiveRole(t, g, "role-a")
	mustAddRule(t, g, "role-a", governanceRule("escalate"))
	mustBindRole(t, g, "alice", "role-a")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	role, ok := g.LookupRole("role-a")
	if !ok || role.State != "active" {
		t.Fatalf("role after bad restore = %+v/%v, want active", role, ok)
	}
	verdict, err := g.Evaluate("alice")
	if err != nil || !verdict.Privileged {
		t.Fatalf("verdict after bad restore = %+v/%v, want privileged", verdict, err)
	}
}
