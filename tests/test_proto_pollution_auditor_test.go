package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-vuln-02"
)

func mustSanitizer(t *testing.T, a *impl.ProtoPollutionAuditor, s impl.Sanitizer) {
	t.Helper()
	if err := a.RegisterSanitizer(s); err != nil {
		t.Fatalf("RegisterSanitizer(%+v) failed: %v", s, err)
	}
}

func TestConfigAndInitialGeneration(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{MaxPathDepth: 4, MaxKeysPerRequest: 3, MaxSanitizers: 2})
	cfg := a.Config()
	if cfg.MaxPathDepth != 4 || cfg.MaxKeysPerRequest != 3 || cfg.MaxSanitizers != 2 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
	if a.Generation() != 0 {
		t.Fatalf("initial generation = %d, want 0", a.Generation())
	}
	if stats := a.Stats(); stats != (impl.AuditStats{}) {
		t.Fatalf("initial stats = %+v, want zero value", stats)
	}
	if generation := a.AdvancePolicy(); generation != 1 {
		t.Fatalf("AdvancePolicy = %d, want 1", generation)
	}
	if a.Generation() != 1 {
		t.Fatalf("Generation = %d, want 1", a.Generation())
	}
}

func TestRegisterSanitizerValidatesCoverage(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	if err := a.RegisterSanitizer(impl.Sanitizer{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank sanitizer error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterSanitizer(impl.Sanitizer{ID: "s1", Source: "src", Keys: []string{"__proto__"}, Depth: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank sink error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterSanitizer(impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Depth: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty key list error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterSanitizer(impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{""}, Depth: 1}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterSanitizer(impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero depth error = %v, want ErrInvalidRequest", err)
	}
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	if err := a.RegisterSanitizer(impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"constructor"}, Depth: 2}); !errors.Is(err, impl.ErrSanitizerExists) {
		t.Fatalf("duplicate sanitizer error = %v, want ErrSanitizerExists", err)
	}
	if stats := a.Stats(); stats.Sanitizers != 1 {
		t.Fatalf("sanitizers = %d, want 1", stats.Sanitizers)
	}
}

func TestRemoveSanitizer(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	if err := a.RemoveSanitizer("ghost"); !errors.Is(err, impl.ErrSanitizerUnknown) {
		t.Fatalf("unknown sanitizer error = %v, want ErrSanitizerUnknown", err)
	}
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	if err := a.RemoveSanitizer("s1"); err != nil {
		t.Fatalf("RemoveSanitizer failed: %v", err)
	}
	if stats := a.Stats(); stats.Sanitizers != 0 {
		t.Fatalf("sanitizers = %d, want 0", stats.Sanitizers)
	}
}

func TestAuditCleanPathsPass(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	result, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"user.name", "settings.theme"}})
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if !result.Allowed || result.RequestID != "r1" || result.Generation != 0 {
		t.Fatalf("result = %+v, want an allowed generation 0 conclusion", result)
	}
	stored, ok := a.Result("r1")
	if !ok || !reflect.DeepEqual(stored, result) {
		t.Fatalf("Result = %+v/%v, want %+v", stored, ok, result)
	}
	if stats := a.Stats(); stats.Requests != 1 || stats.Allowed != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one allowed request", stats)
	}
}

func TestAuditProtoKeyWithoutSanitizerIsPolluted(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	result, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a.__proto__.x"}})
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if result.Allowed {
		t.Fatalf("result = %+v, want a pollution conclusion", result)
	}
	if !reflect.DeepEqual(result.Path, []string{"a", "__proto__", "x"}) {
		t.Fatalf("path = %v, want the normalized key path", result.Path)
	}
	if result.Reason != "proto pollution" {
		t.Fatalf("reason = %q, want proto pollution", result.Reason)
	}
	if stats := a.Stats(); stats.Requests != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejected request", stats)
	}
}

func TestSanitizerCoversFirstLevelProtoKey(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	result, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"__proto__.x"}})
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if !result.Allowed {
		t.Fatalf("result = %+v, want the covered key to pass", result)
	}
}

func TestSanitizerIsBoundToSourceAndSink(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	result, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "other", Sink: "dst", Paths: []string{"__proto__.x"}})
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if result.Allowed {
		t.Fatalf("result = %+v, want rejection for a non-matching source", result)
	}
}

func TestSanitizerDepthCoversSecondLevelProtoKey(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 2})
	result, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a.__proto__"}})
	if err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	if !result.Allowed {
		t.Fatalf("result = %+v, want a depth two sanitizer to cover the second segment", result)
	}
}

func TestAuditRejectsPathDepthOverLimit(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{MaxPathDepth: 2})
	if _, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a.b.c"}}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("deep path error = %v, want ErrLimitExceeded", err)
	}
	if stats := a.Stats(); stats.Requests != 0 {
		t.Fatalf("requests = %d, want none for a rejected request", stats.Requests)
	}
	if _, ok := a.Result("r1"); ok {
		t.Fatal("rejected request left a stored conclusion")
	}
}

func TestAuditRejectsTooManyKeys(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{MaxKeysPerRequest: 1})
	if _, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a", "b"}}); !errors.Is(err, impl.ErrLimitExceeded) {
		t.Fatalf("too many keys error = %v, want ErrLimitExceeded", err)
	}
}

func TestAuditIsIdempotentPerRequestID(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	req := impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"user.name"}}
	first, err := a.Audit(req)
	if err != nil {
		t.Fatalf("first Audit failed: %v", err)
	}
	second, err := a.Audit(req)
	if err != nil {
		t.Fatalf("second Audit failed: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("second result = %+v, want %+v", second, first)
	}
	if stats := a.Stats(); stats.Requests != 1 {
		t.Fatalf("requests = %d, want 1 after an identical resubmission", stats.Requests)
	}
	conflict := impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"other.path"}}
	if _, err := a.Audit(conflict); !errors.Is(err, impl.ErrRequestConflict) {
		t.Fatalf("conflicting resubmission error = %v, want ErrRequestConflict", err)
	}
}

func TestGenerationInvalidatesOldConclusions(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	old, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a.__proto__"}})
	if err != nil {
		t.Fatalf("first Audit failed: %v", err)
	}
	if old.Generation != 0 || old.Allowed {
		t.Fatalf("first result = %+v, want a rejected generation 0 conclusion", old)
	}
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 2})
	if _, ok := a.Result("r1"); ok {
		t.Fatal("Result returned a conclusion from the retired generation")
	}
	if generation := a.AdvancePolicy(); generation != 2 {
		t.Fatalf("AdvancePolicy = %d, want 2", generation)
	}
	fresh, err := a.Audit(impl.MergeRequest{RequestID: "r2", Source: "src", Sink: "dst", Paths: []string{"a.__proto__"}})
	if err != nil {
		t.Fatalf("second Audit failed: %v", err)
	}
	if !fresh.Allowed || fresh.Generation != 2 {
		t.Fatalf("second result = %+v, want an allowed generation 2 conclusion", fresh)
	}
	if stored, ok := a.Result("r2"); !ok || !reflect.DeepEqual(stored, fresh) {
		t.Fatalf("Result(r2) = %+v/%v, want %+v", stored, ok, fresh)
	}
}

func TestConcurrentAuditSeesWholeSanitizerSet(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.AuditResult, workers)
	errs := make(chan error, workers)
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.RemoveSanitizer("s1")
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			result, err := a.Audit(impl.MergeRequest{RequestID: fmt.Sprintf("r%d", i), Source: "src", Sink: "dst", Paths: []string{"__proto__.x"}})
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
		t.Fatalf("concurrent audit error = %v, want nil", err)
	}
	for result := range results {
		switch result.Generation {
		case 1:
			if !result.Allowed {
				t.Fatalf("generation 1 result = %+v, want the covered key to pass", result)
			}
		case 2:
			if result.Allowed {
				t.Fatalf("generation 2 result = %+v, want rejection after sanitizer removal", result)
			}
		default:
			t.Fatalf("result generation = %d, want 1 or 2", result.Generation)
		}
	}
	if a.Generation() != 2 {
		t.Fatalf("final generation = %d, want 2", a.Generation())
	}
}

func TestSnapshotRestorePreservesAuditState(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{MaxPathDepth: 4})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 2})
	if _, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"a.__proto__"}}); err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewProtoPollutionAuditor(impl.AuditConfig{MaxPathDepth: 4})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if stored, ok := restored.Result("r1"); !ok || !stored.Allowed {
		t.Fatalf("Result after restore = %+v/%v, want the allowed conclusion", stored, ok)
	}
	if restored.Generation() != 1 {
		t.Fatalf("restored generation = %d, want 1", restored.Generation())
	}
	if generation := restored.AdvancePolicy(); generation != 2 {
		t.Fatalf("AdvancePolicy after restore = %d, want 2", generation)
	}
	if _, ok := restored.Result("r1"); ok {
		t.Fatal("Result kept a conclusion after the generation advanced")
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	a := impl.NewProtoPollutionAuditor(impl.AuditConfig{})
	mustSanitizer(t, a, impl.Sanitizer{ID: "s1", Source: "src", Sink: "dst", Keys: []string{"__proto__"}, Depth: 1})
	if _, err := a.Audit(impl.MergeRequest{RequestID: "r1", Source: "src", Sink: "dst", Paths: []string{"user.name"}}); err != nil {
		t.Fatalf("Audit failed: %v", err)
	}
	before := a.Stats()
	if err := a.Restore([]byte("not-an-audit-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if stored, ok := a.Result("r1"); !ok || !stored.Allowed {
		t.Fatalf("Result after bad restore = %+v/%v, want the stored conclusion", stored, ok)
	}
	if a.Generation() != 1 {
		t.Fatalf("generation after bad restore = %d, want 1", a.Generation())
	}
}
