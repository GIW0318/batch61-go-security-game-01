package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-13"
)

var uefiBase = time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)

func newEnrolledStore(t *testing.T, max int) *impl.UefiKeyEnrollment {
	t.Helper()
	s := impl.NewUefiKeyEnrollment(impl.UefiConfig{MaxCertsPerDB: max})
	s.SetNow(uefiBase)
	if err := s.Bootstrap("root-a", 1, uefiBase); err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}
	return s
}

func mustUpdate(t *testing.T, s *impl.UefiKeyEnrollment, pkg impl.UpdatePackage) impl.UpdateResult {
	t.Helper()
	res, err := s.Update(pkg)
	if err != nil {
		t.Fatalf("Update(%+v) failed: %v", pkg, err)
	}
	return res
}

func allowedPackage(version uint64, at time.Time, signer string, adds []impl.CertEntry, removes []string) impl.UpdatePackage {
	return impl.UpdatePackage{Kind: impl.KindAllowed, Version: version, Timestamp: at, Adds: adds, Removes: removes, Signer: signer}
}

func TestConfigAndEmptyStore(t *testing.T) {
	s := impl.NewUefiKeyEnrollment(impl.UefiConfig{MaxCertsPerDB: 3})
	if s.Config().MaxCertsPerDB != 3 {
		t.Fatalf("Config = %+v, want bound 3", s.Config())
	}
	if s.KeyVersion() != 0 {
		t.Fatalf("initial version = %d, want 0", s.KeyVersion())
	}
	if stats := s.Stats(); stats != (impl.EnrollmentStats{}) {
		t.Fatalf("initial stats = %+v, want zero value", stats)
	}
	keys, err := s.Keys(impl.KindRoot)
	if err != nil || len(keys) != 0 {
		t.Fatalf("Keys(root) = %v/%v, want an empty list", keys, err)
	}
}

func TestBootstrapValidatesAndRunsOnce(t *testing.T) {
	s := impl.NewUefiKeyEnrollment(impl.UefiConfig{})
	s.SetNow(uefiBase)
	if err := s.Bootstrap("", 1, uefiBase); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Bootstrap("root-a", 0, uefiBase); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero version error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Bootstrap("root-a", 1, time.Time{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero time error = %v, want ErrInvalidRequest", err)
	}
	if err := s.Bootstrap("root-a", 1, uefiBase); err != nil {
		t.Fatalf("Bootstrap failed: %v", err)
	}
	if err := s.Bootstrap("root-b", 2, uefiBase.Add(time.Minute)); !errors.Is(err, impl.ErrAlreadyBootstrapped) {
		t.Fatalf("second bootstrap error = %v, want ErrAlreadyBootstrapped", err)
	}
	if s.KeyVersion() != 1 {
		t.Fatalf("version after bootstrap = %d, want 1", s.KeyVersion())
	}
	if !s.Trusted("root-a") {
		t.Fatal("bootstrapped root is not trusted")
	}
}

func TestUpdateRejectsUnknownKindAndStaleVersion(t *testing.T) {
	s := newEnrolledStore(t, 0)
	if _, err := s.Update(impl.UpdatePackage{Kind: "other", Version: 2, Timestamp: uefiBase.Add(time.Minute), Adds: []impl.CertEntry{{ID: "x"}}, Signer: "root-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Update(allowedPackage(1, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil)); !errors.Is(err, impl.ErrVersionStale) {
		t.Fatalf("equal version error = %v, want ErrVersionStale", err)
	}
	if _, err := s.Update(allowedPackage(0, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil)); !errors.Is(err, impl.ErrVersionStale) {
		t.Fatalf("lower version error = %v, want ErrVersionStale", err)
	}
	if s.KeyVersion() != 1 {
		t.Fatalf("version after rejected updates = %d, want 1", s.KeyVersion())
	}
	if s.Trusted("leaf-a") {
		t.Fatal("rejected update enrolled leaf-a")
	}
}

func TestUpdateRejectsEarlierTimestamp(t *testing.T) {
	s := newEnrolledStore(t, 0)
	pkg := allowedPackage(2, uefiBase.Add(-time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil)
	if _, err := s.Update(pkg); !errors.Is(err, impl.ErrTimestampStale) {
		t.Fatalf("earlier timestamp error = %v, want ErrTimestampStale", err)
	}
	if s.KeyVersion() != 1 {
		t.Fatalf("version after stale timestamp = %d, want 1", s.KeyVersion())
	}
	if s.Trusted("leaf-a") {
		t.Fatal("stale timestamp update enrolled leaf-a")
	}
}

func TestRootUpdateRequiresActiveRootSignature(t *testing.T) {
	s := newEnrolledStore(t, 0)
	bad := impl.UpdatePackage{Kind: impl.KindRoot, Version: 2, Timestamp: uefiBase.Add(time.Minute), Adds: []impl.CertEntry{{ID: "root-b"}}, Signer: "root-ghost"}
	if _, err := s.Update(bad); !errors.Is(err, impl.ErrSignerNotTrusted) {
		t.Fatalf("untrusted root signature error = %v, want ErrSignerNotTrusted", err)
	}
	if s.KeyVersion() != 1 || s.Trusted("root-b") {
		t.Fatalf("rejected root update changed state: version %d, trusted %v", s.KeyVersion(), s.Trusted("root-b"))
	}
	good := impl.UpdatePackage{Kind: impl.KindRoot, Version: 2, Timestamp: uefiBase.Add(time.Minute), Adds: []impl.CertEntry{{ID: "root-b"}}, Signer: "root-a"}
	mustUpdate(t, s, good)
	if !s.Trusted("root-b") {
		t.Fatal("root-signed root update did not enroll root-b")
	}
	if s.KeyVersion() != 2 {
		t.Fatalf("version = %d, want 2", s.KeyVersion())
	}
}

func TestAllowedUpdateSignedByRoot(t *testing.T) {
	s := newEnrolledStore(t, 0)
	res := mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil))
	if res.Kind != impl.KindAllowed || res.Version != 2 || res.Added != 1 || res.Removed != 0 {
		t.Fatalf("update result = %+v, want one allowed certificate at version 2", res)
	}
	if !s.Trusted("leaf-a") {
		t.Fatal("enrolled allowed certificate is not trusted")
	}
	rec, ok := s.Lookup("leaf-a")
	if !ok || rec.Kind != impl.KindAllowed || rec.Parent != "root-a" || !rec.Active {
		t.Fatalf("Lookup = %+v/%v, want an active allowed record issued by root-a", rec, ok)
	}
	if stats := s.Stats(); stats.Allowed != 1 || stats.Roots != 1 || stats.Version != 2 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want one allowed certificate at version 2", stats)
	}
}

func TestAllowedUpdateRejectsUnknownParent(t *testing.T) {
	s := newEnrolledStore(t, 0)
	mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-x", Parent: "root-a"}}, nil))
	if _, err := s.Update(allowedPackage(3, uefiBase.Add(2*time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-y"}}, nil)); !errors.Is(err, impl.ErrParentUnknown) {
		t.Fatalf("empty parent error = %v, want ErrParentUnknown", err)
	}
	if _, err := s.Update(allowedPackage(3, uefiBase.Add(2*time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-z", Parent: "ghost"}}, nil)); !errors.Is(err, impl.ErrParentUnknown) {
		t.Fatalf("unknown parent error = %v, want ErrParentUnknown", err)
	}
	if s.KeyVersion() != 2 {
		t.Fatalf("version = %d, want 2", s.KeyVersion())
	}
}

func TestRemovingAllowedCertInvalidatesChain(t *testing.T) {
	s := newEnrolledStore(t, 0)
	pkg := impl.UpdatePackage{
		Kind:      impl.KindAllowed,
		Version:   2,
		Timestamp: uefiBase.Add(time.Minute),
		Adds:      []impl.CertEntry{{ID: "ca-a", Parent: "root-a"}, {ID: "leaf-b", Parent: "ca-a"}},
		Signer:    "root-a",
	}
	mustUpdate(t, s, pkg)
	if !s.Trusted("ca-a") {
		t.Fatal("ca-a was not trusted after enrollment")
	}
	if !s.Trusted("leaf-b") {
		t.Fatal("leaf-b was not trusted while its issuer was active")
	}
	remove := impl.UpdatePackage{Kind: impl.KindAllowed, Version: 3, Timestamp: uefiBase.Add(2 * time.Minute), Removes: []string{"ca-a"}, Signer: "root-a"}
	res := mustUpdate(t, s, remove)
	if res.Removed != 1 {
		t.Fatalf("removal result = %+v, want one removed certificate", res)
	}
	if s.Trusted("ca-a") {
		t.Fatal("removed certificate is still trusted")
	}
	if s.Trusted("leaf-b") {
		t.Fatal("certificate issued by the removed certificate is still trusted")
	}
	keys, err := s.Keys(impl.KindAllowed)
	if err != nil || len(keys) != 1 || keys[0].ID != "leaf-b" {
		t.Fatalf("allowed keys = %+v/%v, want only leaf-b", keys, err)
	}
}

func TestForbiddenDatabaseIsAppendOnly(t *testing.T) {
	s := newEnrolledStore(t, 0)
	add := impl.UpdatePackage{Kind: impl.KindForbidden, Version: 2, Timestamp: uefiBase.Add(time.Minute), Adds: []impl.CertEntry{{ID: "bad-a"}}, Signer: "root-a"}
	mustUpdate(t, s, add)
	if s.Trusted("bad-a") {
		t.Fatal("forbidden certificate reports trusted")
	}
	rec, ok := s.Lookup("bad-a")
	if !ok || rec.Kind != impl.KindForbidden {
		t.Fatalf("Lookup = %+v/%v, want a forbidden record", rec, ok)
	}
	remove := impl.UpdatePackage{Kind: impl.KindForbidden, Version: 3, Timestamp: uefiBase.Add(2 * time.Minute), Removes: []string{"bad-a"}, Signer: "root-a"}
	if _, err := s.Update(remove); !errors.Is(err, impl.ErrForbiddenImmutable) {
		t.Fatalf("forbidden removal error = %v, want ErrForbiddenImmutable", err)
	}
	if s.KeyVersion() != 2 {
		t.Fatalf("version = %d, want 2", s.KeyVersion())
	}
}

func TestUpdateIsAtomicWhenAnAddConflicts(t *testing.T) {
	s := newEnrolledStore(t, 0)
	pkg := allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}, {ID: "root-a"}}, nil)
	if _, err := s.Update(pkg); !errors.Is(err, impl.ErrCertExists) {
		t.Fatalf("conflicting add error = %v, want ErrCertExists", err)
	}
	if s.KeyVersion() != 1 {
		t.Fatalf("version after atomic rejection = %d, want 1", s.KeyVersion())
	}
	if s.Trusted("leaf-a") {
		t.Fatal("atomic rejection still enrolled leaf-a")
	}
	if keys, err := s.Keys(impl.KindAllowed); err != nil || len(keys) != 0 {
		t.Fatalf("allowed keys after atomic rejection = %+v/%v, want none", keys, err)
	}
}

func TestPerDatabaseCertificateLimit(t *testing.T) {
	s := newEnrolledStore(t, 2)
	tooMany := allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}, {ID: "leaf-b", Parent: "root-a"}, {ID: "leaf-c", Parent: "root-a"}}, nil)
	if _, err := s.Update(tooMany); !errors.Is(err, impl.ErrCertLimit) {
		t.Fatalf("over limit error = %v, want ErrCertLimit", err)
	}
	if s.KeyVersion() != 1 {
		t.Fatalf("version after limit rejection = %d, want 1", s.KeyVersion())
	}
	mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}, {ID: "leaf-b", Parent: "root-a"}}, nil))
	oneMore := allowedPackage(3, uefiBase.Add(2*time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-c", Parent: "root-a"}}, nil)
	if _, err := s.Update(oneMore); !errors.Is(err, impl.ErrCertLimit) {
		t.Fatalf("second over limit error = %v, want ErrCertLimit", err)
	}
	if keys, err := s.Keys(impl.KindAllowed); err != nil || len(keys) != 2 {
		t.Fatalf("allowed keys = %+v/%v, want two", keys, err)
	}
}

func TestConcurrentSameVersionHasOneWinner(t *testing.T) {
	s := newEnrolledStore(t, 0)
	const workers = 2
	var wg sync.WaitGroup
	results := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cert := "leaf-a"
			if i == 1 {
				cert = "leaf-b"
			}
			_, err := s.Update(allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: cert, Parent: "root-a"}}, nil))
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	okCount, staleCount := 0, 0
	for err := range results {
		switch {
		case err == nil:
			okCount++
		case errors.Is(err, impl.ErrVersionStale):
			staleCount++
		default:
			t.Fatalf("concurrent update error = %v, want nil or ErrVersionStale", err)
		}
	}
	if okCount != 1 || staleCount != 1 {
		t.Fatalf("concurrent updates = %d ok / %d stale, want 1/1", okCount, staleCount)
	}
	if s.KeyVersion() != 2 {
		t.Fatalf("version = %d, want 2", s.KeyVersion())
	}
	if keys, err := s.Keys(impl.KindAllowed); err != nil || len(keys) != 1 {
		t.Fatalf("allowed keys after concurrent update = %+v/%v, want one", keys, err)
	}
}

func TestSnapshotRestorePreservesKeyStore(t *testing.T) {
	s := newEnrolledStore(t, 4)
	mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil))
	mustUpdate(t, s, impl.UpdatePackage{Kind: impl.KindForbidden, Version: 3, Timestamp: uefiBase.Add(2 * time.Minute), Adds: []impl.CertEntry{{ID: "bad-a"}}, Signer: "root-a"})
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewUefiKeyEnrollment(impl.UefiConfig{MaxCertsPerDB: 4})
	restored.SetNow(uefiBase.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.KeyVersion() != 3 {
		t.Fatalf("restored version = %d, want 3", restored.KeyVersion())
	}
	if !restored.Trusted("leaf-a") {
		t.Fatal("restored allowed certificate lost trust")
	}
	if restored.Trusted("bad-a") {
		t.Fatal("restored forbidden certificate reports trusted")
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	mustUpdate(t, restored, allowedPackage(4, uefiBase.Add(3*time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-b", Parent: "root-a"}}, nil))
	if !restored.Trusted("leaf-b") || restored.KeyVersion() != 4 {
		t.Fatalf("update after restore failed: version %d, trusted leaf-b %v", restored.KeyVersion(), restored.Trusted("leaf-b"))
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	s := newEnrolledStore(t, 0)
	mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}}, nil))
	before := s.Stats()
	if err := s.Restore([]byte("not-a-key-store-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if !s.Trusted("leaf-a") || s.KeyVersion() != 2 {
		t.Fatalf("state after bad restore: trusted %v, version %d", s.Trusted("leaf-a"), s.KeyVersion())
	}
	if after := s.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
}

func TestStatsAndKeysByDatabase(t *testing.T) {
	s := newEnrolledStore(t, 0)
	mustUpdate(t, s, allowedPackage(2, uefiBase.Add(time.Minute), "root-a", []impl.CertEntry{{ID: "leaf-a", Parent: "root-a"}, {ID: "leaf-b", Parent: "root-a"}}, nil))
	mustUpdate(t, s, impl.UpdatePackage{Kind: impl.KindForbidden, Version: 3, Timestamp: uefiBase.Add(2 * time.Minute), Adds: []impl.CertEntry{{ID: "bad-a"}}, Signer: "root-a"})
	stats := s.Stats()
	if stats.Roots != 1 || stats.Keks != 0 || stats.Allowed != 2 || stats.Forbidden != 1 {
		t.Fatalf("stats = %+v, want 1/0/2/1", stats)
	}
	if stats.Version != 3 || stats.Accepted != 2 || stats.Rejected != 0 {
		t.Fatalf("stats counters = %+v, want version 3 with two accepted updates", stats)
	}
	allowed, err := s.Keys(impl.KindAllowed)
	if err != nil || len(allowed) != 2 {
		t.Fatalf("Keys(allowed) = %+v/%v, want two", allowed, err)
	}
	roots, err := s.Keys(impl.KindRoot)
	if err != nil || len(roots) != 1 || roots[0].ID != "root-a" {
		t.Fatalf("Keys(root) = %+v/%v, want root-a", roots, err)
	}
	if _, err := s.Keys("bogus"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown database error = %v, want ErrInvalidRequest", err)
	}
}
