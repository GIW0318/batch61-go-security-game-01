package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-09"
)

func newGuard(maxHops int) *impl.LdapReferralGuard {
	return impl.NewLdapReferralGuard(impl.ReferralConfig{MaxHops: maxHops})
}

func mustRegisterHost(t *testing.T, g *impl.LdapReferralGuard, host string) {
	t.Helper()
	if err := g.RegisterHost(host); err != nil {
		t.Fatalf("RegisterHost(%q) failed: %v", host, err)
	}
}

func mustOpen(t *testing.T, g *impl.LdapReferralGuard, id, host, credential string, secure bool) impl.SessionInfo {
	t.Helper()
	info, err := g.Open(id, host, credential, secure)
	if err != nil {
		t.Fatalf("Open(%q, %q) failed: %v", id, host, err)
	}
	return info
}

func referral(target string, secure bool) impl.Referral {
	return impl.Referral{TargetHost: target, BaseDN: "dc=example", TLS: secure}
}

func TestRegisterHostValidation(t *testing.T) {
	g := newGuard(3)
	if err := g.RegisterHost(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank host error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterHost(t, g, "Dir.Example.")
	if !g.IsRegistered("dir.example") {
		t.Fatal("IsRegistered missed the normalized host")
	}
	if err := g.RegisterHost("dir.example"); err != nil {
		t.Fatalf("repeated RegisterHost failed: %v", err)
	}
}

func TestRegisterAliasValidation(t *testing.T) {
	g := newGuard(3)
	if err := g.RegisterAlias("alias.example", "missing.example"); !errors.Is(err, impl.ErrUnknownHost) {
		t.Fatalf("alias to unknown host error = %v, want ErrUnknownHost", err)
	}
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "other.example")
	if err := g.RegisterAlias("alias.example", "dir.example"); err != nil {
		t.Fatalf("RegisterAlias failed: %v", err)
	}
	if !g.IsRegistered("alias.example") {
		t.Fatal("IsRegistered missed the registered alias")
	}
	if err := g.RegisterAlias("alias.example", "dir.example"); err != nil {
		t.Fatalf("repeated alias failed: %v", err)
	}
	if err := g.RegisterAlias("alias.example", "other.example"); !errors.Is(err, impl.ErrAliasConflict) {
		t.Fatalf("alias retarget error = %v, want ErrAliasConflict", err)
	}
	if err := g.RegisterAlias("dir.example", "dir.example"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self alias error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterAlias(" ", "dir.example"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank alias error = %v, want ErrInvalidRequest", err)
	}
}

func TestOpenSessionValidation(t *testing.T) {
	g := newGuard(3)
	if _, err := g.Open("", "dir.example", "cred-1", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Open("s1", "dir.example", "cred-1", true); !errors.Is(err, impl.ErrHostNotRegistered) {
		t.Fatalf("open unregistered host error = %v, want ErrHostNotRegistered", err)
	}
	mustRegisterHost(t, g, "dir.example")
	if _, err := g.Open("s1", "dir.example", " ", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank credential error = %v, want ErrInvalidRequest", err)
	}
	info := mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if info.ID != "s1" || info.Host != "dir.example" || info.Credential != "cred-1" {
		t.Fatalf("opened session = %+v, want s1/dir.example/cred-1", info)
	}
	if !info.Secure || info.Hops != 0 || info.State != "bound" {
		t.Fatalf("opened session state = %+v, want secure bound at zero hops", info)
	}
	if _, err := g.Open("s1", "dir.example", "cred-2", true); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
}

func TestQueryValidation(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	if _, err := g.Query("missing", "dc=example"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("query unknown session error = %v, want ErrSessionNotFound", err)
	}
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Query("s1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank base name error = %v, want ErrInvalidRequest", err)
	}
	info, err := g.Query("s1", "dc=example")
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if info.SessionID != "s1" || info.Host != "dir.example" || info.Hops != 0 || info.BaseDN != "dc=example" {
		t.Fatalf("query info = %+v, want s1/dir.example/zero hops", info)
	}
}

func TestReferUnregisteredTarget(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	decision, err := g.Refer("s1", referral("evil.example", true))
	if !errors.Is(err, impl.ErrUnregisteredTarget) {
		t.Fatalf("unregistered target error = %v, want ErrUnregisteredTarget", err)
	}
	if decision.Follow {
		t.Fatalf("decision = %+v, want rejected referral", decision)
	}
	info, ok := g.Session("s1")
	if !ok || info.Host != "dir.example" || info.Hops != 0 {
		t.Fatalf("session after rejection = %+v/%v, want unchanged", info, ok)
	}
	stats := g.Stats()
	if stats.Referrals != 1 || stats.Followed != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejected referral", stats)
	}
}

func TestReferDifferentHostRequiresRebind(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	decision, err := g.Refer("s1", referral("REPLICA.example.", true))
	if err != nil {
		t.Fatalf("Refer failed: %v", err)
	}
	if !decision.Follow || decision.KeepCredential || decision.CredentialForwarded || !decision.RebindRequired {
		t.Fatalf("decision = %+v, want a follow that requires rebinding", decision)
	}
	if decision.TargetHost != "replica.example" {
		t.Fatalf("target host = %q, want replica.example", decision.TargetHost)
	}
	info, ok := g.Session("s1")
	if !ok {
		t.Fatal("session disappeared after referral")
	}
	if info.Host != "replica.example" || info.Hops != 1 || info.State != "rebinding" || info.Credential != "" {
		t.Fatalf("session after follow = %+v, want replica.example at one hop with no credential", info)
	}
	if _, err := g.Query("s1", "dc=example"); !errors.Is(err, impl.ErrRebindRequired) {
		t.Fatalf("query while rebinding error = %v, want ErrRebindRequired", err)
	}
}

func TestRebindAfterReferral(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Refer("s1", referral("replica.example", true)); err != nil {
		t.Fatalf("Refer failed: %v", err)
	}
	if _, err := g.Rebind("s1", " ", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank rebind error = %v, want ErrInvalidRequest", err)
	}
	info, err := g.Rebind("s1", "cred-2", true)
	if err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	if info.State != "bound" || info.Credential != "cred-2" || info.Hops != 1 {
		t.Fatalf("session after rebind = %+v, want bound with the new credential", info)
	}
	query, err := g.Query("s1", "dc=example")
	if err != nil {
		t.Fatalf("Query after rebind failed: %v", err)
	}
	if query.Host != "replica.example" || query.Hops != 1 {
		t.Fatalf("query after rebind = %+v, want replica.example at one hop", query)
	}
	if _, err := g.Rebind("s1", "cred-3", true); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("rebind while bound error = %v, want ErrInvalidState", err)
	}
}

func TestHopLimit(t *testing.T) {
	g := newGuard(1)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustRegisterHost(t, g, "third.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Refer("s1", referral("replica.example", true)); err != nil {
		t.Fatalf("first Refer failed: %v", err)
	}
	if _, err := g.Rebind("s1", "cred-2", true); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	decision, err := g.Refer("s1", referral("third.example", true))
	if !errors.Is(err, impl.ErrHopLimit) {
		t.Fatalf("hop limit error = %v, want ErrHopLimit", err)
	}
	if decision.Follow {
		t.Fatalf("decision at hop limit = %+v, want rejected", decision)
	}
	if _, ok := g.Session("s1"); ok {
		t.Fatal("session survived the hop limit termination")
	}
	stats := g.Stats()
	if stats.Followed != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one follow and one rejection", stats)
	}
}

func TestCloseSession(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if err := g.Close("s1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if _, ok := g.Session("s1"); ok {
		t.Fatal("closed session is still returned")
	}
	if err := g.Close("s1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("second close error = %v, want ErrSessionNotFound", err)
	}
	if _, err := g.Query("s1", "dc=example"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("query after close error = %v, want ErrSessionNotFound", err)
	}
}

func TestConcurrentReferSingleWinner(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Refer("s1", referral("replica.example", true))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	winners := 0
	for err := range errs {
		if err == nil {
			winners++
			continue
		}
		if !errors.Is(err, impl.ErrRebindRequired) {
			t.Fatalf("concurrent refer error = %v, want ErrRebindRequired", err)
		}
	}
	if winners != 1 {
		t.Fatalf("concurrent refer winners = %d, want 1", winners)
	}
	info, ok := g.Session("s1")
	if !ok || info.Hops != 1 || info.State != "rebinding" {
		t.Fatalf("session after concurrent refer = %+v/%v, want one hop and rebinding", info, ok)
	}
	if stats := g.Stats(); stats.Followed != 1 {
		t.Fatalf("followed referrals = %d, want 1", stats.Followed)
	}
}

func TestMultipleSessionsIndependent(t *testing.T) {
	g := newGuard(4)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	mustOpen(t, g, "s2", "dir.example", "cred-2", true)
	if _, err := g.Refer("s1", referral("replica.example", true)); err != nil {
		t.Fatalf("Refer on s1 failed: %v", err)
	}
	info, ok := g.Session("s2")
	if !ok || info.Host != "dir.example" || info.Hops != 0 || info.State != "bound" {
		t.Fatalf("session s2 = %+v/%v, want unchanged", info, ok)
	}
	if stats := g.Stats(); stats.Sessions != 2 {
		t.Fatalf("sessions = %d, want 2", stats.Sessions)
	}
	if err := g.Close("s1"); err != nil {
		t.Fatalf("Close s1 failed: %v", err)
	}
	if stats := g.Stats(); stats.Sessions != 1 {
		t.Fatalf("sessions after close = %d, want 1", stats.Sessions)
	}
}

func TestReferValidation(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Refer("missing", referral("dir.example", true)); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("refer unknown session error = %v, want ErrSessionNotFound", err)
	}
	if _, err := g.Refer("s1", referral(" ", true)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if stats := g.Stats(); stats.Followed != 0 || stats.Rejected != 0 {
		t.Fatalf("stats after invalid referrals = %+v, want no referrals", stats)
	}
}

func TestSnapshotRestorePreservesGuard(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustRegisterHost(t, g, "third.example")
	if err := g.RegisterAlias("alt.example", "dir.example"); err != nil {
		t.Fatalf("RegisterAlias failed: %v", err)
	}
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Refer("s1", referral("replica.example", true)); err != nil {
		t.Fatalf("Refer failed: %v", err)
	}
	if _, err := g.Rebind("s1", "cred-2", true); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuard(9)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if !restored.IsRegistered("alt.example") {
		t.Fatal("restored guard lost the alias")
	}
	info, ok := restored.Session("s1")
	if !ok || info.Host != "replica.example" || info.Hops != 1 || info.State != "bound" || info.Credential != "cred-2" {
		t.Fatalf("restored session = %+v/%v, want replica.example at one hop", info, ok)
	}
	decision, err := restored.Refer("s1", referral("third.example", true))
	if err != nil {
		t.Fatalf("refer after restore failed: %v", err)
	}
	if !decision.Follow || decision.RebindRequired != true {
		t.Fatalf("refer after restore = %+v, want another cross-host follow", decision)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	before, ok := g.Session("s1")
	if !ok {
		t.Fatal("session missing before restore")
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	after, ok := g.Session("s1")
	if !ok {
		t.Fatal("bad restore removed the session")
	}
	if after.ID != before.ID || after.Host != before.Host || after.Credential != before.Credential || after.Hops != before.Hops || after.State != before.State {
		t.Fatalf("session after bad restore = %+v, want %+v", after, before)
	}
}

func TestStatsCounters(t *testing.T) {
	g := newGuard(3)
	mustRegisterHost(t, g, "dir.example")
	mustRegisterHost(t, g, "replica.example")
	mustOpen(t, g, "s1", "dir.example", "cred-1", true)
	if _, err := g.Refer("s1", referral("ghost.example", true)); !errors.Is(err, impl.ErrUnregisteredTarget) {
		t.Fatalf("unregistered refer error = %v, want ErrUnregisteredTarget", err)
	}
	if _, err := g.Refer("s1", referral("replica.example", true)); err != nil {
		t.Fatalf("followed refer failed: %v", err)
	}
	if _, err := g.Rebind("s1", "cred-2", true); err != nil {
		t.Fatalf("Rebind failed: %v", err)
	}
	if err := g.Close("s1"); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	stats := g.Stats()
	if stats.Sessions != 0 {
		t.Fatalf("sessions = %d, want 0", stats.Sessions)
	}
	if stats.Referrals != 2 || stats.Followed != 1 || stats.Rejected != 1 {
		t.Fatalf("referral stats = %+v, want 2 referrals, 1 follow and 1 rejection", stats)
	}
}
