package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring trusted ports, learning bindings and
// checking address resolution replies.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrUntrustedReply  = errors.New("dhcp reply on untrusted port")
	ErrBindingConflict = errors.New("binding conflict")
	ErrBindingLimit    = errors.New("binding limit reached")
	ErrArpMismatch     = errors.New("arp reply does not match binding")
	ErrBindingNotFound = errors.New("binding not found")
	ErrStaticBinding   = errors.New("static binding cannot be released")
	ErrBadSnapshot     = errors.New("malformed snooping snapshot")
)

// GuardConfig carries the per-port and per-VLAN binding bounds and the lease
// duration applied to dynamically learned bindings. A non-positive bound means
// no bound; a non-positive lease duration means bindings do not expire.
type GuardConfig struct {
	MaxBindingsPerPort int
	MaxBindingsPerVLAN int
	BindingTTL         time.Duration
}

// Binding is one address, hardware address, port and VLAN association.
type Binding struct {
	IP        string
	MAC       string
	Port      string
	VLAN      string
	Static    bool
	BoundAt   time.Time
	ExpiresAt time.Time
	Active    bool
}

// DhcpMessage is one request, reply or release observed on a port.
type DhcpMessage struct {
	Kind string
	IP   string
	MAC  string
	Port string
	VLAN string
}

// ArpPacket is one address resolution reply observed on a port.
type ArpPacket struct {
	SenderIP  string
	SenderMAC string
	Port      string
	VLAN      string
}

// GuardStats reports the current trusted ports, bindings and counters.
type GuardStats struct {
	TrustedPorts   int
	Bindings       int
	StaticBindings int
	ExpiredRemoved int
	Conflicts      int
	Dropped        int
}

// DhcpBindingLeaseGuard owns trusted ports, learned bindings and address
// resolution checks.
type DhcpBindingLeaseGuard struct {
	cfg GuardConfig
	now time.Time
	mu  sync.Mutex
}

// NewDhcpBindingLeaseGuard builds an empty guard with the given bounds.
func NewDhcpBindingLeaseGuard(cfg GuardConfig) *DhcpBindingLeaseGuard {
	return &DhcpBindingLeaseGuard{cfg: cfg}
}

// Config returns the bounds the guard was built with.
func (g *DhcpBindingLeaseGuard) Config() GuardConfig {
	return g.cfg
}

// SetNow moves the logical clock used for binding learning and expiry.
func (g *DhcpBindingLeaseGuard) SetNow(now time.Time) {
	g.now = now
}

// SetTrusted marks one port trusted or untrusted. Repeated assignment of the
// same state is accepted.
func (g *DhcpBindingLeaseGuard) SetTrusted(port string, trusted bool) error {
	return errNotImplemented
}

// IsTrusted reports whether one port is trusted.
func (g *DhcpBindingLeaseGuard) IsTrusted(port string) bool {
	return false
}

// HandleDHCP validates one DHCP message. Requests are allowed from every port
// without learning a binding; replies are accepted only from trusted ports and
// learn a binding.
func (g *DhcpBindingLeaseGuard) HandleDHCP(msg DhcpMessage) (Binding, error) {
	return Binding{}, errNotImplemented
}

// HandleARP validates one address resolution reply against the active binding
// of its sender address.
func (g *DhcpBindingLeaseGuard) HandleARP(pkt ArpPacket) error {
	return errNotImplemented
}

// BindStatic installs a fixed binding. Static bindings do not expire.
func (g *DhcpBindingLeaseGuard) BindStatic(b Binding) error {
	return errNotImplemented
}

// ReleaseLease removes the dynamic binding matching one address and hardware
// address.
func (g *DhcpBindingLeaseGuard) ReleaseLease(ip, mac string) error {
	return errNotImplemented
}

// Lookup returns the active binding of one address.
func (g *DhcpBindingLeaseGuard) Lookup(ip string) (Binding, bool) {
	return Binding{}, false
}

// PurgeExpired removes every expired dynamic binding and reports how many were
// removed.
func (g *DhcpBindingLeaseGuard) PurgeExpired() int {
	return 0
}

// Stats reports trusted ports, active bindings and counters.
func (g *DhcpBindingLeaseGuard) Stats() GuardStats {
	return GuardStats{}
}

// Snapshot exports trusted ports, bindings, expiry times and counters.
func (g *DhcpBindingLeaseGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the guard state from a snapshot.
func (g *DhcpBindingLeaseGuard) Restore(data []byte) error {
	return errNotImplemented
}
