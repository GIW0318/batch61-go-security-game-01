package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// DhcpSnoopingBinding owns trusted ports, pending offer/ack pairs and the
// address lease bindings built from them.
type DhcpSnoopingBinding struct {
	cfg SnoopingConfig
	now time.Time
	mu  sync.Mutex
}

// NewDhcpSnoopingBinding builds an empty binding table with the given bound.
func NewDhcpSnoopingBinding(cfg SnoopingConfig) *DhcpSnoopingBinding {
	return &DhcpSnoopingBinding{cfg: cfg}
}

// Config returns the limits the table was built with.
func (b *DhcpSnoopingBinding) Config() SnoopingConfig {
	return b.cfg
}

// SetNow moves the module clock used for binding expiry.
func (b *DhcpSnoopingBinding) SetNow(now time.Time) {
	b.now = now
}

// TrustPort marks one ingress port as trusted.
func (b *DhcpSnoopingBinding) TrustPort(port string) error {
	return errNotImplemented
}

// UntrustPort removes trust from one port.
func (b *DhcpSnoopingBinding) UntrustPort(port string) error {
	return errNotImplemented
}

// IsTrusted reports whether one port is trusted.
func (b *DhcpSnoopingBinding) IsTrusted(port string) bool {
	return false
}

// Offer records a pending offer seen on a trusted port.
func (b *DhcpSnoopingBinding) Offer(pkt LeasePacket) (PacketVerdict, error) {
	return PacketVerdict{}, errNotImplemented
}

// Ack pairs with a pending offer and establishes a binding.
func (b *DhcpSnoopingBinding) Ack(pkt LeasePacket) (PacketVerdict, error) {
	return PacketVerdict{}, errNotImplemented
}

// Binding returns the live binding of one hardware address.
func (b *DhcpSnoopingBinding) Binding(hardwareAddr string) (LeaseBinding, bool) {
	return LeaseBinding{}, false
}

// Bindings returns every live binding ordered by hardware address.
func (b *DhcpSnoopingBinding) Bindings() []LeaseBinding {
	return nil
}

// Release removes the binding of one hardware address.
func (b *DhcpSnoopingBinding) Release(hardwareAddr string) error {
	return errNotImplemented
}

// Expire drops every binding whose lease already elapsed.
func (b *DhcpSnoopingBinding) Expire() int {
	return 0
}

// Stats reports trusted ports, pending offers, bindings, drops and conflicts.
func (b *DhcpSnoopingBinding) Stats() SnoopingStats {
	return SnoopingStats{}
}

// Snapshot exports trusted ports, pending offers and bindings.
func (b *DhcpSnoopingBinding) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole table state from a snapshot.
func (b *DhcpSnoopingBinding) Restore(data []byte) error {
	return errNotImplemented
}
