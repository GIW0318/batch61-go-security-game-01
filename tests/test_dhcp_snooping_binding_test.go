package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-net-07"
)

var snoopNow = time.Date(2026, 10, 8, 9, 0, 0, 0, time.UTC)

func newSnoop(maxBindings int) *impl.DhcpSnoopingBinding {
	b := impl.NewDhcpSnoopingBinding(impl.SnoopingConfig{MaxBindings: maxBindings})
	b.SetNow(snoopNow)
	return b
}

func mustTrust(t *testing.T, b *impl.DhcpSnoopingBinding, port string) {
	t.Helper()
	if err := b.TrustPort(port); err != nil {
		t.Fatalf("TrustPort(%q) failed: %v", port, err)
	}
}

func leasePacket(port, mac, address string, lease int) impl.LeasePacket {
	return impl.LeasePacket{Port: port, HardwareAddr: mac, Address: address, LeaseSeconds: lease}
}

func mustOffer(t *testing.T, b *impl.DhcpSnoopingBinding, pkt impl.LeasePacket) impl.PacketVerdict {
	t.Helper()
	verdict, err := b.Offer(pkt)
	if err != nil {
		t.Fatalf("Offer(%+v) failed: %v", pkt, err)
	}
	return verdict
}

func mustAck(t *testing.T, b *impl.DhcpSnoopingBinding, pkt impl.LeasePacket) impl.PacketVerdict {
	t.Helper()
	verdict, err := b.Ack(pkt)
	if err != nil {
		t.Fatalf("Ack(%+v) failed: %v", pkt, err)
	}
	return verdict
}

func TestTrustPortValidation(t *testing.T) {
	b := newSnoop(4)
	if err := b.TrustPort(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank trust error = %v, want ErrInvalidRequest", err)
	}
	mustTrust(t, b, "eth1")
	if !b.IsTrusted("eth1") {
		t.Fatal("eth1 is not trusted after TrustPort")
	}
	if err := b.TrustPort("eth1"); err != nil {
		t.Fatalf("repeated trust failed: %v", err)
	}
	if stats := b.Stats(); stats.TrustedPorts != 1 {
		t.Fatalf("trusted ports = %d, want 1", stats.TrustedPorts)
	}
	if err := b.UntrustPort("eth1"); err != nil {
		t.Fatalf("UntrustPort failed: %v", err)
	}
	if b.IsTrusted("eth1") {
		t.Fatal("eth1 still trusted after UntrustPort")
	}
	if err := b.UntrustPort("eth1"); !errors.Is(err, impl.ErrPortUnknown) {
		t.Fatalf("second untrust error = %v, want ErrPortUnknown", err)
	}
	if err := b.UntrustPort(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank untrust error = %v, want ErrInvalidRequest", err)
	}
}

func TestOfferValidation(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	if _, err := b.Offer(leasePacket("eth1", "not-a-mac", "10.0.0.5", 60)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad hardware address error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Offer(leasePacket("eth1", "02:00:00:00:00:01", "not-an-ip", 60)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad address error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Offer(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 0)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lease error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Offer(leasePacket("", "02:00:00:00:00:01", "10.0.0.5", 60)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank port error = %v, want ErrInvalidRequest", err)
	}
	stats := b.Stats()
	if stats.PendingOffers != 0 || stats.Bindings != 0 {
		t.Fatalf("stats after invalid offers = %+v, want empty table", stats)
	}
}

func TestUntrustedPortDrops(t *testing.T) {
	b := newSnoop(4)
	verdict, err := b.Offer(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
	if err != nil {
		t.Fatalf("Offer on untrusted port returned error: %v", err)
	}
	if !verdict.Dropped || verdict.Accepted {
		t.Fatalf("untrusted offer verdict = %+v, want dropped", verdict)
	}
	ackVerdict, err := b.Ack(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
	if err != nil {
		t.Fatalf("Ack on untrusted port returned error: %v", err)
	}
	if !ackVerdict.Dropped || ackVerdict.Accepted {
		t.Fatalf("untrusted ack verdict = %+v, want dropped", ackVerdict)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); ok {
		t.Fatal("untrusted packets created a binding")
	}
	stats := b.Stats()
	if stats.Dropped != 2 || stats.PendingOffers != 0 || stats.Bindings != 0 {
		t.Fatalf("stats after untrusted packets = %+v, want two drops", stats)
	}
}

func TestTrustedOfferCreatesPendingOnly(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	verdict := mustOffer(t, b, leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
	if !verdict.Accepted || verdict.Dropped {
		t.Fatalf("trusted offer verdict = %+v, want accepted", verdict)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); ok {
		t.Fatal("offer alone created a binding")
	}
	stats := b.Stats()
	if stats.PendingOffers != 1 || stats.Bindings != 0 {
		t.Fatalf("stats after offer = %+v, want one pending offer", stats)
	}
}

func TestAckWithoutOffer(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	if _, err := b.Ack(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60)); !errors.Is(err, impl.ErrNoPendingOffer) {
		t.Fatalf("ack without offer error = %v, want ErrNoPendingOffer", err)
	}
	if stats := b.Stats(); stats.Bindings != 0 || stats.PendingOffers != 0 {
		t.Fatalf("stats after orphan ack = %+v, want empty table", stats)
	}
}

func TestAckAddressMismatch(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	mustOffer(t, b, leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
	if _, err := b.Ack(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.6", 60)); !errors.Is(err, impl.ErrOfferMismatch) {
		t.Fatalf("mismatched ack error = %v, want ErrOfferMismatch", err)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); ok {
		t.Fatal("mismatched ack created a binding")
	}
	if stats := b.Stats(); stats.PendingOffers != 1 {
		t.Fatalf("pending offers after mismatch = %d, want 1", stats.PendingOffers)
	}
}

func TestAckCreatesBinding(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	pkt := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60)
	mustOffer(t, b, pkt)
	verdict := mustAck(t, b, pkt)
	if !verdict.Accepted || verdict.Dropped {
		t.Fatalf("ack verdict = %+v, want accepted", verdict)
	}
	binding, ok := b.Binding("02:00:00:00:00:01")
	if !ok {
		t.Fatal("Binding missed the established lease")
	}
	if binding.Port != "eth1" || binding.Address != "10.0.0.5" || binding.Generation != 1 || !binding.Active {
		t.Fatalf("binding = %+v, want eth1/10.0.0.5/generation 1", binding)
	}
	if !binding.ExpiresAt.Equal(snoopNow.Add(60 * time.Second)) {
		t.Fatalf("binding expiry = %v, want %v", binding.ExpiresAt, snoopNow.Add(60*time.Second))
	}
	stats := b.Stats()
	if stats.Bindings != 1 || stats.PendingOffers != 0 {
		t.Fatalf("stats after ack = %+v, want one binding", stats)
	}
	if list := b.Bindings(); len(list) != 1 {
		t.Fatalf("Bindings length = %d, want 1", len(list))
	}
}

func TestBindingBudget(t *testing.T) {
	b := newSnoop(1)
	mustTrust(t, b, "eth1")
	first := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60)
	mustOffer(t, b, first)
	mustAck(t, b, first)
	second := leasePacket("eth1", "02:00:00:00:00:02", "10.0.0.6", 60)
	mustOffer(t, b, second)
	if _, err := b.Ack(second); !errors.Is(err, impl.ErrBindingBudget) {
		t.Fatalf("ack at capacity error = %v, want ErrBindingBudget", err)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); !ok {
		t.Fatal("budget rejection removed the existing binding")
	}
	if _, ok := b.Binding("02:00:00:00:00:02"); ok {
		t.Fatal("budget rejection still created a binding")
	}
	if stats := b.Stats(); stats.Bindings != 1 {
		t.Fatalf("bindings at capacity = %d, want 1", stats.Bindings)
	}
}

func TestReleaseAndExpire(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	long := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 3600)
	short := leasePacket("eth1", "02:00:00:00:00:02", "10.0.0.6", 600)
	mustOffer(t, b, long)
	mustAck(t, b, long)
	mustOffer(t, b, short)
	mustAck(t, b, short)
	if err := b.Release("02:00:00:00:00:01"); err != nil {
		t.Fatalf("Release failed: %v", err)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); ok {
		t.Fatal("released binding is still returned")
	}
	if err := b.Release("02:00:00:00:00:01"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("second release error = %v, want ErrBindingNotFound", err)
	}
	b.SetNow(snoopNow.Add(11 * time.Minute))
	if removed := b.Expire(); removed != 1 {
		t.Fatalf("Expire removed %d bindings, want 1", removed)
	}
	if _, ok := b.Binding("02:00:00:00:00:02"); ok {
		t.Fatal("expired binding is still returned")
	}
	if stats := b.Stats(); stats.Bindings != 0 {
		t.Fatalf("bindings after expiry = %d, want 0", stats.Bindings)
	}
}

func TestDuplicateOfferReplacesPending(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	mac := "02:00:00:00:00:01"
	mustOffer(t, b, leasePacket("eth1", mac, "10.0.0.5", 60))
	mustOffer(t, b, leasePacket("eth1", mac, "10.0.0.6", 120))
	if _, err := b.Ack(leasePacket("eth1", mac, "10.0.0.5", 60)); !errors.Is(err, impl.ErrOfferMismatch) {
		t.Fatalf("ack against replaced offer error = %v, want ErrOfferMismatch", err)
	}
	mustAck(t, b, leasePacket("eth1", mac, "10.0.0.6", 120))
	binding, ok := b.Binding(mac)
	if !ok || binding.Address != "10.0.0.6" {
		t.Fatalf("binding = %+v/%v, want the latest address", binding, ok)
	}
	if !binding.ExpiresAt.Equal(snoopNow.Add(120 * time.Second)) {
		t.Fatalf("binding expiry = %v, want %v", binding.ExpiresAt, snoopNow.Add(120*time.Second))
	}
}

func TestBindingsListing(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	second := leasePacket("eth1", "02:00:00:00:00:02", "10.0.0.2", 600)
	first := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.1", 600)
	mustOffer(t, b, second)
	mustAck(t, b, second)
	mustOffer(t, b, first)
	mustAck(t, b, first)
	list := b.Bindings()
	if len(list) != 2 {
		t.Fatalf("Bindings length = %d, want 2", len(list))
	}
	if list[0].HardwareAddr != "02:00:00:00:00:01" || list[1].HardwareAddr != "02:00:00:00:00:02" {
		t.Fatalf("Bindings order = %q, %q, want ascending hardware address", list[0].HardwareAddr, list[1].HardwareAddr)
	}
	if !list[0].Active || !list[1].Active {
		t.Fatalf("Bindings reported inactive entries: %+v", list)
	}
}

func TestConcurrentOffersSinglePending(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.Offer(leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent offer error = %v, want nil", err)
		}
	}
	if stats := b.Stats(); stats.PendingOffers != 1 || stats.Bindings != 0 {
		t.Fatalf("stats after concurrent offers = %+v, want one pending offer", stats)
	}
}

func TestSnapshotRestorePreservesBindings(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	mustTrust(t, b, "eth2")
	mustOffer(t, b, leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60))
	bound := leasePacket("eth2", "02:00:00:00:00:02", "10.0.0.6", 1200)
	mustOffer(t, b, bound)
	mustAck(t, b, bound)
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDhcpSnoopingBinding(impl.SnoopingConfig{MaxBindings: 9})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if !restored.IsTrusted("eth1") || !restored.IsTrusted("eth2") {
		t.Fatal("restored table lost a trusted port")
	}
	binding, ok := restored.Binding("02:00:00:00:00:02")
	if !ok || !binding.ExpiresAt.Equal(snoopNow.Add(1200*time.Second)) {
		t.Fatalf("restored binding = %+v/%v, want the original expiry", binding, ok)
	}
	stats := restored.Stats()
	if stats.PendingOffers != 1 || stats.Bindings != 1 || stats.TrustedPorts != 2 {
		t.Fatalf("restored stats = %+v, want one pending offer, one binding and two ports", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	pkt := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60)
	mustOffer(t, b, pkt)
	mustAck(t, b, pkt)
	before := b.Stats()
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if after := b.Stats(); after != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", after, before)
	}
	if _, ok := b.Binding("02:00:00:00:00:01"); !ok {
		t.Fatal("bad restore removed the existing binding")
	}
}

func TestStatsCounters(t *testing.T) {
	b := newSnoop(4)
	mustTrust(t, b, "eth1")
	if _, err := b.Offer(leasePacket("eth2", "02:00:00:00:00:09", "10.0.0.9", 60)); err != nil {
		t.Fatalf("untrusted offer returned error: %v", err)
	}
	pkt := leasePacket("eth1", "02:00:00:00:00:01", "10.0.0.5", 60)
	mustOffer(t, b, pkt)
	mustAck(t, b, pkt)
	stats := b.Stats()
	if stats.TrustedPorts != 1 || stats.PendingOffers != 0 || stats.Bindings != 1 {
		t.Fatalf("stats = %+v, want one trusted port and one binding", stats)
	}
	if stats.Dropped != 1 || stats.Conflicts != 0 {
		t.Fatalf("drop/conflict counters = %d/%d, want 1/0", stats.Dropped, stats.Conflicts)
	}
}
