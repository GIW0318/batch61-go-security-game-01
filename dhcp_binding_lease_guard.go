package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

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

	trusted        map[string]bool
	bindings       map[string]Binding
	expiredRemoved int
	conflicts      int
	dropped        int

	mu sync.Mutex
}

const (
	guardSnapshotMagic   = "gsb/dhcp-binding-lease-guard"
	guardSnapshotVersion = 1
)

type guardSnapshot struct {
	Magic        string     `json:"magic"`
	Version      int        `json:"version"`
	TrustedPorts []string   `json:"trusted_ports"`
	Bindings     []Binding  `json:"bindings"`
	Stats        GuardStats `json:"stats"`
}

// NewDhcpBindingLeaseGuard builds an empty guard with the given bounds.
func NewDhcpBindingLeaseGuard(cfg GuardConfig) *DhcpBindingLeaseGuard {
	return &DhcpBindingLeaseGuard{
		cfg:      cfg,
		trusted:  make(map[string]bool),
		bindings: make(map[string]Binding),
	}
}

// Config returns the bounds the guard was built with.
func (g *DhcpBindingLeaseGuard) Config() GuardConfig {
	return g.cfg
}

// SetNow moves the logical clock used for binding learning and expiry.
func (g *DhcpBindingLeaseGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// SetTrusted marks one port trusted or untrusted. Repeated assignment of the
// same state is accepted.
func (g *DhcpBindingLeaseGuard) SetTrusted(port string, trusted bool) error {
	if strings.TrimSpace(port) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if trusted {
		g.trusted[port] = true
	} else {
		delete(g.trusted, port)
	}
	return nil
}

// IsTrusted reports whether one port is trusted.
func (g *DhcpBindingLeaseGuard) IsTrusted(port string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.trusted[port]
}

// HandleDHCP validates one DHCP message. Requests are allowed from every port
// without learning a binding; replies are accepted only from trusted ports and
// learn a binding.
func (g *DhcpBindingLeaseGuard) HandleDHCP(msg DhcpMessage) (Binding, error) {
	if strings.TrimSpace(msg.Port) == "" {
		return Binding{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	switch msg.Kind {
	case "request":
		return Binding{}, nil
	case "reply":
		if !g.trusted[msg.Port] {
			g.dropped++
			return Binding{}, ErrUntrustedReply
		}
	default:
		return Binding{}, ErrInvalidRequest
	}

	if !validIdentity(msg.IP, msg.MAC, msg.Port, msg.VLAN) {
		return Binding{}, ErrInvalidRequest
	}

	now := g.now
	if existing, ok := g.bindings[msg.IP]; ok && bindingActive(existing, now) {
		if existing.Static {
			g.conflicts++
			return Binding{}, ErrBindingConflict
		}
		if existing.MAC != msg.MAC || existing.Port != msg.Port || existing.VLAN != msg.VLAN {
			g.conflicts++
			return Binding{}, ErrBindingConflict
		}

		existing.ExpiresAt = g.expiryFor(now)
		existing.Active = true
		g.bindings[msg.IP] = existing
		return existing, nil
	}

	learned := Binding{
		IP:        msg.IP,
		MAC:       msg.MAC,
		Port:      msg.Port,
		VLAN:      msg.VLAN,
		BoundAt:   now,
		ExpiresAt: g.expiryFor(now),
		Active:    true,
	}
	if g.exceedsLimits(learned, msg.IP) {
		return Binding{}, ErrBindingLimit
	}

	delete(g.bindings, msg.IP)
	g.bindings[msg.IP] = learned
	return learned, nil
}

// HandleARP validates one address resolution reply against the active binding
// of its sender address.
func (g *DhcpBindingLeaseGuard) HandleARP(pkt ArpPacket) error {
	if strings.TrimSpace(pkt.Port) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	binding, ok := g.bindings[pkt.SenderIP]
	if !ok || !bindingActive(binding, g.now) ||
		binding.MAC != pkt.SenderMAC ||
		binding.Port != pkt.Port ||
		binding.VLAN != pkt.VLAN {
		g.dropped++
		return ErrArpMismatch
	}
	return nil
}

// BindStatic installs a fixed binding. Static bindings do not expire.
func (g *DhcpBindingLeaseGuard) BindStatic(b Binding) error {
	if !validIdentity(b.IP, b.MAC, b.Port, b.VLAN) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	b.Static = true
	b.BoundAt = g.now
	b.ExpiresAt = time.Time{}
	b.Active = true

	if existing, ok := g.bindings[b.IP]; ok {
		if existing.Static {
			if sameTuple(existing, b) {
				return nil
			}
			return ErrBindingConflict
		}
	}

	if g.exceedsLimits(b, b.IP) {
		return ErrBindingLimit
	}

	g.bindings[b.IP] = b
	return nil
}

// ReleaseLease removes the dynamic binding matching one address and hardware
// address.
func (g *DhcpBindingLeaseGuard) ReleaseLease(ip, mac string) error {
	if strings.TrimSpace(ip) == "" || strings.TrimSpace(mac) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	binding, ok := g.bindings[ip]
	if !ok || !bindingActive(binding, g.now) || binding.MAC != mac {
		return ErrBindingNotFound
	}
	if binding.Static {
		return ErrStaticBinding
	}

	delete(g.bindings, ip)
	return nil
}

// Lookup returns the active binding of one address.
func (g *DhcpBindingLeaseGuard) Lookup(ip string) (Binding, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	binding, ok := g.bindings[ip]
	if !ok || !bindingActive(binding, g.now) {
		return Binding{}, false
	}
	binding.Active = true
	return binding, true
}

// PurgeExpired removes every expired dynamic binding and reports how many were
// removed.
func (g *DhcpBindingLeaseGuard) PurgeExpired() int {
	g.mu.Lock()
	defer g.mu.Unlock()

	removed := 0
	for ip, binding := range g.bindings {
		if binding.Static || bindingActive(binding, g.now) {
			continue
		}
		delete(g.bindings, ip)
		removed++
	}
	g.expiredRemoved += removed
	return removed
}

// Stats reports trusted ports, active bindings and counters.
func (g *DhcpBindingLeaseGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statsLocked()
}

// Snapshot exports trusted ports, bindings, expiry times and counters.
func (g *DhcpBindingLeaseGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	ports := make([]string, 0, len(g.trusted))
	for port := range g.trusted {
		ports = append(ports, port)
	}
	sort.Strings(ports)

	bindings := make([]Binding, 0, len(g.bindings))
	for _, binding := range g.bindings {
		bindings = append(bindings, binding)
	}
	sort.Slice(bindings, func(i, j int) bool {
		return bindings[i].IP < bindings[j].IP
	})

	return json.Marshal(guardSnapshot{
		Magic:        guardSnapshotMagic,
		Version:      guardSnapshotVersion,
		TrustedPorts: ports,
		Bindings:     bindings,
		Stats:        g.statsLocked(),
	})
}

// Restore replaces the guard state from a snapshot.
func (g *DhcpBindingLeaseGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap guardSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != guardSnapshotMagic || snap.Version != guardSnapshotVersion {
		return ErrBadSnapshot
	}
	if snap.Stats.TrustedPorts < 0 ||
		snap.Stats.Bindings < 0 ||
		snap.Stats.StaticBindings < 0 ||
		snap.Stats.ExpiredRemoved < 0 ||
		snap.Stats.Conflicts < 0 ||
		snap.Stats.Dropped < 0 {
		return ErrBadSnapshot
	}

	trusted := make(map[string]bool, len(snap.TrustedPorts))
	for _, port := range snap.TrustedPorts {
		if strings.TrimSpace(port) == "" {
			return ErrBadSnapshot
		}
		if trusted[port] {
			return ErrBadSnapshot
		}
		trusted[port] = true
	}

	bindings := make(map[string]Binding, len(snap.Bindings))
	for _, binding := range snap.Bindings {
		if !validIdentity(binding.IP, binding.MAC, binding.Port, binding.VLAN) {
			return ErrBadSnapshot
		}
		if _, exists := bindings[binding.IP]; exists {
			return ErrBadSnapshot
		}
		if binding.Static {
			binding.ExpiresAt = time.Time{}
		}
		bindings[binding.IP] = binding
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.trusted = trusted
	g.bindings = bindings
	g.expiredRemoved = snap.Stats.ExpiredRemoved
	g.conflicts = snap.Stats.Conflicts
	g.dropped = snap.Stats.Dropped
	return nil
}

func (g *DhcpBindingLeaseGuard) expiryFor(now time.Time) time.Time {
	if g.cfg.BindingTTL <= 0 {
		return time.Time{}
	}
	return now.Add(g.cfg.BindingTTL)
}

func (g *DhcpBindingLeaseGuard) exceedsLimits(candidate Binding, ignoreIP string) bool {
	perPort := 0
	perVLAN := 0
	for ip, binding := range g.bindings {
		if ip == ignoreIP || !bindingActive(binding, g.now) {
			continue
		}
		if binding.Port == candidate.Port {
			perPort++
		}
		if binding.VLAN == candidate.VLAN {
			perVLAN++
		}
	}
	return (g.cfg.MaxBindingsPerPort > 0 && perPort >= g.cfg.MaxBindingsPerPort) ||
		(g.cfg.MaxBindingsPerVLAN > 0 && perVLAN >= g.cfg.MaxBindingsPerVLAN)
}

func (g *DhcpBindingLeaseGuard) statsLocked() GuardStats {
	stats := GuardStats{
		TrustedPorts:   len(g.trusted),
		ExpiredRemoved: g.expiredRemoved,
		Conflicts:      g.conflicts,
		Dropped:        g.dropped,
	}
	for _, binding := range g.bindings {
		if !bindingActive(binding, g.now) {
			continue
		}
		stats.Bindings++
		if binding.Static {
			stats.StaticBindings++
		}
	}
	return stats
}

func bindingActive(binding Binding, now time.Time) bool {
	if binding.Static || binding.ExpiresAt.IsZero() {
		return true
	}
	return now.Before(binding.ExpiresAt)
}

func validIdentity(ip, mac, port, vlan string) bool {
	return strings.TrimSpace(ip) != "" &&
		strings.TrimSpace(mac) != "" &&
		strings.TrimSpace(port) != "" &&
		strings.TrimSpace(vlan) != ""
}

func sameTuple(a, b Binding) bool {
	return a.IP == b.IP && a.MAC == b.MAC && a.Port == b.Port && a.VLAN == b.VLAN
}
