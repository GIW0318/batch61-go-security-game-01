package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-vuln-03"
)

func mustPlan(t *testing.T, b *impl.MassAssignmentBinder, plan impl.BindPlan) int {
	t.Helper()
	generation, err := b.DefinePlan(plan)
	if err != nil {
		t.Fatalf("DefinePlan(%+v) failed: %v", plan, err)
	}
	return generation
}

func mustRole(t *testing.T, b *impl.MassAssignmentBinder, principal, role string) {
	t.Helper()
	if err := b.AssignRole(principal, role); err != nil {
		t.Fatalf("AssignRole(%q, %q) failed: %v", principal, role, err)
	}
}

func mustBind(t *testing.T, b *impl.MassAssignmentBinder, req impl.BindRequest) impl.BindResult {
	t.Helper()
	result, err := b.Bind(req)
	if err != nil {
		t.Fatalf("Bind(%+v) failed: %v", req, err)
	}
	return result
}

func TestConfigAndPlanGeneration(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{MaxDepth: 4, MaxFields: 8})
	cfg := b.Config()
	if cfg.MaxDepth != 4 || cfg.MaxFields != 8 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
	if b.Generation() != 0 {
		t.Fatalf("initial generation = %d, want 0", b.Generation())
	}
	if stats := b.Stats(); stats != (impl.BindStats{}) {
		t.Fatalf("initial stats = %+v, want zero value", stats)
	}
	generation := mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	if generation != 1 {
		t.Fatalf("first plan generation = %d, want 1", generation)
	}
	if stats := b.Stats(); stats.Plans != 1 || stats.Generation != 1 {
		t.Fatalf("stats = %+v, want one plan at generation 1", stats)
	}
}

func TestDefinePlanValidatesPaths(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	if _, err := b.DefinePlan(impl.BindPlan{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank plan error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.DefinePlan(impl.BindPlan{Role: "admin", Writable: []string{"a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank operation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.DefinePlan(impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"a..b"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty segment error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.DefinePlan(impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"a", "a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate writable error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.DefinePlan(impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"a"}, Privileged: []string{"a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("overlapping paths error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.DefinePlan(impl.BindPlan{Role: "admin", Operation: "update", Privileged: []string{"a", "a"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate privileged error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.Plans != 0 || stats.Generation != 0 {
		t.Fatalf("stats after rejected plans = %+v, want none", stats)
	}
}

func TestPlanReplacementBumpsGenerationWithoutLosingResults(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	first := mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	oldResult := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1"}})
	if !reflect.DeepEqual(oldResult.Bound, map[string]string{"profile.name": "n1"}) {
		t.Fatalf("first result = %+v, want profile.name bound", oldResult)
	}
	second := mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.email"}})
	if second != first+1 {
		t.Fatalf("replacement generation = %d, want %d", second, first+1)
	}
	newResult := mustBind(t, b, impl.BindRequest{RequestID: "r2", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.email": "e1"}})
	if !reflect.DeepEqual(newResult.Bound, map[string]string{"profile.email": "e1"}) || newResult.Generation != second {
		t.Fatalf("second result = %+v, want the replacement plan to bind email", newResult)
	}
	if stored, ok := b.Result("r1"); !ok || !reflect.DeepEqual(stored, oldResult) {
		t.Fatalf("old result = %+v/%v, want %+v", stored, ok, oldResult)
	}
	if stats := b.Stats(); stats.Plans != 1 {
		t.Fatalf("plans = %d, want 1 after replacement", stats.Plans)
	}
}

func TestRemovePlan(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	if err := b.RemovePlan("admin", "update"); !errors.Is(err, impl.ErrPlanUnknown) {
		t.Fatalf("unknown plan removal error = %v, want ErrPlanUnknown", err)
	}
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	if _, ok := b.Plan("admin", "update"); !ok {
		t.Fatal("Plan missed the installed plan")
	}
	if err := b.RemovePlan("admin", "update"); err != nil {
		t.Fatalf("RemovePlan failed: %v", err)
	}
	if _, ok := b.Plan("admin", "update"); ok {
		t.Fatal("Plan returned a removed plan")
	}
	if _, err := b.Bind(impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n"}}); !errors.Is(err, impl.ErrPlanMissing) {
		t.Fatalf("bind after removal error = %v, want ErrPlanMissing", err)
	}
}

func TestAssignRoleValidatesAndReassigns(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	if err := b.AssignRole("", "admin"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank principal error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AssignRole("alice", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank role error = %v, want ErrInvalidRequest", err)
	}
	mustRole(t, b, "alice", "admin")
	mustRole(t, b, "alice", "editor")
	if stats := b.Stats(); stats.Principals != 1 || stats.Plans != 0 {
		t.Fatalf("stats = %+v, want one principal and no plans", stats)
	}
}

func TestBindRejectsUnknownPrincipal(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	if _, err := b.Bind(impl.BindRequest{RequestID: "r1", Principal: "ghost", Operation: "update", Fields: map[string]string{"profile.name": "n"}}); !errors.Is(err, impl.ErrPrincipalUnknown) {
		t.Fatalf("unknown principal error = %v, want ErrPrincipalUnknown", err)
	}
}

func TestBindRejectsMissingPlanForOperation(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	if _, err := b.Bind(impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "create", Fields: map[string]string{"profile.name": "n"}}); !errors.Is(err, impl.ErrPlanMissing) {
		t.Fatalf("missing plan error = %v, want ErrPlanMissing", err)
	}
}

func TestBindWritableFields(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name", "settings.theme"}})
	mustRole(t, b, "alice", "admin")
	result := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1", "settings.theme": "dark"}})
	want := map[string]string{"profile.name": "n1", "settings.theme": "dark"}
	if !reflect.DeepEqual(result.Bound, want) {
		t.Fatalf("bound = %v, want %v", result.Bound, want)
	}
	if len(result.Rejected) != 0 || result.Role != "admin" || result.Generation != 1 {
		t.Fatalf("result = %+v, want an unrestricted admin binding", result)
	}
	if stats := b.Stats(); stats.Requests != 1 || stats.BoundFields != 2 || stats.RejectedFields != 0 {
		t.Fatalf("stats = %+v, want one request with two bound fields", stats)
	}
}

func TestUnknownFieldRejectedOthersBound(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	result := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1", "admin.secret": "x"}})
	if !reflect.DeepEqual(result.Bound, map[string]string{"profile.name": "n1"}) {
		t.Fatalf("bound = %v, want only profile.name", result.Bound)
	}
	if result.Rejected["admin.secret"] != "not writable" {
		t.Fatalf("rejected = %v, want admin.secret marked not writable", result.Rejected)
	}
	if stats := b.Stats(); stats.BoundFields != 1 || stats.RejectedFields != 1 {
		t.Fatalf("stats = %+v, want one bound and one rejected field", stats)
	}
}

func TestPrivilegedFieldIsIgnored(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}, Privileged: []string{"profile.role"}})
	mustRole(t, b, "alice", "admin")
	result := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1", "profile.role": "root"}})
	if !reflect.DeepEqual(result.Bound, map[string]string{"profile.name": "n1"}) {
		t.Fatalf("bound = %v, want the privileged field excluded", result.Bound)
	}
	if result.Rejected["profile.role"] != "privileged" {
		t.Fatalf("rejected = %v, want profile.role marked privileged", result.Rejected)
	}
}

func TestBindLimits(t *testing.T) {
	many := impl.NewMassAssignmentBinder(impl.BindConfig{MaxFields: 1})
	mustPlan(t, many, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"a", "b"}})
	mustRole(t, many, "alice", "admin")
	if _, err := many.Bind(impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"a": "1", "b": "2"}}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("too many fields error = %v, want ErrLimitExceeded", err)
	}
	if stats := many.Stats(); stats.Requests != 0 {
		t.Fatalf("requests = %d, want none for a rejected request", stats.Requests)
	}
	deep := impl.NewMassAssignmentBinder(impl.BindConfig{MaxDepth: 2})
	mustPlan(t, deep, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"a.b", "a.b.c"}})
	mustRole(t, deep, "alice", "admin")
	result := mustBind(t, deep, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"a.b": "1", "a.b.c": "2"}})
	if !reflect.DeepEqual(result.Bound, map[string]string{"a.b": "1"}) {
		t.Fatalf("bound = %v, want the shallow field only", result.Bound)
	}
	if result.Rejected["a.b.c"] != "too deep" {
		t.Fatalf("rejected = %v, want a.b.c marked too deep", result.Rejected)
	}
}

func TestBindIsIdempotentPerRequestID(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	req := impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1"}}
	first := mustBind(t, b, req)
	second := mustBind(t, b, req)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second result = %+v, want %+v", second, first)
	}
	if stats := b.Stats(); stats.Requests != 1 {
		t.Fatalf("requests = %d, want 1 after identical resubmission", stats.Requests)
	}
	conflict := impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n2"}}
	if _, err := b.Bind(conflict); !errors.Is(err, impl.ErrRequestConflict) {
		t.Fatalf("conflicting resubmission error = %v, want ErrRequestConflict", err)
	}
}

func TestRoleChangeAffectsNextBind(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustPlan(t, b, impl.BindPlan{Role: "editor", Operation: "update", Writable: []string{"profile.email"}})
	mustRole(t, b, "alice", "admin")
	adminResult := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1"}})
	if !reflect.DeepEqual(adminResult.Bound, map[string]string{"profile.name": "n1"}) {
		t.Fatalf("admin result = %+v, want profile.name bound", adminResult)
	}
	mustRole(t, b, "alice", "editor")
	editorResult := mustBind(t, b, impl.BindRequest{RequestID: "r2", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n2", "profile.email": "e2"}})
	if editorResult.Role != "editor" {
		t.Fatalf("role = %q, want editor", editorResult.Role)
	}
	if !reflect.DeepEqual(editorResult.Bound, map[string]string{"profile.email": "e2"}) {
		t.Fatalf("editor bound = %v, want only profile.email", editorResult.Bound)
	}
	if editorResult.Rejected["profile.name"] != "not writable" {
		t.Fatalf("editor rejected = %v, want profile.name rejected", editorResult.Rejected)
	}
}

func TestConcurrentBindAndPlanReplacementAreAtomic(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.BindResult, workers)
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, err := b.DefinePlan(impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.email"}})
		if err != nil {
			errs <- err
		}
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			result, err := b.Bind(impl.BindRequest{RequestID: fmt.Sprintf("r%d", i), Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n", "profile.email": "e"}})
			if err != nil {
				errs <- err
				return
			}
			results <- result
		}(i)
	}
	wg.Wait()
	close(errs)
	close(results)
	for err := range errs {
		t.Fatalf("concurrent bind or plan error = %v, want nil", err)
	}
	for result := range results {
		switch result.Generation {
		case 1:
			if !reflect.DeepEqual(result.Bound, map[string]string{"profile.name": "n"}) || result.Rejected["profile.email"] != "not writable" {
				t.Fatalf("generation 1 result = %+v, want the name plan applied whole", result)
			}
		case 2:
			if !reflect.DeepEqual(result.Bound, map[string]string{"profile.email": "e"}) || result.Rejected["profile.name"] != "not writable" {
				t.Fatalf("generation 2 result = %+v, want the email plan applied whole", result)
			}
		default:
			t.Fatalf("result generation = %d, want 1 or 2", result.Generation)
		}
	}
	if b.Generation() != 2 {
		t.Fatalf("final generation = %d, want 2", b.Generation())
	}
}

func TestSnapshotRestoreKeepsPlansRolesAndResults(t *testing.T) {
	b := impl.NewMassAssignmentBinder(impl.BindConfig{MaxFields: 4})
	mustPlan(t, b, impl.BindPlan{Role: "admin", Operation: "update", Writable: []string{"profile.name"}})
	mustRole(t, b, "alice", "admin")
	oldResult := mustBind(t, b, impl.BindRequest{RequestID: "r1", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n1"}})
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewMassAssignmentBinder(impl.BindConfig{MaxFields: 4})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	if _, ok := restored.Plan("admin", "update"); !ok {
		t.Fatal("restored binder lost the binding plan")
	}
	if stored, ok := restored.Result("r1"); !ok || !reflect.DeepEqual(stored, oldResult) {
		t.Fatalf("restored result = %+v/%v, want %+v", stored, ok, oldResult)
	}
	fresh := mustBind(t, restored, impl.BindRequest{RequestID: "r2", Principal: "alice", Operation: "update", Fields: map[string]string{"profile.name": "n2"}})
	if !reflect.DeepEqual(fresh.Bound, map[string]string{"profile.name": "n2"}) {
		t.Fatalf("bind after restore = %+v, want profile.name bound", fresh)
	}
	before := restored.Stats()
	if err := restored.Restore([]byte("not-a-binder-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if stored, ok := restored.Result("r2"); !ok || !reflect.DeepEqual(stored.Bound, fresh.Bound) {
		t.Fatalf("result after bad restore = %+v/%v, want %+v", stored, ok, fresh.Bound)
	}
}
