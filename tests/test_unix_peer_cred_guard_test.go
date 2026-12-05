package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-03"
)

var guardNow = time.Date(2026, 10, 19, 14, 5, 0, 0, time.UTC)

func newGuardTest(maxDesc, maxBytes, maxPending int) *impl.UnixPeerCredGuard {
	g := impl.NewUnixPeerCredGuard(impl.GuardConfig{
		AllowedUIDs:              []int{1000},
		AllowedKinds:             []impl.DescriptorKind{impl.KindFile, impl.KindPipe},
		MaxDescriptorsPerMessage: maxDesc,
		MaxBytesPerMessage:       maxBytes,
		MaxPendingMessages:       maxPending,
	})
	g.SetNow(guardNow)
	return g
}

func peerA() impl.PeerCred {
	return impl.PeerCred{UID: 1000, GID: 1000, PID: 4242, Groups: []int{1000, 27}}
}

func mustConnect(t *testing.T, g *impl.UnixPeerCredGuard, connID string, peer impl.PeerCred) {
	t.Helper()
	if err := g.Connect(connID, peer); err != nil {
		t.Fatalf("Connect(%q) failed: %v", connID, err)
	}
}

func fileDesc(fd, owner int) impl.Descriptor {
	return impl.Descriptor{FD: fd, Kind: impl.KindFile, OwnerUID: owner}
}

func TestConnectValidationPolicyAndDuplicates(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	if err := g.Connect("", peerA()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank connection error = %v, want ErrInvalidRequest", err)
	}
	badPID := peerA()
	badPID.PID = 0
	if err := g.Connect("conn-1", badPID); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad pid error = %v, want ErrInvalidRequest", err)
	}
	other := peerA()
	other.UID = 2000
	if err := g.Connect("conn-1", other); !errors.Is(err, impl.ErrPeerDenied) {
		t.Fatalf("disallowed uid error = %v, want ErrPeerDenied", err)
	}
	mustConnect(t, g, "conn-1", peerA())
	if err := g.Connect("conn-1", peerA()); !errors.Is(err, impl.ErrConnExists) {
		t.Fatalf("duplicate connection error = %v, want ErrConnExists", err)
	}
	cred, ok := g.PeerSnapshot("conn-1")
	if !ok || !reflect.DeepEqual(cred, peerA()) {
		t.Fatalf("peer snapshot = %+v/%v, want %+v", cred, ok, peerA())
	}
	if _, ok := g.PeerSnapshot("ghost"); ok {
		t.Fatal("PeerSnapshot reported an unknown connection")
	}
	if stats := g.Stats(); stats.Connections != 1 || stats.Accepted != 0 || stats.Rejected != 0 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one fresh connection", stats)
	}
}

func TestPeerSnapshotIsDefensiveCopy(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	cred, ok := g.PeerSnapshot("conn-1")
	if !ok || cred.UID != 1000 || cred.GID != 1000 || cred.PID != 4242 || len(cred.Groups) != 2 {
		t.Fatalf("snapshot = %+v/%v", cred, ok)
	}
	cred.Groups[0] = 999
	cred.UID = 777
	again, _ := g.PeerSnapshot("conn-1")
	if again.UID != 1000 || again.Groups[0] != 1000 {
		t.Fatalf("snapshot changed through its returned value: %+v", again)
	}
	if err := g.CloseConnection("conn-1"); err != nil {
		t.Fatalf("CloseConnection failed: %v", err)
	}
	if _, ok := g.PeerSnapshot("conn-1"); ok {
		t.Fatal("closed connection still has a credential snapshot")
	}
	if err := g.CloseConnection("conn-1"); !errors.Is(err, impl.ErrConnNotFound) {
		t.Fatalf("second close error = %v, want ErrConnNotFound", err)
	}
}

func TestSendRequiresConnection(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	if _, err := g.Send("ghost", []byte("x"), nil); !errors.Is(err, impl.ErrConnNotFound) {
		t.Fatalf("send unknown error = %v, want ErrConnNotFound", err)
	}
	if _, ok := g.Receive("ghost"); ok {
		t.Fatal("Receive reported a message on an unknown connection")
	}
	if pending := g.Pending("ghost"); pending != 0 {
		t.Fatalf("pending on unknown connection = %d, want 0", pending)
	}
	if err := g.CloseConnection("ghost"); !errors.Is(err, impl.ErrConnNotFound) {
		t.Fatalf("close unknown error = %v, want ErrConnNotFound", err)
	}
	mustConnect(t, g, "conn-1", peerA())
	if err := g.CloseConnection("conn-1"); err != nil {
		t.Fatalf("close failed: %v", err)
	}
	if _, err := g.Send("conn-1", []byte("x"), nil); !errors.Is(err, impl.ErrConnNotFound) {
		t.Fatalf("send after close error = %v, want ErrConnNotFound", err)
	}
}

func TestSendRejectsOversizedPayload(t *testing.T) {
	g := newGuardTest(3, 4, 3)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("12345"), nil); !errors.Is(err, impl.ErrMessageTooLarge) {
		t.Fatalf("oversized send error = %v, want ErrMessageTooLarge", err)
	}
	if pending := g.Pending("conn-1"); pending != 0 {
		t.Fatalf("pending after rejected send = %d, want 0", pending)
	}
	receipt, err := g.Send("conn-1", []byte("1234"), nil)
	if err != nil || receipt.Seq != 1 || receipt.Bytes != 4 {
		t.Fatalf("accepted send = %+v/%v, want seq 1 bytes 4", receipt, err)
	}
	if stats := g.Stats(); stats.Accepted != 1 || stats.Rejected != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one accepted one rejected one pending", stats)
	}
}

func TestSendRejectsTooManyDescriptors(t *testing.T) {
	g := newGuardTest(2, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	descs := []impl.Descriptor{fileDesc(3, 1000), fileDesc(4, 1000), fileDesc(5, 1000)}
	if _, err := g.Send("conn-1", []byte("x"), descs); !errors.Is(err, impl.ErrTooManyDescriptors) {
		t.Fatalf("too many descriptors error = %v, want ErrTooManyDescriptors", err)
	}
	if pending := g.Pending("conn-1"); pending != 0 {
		t.Fatalf("pending after rejected send = %d, want 0", pending)
	}
	receipt, err := g.Send("conn-1", []byte("x"), descs[:2])
	if err != nil || receipt.Descriptors != 2 {
		t.Fatalf("accepted send = %+v/%v, want two descriptors", receipt, err)
	}
	if stats := g.Stats(); stats.Descriptors != 2 || stats.Accepted != 1 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two descriptors one accepted one rejected", stats)
	}
}

func TestSendRejectsWrongOwner(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{fileDesc(3, 2000)}); !errors.Is(err, impl.ErrDescriptorDenied) {
		t.Fatalf("wrong owner error = %v, want ErrDescriptorDenied", err)
	}
	if pending := g.Pending("conn-1"); pending != 0 {
		t.Fatalf("pending after rejected send = %d, want 0", pending)
	}
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{fileDesc(3, 1000)}); err != nil {
		t.Fatalf("owner matching send failed: %v", err)
	}
}

func TestSendRejectsDisallowedKind(t *testing.T) {
	g := impl.NewUnixPeerCredGuard(impl.GuardConfig{
		AllowedUIDs:              []int{1000},
		AllowedKinds:             []impl.DescriptorKind{impl.KindFile},
		MaxDescriptorsPerMessage: 3,
		MaxBytesPerMessage:       16,
		MaxPendingMessages:       3,
	})
	g.SetNow(guardNow)
	mustConnect(t, g, "conn-1", peerA())
	socket := impl.Descriptor{FD: 3, Kind: impl.KindSocket, OwnerUID: 1000}
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{socket}); !errors.Is(err, impl.ErrDescriptorDenied) {
		t.Fatalf("disallowed kind error = %v, want ErrDescriptorDenied", err)
	}
	pipe := impl.Descriptor{FD: 4, Kind: impl.KindPipe, OwnerUID: 1000}
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{pipe}); !errors.Is(err, impl.ErrDescriptorDenied) {
		t.Fatalf("second disallowed kind error = %v, want ErrDescriptorDenied", err)
	}
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{fileDesc(5, 1000)}); err != nil {
		t.Fatalf("allowed kind send failed: %v", err)
	}
}

func TestSendAcceptsGroupAndReceiveFIFO(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	descs := []impl.Descriptor{fileDesc(3, 1000), {FD: 4, Kind: impl.KindPipe, OwnerUID: 1000}}
	first, err := g.Send("conn-1", []byte("hello"), descs)
	if err != nil || first.Seq != 1 || first.Bytes != 5 || first.Descriptors != 2 {
		t.Fatalf("first receipt = %+v/%v", first, err)
	}
	second, err := g.Send("conn-1", []byte("world"), nil)
	if err != nil || second.Seq != 2 || second.Descriptors != 0 {
		t.Fatalf("second receipt = %+v/%v", second, err)
	}
	msg, ok := g.Receive("conn-1")
	if !ok || msg.Seq != 1 || string(msg.Payload) != "hello" || !reflect.DeepEqual(msg.Descriptors, descs) {
		t.Fatalf("first received message = %+v/%v", msg, ok)
	}
	msg, ok = g.Receive("conn-1")
	if !ok || msg.Seq != 2 || string(msg.Payload) != "world" {
		t.Fatalf("second received message = %+v/%v", msg, ok)
	}
	if _, ok := g.Receive("conn-1"); ok {
		t.Fatal("Receive returned a message after the buffer drained")
	}
	if stats := g.Stats(); stats.Accepted != 2 || stats.Pending != 0 || stats.Descriptors != 2 {
		t.Fatalf("stats = %+v, want two accepted and no pending", stats)
	}
}

func TestSequenceSkipsRejectedMessages(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	first, err := g.Send("conn-1", []byte("a"), nil)
	if err != nil || first.Seq != 1 {
		t.Fatalf("first send = %+v/%v, want seq 1", first, err)
	}
	if _, err := g.Send("conn-1", []byte("x"), []impl.Descriptor{fileDesc(3, 2000)}); !errors.Is(err, impl.ErrDescriptorDenied) {
		t.Fatalf("rejected send error = %v, want ErrDescriptorDenied", err)
	}
	second, err := g.Send("conn-1", []byte("b"), nil)
	if err != nil || second.Seq != 2 {
		t.Fatalf("second send = %+v/%v, want seq 2", second, err)
	}
	if msg, _ := g.Receive("conn-1"); string(msg.Payload) != "a" {
		t.Fatalf("first received payload = %q, want a", msg.Payload)
	}
	if msg, _ := g.Receive("conn-1"); string(msg.Payload) != "b" {
		t.Fatalf("second received payload = %q, want b", msg.Payload)
	}
	events := g.AuditLog()
	if len(events) != 4 {
		t.Fatalf("audit events = %d, want 4", len(events))
	}
	if events[0].Action != "connect" || events[1].Action != "accept" || events[2].Action != "reject" || events[3].Action != "accept" {
		t.Fatalf("audit actions = %q/%q/%q/%q", events[0].Action, events[1].Action, events[2].Action, events[3].Action)
	}
	if stats := g.Stats(); stats.Accepted != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two accepted one rejected", stats)
	}
}

func TestPendingLimit(t *testing.T) {
	g := newGuardTest(3, 16, 1)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("a"), nil); err != nil {
		t.Fatalf("first send failed: %v", err)
	}
	if _, err := g.Send("conn-1", []byte("b"), nil); !errors.Is(err, impl.ErrBufferFull) {
		t.Fatalf("second send error = %v, want ErrBufferFull", err)
	}
	if pending := g.Pending("conn-1"); pending != 1 {
		t.Fatalf("pending = %d, want 1", pending)
	}
	if msg, ok := g.Receive("conn-1"); !ok || string(msg.Payload) != "a" {
		t.Fatalf("receive = %+v/%v, want a", msg, ok)
	}
	if receipt, err := g.Send("conn-1", []byte("c"), nil); err != nil || receipt.Seq != 2 {
		t.Fatalf("send after drain = %+v/%v, want seq 2", receipt, err)
	}
	if stats := g.Stats(); stats.Accepted != 2 || stats.Rejected != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want two accepted one rejected one pending", stats)
	}
}

func TestCloseDropsPendingAndAllowsReconnect(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("queued"), nil); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if pending := g.Pending("conn-1"); pending != 1 {
		t.Fatalf("pending before close = %d, want 1", pending)
	}
	if err := g.CloseConnection("conn-1"); err != nil {
		t.Fatalf("CloseConnection failed: %v", err)
	}
	if _, ok := g.Receive("conn-1"); ok {
		t.Fatal("Receive returned a message after the connection closed")
	}
	if stats := g.Stats(); stats.Connections != 0 || stats.Pending != 0 || stats.Accepted != 1 {
		t.Fatalf("stats after close = %+v, want no connections and one accepted", stats)
	}
	reconnected := peerA()
	reconnected.PID = 5252
	mustConnect(t, g, "conn-1", reconnected)
	cred, ok := g.PeerSnapshot("conn-1")
	if !ok || cred.PID != 5252 {
		t.Fatalf("reconnected snapshot = %+v/%v, want the new process identity", cred, ok)
	}
	receipt, err := g.Send("conn-1", []byte("again"), nil)
	if err != nil || receipt.Seq != 2 {
		t.Fatalf("send after reconnect = %+v/%v, want seq 2", receipt, err)
	}
	if stats := g.Stats(); stats.Connections != 1 || stats.Pending != 1 {
		t.Fatalf("stats after reconnect = %+v, want one connection one pending", stats)
	}
}

func TestAuditAndStats(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	later := guardNow.Add(20 * time.Minute)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("ok"), []impl.Descriptor{fileDesc(3, 1000)}); err != nil {
		t.Fatalf("accepted send failed: %v", err)
	}
	if _, err := g.Send("conn-1", []byte("bad"), []impl.Descriptor{fileDesc(4, 2000)}); !errors.Is(err, impl.ErrDescriptorDenied) {
		t.Fatalf("rejected send error = %v, want ErrDescriptorDenied", err)
	}
	g.SetNow(later)
	if err := g.CloseConnection("conn-1"); err != nil {
		t.Fatalf("CloseConnection failed: %v", err)
	}
	events := g.AuditLog()
	if len(events) != 4 {
		t.Fatalf("audit events = %d, want 4", len(events))
	}
	for i, event := range events {
		if event.Seq != i+1 {
			t.Fatalf("audit seq %d = %d, want %d", i, event.Seq, i+1)
		}
		if event.ConnID != "conn-1" {
			t.Fatalf("audit conn id = %q, want conn-1", event.ConnID)
		}
	}
	if events[0].Action != "connect" || events[1].Action != "accept" || events[2].Action != "reject" || events[3].Action != "close" {
		t.Fatalf("audit actions = %v", []string{events[0].Action, events[1].Action, events[2].Action, events[3].Action})
	}
	if !events[0].At.Equal(guardNow) || !events[2].At.Equal(guardNow) || !events[3].At.Equal(later) {
		t.Fatalf("audit timestamps = %v/%v/%v", events[0].At, events[2].At, events[3].At)
	}
	if stats := g.Stats(); stats.Connections != 0 || stats.Accepted != 1 || stats.Rejected != 1 || stats.Descriptors != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one accepted one rejected", stats)
	}
}

func TestConcurrentSendsRespectPendingLimit(t *testing.T) {
	g := newGuardTest(3, 16, 4)
	mustConnect(t, g, "conn-1", peerA())
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.Send("conn-1", []byte("x"), nil)
			if err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	failed := 0
	for err := range errs {
		failed++
		if !errors.Is(err, impl.ErrBufferFull) {
			t.Fatalf("concurrent send error = %v, want ErrBufferFull", err)
		}
	}
	if failed != workers-4 {
		t.Fatalf("failed sends = %d, want %d", failed, workers-4)
	}
	stats := g.Stats()
	if stats.Accepted != 4 || stats.Rejected != workers-4 || stats.Pending != 4 {
		t.Fatalf("stats = %+v, want four accepted and the rest rejected", stats)
	}
	seen := make(map[int]bool)
	for {
		msg, ok := g.Receive("conn-1")
		if !ok {
			break
		}
		if seen[msg.Seq] {
			t.Fatalf("duplicate message sequence %d", msg.Seq)
		}
		seen[msg.Seq] = true
	}
	if len(seen) != 4 {
		t.Fatalf("received messages = %d, want 4", len(seen))
	}
}

func TestSnapshotRestoreConnectionsPendingAndCounters(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("one"), []impl.Descriptor{fileDesc(3, 1000)}); err != nil {
		t.Fatalf("first send failed: %v", err)
	}
	if _, err := g.Send("conn-1", []byte("two"), nil); err != nil {
		t.Fatalf("second send failed: %v", err)
	}
	if msg, ok := g.Receive("conn-1"); !ok || string(msg.Payload) != "one" {
		t.Fatalf("drain = %+v/%v, want one", msg, ok)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGuardTest(3, 16, 3)
	restored.SetNow(guardNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxBytesPerMessage != g.Config().MaxBytesPerMessage {
		t.Fatalf("config mismatch: %+v vs %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	cred, ok := restored.PeerSnapshot("conn-1")
	if !ok || !reflect.DeepEqual(cred, peerA()) {
		t.Fatalf("restored snapshot = %+v/%v", cred, ok)
	}
	originalAudit := len(g.AuditLog())
	if len(restored.AuditLog()) != originalAudit {
		t.Fatalf("restored audit events = %d, want %d", len(restored.AuditLog()), originalAudit)
	}
	msg, ok := restored.Receive("conn-1")
	if !ok || msg.Seq != 2 || string(msg.Payload) != "two" {
		t.Fatalf("restored pending message = %+v/%v, want seq 2 two", msg, ok)
	}
	receipt, err := restored.Send("conn-1", []byte("three"), nil)
	if err != nil || receipt.Seq != 3 {
		t.Fatalf("send after restore = %+v/%v, want seq 3", receipt, err)
	}
	if len(restored.AuditLog()) != originalAudit+1 {
		t.Fatalf("audit events after restore send = %d, want %d", len(restored.AuditLog()), originalAudit+1)
	}
}

func TestRestoreRejectsMalformedKeepsState(t *testing.T) {
	g := newGuardTest(3, 16, 3)
	mustConnect(t, g, "conn-1", peerA())
	if _, err := g.Send("conn-1", []byte("kept"), nil); err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if pending := g.Pending("conn-1"); pending != 1 {
		t.Fatalf("pending after failed restore = %d, want 1", pending)
	}
	msg, ok := g.Receive("conn-1")
	if !ok || string(msg.Payload) != "kept" {
		t.Fatalf("receive after failed restore = %+v/%v, want kept", msg, ok)
	}
}
