package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-06"
)

func newPolicy(t *testing.T, local string, maxDepth int) *impl.KerberosTransitedPolicy {
	t.Helper()
	p, err := impl.NewKerberosTransitedPolicy(impl.TransitConfig{LocalRealm: local, MaxDepth: maxDepth})
	if err != nil {
		t.Fatalf("NewKerberosTransitedPolicy(%q, %d) failed: %v", local, maxDepth, err)
	}
	return p
}

func TestNewValidatesConfigAndStartsAtVersionOne(t *testing.T) {
	if _, err := impl.NewKerberosTransitedPolicy(impl.TransitConfig{LocalRealm: " ", MaxDepth: 2}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank local realm error = %v, want ErrInvalidRequest", err)
	}
	if _, err := impl.NewKerberosTransitedPolicy(impl.TransitConfig{LocalRealm: "A", MaxDepth: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero depth error = %v, want ErrInvalidRequest", err)
	}
	p := newPolicy(t, "A", 2)
	if p.Config().LocalRealm != "A" || p.Config().MaxDepth != 2 {
		t.Fatalf("Config = %+v, want realm A and depth 2", p.Config())
	}
	if p.Version() != 1 {
		t.Fatalf("initial Version = %d, want 1", p.Version())
	}
}

func TestTrustedRealmAddRemoveAndIdempotence(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank realm error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("repeated AddTrustedRealm(B) failed: %v", err)
	}
	if p.Version() != 2 {
		t.Fatalf("version after one add = %d, want 2", p.Version())
	}
	if err := p.RemoveTrustedRealm("C"); !errors.Is(err, impl.ErrRealmNotTrusted) {
		t.Fatalf("remove unknown realm error = %v, want ErrRealmNotTrusted", err)
	}
	if err := p.RemoveTrustedRealm("B"); err != nil {
		t.Fatalf("RemoveTrustedRealm(B) failed: %v", err)
	}
	if p.Version() != 3 {
		t.Fatalf("version after removal = %d, want 3", p.Version())
	}
	if stats := p.Stats(); stats.TrustedRealms != 0 || stats.Version != 3 {
		t.Fatalf("stats after removal = %+v, want no trusted realms and version 3", stats)
	}
}

func TestRealmAliasValidationAndConflicts(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddRealmAlias("", "B"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank alias error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddRealmAlias("B", "B"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self alias error = %v, want ErrInvalidRequest", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "B"); err != nil {
		t.Fatalf("AddRealmAlias failed: %v", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "B"); err != nil {
		t.Fatalf("repeated AddRealmAlias failed: %v", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "C"); !errors.Is(err, impl.ErrAliasConflict) {
		t.Fatalf("conflicting alias error = %v, want ErrAliasConflict", err)
	}
	if stats := p.Stats(); stats.AliasGroups != 1 {
		t.Fatalf("alias groups = %d, want 1", stats.AliasGroups)
	}
}

func TestSameRealmTicketAllowedWithoutTransitedPath(t *testing.T) {
	p := newPolicy(t, "A", 2)
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "A", ServiceRealm: "A"})
	if err != nil {
		t.Fatalf("Evaluate same realm failed: %v", err)
	}
	if !decision.Allowed || decision.Reason != impl.ReasonTransitAllowed {
		t.Fatalf("decision = %+v, want an allowed same-realm decision", decision)
	}
	if decision.Depth != 0 || len(decision.Path) != 0 {
		t.Fatalf("decision depth/path = %d/%v, want 0/empty", decision.Depth, decision.Path)
	}
	if decision.Version != 1 {
		t.Fatalf("decision version = %d, want 1", decision.Version)
	}
	if err := p.Confirm(decision); err != nil {
		t.Fatalf("Confirm of a fresh allowed decision failed: %v", err)
	}
}

func TestCrossRealmTicketChecksEveryHop(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("Evaluate trusted path failed: %v", err)
	}
	if !decision.Allowed || decision.Depth != 1 || decision.Reason != impl.ReasonTransitAllowed {
		t.Fatalf("decision = %+v, want allowed depth 1", decision)
	}
	if len(decision.Path) != 1 || decision.Path[0] != "B" {
		t.Fatalf("normalized path = %v, want [B]", decision.Path)
	}
	untrusted, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B", "Z"}})
	if err != nil {
		t.Fatalf("Evaluate untrusted path failed: %v", err)
	}
	if untrusted.Allowed || untrusted.Reason != impl.ReasonUntrustedRealm {
		t.Fatalf("untrusted decision = %+v, want rejection with %q", untrusted, impl.ReasonUntrustedRealm)
	}
	foreign, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "C", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("Evaluate foreign service failed: %v", err)
	}
	if foreign.Allowed || foreign.Reason != impl.ReasonForeignService {
		t.Fatalf("foreign decision = %+v, want rejection with %q", foreign, impl.ReasonForeignService)
	}
}

func TestDepthLimitRejectsOverlongPath(t *testing.T) {
	p := newPolicy(t, "A", 2)
	for _, realm := range []string{"B", "C", "D"} {
		if err := p.AddTrustedRealm(realm); err != nil {
			t.Fatalf("AddTrustedRealm(%q) failed: %v", realm, err)
		}
	}
	deep, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B", "C", "D"}})
	if err != nil {
		t.Fatalf("Evaluate deep path failed: %v", err)
	}
	if deep.Allowed || deep.Reason != impl.ReasonDepthExceeded {
		t.Fatalf("deep decision = %+v, want rejection with %q", deep, impl.ReasonDepthExceeded)
	}
	if deep.Depth != 3 {
		t.Fatalf("deep decision depth = %d, want 3", deep.Depth)
	}
	exact, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B", "C"}})
	if err != nil {
		t.Fatalf("Evaluate exact-depth path failed: %v", err)
	}
	if !exact.Allowed || exact.Depth != 2 {
		t.Fatalf("exact-depth decision = %+v, want allowed depth 2", exact)
	}
}

func TestSetMaxDepthValidation(t *testing.T) {
	p := newPolicy(t, "A", 2)
	if err := p.SetMaxDepth(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero max depth error = %v, want ErrInvalidRequest", err)
	}
	if err := p.SetMaxDepth(4); err != nil {
		t.Fatalf("SetMaxDepth(4) failed: %v", err)
	}
	if p.Config().MaxDepth != 4 {
		t.Fatalf("max depth = %d, want 4", p.Config().MaxDepth)
	}
	if p.Version() != 2 {
		t.Fatalf("version after depth change = %d, want 2", p.Version())
	}
}

func TestDecisionBoundToConfigurationVersion(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if !decision.Allowed || decision.Version != 2 {
		t.Fatalf("decision = %+v, want an allowed version-2 decision", decision)
	}
	if err := p.AddTrustedRealm("C"); err != nil {
		t.Fatalf("AddTrustedRealm(C) failed: %v", err)
	}
	if err := p.Confirm(decision); !errors.Is(err, impl.ErrStaleDecision) {
		t.Fatalf("Confirm after configuration change error = %v, want ErrStaleDecision", err)
	}
	fresh, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("fresh Evaluate failed: %v", err)
	}
	if fresh.Version != 3 {
		t.Fatalf("fresh decision version = %d, want 3", fresh.Version)
	}
	if err := p.Confirm(fresh); err != nil {
		t.Fatalf("Confirm of a fresh decision failed: %v", err)
	}
}

func TestConfirmRejectsDeniedDecision(t *testing.T) {
	p := newPolicy(t, "A", 2)
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("Evaluate failed: %v", err)
	}
	if decision.Allowed {
		t.Fatalf("decision = %+v, want a rejection", decision)
	}
	if err := p.Confirm(decision); !errors.Is(err, impl.ErrDecisionRejected) {
		t.Fatalf("Confirm denied decision error = %v, want ErrDecisionRejected", err)
	}
}

func TestAliasesNormalizeTrustMatching(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "B"); err != nil {
		t.Fatalf("AddRealmAlias failed: %v", err)
	}
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B-ALIAS", ServiceRealm: "A", Transited: []string{"B-ALIAS"}})
	if err != nil {
		t.Fatalf("Evaluate alias path failed: %v", err)
	}
	if !decision.Allowed || decision.Depth != 1 {
		t.Fatalf("alias decision = %+v, want allowed depth 1", decision)
	}
}

func TestStatsTrackEvaluationCounts(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if _, err := p.Evaluate(impl.TransitRequest{ClientRealm: "A", ServiceRealm: "A"}); err != nil {
		t.Fatalf("same-realm Evaluate failed: %v", err)
	}
	if _, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}}); err != nil {
		t.Fatalf("trusted Evaluate failed: %v", err)
	}
	if _, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"Z"}}); err != nil {
		t.Fatalf("untrusted Evaluate failed: %v", err)
	}
	stats := p.Stats()
	if stats.Evaluations != 3 || stats.Allowed != 2 || stats.Rejected != 1 {
		t.Fatalf("evaluation stats = %+v, want 3/2/1", stats)
	}
	if stats.TrustedRealms != 1 || stats.Version != 2 {
		t.Fatalf("configuration stats = %+v, want one trusted realm and version 2", stats)
	}
}

func TestSnapshotRestorePreservesPolicy(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "B"); err != nil {
		t.Fatalf("AddRealmAlias failed: %v", err)
	}
	request := impl.TransitRequest{ClientRealm: "B-ALIAS", ServiceRealm: "A", Transited: []string{"B-ALIAS"}}
	if _, err := p.Evaluate(request); err != nil {
		t.Fatalf("Evaluate before snapshot failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPolicy(t, "X", 1)
	if err := restored.AddTrustedRealm("Y"); err != nil {
		t.Fatalf("pre-restore AddTrustedRealm failed: %v", err)
	}
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().LocalRealm != "A" || restored.Config().MaxDepth != 3 {
		t.Fatalf("restored config = %+v, want realm A and depth 3", restored.Config())
	}
	if restored.Version() != p.Version() {
		t.Fatalf("restored version = %d, want %d", restored.Version(), p.Version())
	}
	decision, err := restored.Evaluate(request)
	if err != nil {
		t.Fatalf("Evaluate after restore failed: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("restored decision = %+v, want allowed", decision)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
}

func TestRestoreRejectsMalformedPayloadAndKeepsState(t *testing.T) {
	p := newPolicy(t, "A", 2)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore([]byte("not-a-policy-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}})
	if err != nil {
		t.Fatalf("Evaluate after bad restore failed: %v", err)
	}
	if !decision.Allowed || decision.Version != 2 {
		t.Fatalf("decision after bad restore = %+v, want allowed version 2", decision)
	}
	if err := p.Confirm(decision); err != nil {
		t.Fatalf("Confirm after bad restore failed: %v", err)
	}
}

func TestConcurrentEvaluateWithConfigurationChanges(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	const workers = 24
	var wg sync.WaitGroup
	failures := make(chan error, workers+4)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			request := impl.TransitRequest{ClientRealm: "A", ServiceRealm: "A"}
			if index%2 == 1 {
				request = impl.TransitRequest{ClientRealm: "B", ServiceRealm: "A", Transited: []string{"B"}}
			}
			decision, err := p.Evaluate(request)
			if err != nil {
				failures <- err
				return
			}
			if !decision.Allowed {
				failures <- fmt.Errorf("decision rejected: %+v", decision)
			}
		}(i)
	}
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := p.AddTrustedRealm("C"); err != nil {
				failures <- err
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent operation failed: %v", err)
	}
	stats := p.Stats()
	if stats.Evaluations != workers || stats.Allowed != workers {
		t.Fatalf("stats after concurrency = %+v, want %d evaluations and %d allowed", stats, workers, workers)
	}
}

func TestAliasTrustRemovalWithdrawsCoverage(t *testing.T) {
	p := newPolicy(t, "A", 3)
	if err := p.AddTrustedRealm("B"); err != nil {
		t.Fatalf("AddTrustedRealm(B) failed: %v", err)
	}
	if err := p.AddRealmAlias("B-ALIAS", "B"); err != nil {
		t.Fatalf("AddRealmAlias failed: %v", err)
	}
	decision, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B-ALIAS", ServiceRealm: "A", Transited: []string{"B-ALIAS"}})
	if err != nil {
		t.Fatalf("Evaluate before removal failed: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("decision before removal = %+v, want allowed", decision)
	}
	if err := p.RemoveTrustedRealm("B"); err != nil {
		t.Fatalf("RemoveTrustedRealm(B) failed: %v", err)
	}
	after, err := p.Evaluate(impl.TransitRequest{ClientRealm: "B-ALIAS", ServiceRealm: "A", Transited: []string{"B-ALIAS"}})
	if err != nil {
		t.Fatalf("Evaluate after removal failed: %v", err)
	}
	if after.Allowed || after.Reason != impl.ReasonUntrustedRealm {
		t.Fatalf("decision after removal = %+v, want rejection with %q", after, impl.ReasonUntrustedRealm)
	}
}
