package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-net-11"
)

var guardNow = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)

func newGuard(cfg impl.GuardConfig) *impl.DhcpBindingLeaseGuard {
	g := impl.NewDhcpBindingLeaseGuard(cfg)
	g.SetNow(guardNow)
	return g
}

func trustPort(t *testing.T, g *impl.DhcpBindingLeaseGuard, port string) {
	t.Helper()
	if err := g.SetTrusted(port, true); err != nil {
		t.Fatalf("SetTrusted(%q, true) failed: %v", port, err)
	}
}

func learnBinding(t *testing.T, g *impl.DhcpBindingLeaseGuard, ip, mac, port, vlan string) impl.Binding {
	t.Helper()
	binding, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: ip, MAC: mac, Port: port, VLAN: vlan})
	if err != nil {
		t.Fatalf("HandleDHCP(%s/%s/%s/%s) failed: %v", ip, mac, port, vlan, err)
	}
	return binding
}

func TestSetTrustedValidatesAndCounts(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	if err := g.SetTrusted(" ", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank port error = %v, want ErrInvalidRequest", err)
	}
	if g.IsTrusted("port-1") {
		t.Fatal("unconfigured port reported as trusted")
	}
	trustPort(t, g, "port-1")
	if !g.IsTrusted("port-1") {
		t.Fatal("trusted port reported as untrusted")
	}
	if err := g.SetTrusted("port-1", true); err != nil {
		t.Fatalf("repeated trust assignment failed: %v", err)
	}
	if stats := g.Stats(); stats.TrustedPorts != 1 {
		t.Fatalf("trusted ports = %d, want 1", stats.TrustedPorts)
	}
	if err := g.SetTrusted("port-1", false); err != nil {
		t.Fatalf("untrust failed: %v", err)
	}
	if g.IsTrusted("port-1") {
		t.Fatal("port still reported as trusted after removal")
	}
	if stats := g.Stats(); stats.TrustedPorts != 0 {
		t.Fatalf("trusted ports after removal = %d, want 0", stats.TrustedPorts)
	}
}

func TestRequestFromUntrustedPortIsAllowedWithoutBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	binding, err := g.HandleDHCP(impl.DhcpMessage{Kind: "request", IP: "10.0.0.5", MAC: "aa:01", Port: "port-1", VLAN: "vlan-1"})
	if err != nil {
		t.Fatalf("request from untrusted port failed: %v", err)
	}
	if binding.Active || binding.IP != "" {
		t.Fatalf("request produced binding %+v, want an empty result", binding)
	}
	if _, ok := g.Lookup("10.0.0.5"); ok {
		t.Fatal("request created a binding")
	}
	if stats := g.Stats(); stats.Bindings != 0 || stats.Dropped != 0 {
		t.Fatalf("stats = %+v, want no bindings and no drops", stats)
	}
}

func TestReplyFromUntrustedPortIsDropped(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	_, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: "10.0.0.5", MAC: "aa:01", Port: "port-1", VLAN: "vlan-1"})
	if !errors.Is(err, impl.ErrUntrustedReply) {
		t.Fatalf("reply from untrusted port error = %v, want ErrUntrustedReply", err)
	}
	if _, ok := g.Lookup("10.0.0.5"); ok {
		t.Fatal("dropped reply still created a binding")
	}
	if stats := g.Stats(); stats.Bindings != 0 || stats.Dropped != 1 {
		t.Fatalf("stats = %+v, want one drop and no bindings", stats)
	}
}

func TestTrustedReplyLearnsFullBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	binding := learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	if !binding.Active || binding.Static {
		t.Fatalf("binding = %+v, want an active dynamic binding", binding)
	}
	if binding.IP != "10.0.0.5" || binding.MAC != "aa:01" || binding.Port != "port-1" || binding.VLAN != "vlan-1" {
		t.Fatalf("binding identity = %+v, want all four fields", binding)
	}
	if !binding.BoundAt.Equal(guardNow) {
		t.Fatalf("bound at = %v, want %v", binding.BoundAt, guardNow)
	}
	if !binding.ExpiresAt.Equal(guardNow.Add(10 * time.Minute)) {
		t.Fatalf("expires at = %v, want %v", binding.ExpiresAt, guardNow.Add(10*time.Minute))
	}
	stored, ok := g.Lookup("10.0.0.5")
	if !ok || stored.MAC != "aa:01" || stored.ExpiresAt != binding.ExpiresAt {
		t.Fatalf("Lookup = %+v/%v, want the learned binding", stored, ok)
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Conflicts != 0 {
		t.Fatalf("stats = %+v, want one binding and no conflict", stats)
	}
}

func TestConflictingReplyKeepsFirstBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	trustPort(t, g, "port-2")
	first := learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	_, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: "10.0.0.5", MAC: "bb:02", Port: "port-2", VLAN: "vlan-1"})
	if !errors.Is(err, impl.ErrBindingConflict) {
		t.Fatalf("conflicting reply error = %v, want ErrBindingConflict", err)
	}
	stored, ok := g.Lookup("10.0.0.5")
	if !ok || stored.MAC != "aa:01" || !stored.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatalf("binding after conflict = %+v/%v, want the first binding", stored, ok)
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Conflicts != 1 {
		t.Fatalf("stats = %+v, want one binding and one conflict", stats)
	}
}

func TestBindingBoundsPerPortAndPerVLAN(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 1, MaxBindingsPerVLAN: 2, BindingTTL: 10 * time.Minute})
	for _, port := range []string{"port-1", "port-2", "port-3"} {
		trustPort(t, g, port)
	}
	learnBinding(t, g, "10.0.0.1", "aa:01", "port-1", "vlan-1")
	if _, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: "10.0.0.2", MAC: "bb:02", Port: "port-1", VLAN: "vlan-1"}); !errors.Is(err, impl.ErrBindingLimit) {
		t.Fatalf("second binding on one port error = %v, want ErrBindingLimit", err)
	}
	learnBinding(t, g, "10.0.0.2", "bb:02", "port-2", "vlan-1")
	if _, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: "10.0.0.3", MAC: "cc:03", Port: "port-3", VLAN: "vlan-1"}); !errors.Is(err, impl.ErrBindingLimit) {
		t.Fatalf("third binding in one VLAN error = %v, want ErrBindingLimit", err)
	}
	if _, ok := g.Lookup("10.0.0.2"); !ok {
		t.Fatal("binding within the bounds is missing")
	}
	if _, ok := g.Lookup("10.0.0.3"); ok {
		t.Fatal("rejected binding was stored")
	}
	if stats := g.Stats(); stats.Bindings != 2 {
		t.Fatalf("bindings = %d, want 2", stats.Bindings)
	}
}

func TestAddressReplyRequiresExactBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	if err := g.HandleARP(impl.ArpPacket{SenderIP: "10.0.0.5", SenderMAC: "aa:01", Port: "port-1", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("matching address reply failed: %v", err)
	}
	cases := []impl.ArpPacket{
		{SenderIP: "10.0.0.5", SenderMAC: "bb:02", Port: "port-1", VLAN: "vlan-1"},
		{SenderIP: "10.0.0.5", SenderMAC: "aa:01", Port: "port-2", VLAN: "vlan-1"},
		{SenderIP: "10.0.0.5", SenderMAC: "aa:01", Port: "port-1", VLAN: "vlan-2"},
		{SenderIP: "10.0.0.9", SenderMAC: "aa:01", Port: "port-1", VLAN: "vlan-1"},
	}
	for _, pkt := range cases {
		if err := g.HandleARP(pkt); !errors.Is(err, impl.ErrArpMismatch) {
			t.Fatalf("mismatching reply %+v error = %v, want ErrArpMismatch", pkt, err)
		}
	}
	if stats := g.Stats(); stats.Dropped != len(cases) {
		t.Fatalf("dropped = %d, want %d", stats.Dropped, len(cases))
	}
}

func TestReleaseLeaseRemovesOnlyDynamicBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	if err := g.ReleaseLease("10.0.0.5", "aa:01"); err != nil {
		t.Fatalf("ReleaseLease failed: %v", err)
	}
	if _, ok := g.Lookup("10.0.0.5"); ok {
		t.Fatal("released binding is still present")
	}
	if err := g.HandleARP(impl.ArpPacket{SenderIP: "10.0.0.5", SenderMAC: "aa:01", Port: "port-1", VLAN: "vlan-1"}); !errors.Is(err, impl.ErrArpMismatch) {
		t.Fatalf("address reply after release error = %v, want ErrArpMismatch", err)
	}
	if err := g.ReleaseLease("10.0.0.5", "aa:01"); !errors.Is(err, impl.ErrBindingNotFound) {
		t.Fatalf("second release error = %v, want ErrBindingNotFound", err)
	}
	if stats := g.Stats(); stats.Bindings != 0 {
		t.Fatalf("bindings after release = %d, want 0", stats.Bindings)
	}
}

func TestStaticBindingIgnoresLeaseExpiry(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	if err := g.BindStatic(impl.Binding{IP: "10.0.0.9", MAC: "aa:09", Port: "port-9", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("BindStatic failed: %v", err)
	}
	g.SetNow(guardNow.Add(24 * time.Hour))
	stored, ok := g.Lookup("10.0.0.9")
	if !ok || !stored.Static || !stored.Active {
		t.Fatalf("static binding = %+v/%v, want an active static binding", stored, ok)
	}
	if !stored.ExpiresAt.IsZero() {
		t.Fatalf("static expires at = %v, want zero", stored.ExpiresAt)
	}
	if err := g.HandleARP(impl.ArpPacket{SenderIP: "10.0.0.9", SenderMAC: "aa:09", Port: "port-9", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("static address reply failed: %v", err)
	}
	if purged := g.PurgeExpired(); purged != 0 {
		t.Fatalf("purged = %d, want 0", purged)
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.StaticBindings != 1 {
		t.Fatalf("stats = %+v, want one static binding", stats)
	}
}

func TestDynamicBindingExpiresAndIsPurged(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	g.SetNow(guardNow.Add(10*time.Minute + time.Second))
	if _, ok := g.Lookup("10.0.0.5"); ok {
		t.Fatal("expired binding still reported as active")
	}
	if err := g.HandleARP(impl.ArpPacket{SenderIP: "10.0.0.5", SenderMAC: "aa:01", Port: "port-1", VLAN: "vlan-1"}); !errors.Is(err, impl.ErrArpMismatch) {
		t.Fatalf("expired address reply error = %v, want ErrArpMismatch", err)
	}
	if stats := g.Stats(); stats.Bindings != 0 {
		t.Fatalf("bindings before purge = %d, want 0", stats.Bindings)
	}
	if purged := g.PurgeExpired(); purged != 1 {
		t.Fatalf("purged = %d, want 1", purged)
	}
	if purged := g.PurgeExpired(); purged != 0 {
		t.Fatalf("second purge = %d, want 0", purged)
	}
	if stats := g.Stats(); stats.ExpiredRemoved != 1 {
		t.Fatalf("expired removed = %d, want 1", stats.ExpiredRemoved)
	}
}

func TestPurgeExpiredKeepsStaticBindings(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	if err := g.BindStatic(impl.Binding{IP: "10.0.0.9", MAC: "aa:09", Port: "port-9", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("BindStatic failed: %v", err)
	}
	g.SetNow(guardNow.Add(time.Hour))
	if purged := g.PurgeExpired(); purged != 1 {
		t.Fatalf("purged = %d, want 1", purged)
	}
	if _, ok := g.Lookup("10.0.0.5"); ok {
		t.Fatal("dynamic binding survived purge")
	}
	if _, ok := g.Lookup("10.0.0.9"); !ok {
		t.Fatal("static binding was purged")
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.StaticBindings != 1 || stats.ExpiredRemoved != 1 {
		t.Fatalf("stats = %+v, want one static binding and one removal", stats)
	}
}

func TestConcurrentRepeatedLearningKeepsOneBinding(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := g.HandleDHCP(impl.DhcpMessage{Kind: "reply", IP: "10.0.0.5", MAC: "aa:01", Port: "port-1", VLAN: "vlan-1"})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent learning error = %v, want nil", err)
		}
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Conflicts != 0 {
		t.Fatalf("stats = %+v, want exactly one binding", stats)
	}
}

func TestConcurrentConflictingLearningKeepsFirstWinner(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	trustPort(t, g, "port-2")
	const perGroup = 16
	var wg sync.WaitGroup
	errs := make(chan error, perGroup*2)
	for _, msg := range []impl.DhcpMessage{
		{Kind: "reply", IP: "10.0.0.5", MAC: "aa:01", Port: "port-1", VLAN: "vlan-1"},
		{Kind: "reply", IP: "10.0.0.5", MAC: "bb:02", Port: "port-2", VLAN: "vlan-1"},
	} {
		for i := 0; i < perGroup; i++ {
			msg := msg
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := g.HandleDHCP(msg)
				errs <- err
			}()
		}
	}
	wg.Wait()
	close(errs)
	successes := 0
	conflicts := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrBindingConflict):
			conflicts++
		default:
			t.Fatalf("unexpected concurrent error = %v", err)
		}
	}
	if successes != perGroup || conflicts != perGroup {
		t.Fatalf("successes/conflicts = %d/%d, want %d/%d", successes, conflicts, perGroup, perGroup)
	}
	stored, ok := g.Lookup("10.0.0.5")
	if !ok || (stored.MAC != "aa:01" && stored.MAC != "bb:02") {
		t.Fatalf("stored binding = %+v/%v, want one of the two contenders", stored, ok)
	}
	if stats := g.Stats(); stats.Bindings != 1 || stats.Conflicts != perGroup {
		t.Fatalf("stats = %+v, want one binding and %d conflicts", stats, perGroup)
	}
}

func TestSnapshotRestorePreservesBindingsAndTrust(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	dynamic := learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	if err := g.BindStatic(impl.Binding{IP: "10.0.0.9", MAC: "aa:09", Port: "port-9", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("BindStatic failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewDhcpBindingLeaseGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	restored.SetNow(guardNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !restored.IsTrusted("port-1") {
		t.Fatal("trusted port was not restored")
	}
	stored, ok := restored.Lookup("10.0.0.5")
	if !ok || stored.MAC != dynamic.MAC || !stored.ExpiresAt.Equal(dynamic.ExpiresAt) {
		t.Fatalf("restored dynamic binding = %+v/%v, want %+v", stored, ok, dynamic)
	}
	if stats := restored.Stats(); stats != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", stats, g.Stats())
	}
	restored.SetNow(guardNow.Add(time.Hour))
	if _, ok := restored.Lookup("10.0.0.5"); ok {
		t.Fatal("restored dynamic binding ignored its expiry time")
	}
	if _, ok := restored.Lookup("10.0.0.9"); !ok {
		t.Fatal("restored static binding is missing")
	}
	if err := restored.HandleARP(impl.ArpPacket{SenderIP: "10.0.0.9", SenderMAC: "aa:09", Port: "port-9", VLAN: "vlan-1"}); err != nil {
		t.Fatalf("restored static address reply failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	g := newGuard(impl.GuardConfig{MaxBindingsPerPort: 4, MaxBindingsPerVLAN: 8, BindingTTL: 10 * time.Minute})
	trustPort(t, g, "port-1")
	learnBinding(t, g, "10.0.0.5", "aa:01", "port-1", "vlan-1")
	before := g.Stats()
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := g.Lookup("10.0.0.5"); !ok {
		t.Fatal("binding was lost after a rejected restore")
	}
	if stats := g.Stats(); stats != before {
		t.Fatalf("stats after rejected restore = %+v, want %+v", stats, before)
	}
}
