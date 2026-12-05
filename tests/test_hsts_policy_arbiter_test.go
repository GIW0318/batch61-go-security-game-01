package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-net-08"
)

var hstsNow = time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)

func newHsts(preloadMaxAge int64) *impl.HstsPolicyArbiter {
	a := impl.NewHstsPolicyArbiter(impl.HstsConfig{PreloadMaxAgeSeconds: preloadMaxAge})
	a.SetNow(hstsNow)
	return a
}

func policyHeader(maxAge int64, includeSubDomains, preloadToken bool) impl.PolicyHeader {
	return impl.PolicyHeader{
		MaxAgeSeconds:     maxAge,
		IncludeSubDomains: includeSubDomains,
		PreloadToken:      preloadToken,
	}
}

func mustApply(t *testing.T, a *impl.HstsPolicyArbiter, host string, header impl.PolicyHeader, expectedGeneration int) impl.PolicyDecision {
	t.Helper()
	decision, err := a.Apply(host, header, expectedGeneration)
	if err != nil {
		t.Fatalf("Apply(%q, generation %d) failed: %v", host, expectedGeneration, err)
	}
	return decision
}

func TestApplyValidatesAndNormalizes(t *testing.T) {
	a := newHsts(31536000)
	if _, err := a.Apply(" ", policyHeader(60, false, false), 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Apply("example.com", policyHeader(-1, false, false), 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative lifetime error = %v, want ErrInvalidRequest", err)
	}
	decision := mustApply(t, a, "Example.COM.", policyHeader(60, false, false), 0)
	if !decision.Applied {
		t.Fatalf("apply decision = %+v, want applied", decision)
	}
	if _, ok := a.Lookup("example.com"); !ok {
		t.Fatal("Lookup missed the normalized host")
	}
}

func TestApplyCreatesPolicy(t *testing.T) {
	a := newHsts(31536000)
	decision := mustApply(t, a, "example.com", policyHeader(3600, true, false), 0)
	if !decision.Applied || decision.Generation != 1 {
		t.Fatalf("decision = %+v, want applied generation 1", decision)
	}
	policy, ok := a.Lookup("example.com")
	if !ok {
		t.Fatal("Lookup missed the new policy")
	}
	if policy.MaxAgeSeconds != 3600 || !policy.IncludeSubDomains || policy.Preloaded {
		t.Fatalf("policy = %+v, want 3600 seconds with subdomains", policy)
	}
	if policy.Generation != 1 || !policy.UpdatedAt.Equal(hstsNow) {
		t.Fatalf("policy metadata = %+v, want generation 1 at %v", policy, hstsNow)
	}
	if !policy.ExpiresAt.Equal(hstsNow.Add(3600 * time.Second)) {
		t.Fatalf("policy expiry = %v, want %v", policy.ExpiresAt, hstsNow.Add(3600*time.Second))
	}
}

func TestApplyGenerationGuard(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(3600, false, false), 0)
	if _, err := a.Apply("example.com", policyHeader(7200, false, false), 0); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale generation error = %v, want ErrStaleGeneration", err)
	}
	policy, ok := a.Lookup("example.com")
	if !ok || policy.Generation != 1 || policy.MaxAgeSeconds != 3600 {
		t.Fatalf("policy after stale write = %+v/%v, want unchanged generation 1", policy, ok)
	}
	decision := mustApply(t, a, "example.com", policyHeader(7200, false, false), 1)
	if decision.Generation != 2 {
		t.Fatalf("updated generation = %d, want 2", decision.Generation)
	}
	policy, ok = a.Lookup("example.com")
	if !ok || policy.MaxAgeSeconds != 7200 {
		t.Fatalf("policy after update = %+v/%v, want 7200 seconds", policy, ok)
	}
	if !policy.ExpiresAt.Equal(hstsNow.Add(7200 * time.Second)) {
		t.Fatalf("updated expiry = %v, want %v", policy.ExpiresAt, hstsNow.Add(7200*time.Second))
	}
}

func TestExpireRemovesExpired(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(60, false, false), 0)
	a.SetNow(hstsNow.Add(61 * time.Second))
	if _, ok := a.Lookup("example.com"); ok {
		t.Fatal("expired policy is still returned by Lookup")
	}
	before := a.Stats()
	if before.Hosts != 1 || before.Active != 0 || before.Expired != 1 {
		t.Fatalf("stats before expiry cleanup = %+v, want one expired record", before)
	}
	if removed := a.Expire(); removed != 1 {
		t.Fatalf("Expire removed %d records, want 1", removed)
	}
	after := a.Stats()
	if after.Hosts != 0 || after.Expired != 0 {
		t.Fatalf("stats after expiry cleanup = %+v, want empty", after)
	}
}

func TestEffectiveInheritsSubdomains(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(3600, true, false), 0)
	policy, ok := a.Effective("a.b.example.com")
	if !ok {
		t.Fatal("Effective missed the inherited policy")
	}
	if policy.Host != "example.com" || policy.MaxAgeSeconds != 3600 {
		t.Fatalf("effective policy = %+v, want the parent example.com", policy)
	}
	if _, ok := a.Effective("example.org"); ok {
		t.Fatal("Effective returned a policy for an unrelated host")
	}
}

func TestEffectiveWithoutIncludeSubdomains(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(3600, false, false), 0)
	if _, ok := a.Effective("a.example.com"); ok {
		t.Fatal("Effective inherited a policy without the subdomain mark")
	}
	if _, ok := a.Effective("example.com"); !ok {
		t.Fatal("Effective missed the exact host policy")
	}
}

func TestPreloadRegistration(t *testing.T) {
	a := newHsts(31536000)
	if err := a.Preload("pre.example"); err != nil {
		t.Fatalf("Preload failed: %v", err)
	}
	policy, ok := a.Lookup("pre.example")
	if !ok {
		t.Fatal("Lookup missed the preloaded host")
	}
	if !policy.Preloaded || !policy.IncludeSubDomains {
		t.Fatalf("preload policy = %+v, want preloaded with subdomains", policy)
	}
	if policy.MaxAgeSeconds != 31536000 {
		t.Fatalf("preload lifetime = %d, want 31536000", policy.MaxAgeSeconds)
	}
	if !policy.ExpiresAt.Equal(hstsNow.Add(31536000 * time.Second)) {
		t.Fatalf("preload expiry = %v, want %v", policy.ExpiresAt, hstsNow.Add(31536000*time.Second))
	}
	if err := a.Preload("pre.example"); err != nil {
		t.Fatalf("repeated Preload failed: %v", err)
	}
	stats := a.Stats()
	if stats.Preloaded != 1 || stats.Hosts != 1 {
		t.Fatalf("stats after preload = %+v, want one preloaded host", stats)
	}
}

func TestClearOrdinaryHost(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(60, false, false), 0)
	if err := a.Clear("example.com", 1); err != nil {
		t.Fatalf("Clear failed: %v", err)
	}
	if _, ok := a.Lookup("example.com"); ok {
		t.Fatal("cleared policy is still returned")
	}
	if err := a.Clear("example.com", 1); !errors.Is(err, impl.ErrPolicyNotFound) {
		t.Fatalf("second clear error = %v, want ErrPolicyNotFound", err)
	}
}

func TestHostsListing(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "b.example", policyHeader(60, false, false), 0)
	mustApply(t, a, "a.example", policyHeader(60, false, false), 0)
	if err := a.Preload("p.example"); err != nil {
		t.Fatalf("Preload failed: %v", err)
	}
	hosts := a.Hosts()
	want := []string{"a.example", "b.example", "p.example"}
	if len(hosts) != len(want) {
		t.Fatalf("Hosts = %v, want %v", hosts, want)
	}
	for i := range want {
		if hosts[i] != want[i] {
			t.Fatalf("Hosts[%d] = %q, want %q", i, hosts[i], want[i])
		}
	}
}

func TestConcurrentApplySingleWinner(t *testing.T) {
	a := newHsts(31536000)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := a.Apply("example.com", policyHeader(int64(60+i), true, false), 0)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	winners := 0
	for err := range errs {
		if err == nil {
			winners++
			continue
		}
		if !errors.Is(err, impl.ErrStaleGeneration) {
			t.Fatalf("concurrent apply error = %v, want ErrStaleGeneration", err)
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent apply winners = %d, want 1", winners)
	}
	policy, ok := a.Lookup("example.com")
	if !ok || policy.Generation != 1 {
		t.Fatalf("policy after concurrent apply = %+v/%v, want generation 1", policy, ok)
	}
	if policy.MaxAgeSeconds < 60 || policy.MaxAgeSeconds >= 60+workers {
		t.Fatalf("policy max age = %d, want one of the concurrent inputs", policy.MaxAgeSeconds)
	}
}

func TestPreloadTokenInHeader(t *testing.T) {
	a := newHsts(31536000)
	decision := mustApply(t, a, "token.example", policyHeader(600, false, true), 0)
	if !decision.Applied {
		t.Fatalf("preload token apply decision = %+v, want applied", decision)
	}
	policy, ok := a.Lookup("token.example")
	if !ok || !policy.Preloaded {
		t.Fatalf("policy = %+v/%v, want the preload mark preserved", policy, ok)
	}
}

func TestSnapshotRestorePreservesPolicies(t *testing.T) {
	a := newHsts(1000)
	mustApply(t, a, "example.com", policyHeader(3600, true, false), 0)
	mustApply(t, a, "sub.example.com", policyHeader(60, false, false), 0)
	if err := a.Preload("pre.example"); err != nil {
		t.Fatalf("Preload failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewHstsPolicyArbiter(impl.HstsConfig{PreloadMaxAgeSeconds: 5})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	parent, ok := restored.Lookup("example.com")
	if !ok || parent.MaxAgeSeconds != 3600 || !parent.IncludeSubDomains {
		t.Fatalf("restored parent = %+v/%v, want the original policy", parent, ok)
	}
	if child, ok := restored.Lookup("sub.example.com"); !ok || child.MaxAgeSeconds != 60 {
		t.Fatalf("restored child = %+v/%v, want the original policy", child, ok)
	}
	if pre, ok := restored.Lookup("pre.example"); !ok || !pre.Preloaded {
		t.Fatalf("restored preload = %+v/%v, want the preload mark", pre, ok)
	}
	if inherited, ok := restored.Effective("x.example.com"); !ok || inherited.Host != "example.com" {
		t.Fatalf("restored inheritance = %+v/%v, want example.com", inherited, ok)
	}
	if len(restored.Hosts()) != 3 {
		t.Fatalf("restored hosts = %v, want three records", restored.Hosts())
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newHsts(31536000)
	mustApply(t, a, "example.com", policyHeader(60, false, false), 0)
	before := a.Stats()
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := a.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if _, ok := a.Lookup("example.com"); !ok {
		t.Fatal("bad restore removed the existing policy")
	}
}

func TestStatsCounters(t *testing.T) {
	a := newHsts(1000)
	mustApply(t, a, "short.example", policyHeader(60, false, false), 0)
	mustApply(t, a, "long.example", policyHeader(3600, false, false), 0)
	if err := a.Preload("pre.example"); err != nil {
		t.Fatalf("Preload failed: %v", err)
	}
	a.SetNow(hstsNow.Add(61 * time.Second))
	stats := a.Stats()
	if stats.Hosts != 3 || stats.Preloaded != 1 {
		t.Fatalf("stats = %+v, want three records and one preload", stats)
	}
	if stats.Active != 2 || stats.Expired != 1 {
		t.Fatalf("active/expired = %d/%d, want 2/1", stats.Active, stats.Expired)
	}
	if removed := a.Expire(); removed != 1 {
		t.Fatalf("Expire removed %d records, want 1", removed)
	}
	if after := a.Stats(); after.Hosts != 2 || after.Expired != 0 {
		t.Fatalf("stats after cleanup = %+v, want two live records", after)
	}
}

func TestConfigAndClock(t *testing.T) {
	a := impl.NewHstsPolicyArbiter(impl.HstsConfig{PreloadMaxAgeSeconds: 7200})
	if a.Config().PreloadMaxAgeSeconds != 7200 {
		t.Fatalf("Config = %+v, want preload lifetime 7200", a.Config())
	}
	late := hstsNow.Add(2 * time.Hour)
	a.SetNow(late)
	if err := a.Preload("pre.example"); err != nil {
		t.Fatalf("Preload failed: %v", err)
	}
	policy, ok := a.Lookup("pre.example")
	if !ok {
		t.Fatal("Lookup missed the preloaded host")
	}
	if !policy.UpdatedAt.Equal(late) || !policy.ExpiresAt.Equal(late.Add(7200*time.Second)) {
		t.Fatalf("preload times = %v/%v, want %v/%v", policy.UpdatedAt, policy.ExpiresAt, late, late.Add(7200*time.Second))
	}
}
