package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-06"
)

var admissionNow = time.Date(2026, 12, 3, 11, 10, 0, 0, time.UTC)

func newAdmissionTest(maxNodes, maxBatch int) *impl.DeviceNodeAdmission {
	a := impl.NewDeviceNodeAdmission(impl.AdmissionConfig{MaxNodesPerNamespace: maxNodes, MaxBatchRequests: maxBatch})
	a.SetNow(admissionNow)
	return a
}

func charRange(majorMin, majorMax, minorMin, minorMax int) impl.DeviceRange {
	return impl.DeviceRange{Kind: impl.DeviceChar, MajorMin: majorMin, MajorMax: majorMax, MinorMin: minorMin, MinorMax: minorMax}
}

func blockRange(majorMin, majorMax, minorMin, minorMax int) impl.DeviceRange {
	return impl.DeviceRange{Kind: impl.DeviceBlock, MajorMin: majorMin, MajorMax: majorMax, MinorMin: minorMin, MinorMax: minorMax}
}

func mustDeclare(t *testing.T, a *impl.DeviceNodeAdmission, spec impl.NamespaceSpec) {
	t.Helper()
	if err := a.DeclareNamespace(spec); err != nil {
		t.Fatalf("DeclareNamespace(%q) failed: %v", spec.ID, err)
	}
}

func mustWhitelist(t *testing.T, a *impl.DeviceNodeAdmission, ranges ...impl.DeviceRange) int {
	t.Helper()
	gen, err := a.UpdateWhitelist(ranges)
	if err != nil {
		t.Fatalf("UpdateWhitelist failed: %v", err)
	}
	return gen
}

func mustSubmit(t *testing.T, a *impl.DeviceNodeAdmission, req impl.CreateRequest) impl.Decision {
	t.Helper()
	decision, err := a.Submit(req)
	if err != nil {
		t.Fatalf("Submit(%q) failed: %v", req.RequestID, err)
	}
	if !decision.Allowed {
		t.Fatalf("Submit(%q) denied with reason %v", req.RequestID, decision.Reason)
	}
	return decision
}

func charRequest(id, namespace, path string, major, minor int) impl.CreateRequest {
	return impl.CreateRequest{
		RequestID: id,
		Namespace: namespace,
		Path:      path,
		Kind:      impl.DeviceChar,
		Major:     major,
		Minor:     minor,
	}
}

func TestDeclareNamespaceValidationAndLookup(t *testing.T) {
	a := newAdmissionTest(8, 8)
	if err := a.DeclareNamespace(impl.NamespaceSpec{ID: ""}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank namespace error = %v, want ErrInvalidRequest", err)
	}
	if err := a.DeclareNamespace(impl.NamespaceSpec{ID: "bad", Ranges: []impl.DeviceRange{{Kind: impl.DeviceChar, MajorMin: 5, MajorMax: 3}}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid range error = %v, want ErrInvalidRequest", err)
	}
	root := impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}}
	mustDeclare(t, a, root)
	if err := a.DeclareNamespace(root); !errors.Is(err, impl.ErrNamespaceExists) {
		t.Fatalf("duplicate namespace error = %v, want ErrNamespaceExists", err)
	}
	if err := a.DeclareNamespace(impl.NamespaceSpec{ID: "orphan", ParentID: "ghost"}); !errors.Is(err, impl.ErrNamespaceNotFound) {
		t.Fatalf("unknown parent error = %v, want ErrNamespaceNotFound", err)
	}
	outside := impl.NamespaceSpec{ID: "outside", ParentID: "root", Ranges: []impl.DeviceRange{charRange(5, 6, 0, 9)}}
	if err := a.DeclareNamespace(outside); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("range outside parent error = %v, want ErrInvalidRequest", err)
	}
	child := impl.NamespaceSpec{ID: "child", ParentID: "root", Ranges: []impl.DeviceRange{charRange(1, 2, 0, 9)}}
	mustDeclare(t, a, child)
	info, ok := a.Namespace("child")
	if !ok || info.ID != "child" || info.ParentID != "root" || len(info.Ranges) != 1 || info.Nodes != 0 || info.Disabled {
		t.Fatalf("child namespace = %+v/%v", info, ok)
	}
	if _, ok := a.Namespace("ghost"); ok {
		t.Fatal("Namespace reported an undeclared namespace")
	}
}

func TestWhitelistGeneration(t *testing.T) {
	a := newAdmissionTest(8, 8)
	gen, ranges := a.Whitelist()
	if gen != 0 || len(ranges) != 0 {
		t.Fatalf("initial whitelist = %d/%+v, want generation 0 empty", gen, ranges)
	}
	if got := mustWhitelist(t, a, charRange(1, 4, 0, 9)); got != 1 {
		t.Fatalf("first generation = %d, want 1", got)
	}
	if got := mustWhitelist(t, a, blockRange(2, 2, 0, 0)); got != 2 {
		t.Fatalf("second generation = %d, want 2", got)
	}
	if _, err := a.UpdateWhitelist([]impl.DeviceRange{{Kind: impl.DeviceChar, MajorMin: 9, MajorMax: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid whitelist error = %v, want ErrInvalidRequest", err)
	}
	gen, ranges = a.Whitelist()
	if gen != 2 || len(ranges) != 1 || ranges[0].Kind != impl.DeviceBlock || ranges[0].MajorMin != 2 {
		t.Fatalf("whitelist after rejected update = %d/%+v", gen, ranges)
	}
	ranges[0].MajorMin = 99
	if _, again := a.Whitelist(); again[0].MajorMin != 2 {
		t.Fatalf("whitelist changed through its returned slice: %+v", again)
	}
}

func TestWhitelistAdmissionByKind(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9), blockRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 1, 0, 4), blockRange(2, 2, 0, 4))
	charDecision := mustSubmit(t, a, impl.CreateRequest{RequestID: "char-1", Namespace: "root", Path: "dev/char", Kind: impl.DeviceChar, Major: 1, Minor: 1, Permissions: 0600})
	if charDecision.Seq != 1 || charDecision.WhitelistGeneration != 1 {
		t.Fatalf("char decision = %+v, want seq 1 generation 1", charDecision)
	}
	blockDecision := mustSubmit(t, a, impl.CreateRequest{RequestID: "block-1", Namespace: "root", Path: "dev/block", Kind: impl.DeviceBlock, Major: 2, Minor: 3, Permissions: 0660})
	if blockDecision.Seq != 2 {
		t.Fatalf("block decision = %+v, want seq 2", blockDecision)
	}
	denied, err := a.Submit(charRequest("char-2", "root", "dev/other", 3, 0))
	if err != nil {
		t.Fatalf("denied submit error = %v", err)
	}
	if denied.Allowed || denied.Reason != impl.ReasonNotWhitelisted {
		t.Fatalf("denied decision = %+v, want not whitelisted", denied)
	}
	if nodes := a.Nodes(); len(nodes) != 2 {
		t.Fatalf("nodes = %+v, want two", nodes)
	}
}

func TestSubmitRequiresNamespaceOwnership(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 2, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 3, 0, 9))
	denied, err := a.Submit(charRequest("req-1", "root", "dev/a", 3, 1))
	if err != nil {
		t.Fatalf("submit error = %v", err)
	}
	if denied.Allowed || denied.Reason != impl.ReasonNotOwned {
		t.Fatalf("decision = %+v, want not owned", denied)
	}
	allowed := mustSubmit(t, a, charRequest("req-2", "root", "dev/b", 2, 5))
	if allowed.Seq != 2 {
		t.Fatalf("allowed decision = %+v, want seq 2", allowed)
	}
}

func TestSubmitInvalidRequest(t *testing.T) {
	a := newAdmissionTest(8, 8)
	invalid := []impl.CreateRequest{
		{RequestID: "", Namespace: "root", Path: "dev/a", Kind: impl.DeviceChar, Major: 1},
		{RequestID: "req-1", Namespace: "root", Path: "", Kind: impl.DeviceChar, Major: 1},
		{RequestID: "req-2", Namespace: "root", Path: "dev/a", Kind: impl.DeviceChar, Major: -1},
		{RequestID: "req-3", Namespace: "root", Path: "dev/a", Kind: impl.DeviceKind(9), Major: 1},
	}
	for _, req := range invalid {
		if _, err := a.Submit(req); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("Submit(%+v) error = %v, want ErrInvalidRequest", req, err)
		}
	}
	stats := a.Stats()
	if stats.Requests != 0 || stats.Nodes != 0 || stats.Allowed != 0 || stats.Denied != 0 {
		t.Fatalf("stats = %+v, want no requests recorded", stats)
	}
}

func TestSubmitCreatesAndDeletesNode(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	decision := mustSubmit(t, a, impl.CreateRequest{RequestID: "req-1", Namespace: "root", Path: "dev/a", Kind: impl.DeviceChar, Major: 1, Minor: 2, Permissions: 0600})
	if decision.Seq != 1 {
		t.Fatalf("decision = %+v, want seq 1", decision)
	}
	nodes := a.Nodes()
	if len(nodes) != 1 {
		t.Fatalf("nodes = %+v, want one", nodes)
	}
	node := nodes[0]
	if node.Path != "dev/a" || node.Namespace != "root" || node.Kind != impl.DeviceChar || node.Major != 1 || node.Minor != 2 || node.Permissions != 0600 {
		t.Fatalf("node = %+v", node)
	}
	info, _ := a.Namespace("root")
	if info.Nodes != 1 {
		t.Fatalf("namespace nodes = %d, want 1", info.Nodes)
	}
	if err := a.DeleteNode("dev/a"); err != nil {
		t.Fatalf("DeleteNode failed: %v", err)
	}
	if nodes := a.Nodes(); len(nodes) != 0 {
		t.Fatalf("nodes after delete = %+v, want none", nodes)
	}
	info, _ = a.Namespace("root")
	if info.Nodes != 0 {
		t.Fatalf("namespace nodes after delete = %d, want 0", info.Nodes)
	}
	if err := a.DeleteNode("dev/a"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("second delete error = %v, want ErrNodeNotFound", err)
	}
	if err := a.DeleteNode(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank delete error = %v, want ErrInvalidRequest", err)
	}
}

func TestReplaceRequiresSameNamespaceAndUpdatesPermissions(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustDeclare(t, a, impl.NamespaceSpec{ID: "other", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	mustSubmit(t, a, impl.CreateRequest{RequestID: "req-1", Namespace: "root", Path: "dev/n", Kind: impl.DeviceChar, Major: 1, Minor: 1, Permissions: 0600})
	denied, err := a.Submit(impl.CreateRequest{RequestID: "req-2", Namespace: "root", Path: "dev/n", Kind: impl.DeviceChar, Major: 1, Minor: 2, Permissions: 0640})
	if err != nil {
		t.Fatalf("submit error = %v", err)
	}
	if denied.Allowed || denied.Reason != impl.ReasonPathExists {
		t.Fatalf("non-replace decision = %+v, want path exists", denied)
	}
	replaced := mustSubmit(t, a, impl.CreateRequest{RequestID: "req-3", Namespace: "root", Path: "dev/n", Kind: impl.DeviceChar, Major: 1, Minor: 2, Permissions: 0640, Replace: true})
	if replaced.Seq != 3 {
		t.Fatalf("replace decision = %+v, want seq 3", replaced)
	}
	nodes := a.Nodes()
	if len(nodes) != 1 || nodes[0].Permissions != 0640 || nodes[0].Minor != 2 {
		t.Fatalf("node after replace = %+v", nodes)
	}
	foreign, err := a.Submit(impl.CreateRequest{RequestID: "req-4", Namespace: "other", Path: "dev/n", Kind: impl.DeviceChar, Major: 1, Minor: 3, Permissions: 0666, Replace: true})
	if err != nil {
		t.Fatalf("foreign submit error = %v", err)
	}
	if foreign.Allowed || foreign.Reason != impl.ReasonPathExists {
		t.Fatalf("foreign replace decision = %+v, want path exists", foreign)
	}
	if nodes := a.Nodes(); nodes[0].Namespace != "root" || nodes[0].Permissions != 0640 {
		t.Fatalf("node changed by foreign replace: %+v", nodes)
	}
}

func TestNamespaceNodeLimit(t *testing.T) {
	a := newAdmissionTest(2, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	mustSubmit(t, a, charRequest("req-1", "root", "dev/a", 1, 1))
	mustSubmit(t, a, charRequest("req-2", "root", "dev/b", 1, 2))
	denied, err := a.Submit(charRequest("req-3", "root", "dev/c", 1, 3))
	if err != nil {
		t.Fatalf("third submit error = %v", err)
	}
	if denied.Allowed || denied.Reason != impl.ReasonNodeLimit {
		t.Fatalf("third decision = %+v, want node limit", denied)
	}
	if err := a.DeleteNode("dev/a"); err != nil {
		t.Fatalf("DeleteNode failed: %v", err)
	}
	mustSubmit(t, a, charRequest("req-4", "root", "dev/c", 1, 3))
	if nodes := a.Nodes(); len(nodes) != 2 {
		t.Fatalf("nodes = %+v, want two", nodes)
	}
	info, _ := a.Namespace("root")
	if info.Nodes != 2 {
		t.Fatalf("namespace nodes = %d, want 2", info.Nodes)
	}
}

func TestRequestIdempotencyAcrossWhitelistChanges(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	original := mustSubmit(t, a, charRequest("req-1", "root", "dev/a", 1, 1))
	if gen := mustWhitelist(t, a); gen != 2 {
		t.Fatalf("whitelist generation = %d, want 2", gen)
	}
	repeated, err := a.Submit(charRequest("req-1", "root", "dev/a", 1, 1))
	if err != nil {
		t.Fatalf("repeat submit error = %v", err)
	}
	if !reflect.DeepEqual(repeated, original) {
		t.Fatalf("repeated decision = %+v, want original %+v", repeated, original)
	}
	stats := a.Stats()
	if stats.Requests != 1 || stats.Allowed != 1 || stats.Denied != 0 {
		t.Fatalf("stats after repeat = %+v, want one request", stats)
	}
	fresh, err := a.Submit(charRequest("req-2", "root", "dev/b", 1, 2))
	if err != nil {
		t.Fatalf("new submit error = %v", err)
	}
	if fresh.Allowed || fresh.Reason != impl.ReasonNotWhitelisted || fresh.WhitelistGeneration != 2 {
		t.Fatalf("fresh decision = %+v, want not whitelisted at generation 2", fresh)
	}
}

func TestBatchTooLargeAndAtomicValidation(t *testing.T) {
	a := newAdmissionTest(8, 2)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	three := []impl.CreateRequest{
		charRequest("req-1", "root", "dev/a", 1, 1),
		charRequest("req-2", "root", "dev/b", 1, 2),
		charRequest("req-3", "root", "dev/c", 1, 3),
	}
	if _, err := a.SubmitBatch(three); !errors.Is(err, impl.ErrBatchTooLarge) {
		t.Fatalf("oversized batch error = %v, want ErrBatchTooLarge", err)
	}
	broken := []impl.CreateRequest{charRequest("req-1", "root", "dev/a", 1, 1), {RequestID: "", Namespace: "root", Path: "dev/b", Kind: impl.DeviceChar, Major: 1}}
	if _, err := a.SubmitBatch(broken); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid batch error = %v, want ErrInvalidRequest", err)
	}
	duplicate := []impl.CreateRequest{charRequest("req-1", "root", "dev/a", 1, 1), charRequest("req-1", "root", "dev/b", 1, 2)}
	if _, err := a.SubmitBatch(duplicate); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate batch error = %v, want ErrInvalidRequest", err)
	}
	stats := a.Stats()
	if stats.Requests != 0 || stats.Nodes != 0 {
		t.Fatalf("stats after rejected batches = %+v, want no changes", stats)
	}
}

func TestBatchMixedDecisions(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	mustSubmit(t, a, charRequest("req-0", "root", "dev/a", 1, 1))
	batch := []impl.CreateRequest{
		charRequest("req-1", "root", "dev/b", 1, 2),
		charRequest("req-2", "root", "dev/c", 9, 0),
		charRequest("req-3", "root", "dev/a", 1, 3),
	}
	decisions, err := a.SubmitBatch(batch)
	if err != nil {
		t.Fatalf("SubmitBatch failed: %v", err)
	}
	if len(decisions) != 3 {
		t.Fatalf("decisions = %d, want 3", len(decisions))
	}
	if !decisions[0].Allowed || decisions[0].Seq != 2 {
		t.Fatalf("first batch decision = %+v, want allowed seq 2", decisions[0])
	}
	if decisions[1].Allowed || decisions[1].Reason != impl.ReasonNotWhitelisted {
		t.Fatalf("second batch decision = %+v, want not whitelisted", decisions[1])
	}
	if decisions[2].Allowed || decisions[2].Reason != impl.ReasonPathExists {
		t.Fatalf("third batch decision = %+v, want path exists", decisions[2])
	}
	if nodes := a.Nodes(); len(nodes) != 2 {
		t.Fatalf("nodes = %+v, want two", nodes)
	}
	stats := a.Stats()
	if stats.Requests != 4 || stats.Allowed != 2 || stats.Denied != 2 {
		t.Fatalf("stats = %+v, want four requests two allowed two denied", stats)
	}
}

func TestDisabledNamespace(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}, Disabled: true})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	decision, err := a.Submit(charRequest("req-1", "root", "dev/a", 1, 1))
	if err != nil {
		t.Fatalf("submit error = %v", err)
	}
	if decision.Allowed || decision.Reason != impl.ReasonNamespaceDisabled {
		t.Fatalf("decision = %+v, want namespace disabled", decision)
	}
	if nodes := a.Nodes(); len(nodes) != 0 {
		t.Fatalf("nodes = %+v, want none", nodes)
	}
}

func TestConcurrentSubmitRespectsNodeLimit(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	const workers = 32
	var wg sync.WaitGroup
	decisions := make(chan impl.Decision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			decision, err := a.Submit(charRequest(fmt.Sprintf("req-%02d", i), "root", fmt.Sprintf("dev/%02d", i), 1, 0))
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}(i)
	}
	wg.Wait()
	close(decisions)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent submit error = %v, want nil", err)
	}
	allowed := 0
	limited := 0
	seqs := make(map[int]bool)
	for decision := range decisions {
		if seqs[decision.Seq] {
			t.Fatalf("duplicate decision sequence %d", decision.Seq)
		}
		seqs[decision.Seq] = true
		if decision.Allowed {
			allowed++
			continue
		}
		if decision.Reason != impl.ReasonNodeLimit {
			t.Fatalf("denied decision = %+v, want node limit", decision)
		}
		limited++
	}
	if allowed != 8 || limited != workers-8 {
		t.Fatalf("allowed/limited = %d/%d, want 8/%d", allowed, limited, workers-8)
	}
	if len(seqs) != workers {
		t.Fatalf("unique sequences = %d, want %d", len(seqs), workers)
	}
	if nodes := a.Nodes(); len(nodes) != 8 {
		t.Fatalf("nodes = %d, want 8", len(nodes))
	}
	stats := a.Stats()
	if stats.Requests != workers || stats.Allowed != 8 || stats.Denied != workers-8 {
		t.Fatalf("stats = %+v, want eight allowed and the rest denied", stats)
	}
}

func TestSnapshotRestoreStateAndIdempotency(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustDeclare(t, a, impl.NamespaceSpec{ID: "child", ParentID: "root", Ranges: []impl.DeviceRange{charRange(1, 2, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	allowed := mustSubmit(t, a, charRequest("req-1", "child", "dev/a", 1, 1))
	denied, err := a.Submit(charRequest("req-2", "child", "dev/b", 9, 0))
	if err != nil || denied.Allowed {
		t.Fatalf("setup denial = %+v/%v", denied, err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAdmissionTest(8, 8)
	restored.SetNow(admissionNow.Add(2 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if !reflect.DeepEqual(restored.Nodes(), a.Nodes()) {
		t.Fatalf("restored nodes = %+v, want %+v", restored.Nodes(), a.Nodes())
	}
	root, ok := restored.Namespace("root")
	if !ok || !reflect.DeepEqual(root, mustNamespaceInfo(t, a, "root")) {
		t.Fatalf("restored root = %+v/%v", root, ok)
	}
	repeated, err := restored.Submit(charRequest("req-1", "child", "dev/a", 1, 1))
	if err != nil {
		t.Fatalf("repeat after restore error = %v", err)
	}
	if !reflect.DeepEqual(repeated, allowed) {
		t.Fatalf("repeated decision after restore = %+v, want %+v", repeated, allowed)
	}
	if gen := mustWhitelist(t, restored, charRange(1, 4, 0, 9)); gen != 2 {
		t.Fatalf("restored whitelist generation = %d, want 2", gen)
	}
	if _, err := restored.Submit(charRequest("req-3", "child", "dev/c", 2, 2)); err != nil {
		t.Fatalf("submit after restore update failed: %v", err)
	}
}

func mustNamespaceInfo(t *testing.T, a *impl.DeviceNodeAdmission, id string) impl.NamespaceInfo {
	t.Helper()
	info, ok := a.Namespace(id)
	if !ok {
		t.Fatalf("Namespace(%q) not found", id)
	}
	return info
}

func TestRestoreMalformedAuditAndStats(t *testing.T) {
	a := newAdmissionTest(8, 8)
	mustDeclare(t, a, impl.NamespaceSpec{ID: "root", Ranges: []impl.DeviceRange{charRange(1, 4, 0, 9)}})
	mustWhitelist(t, a, charRange(1, 4, 0, 9))
	mustSubmit(t, a, charRequest("req-1", "root", "dev/a", 1, 1))
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if nodes := a.Nodes(); len(nodes) != 1 {
		t.Fatalf("nodes after failed restore = %+v, want one", nodes)
	}
	events := a.AuditLog()
	if len(events) != 3 {
		t.Fatalf("audit events = %d, want 3", len(events))
	}
	want := []string{"declare", "whitelist", "admit"}
	for i, event := range events {
		if event.Seq != i+1 || event.Action != want[i] {
			t.Fatalf("event %d = %+v, want seq %d action %q", i, event, i+1, want[i])
		}
		if !event.At.Equal(admissionNow) {
			t.Fatalf("event %d time = %v, want %v", i, event.At, admissionNow)
		}
	}
	stats := a.Stats()
	if stats.Namespaces != 1 || stats.Nodes != 1 || stats.Requests != 1 || stats.Allowed != 1 || stats.Denied != 0 || stats.Whitelist != 1 || stats.AuditEvents != 3 {
		t.Fatalf("stats = %+v", stats)
	}
}
