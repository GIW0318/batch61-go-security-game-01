package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-14"
)

func newLdapGuard(maxAttempts, maxHops int) *impl.LdapBindChannelGuard {
	return impl.NewLdapBindChannelGuard(impl.LdapGuardConfig{MaxBindAttemptsPerConnection: maxAttempts, MaxReferenceHops: maxHops})
}

func newConnection(t *testing.T, g *impl.LdapBindChannelGuard, connID, layer string) {
	t.Helper()
	if err := g.NewConnection(connID, layer); err != nil {
		t.Fatalf("NewConnection(%q, %q) failed: %v", connID, layer, err)
	}
}

func setChannel(t *testing.T, g *impl.LdapBindChannelGuard, connID, value string) {
	t.Helper()
	if err := g.SetChannelBinding(connID, value); err != nil {
		t.Fatalf("SetChannelBinding(%q, %q) failed: %v", connID, value, err)
	}
}

func doBind(t *testing.T, g *impl.LdapBindChannelGuard, req impl.LdapBindRequest) impl.LdapBindResult {
	t.Helper()
	result, err := g.Bind(req)
	if err != nil {
		t.Fatalf("Bind(%+v) failed: %v", req, err)
	}
	return result
}

func TestNewConnectionValidatesLayerAndRejectsDuplicates(t *testing.T) {
	g := newLdapGuard(4, 2)
	if err := g.NewConnection(" ", "tls"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank connection error = %v, want ErrInvalidRequest", err)
	}
	if err := g.NewConnection("c-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank layer error = %v, want ErrInvalidRequest", err)
	}
	if err := g.NewConnection("c-1", "datagram"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown layer error = %v, want ErrInvalidRequest", err)
	}
	newConnection(t, g, "c-1", "tls")
	if err := g.NewConnection("c-1", "tls"); !errors.Is(err, impl.ErrConnectionExists) {
		t.Fatalf("duplicate connection error = %v, want ErrConnectionExists", err)
	}
	conn, ok := g.LookupConnection("c-1")
	if !ok || conn.SecurityLayer != "tls" || conn.Generation != 1 || !conn.Active {
		t.Fatalf("connection = %+v/%v, want an active tls generation 1 connection", conn, ok)
	}
	if stats := g.Stats(); stats.Connections != 1 {
		t.Fatalf("connections = %d, want 1", stats.Connections)
	}
}

func TestSetChannelBindingRequiresProtectedConnection(t *testing.T) {
	g := newLdapGuard(4, 2)
	newConnection(t, g, "c-plain", "plaintext")
	if err := g.SetChannelBinding("c-plain", "abc"); !errors.Is(err, impl.ErrChannelUnavailable) {
		t.Fatalf("plaintext channel binding error = %v, want ErrChannelUnavailable", err)
	}
	if err := g.SetChannelBinding("c-missing", "abc"); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("unknown connection error = %v, want ErrConnectionNotFound", err)
	}
	newConnection(t, g, "c-tls", "tls")
	if err := g.SetChannelBinding("c-tls", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank channel binding error = %v, want ErrInvalidRequest", err)
	}
	setChannel(t, g, "c-tls", "abc")
	setChannel(t, g, "c-tls", "abc")
	if err := g.SetChannelBinding("c-tls", "xyz"); !errors.Is(err, impl.ErrChannelMismatch) {
		t.Fatalf("changed channel binding error = %v, want ErrChannelMismatch", err)
	}
	conn, _ := g.LookupConnection("c-tls")
	if conn.ChannelBinding != "abc" {
		t.Fatalf("channel binding = %q, want abc", conn.ChannelBinding)
	}
}

func TestSetExemptTogglesConnectionFlag(t *testing.T) {
	g := newLdapGuard(4, 2)
	newConnection(t, g, "c-1", "tls")
	if err := g.SetExempt("c-missing", true); !errors.Is(err, impl.ErrConnectionNotFound) {
		t.Fatalf("unknown exemption error = %v, want ErrConnectionNotFound", err)
	}
	if err := g.SetExempt("c-1", true); err != nil {
		t.Fatalf("SetExempt failed: %v", err)
	}
	conn, _ := g.LookupConnection("c-1")
	if !conn.Exempt {
		t.Fatal("connection was not marked exempt")
	}
	if stats := g.Stats(); stats.ExemptConnections != 1 {
		t.Fatalf("exempt connections = %d, want 1", stats.ExemptConnections)
	}
	if err := g.SetExempt("c-1", false); err != nil {
		t.Fatalf("clearing exemption failed: %v", err)
	}
	conn, _ = g.LookupConnection("c-1")
	if conn.Exempt {
		t.Fatal("connection is still exempt")
	}
	if stats := g.Stats(); stats.ExemptConnections != 0 {
		t.Fatalf("exempt connections = %d, want 0", stats.ExemptConnections)
	}
}

func TestBindRequiresSignatureWhenPolicyDemandsIt(t *testing.T) {
	g := newLdapGuard(4, 2)
	if generation := g.SetPolicy(impl.LdapPolicy{RequireSigned: true}); generation != 2 {
		t.Fatalf("SetPolicy generation = %d, want 2", generation)
	}
	newConnection(t, g, "c-1", "plaintext")
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw"}); !errors.Is(err, impl.ErrBindRejected) {
		t.Fatalf("unsigned bind error = %v, want ErrBindRejected", err)
	}
	result := doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true})
	if result.SessionID == "" || result.BindDN != "cn=alice" || result.Generation != 2 {
		t.Fatalf("bind result = %+v, want a generation 2 session for cn=alice", result)
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one binding and one rejection", stats)
	}
}

func TestBindRequiresMatchingChannelBinding(t *testing.T) {
	g := newLdapGuard(4, 2)
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true, RequireChannelBinding: true})
	newConnection(t, g, "c-1", "tls")
	setChannel(t, g, "c-1", "abc")
	for _, binding := range []string{"", "xyz"} {
		if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true, ChannelBinding: binding}); !errors.Is(err, impl.ErrBindRejected) {
			t.Fatalf("bind with channel binding %q error = %v, want ErrBindRejected", binding, err)
		}
	}
	result := doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true, ChannelBinding: "abc"})
	if result.SessionID == "" {
		t.Fatal("accepted bind returned an empty session")
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Rejected != 2 {
		t.Fatalf("stats = %+v, want one binding and two rejections", stats)
	}
}

func TestRepeatedBindReturnsSameSession(t *testing.T) {
	g := newLdapGuard(4, 2)
	newConnection(t, g, "c-1", "tls")
	req := impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw"}
	first := doBind(t, g, req)
	second := doBind(t, g, req)
	if first.SessionID == "" || second.SessionID != first.SessionID {
		t.Fatalf("sessions = %q/%q, want the same identifier", first.SessionID, second.SessionID)
	}
	conn, _ := g.LookupConnection("c-1")
	if conn.BoundDN != "cn=alice" || conn.Attempts != 2 {
		t.Fatalf("connection = %+v, want cn=alice with two attempts", conn)
	}
	if stats := g.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings = %d, want 1", stats.Bindings)
	}
}

func TestBindRejectsSecondIdentityOnBoundConnection(t *testing.T) {
	g := newLdapGuard(4, 2)
	newConnection(t, g, "c-1", "tls")
	doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw"})
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=bob", Password: "pw"}); !errors.Is(err, impl.ErrAlreadyBound) {
		t.Fatalf("second identity error = %v, want ErrAlreadyBound", err)
	}
	if stats := g.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings = %d, want 1", stats.Bindings)
	}
}

func TestBindAttemptBoundIsEnforced(t *testing.T) {
	g := newLdapGuard(2, 2)
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true})
	newConnection(t, g, "c-1", "plaintext")
	for i := 0; i < 2; i++ {
		if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw"}); !errors.Is(err, impl.ErrBindRejected) {
			t.Fatalf("attempt %d error = %v, want ErrBindRejected", i, err)
		}
	}
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true}); !errors.Is(err, impl.ErrBindLimit) {
		t.Fatalf("attempt after the bound error = %v, want ErrBindLimit", err)
	}
	conn, _ := g.LookupConnection("c-1")
	if conn.Attempts != 2 {
		t.Fatalf("attempts = %d, want 2", conn.Attempts)
	}
	if stats := g.Stats(); stats.Rejected != 2 || stats.Bindings != 0 {
		t.Fatalf("stats = %+v, want two rejections and no binding", stats)
	}
}

func TestPolicyGenerationAppliesOnlyToNewConnections(t *testing.T) {
	g := newLdapGuard(4, 2)
	newConnection(t, g, "c-old", "plaintext")
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true})
	newConnection(t, g, "c-new", "plaintext")
	oldConn, _ := g.LookupConnection("c-old")
	newConn, _ := g.LookupConnection("c-new")
	if oldConn.Generation != 1 || newConn.Generation != 2 {
		t.Fatalf("generations = %d/%d, want 1/2", oldConn.Generation, newConn.Generation)
	}
	doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-old", BindDN: "cn=alice", Password: "pw"})
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-new", BindDN: "cn=bob", Password: "pw"}); !errors.Is(err, impl.ErrBindRejected) {
		t.Fatalf("new connection bind error = %v, want ErrBindRejected", err)
	}
	doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-new", BindDN: "cn=bob", Password: "pw", Signed: true})
	if stats := g.Stats(); stats.Generations != 2 || stats.Bindings != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two generations, two bindings and one rejection", stats)
	}
}

func TestPolicyAccessorAdvancesGeneration(t *testing.T) {
	g := newLdapGuard(4, 2)
	if policy := g.Policy(); policy.RequireSigned || policy.RequireChannelBinding {
		t.Fatalf("initial policy = %+v, want a permissive policy", policy)
	}
	if generation := g.SetPolicy(impl.LdapPolicy{RequireSigned: true}); generation != 2 {
		t.Fatalf("first policy generation = %d, want 2", generation)
	}
	if policy := g.Policy(); !policy.RequireSigned || policy.RequireChannelBinding {
		t.Fatalf("policy = %+v, want signed only", policy)
	}
	if generation := g.SetPolicy(impl.LdapPolicy{RequireSigned: true, RequireChannelBinding: true}); generation != 3 {
		t.Fatalf("second policy generation = %d, want 3", generation)
	}
	if stats := g.Stats(); stats.Generations != 3 {
		t.Fatalf("generations = %d, want 3", stats.Generations)
	}
	newConnection(t, g, "c-1", "tls")
	conn, _ := g.LookupConnection("c-1")
	if conn.Generation != 3 {
		t.Fatalf("new connection generation = %d, want 3", conn.Generation)
	}
}

func TestFollowReferenceCreatesFreshPolicyState(t *testing.T) {
	g := newLdapGuard(4, 3)
	newConnection(t, g, "c-source", "tls")
	setChannel(t, g, "c-source", "source-binding")
	if err := g.SetExempt("c-source", true); err != nil {
		t.Fatalf("SetExempt failed: %v", err)
	}
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true})
	if err := g.FollowReference("c-source", "c-target"); err != nil {
		t.Fatalf("FollowReference failed: %v", err)
	}
	target, ok := g.LookupConnection("c-target")
	if !ok || target.SecurityLayer != "tls" || target.Generation != 2 || target.Exempt || target.ChannelBinding != "" || target.ReferenceHops != 1 {
		t.Fatalf("target = %+v/%v, want a fresh generation 2 connection", target, ok)
	}
	source, _ := g.LookupConnection("c-source")
	if !source.Exempt || source.Generation != 1 {
		t.Fatalf("source = %+v, want its own exemption and generation", source)
	}
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-target", BindDN: "cn=alice", Password: "pw"}); !errors.Is(err, impl.ErrBindRejected) {
		t.Fatalf("target bind error = %v, want ErrBindRejected", err)
	}
	if stats := g.Stats(); stats.References != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one reference and one rejection", stats)
	}
}

func TestFollowReferenceRespectsHopBound(t *testing.T) {
	g := newLdapGuard(4, 1)
	newConnection(t, g, "c-source", "tls")
	if err := g.FollowReference("c-source", "c-target"); err != nil {
		t.Fatalf("first reference failed: %v", err)
	}
	if err := g.FollowReference("c-target", "c-target-2"); !errors.Is(err, impl.ErrReferenceLimit) {
		t.Fatalf("second reference error = %v, want ErrReferenceLimit", err)
	}
	if _, ok := g.LookupConnection("c-target-2"); ok {
		t.Fatal("rejected reference still created a connection")
	}
	if stats := g.Stats(); stats.References != 1 {
		t.Fatalf("references = %d, want 1", stats.References)
	}
}

func TestSnapshotRestorePreservesConnectionsAndPolicy(t *testing.T) {
	g := newLdapGuard(10, 5)
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true, RequireChannelBinding: true})
	newConnection(t, g, "c-1", "tls")
	setChannel(t, g, "c-1", "abc")
	first := doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true, ChannelBinding: "abc"})
	newConnection(t, g, "c-2", "plaintext")
	if _, err := g.Bind(impl.LdapBindRequest{ConnectionID: "c-2", BindDN: "cn=bob", Password: "pw"}); !errors.Is(err, impl.ErrBindRejected) {
		t.Fatalf("pre-snapshot rejection error = %v, want ErrBindRejected", err)
	}
	beforeStats := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newLdapGuard(10, 5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	conn, ok := restored.LookupConnection("c-1")
	if !ok || conn.ChannelBinding != "abc" || conn.BoundDN != "cn=alice" || conn.Attempts != 1 || conn.Generation != 2 {
		t.Fatalf("restored connection = %+v/%v, want the bound generation 2 connection", conn, ok)
	}
	if policy := restored.Policy(); !policy.RequireSigned || !policy.RequireChannelBinding {
		t.Fatalf("restored policy = %+v, want the strict policy", policy)
	}
	if stats := restored.Stats(); stats != beforeStats {
		t.Fatalf("restored stats = %+v, want %+v", stats, beforeStats)
	}
	again := doBind(t, restored, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true, ChannelBinding: "abc"})
	if again.SessionID != first.SessionID {
		t.Fatalf("session after restore = %q, want %q", again.SessionID, first.SessionID)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	g := newLdapGuard(4, 2)
	g.SetPolicy(impl.LdapPolicy{RequireSigned: true})
	newConnection(t, g, "c-1", "tls")
	result := doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true})
	beforeStats := g.Stats()
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	conn, ok := g.LookupConnection("c-1")
	if !ok || conn.BoundDN != "cn=alice" {
		t.Fatalf("connection after rejected restore = %+v/%v, want cn=alice", conn, ok)
	}
	if stats := g.Stats(); stats != beforeStats {
		t.Fatalf("stats after rejected restore = %+v, want %+v", stats, beforeStats)
	}
	again := doBind(t, g, impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw", Signed: true})
	if again.SessionID != result.SessionID {
		t.Fatalf("session after rejected restore = %q, want %q", again.SessionID, result.SessionID)
	}
}

func TestConcurrentBindSameCredentialYieldsOneSession(t *testing.T) {
	g := newLdapGuard(100, 2)
	newConnection(t, g, "c-1", "tls")
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.LdapBindResult, workers)
	errs := make(chan error, workers)
	req := impl.LdapBindRequest{ConnectionID: "c-1", BindDN: "cn=alice", Password: "pw"}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := g.Bind(req)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent bind error = %v, want nil", err)
		}
	}
	session := ""
	for result := range results {
		if result.SessionID == "" {
			t.Fatal("concurrent bind returned an empty session")
		}
		if session == "" {
			session = result.SessionID
		}
		if result.SessionID != session {
			t.Fatalf("sessions diverged: %q vs %q", result.SessionID, session)
		}
	}
	conn, _ := g.LookupConnection("c-1")
	if conn.Attempts != workers || conn.BoundDN != "cn=alice" {
		t.Fatalf("connection = %+v, want %d attempts and cn=alice", conn, workers)
	}
	if stats := g.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings = %d, want 1", stats.Bindings)
	}
}
