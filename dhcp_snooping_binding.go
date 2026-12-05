package task

import (
	"encoding/json"
	"errors"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while configuring ports and pairing lease messages.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrPortUnknown     = errors.New("port not trusted")
	ErrNoPendingOffer  = errors.New("no pending offer")
	ErrOfferMismatch   = errors.New("ack does not match pending offer")
	ErrAddressConflict = errors.New("hardware address bound on another port")
	ErrBindingBudget   = errors.New("binding budget exhausted")
	ErrBindingNotFound = errors.New("binding not found")
	ErrBadSnapshot     = errors.New("malformed binding snapshot")
)

const snapshotVersion = 1

// SnoopingConfig bounds the number of live bindings. A non-positive value
// means no bound.
type SnoopingConfig struct {
	MaxBindings int
}

// LeasePacket is one address assignment message seen on an ingress port.
type LeasePacket struct {
	Port         string
	HardwareAddr string
	Address      string
	LeaseSeconds int
	ClaimedPort  string
}

// PacketVerdict reports whether a packet was accepted or dropped.
type PacketVerdict struct {
	Port         string
	HardwareAddr string
	Accepted     bool
	Dropped      bool
	Reason       string
}

// LeaseBinding is one address-to-port-to-hardware mapping.
type LeaseBinding struct {
	Port         string
	HardwareAddr string
	Address      string
	Generation   int
	ExpiresAt    time.Time
	Active       bool
}

// SnoopingStats reports the current port and binding occupancy.
type SnoopingStats struct {
	TrustedPorts  int
	PendingOffers int
	Bindings      int
	Dropped       int
	Conflicts     int
}

// pendingOffer is an offer waiting for its matching ack.
type pendingOffer struct {
	Port         string `json:"port"`
	HardwareAddr string `json:"hardware_addr"`
	Address      string `json:"address"`
	LeaseSeconds int    `json:"lease_seconds"`
}

// bindingSnapshot is the serialized form of the whole table state.
type bindingSnapshot struct {
	Version      int            `json:"version"`
	Config       SnoopingConfig `json:"config"`
	Now          time.Time      `json:"now"`
	TrustedPorts []string       `json:"trusted_ports"`
	Pending      []pendingOffer `json:"pending_offers"`
	Bindings     []LeaseBinding `json:"bindings"`
	Dropped      int            `json:"dropped"`
	Conflicts    int            `json:"conflicts"`
}

// DhcpSnoopingBinding owns trusted ports, pending offer/ack pairs and the
// address lease bindings built from them.
type DhcpSnoopingBinding struct {
	cfg       SnoopingConfig
	now       time.Time
	mu        sync.Mutex
	trusted   map[string]struct{}
	pending   map[string]pendingOffer
	bindings  map[string]LeaseBinding
	dropped   int
	conflicts int
}

// NewDhcpSnoopingBinding builds an empty binding table with the given bound.
func NewDhcpSnoopingBinding(cfg SnoopingConfig) *DhcpSnoopingBinding {
	return &DhcpSnoopingBinding{
		cfg:      cfg,
		trusted:  make(map[string]struct{}),
		pending:  make(map[string]pendingOffer),
		bindings: make(map[string]LeaseBinding),
	}
}

// Config returns the limits the table was built with.
func (b *DhcpSnoopingBinding) Config() SnoopingConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

// SetNow moves the module clock used for binding expiry.
func (b *DhcpSnoopingBinding) SetNow(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.now = now
}

// TrustPort marks one ingress port as trusted.
func (b *DhcpSnoopingBinding) TrustPort(port string) error {
	if strings.TrimSpace(port) == "" {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.trusted[port] = struct{}{}
	return nil
}

// UntrustPort removes trust from one port.
func (b *DhcpSnoopingBinding) UntrustPort(port string) error {
	if strings.TrimSpace(port) == "" {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.trusted[port]; !ok {
		return ErrPortUnknown
	}
	delete(b.trusted, port)
	return nil
}

// IsTrusted reports whether one port is trusted.
func (b *DhcpSnoopingBinding) IsTrusted(port string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, ok := b.trusted[port]
	return ok
}

// validatePacket checks the packet fields and returns the canonical hardware
// address. No state is touched when validation fails.
func validatePacket(pkt LeasePacket) (string, error) {
	if strings.TrimSpace(pkt.Port) == "" {
		return "", ErrInvalidRequest
	}
	hw, err := net.ParseMAC(pkt.HardwareAddr)
	if err != nil || len(hw) != 6 {
		return "", ErrInvalidRequest
	}
	if net.ParseIP(pkt.Address) == nil {
		return "", ErrInvalidRequest
	}
	if pkt.LeaseSeconds < 1 {
		return "", ErrInvalidRequest
	}
	return hw.String(), nil
}

func pendingKey(port, mac string) string {
	return port + "\x00" + mac
}

// expiredLocked reports whether the binding's lease has elapsed at the
// current module clock. The caller must hold the lock.
func (b *DhcpSnoopingBinding) expiredLocked(binding LeaseBinding) bool {
	return !binding.ExpiresAt.After(b.now)
}

// liveBindingsLocked counts bindings whose lease has not elapsed. The caller
// must hold the lock.
func (b *DhcpSnoopingBinding) liveBindingsLocked() int {
	count := 0
	for _, binding := range b.bindings {
		if !b.expiredLocked(binding) {
			count++
		}
	}
	return count
}

// Offer records a pending offer seen on a trusted port.
func (b *DhcpSnoopingBinding) Offer(pkt LeasePacket) (PacketVerdict, error) {
	mac, err := validatePacket(pkt)
	if err != nil {
		return PacketVerdict{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	verdict := PacketVerdict{Port: pkt.Port, HardwareAddr: mac}
	if _, ok := b.trusted[pkt.Port]; !ok {
		verdict.Dropped = true
		verdict.Reason = "untrusted port"
		b.dropped++
		return verdict, nil
	}
	b.pending[pendingKey(pkt.Port, mac)] = pendingOffer{
		Port:         pkt.Port,
		HardwareAddr: mac,
		Address:      pkt.Address,
		LeaseSeconds: pkt.LeaseSeconds,
	}
	verdict.Accepted = true
	return verdict, nil
}

// Ack pairs with a pending offer and establishes a binding.
func (b *DhcpSnoopingBinding) Ack(pkt LeasePacket) (PacketVerdict, error) {
	mac, err := validatePacket(pkt)
	if err != nil {
		return PacketVerdict{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	verdict := PacketVerdict{Port: pkt.Port, HardwareAddr: mac}
	if _, ok := b.trusted[pkt.Port]; !ok {
		verdict.Dropped = true
		verdict.Reason = "untrusted port"
		b.dropped++
		return verdict, nil
	}
	if existing, ok := b.bindings[mac]; ok && !b.expiredLocked(existing) {
		if existing.Port == pkt.Port && existing.Address == pkt.Address {
			verdict.Accepted = true
			return verdict, nil
		}
		b.conflicts++
		return PacketVerdict{}, ErrAddressConflict
	}
	key := pendingKey(pkt.Port, mac)
	offer, ok := b.pending[key]
	if !ok {
		return PacketVerdict{}, ErrNoPendingOffer
	}
	if offer.Address != pkt.Address || offer.LeaseSeconds != pkt.LeaseSeconds {
		return PacketVerdict{}, ErrOfferMismatch
	}
	if b.cfg.MaxBindings > 0 && b.liveBindingsLocked() >= b.cfg.MaxBindings {
		return PacketVerdict{}, ErrBindingBudget
	}
	b.bindings[mac] = LeaseBinding{
		Port:         pkt.Port,
		HardwareAddr: mac,
		Address:      pkt.Address,
		Generation:   1,
		ExpiresAt:    b.now.Add(time.Duration(pkt.LeaseSeconds) * time.Second),
		Active:       true,
	}
	delete(b.pending, key)
	verdict.Accepted = true
	return verdict, nil
}

// Binding returns the live binding of one hardware address.
func (b *DhcpSnoopingBinding) Binding(hardwareAddr string) (LeaseBinding, bool) {
	hw, err := net.ParseMAC(hardwareAddr)
	if err != nil || len(hw) != 6 {
		return LeaseBinding{}, false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	binding, ok := b.bindings[hw.String()]
	if !ok || b.expiredLocked(binding) {
		return LeaseBinding{}, false
	}
	return binding, true
}

// Bindings returns every live binding ordered by hardware address.
func (b *DhcpSnoopingBinding) Bindings() []LeaseBinding {
	b.mu.Lock()
	defer b.mu.Unlock()
	var list []LeaseBinding
	for _, binding := range b.bindings {
		if !b.expiredLocked(binding) {
			list = append(list, binding)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].HardwareAddr < list[j].HardwareAddr
	})
	return list
}

// Release removes the binding of one hardware address.
func (b *DhcpSnoopingBinding) Release(hardwareAddr string) error {
	hw, err := net.ParseMAC(hardwareAddr)
	if err != nil || len(hw) != 6 {
		return ErrInvalidRequest
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.bindings[hw.String()]; !ok {
		return ErrBindingNotFound
	}
	delete(b.bindings, hw.String())
	return nil
}

// Expire drops every binding whose lease already elapsed.
func (b *DhcpSnoopingBinding) Expire() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	removed := 0
	for mac, binding := range b.bindings {
		if b.expiredLocked(binding) {
			delete(b.bindings, mac)
			removed++
		}
	}
	return removed
}

// Stats reports trusted ports, pending offers, bindings, drops and conflicts.
func (b *DhcpSnoopingBinding) Stats() SnoopingStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return SnoopingStats{
		TrustedPorts:  len(b.trusted),
		PendingOffers: len(b.pending),
		Bindings:      b.liveBindingsLocked(),
		Dropped:       b.dropped,
		Conflicts:     b.conflicts,
	}
}

// Snapshot exports trusted ports, pending offers and bindings.
func (b *DhcpSnoopingBinding) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	snap := bindingSnapshot{
		Version:   snapshotVersion,
		Config:    b.cfg,
		Now:       b.now,
		Dropped:   b.dropped,
		Conflicts: b.conflicts,
	}
	for port := range b.trusted {
		snap.TrustedPorts = append(snap.TrustedPorts, port)
	}
	sort.Strings(snap.TrustedPorts)
	for _, offer := range b.pending {
		snap.Pending = append(snap.Pending, offer)
	}
	sort.Slice(snap.Pending, func(i, j int) bool {
		if snap.Pending[i].Port != snap.Pending[j].Port {
			return snap.Pending[i].Port < snap.Pending[j].Port
		}
		return snap.Pending[i].HardwareAddr < snap.Pending[j].HardwareAddr
	})
	for _, binding := range b.bindings {
		snap.Bindings = append(snap.Bindings, binding)
	}
	sort.Slice(snap.Bindings, func(i, j int) bool {
		return snap.Bindings[i].HardwareAddr < snap.Bindings[j].HardwareAddr
	})
	return json.Marshal(snap)
}

// Restore replaces the whole table state from a snapshot.
func (b *DhcpSnoopingBinding) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap bindingSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	trusted := make(map[string]struct{}, len(snap.TrustedPorts))
	for _, port := range snap.TrustedPorts {
		if strings.TrimSpace(port) == "" {
			return ErrBadSnapshot
		}
		trusted[port] = struct{}{}
	}
	pending := make(map[string]pendingOffer, len(snap.Pending))
	for _, offer := range snap.Pending {
		mac, err := validatePacket(LeasePacket{
			Port:         offer.Port,
			HardwareAddr: offer.HardwareAddr,
			Address:      offer.Address,
			LeaseSeconds: offer.LeaseSeconds,
		})
		if err != nil {
			return ErrBadSnapshot
		}
		offer.HardwareAddr = mac
		pending[pendingKey(offer.Port, mac)] = offer
	}
	bindings := make(map[string]LeaseBinding, len(snap.Bindings))
	for _, binding := range snap.Bindings {
		hw, err := net.ParseMAC(binding.HardwareAddr)
		if err != nil || len(hw) != 6 {
			return ErrBadSnapshot
		}
		if strings.TrimSpace(binding.Port) == "" || net.ParseIP(binding.Address) == nil {
			return ErrBadSnapshot
		}
		binding.HardwareAddr = hw.String()
		bindings[binding.HardwareAddr] = binding
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg = snap.Config
	b.now = snap.Now
	b.trusted = trusted
	b.pending = pending
	b.bindings = bindings
	b.dropped = snap.Dropped
	b.conflicts = snap.Conflicts
	return nil
}
