package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while fixing peer credentials and admitting descriptor
// carrying messages.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrConnExists         = errors.New("connection already exists")
	ErrConnNotFound       = errors.New("connection not found")
	ErrPeerDenied         = errors.New("peer credential denied")
	ErrMessageTooLarge    = errors.New("message exceeds byte limit")
	ErrTooManyDescriptors = errors.New("descriptor count exceeds limit")
	ErrDescriptorDenied   = errors.New("descriptor denied")
	ErrBufferFull         = errors.New("pending message buffer full")
	ErrBadSnapshot        = errors.New("malformed snapshot")
)

// PeerCred is the peer identity fixed when a Unix domain connection opens.
type PeerCred struct {
	UID    int
	GID    int
	PID    int
	Groups []int
}

// DescriptorKind is the type of one transferred descriptor.
type DescriptorKind int

// Descriptor kinds admitted by the guard.
const (
	KindFile DescriptorKind = iota
	KindSocket
	KindPipe
	KindDevice
)

// Descriptor is one file descriptor sent with a message.
type Descriptor struct {
	FD       int
	Kind     DescriptorKind
	OwnerUID int
}

// GuardConfig carries the peer identity allow list, descriptor kinds and
// per-connection message bounds.
type GuardConfig struct {
	AllowedUIDs              []int
	AllowedKinds             []DescriptorKind
	MaxDescriptorsPerMessage int
	MaxBytesPerMessage       int
	MaxPendingMessages       int
}

// Message is one accepted message with its descriptor set.
type Message struct {
	Seq         int
	Payload     []byte
	Descriptors []Descriptor
}

// Receipt describes one accepted message.
type Receipt struct {
	Seq         int
	Bytes       int
	Descriptors int
}

// GuardStats reports connection and message counters.
type GuardStats struct {
	Connections int
	Accepted    int
	Rejected    int
	Pending     int
	Descriptors int
}

// AuditEvent is one connection or message decision.
type AuditEvent struct {
	Seq    int
	ConnID string
	Action string
	Detail string
	At     time.Time
}

// UnixPeerCredGuard owns fixed peer credential snapshots, per-connection
// message buffers and the descriptor admission decisions.
type UnixPeerCredGuard struct {
	cfg GuardConfig
	now time.Time
	mu  sync.Mutex
}

// NewUnixPeerCredGuard builds an empty guard with the given policy.
func NewUnixPeerCredGuard(cfg GuardConfig) *UnixPeerCredGuard {
	return &UnixPeerCredGuard{cfg: cfg}
}

// Config returns the policy the guard was built with.
func (g *UnixPeerCredGuard) Config() GuardConfig {
	return g.cfg
}

// SetNow moves the module clock used for audit records.
func (g *UnixPeerCredGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// Connect fixes the peer credential snapshot for one connection.
func (g *UnixPeerCredGuard) Connect(connID string, peer PeerCred) error {
	return errNotImplemented
}

// CloseConnection closes one connection and discards its pending messages.
func (g *UnixPeerCredGuard) CloseConnection(connID string) error {
	return errNotImplemented
}

// Send admits one message and its descriptor set as a single group.
func (g *UnixPeerCredGuard) Send(connID string, payload []byte, descs []Descriptor) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// Receive removes and returns the oldest accepted message of a connection.
func (g *UnixPeerCredGuard) Receive(connID string) (Message, bool) {
	return Message{}, false
}

// PeerSnapshot returns the credential snapshot fixed at connect time.
func (g *UnixPeerCredGuard) PeerSnapshot(connID string) (PeerCred, bool) {
	return PeerCred{}, false
}

// Pending reports the number of accepted messages waiting on a connection.
func (g *UnixPeerCredGuard) Pending(connID string) int {
	return 0
}

// Stats reports connection and message counters.
func (g *UnixPeerCredGuard) Stats() GuardStats {
	return GuardStats{}
}

// AuditLog returns connection and message decisions in sequence order.
func (g *UnixPeerCredGuard) AuditLog() []AuditEvent {
	return nil
}

// Snapshot exports connections, credential snapshots, pending messages and
// counters.
func (g *UnixPeerCredGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole connection state from a snapshot.
func (g *UnixPeerCredGuard) Restore(data []byte) error {
	return errNotImplemented
}
