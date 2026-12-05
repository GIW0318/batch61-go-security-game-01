package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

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

const (
	snapshotMagic   = "gsb/batch61-go-safety-sys-03/unix-peer-cred-guard"
	snapshotVersion = 1
)

const (
	auditConnect = "connect"
	auditAccept  = "accept"
	auditReject  = "reject"
	auditClose   = "close"
)

// connState is the fixed credential snapshot plus the FIFO pending queue of
// one connection.
type connState struct {
	peer  PeerCred
	queue []*Message
}

type guardSnapshot struct {
	Magic     string         `json:"magic"`
	Version   int            `json:"version"`
	NextSeq   int            `json:"next_seq"`
	Accepted  int            `json:"accepted"`
	Rejected  int            `json:"rejected"`
	DescCount int            `json:"desc_count"`
	AuditSeq  int            `json:"audit_seq"`
	Audit     []AuditEvent   `json:"audit"`
	Conns     []connSnapshot `json:"conns"`
}

type connSnapshot struct {
	ID      string    `json:"id"`
	Peer    PeerCred  `json:"peer"`
	Pending []Message `json:"pending"`
}

// UnixPeerCredGuard owns fixed peer credential snapshots, per-connection
// message buffers and the descriptor admission decisions.
type UnixPeerCredGuard struct {
	cfg        GuardConfig
	allowedUID map[int]struct{}
	allowedKnd map[DescriptorKind]struct{}
	now        time.Time
	mu         sync.Mutex

	conns     map[string]*connState
	nextSeq   int
	accepted  int
	rejected  int
	descCount int
	audit     []AuditEvent
	auditSeq  int
}

// NewUnixPeerCredGuard builds an empty guard with the given policy.
func NewUnixPeerCredGuard(cfg GuardConfig) *UnixPeerCredGuard {
	cfg = cloneConfig(cfg)
	allowedUID := make(map[int]struct{}, len(cfg.AllowedUIDs))
	for _, uid := range cfg.AllowedUIDs {
		allowedUID[uid] = struct{}{}
	}
	allowedKinds := make(map[DescriptorKind]struct{}, len(cfg.AllowedKinds))
	for _, kind := range cfg.AllowedKinds {
		allowedKinds[kind] = struct{}{}
	}
	return &UnixPeerCredGuard{
		cfg:        cfg,
		allowedUID: allowedUID,
		allowedKnd: allowedKinds,
		now:        time.Now(),
		conns:      make(map[string]*connState),
		nextSeq:    1,
	}
}

// Config returns a defensive copy of the policy the guard was built with.
func (g *UnixPeerCredGuard) Config() GuardConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneConfig(g.cfg)
}

// SetNow moves the module clock used for audit records.
func (g *UnixPeerCredGuard) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.mu.Unlock()
}

// Connect fixes the peer credential snapshot for one connection.
func (g *UnixPeerCredGuard) Connect(connID string, peer PeerCred) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if connID == "" {
		g.recordAudit(connID, auditReject, "connect rejected: empty connection id")
		return ErrInvalidRequest
	}
	if !peerCredValid(peer) {
		g.recordAudit(connID, auditReject, fmt.Sprintf("connect rejected: invalid credentials uid=%d gid=%d pid=%d", peer.UID, peer.GID, peer.PID))
		return ErrInvalidRequest
	}
	if _, ok := g.allowedUID[peer.UID]; !ok {
		g.recordAudit(connID, auditReject, fmt.Sprintf("connect rejected: uid %d is not in the allowed set", peer.UID))
		return ErrPeerDenied
	}
	if _, exists := g.conns[connID]; exists {
		g.recordAudit(connID, auditReject, "connect rejected: connection id already exists")
		return ErrConnExists
	}

	snapshot := clonePeer(peer)
	g.conns[connID] = &connState{peer: snapshot}
	g.recordAudit(connID, auditConnect, fmt.Sprintf("connected uid=%d gid=%d pid=%d groups=%v", snapshot.UID, snapshot.GID, snapshot.PID, snapshot.Groups))
	return nil
}

// CloseConnection closes one connection and discards its pending messages.
func (g *UnixPeerCredGuard) CloseConnection(connID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.conns[connID]
	if !ok {
		g.recordAudit(connID, auditReject, "close rejected: connection not found")
		return ErrConnNotFound
	}
	dropped := len(conn.queue)
	delete(g.conns, connID)
	g.recordAudit(connID, auditClose, fmt.Sprintf("connection closed; %d pending message(s) discarded", dropped))
	return nil
}

// Send admits one message and its descriptor set as a single group.
func (g *UnixPeerCredGuard) Send(connID string, payload []byte, descs []Descriptor) (Receipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.conns[connID]
	if !ok {
		g.recordAudit(connID, auditReject, "send rejected: connection not found or already closed")
		return Receipt{}, ErrConnNotFound
	}

	if g.cfg.MaxBytesPerMessage > 0 && len(payload) > g.cfg.MaxBytesPerMessage {
		return g.rejectSend(connID, ErrMessageTooLarge, fmt.Sprintf("payload bytes=%d exceeds MaxBytesPerMessage=%d", len(payload), g.cfg.MaxBytesPerMessage))
	}
	if g.cfg.MaxDescriptorsPerMessage > 0 && len(descs) > g.cfg.MaxDescriptorsPerMessage {
		return g.rejectSend(connID, ErrTooManyDescriptors, fmt.Sprintf("descriptor count=%d exceeds MaxDescriptorsPerMessage=%d", len(descs), g.cfg.MaxDescriptorsPerMessage))
	}

	admitted, err := g.admitDescriptors(conn.peer, descs)
	if err != nil {
		return g.rejectSend(connID, ErrDescriptorDenied, err.Error())
	}

	if g.cfg.MaxPendingMessages > 0 && len(conn.queue) >= g.cfg.MaxPendingMessages {
		return g.rejectSend(connID, ErrBufferFull, fmt.Sprintf("pending=%d reached MaxPendingMessages=%d", len(conn.queue), g.cfg.MaxPendingMessages))
	}

	seq := g.nextSeq
	g.nextSeq++
	message := &Message{
		Seq:         seq,
		Payload:     cloneBytes(payload),
		Descriptors: admitted,
	}
	conn.queue = append(conn.queue, message)
	g.accepted++
	g.descCount += len(admitted)
	g.recordAudit(connID, auditAccept, fmt.Sprintf("accepted seq=%d bytes=%d descriptors=%d", seq, len(payload), len(admitted)))

	return Receipt{Seq: seq, Bytes: len(payload), Descriptors: len(admitted)}, nil
}

// Receive removes and returns the oldest accepted message of a connection.
func (g *UnixPeerCredGuard) Receive(connID string) (Message, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.conns[connID]
	if !ok || len(conn.queue) == 0 {
		return Message{}, false
	}
	oldest := conn.queue[0]
	conn.queue[0] = nil
	conn.queue = conn.queue[1:]
	return Message{
		Seq:         oldest.Seq,
		Payload:     cloneBytes(oldest.Payload),
		Descriptors: cloneDescriptors(oldest.Descriptors),
	}, true
}

// PeerSnapshot returns the credential snapshot fixed at connect time.
func (g *UnixPeerCredGuard) PeerSnapshot(connID string) (PeerCred, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.conns[connID]
	if !ok {
		return PeerCred{}, false
	}
	return clonePeer(conn.peer), true
}

// Pending reports the number of accepted messages waiting on a connection.
func (g *UnixPeerCredGuard) Pending(connID string) int {
	g.mu.Lock()
	defer g.mu.Unlock()

	conn, ok := g.conns[connID]
	if !ok {
		return 0
	}
	return len(conn.queue)
}

// Stats reports connection and message counters.
func (g *UnixPeerCredGuard) Stats() GuardStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	pending := 0
	for _, conn := range g.conns {
		pending += len(conn.queue)
	}
	return GuardStats{
		Connections: len(g.conns),
		Accepted:    g.accepted,
		Rejected:    g.rejected,
		Pending:     pending,
		Descriptors: g.descCount,
	}
}

// AuditLog returns connection and message decisions in sequence order.
func (g *UnixPeerCredGuard) AuditLog() []AuditEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	return cloneAudit(g.audit)
}

// Snapshot exports connections, credential snapshots, pending messages and
// counters.
func (g *UnixPeerCredGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := guardSnapshot{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		NextSeq:   g.nextSeq,
		Accepted:  g.accepted,
		Rejected:  g.rejected,
		DescCount: g.descCount,
		AuditSeq:  g.auditSeq,
		Audit:     cloneAudit(g.audit),
		Conns:     make([]connSnapshot, 0, len(g.conns)),
	}

	connIDs := make([]string, 0, len(g.conns))
	for connID := range g.conns {
		connIDs = append(connIDs, connID)
	}
	sort.Strings(connIDs)

	for _, connID := range connIDs {
		conn := g.conns[connID]
		pending := make([]Message, 0, len(conn.queue))
		for _, message := range conn.queue {
			pending = append(pending, *cloneMessage(message))
		}
		snapshot.Conns = append(snapshot.Conns, connSnapshot{
			ID:      connID,
			Peer:    clonePeer(conn.peer),
			Pending: pending,
		})
	}

	data, err := json.Marshal(&snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode guard snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole connection state from a snapshot.
func (g *UnixPeerCredGuard) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	var snapshot guardSnapshot
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return ErrBadSnapshot
	}

	conns := make(map[string]*connState, len(snapshot.Conns))
	for _, entry := range snapshot.Conns {
		queue := make([]*Message, 0, len(entry.Pending))
		for index := range entry.Pending {
			message := entry.Pending[index]
			queue = append(queue, cloneMessage(&message))
		}
		conns[entry.ID] = &connState{peer: clonePeer(entry.Peer), queue: queue}
	}

	// Swap only after the whole payload decoded and validated, so a failed
	// restore leaves the live state untouched.
	g.conns = conns
	g.nextSeq = snapshot.NextSeq
	g.accepted = snapshot.Accepted
	g.rejected = snapshot.Rejected
	g.descCount = snapshot.DescCount
	g.audit = cloneAudit(snapshot.Audit)
	g.auditSeq = snapshot.AuditSeq
	return nil
}

// recordAudit appends one numbered audit event using the module clock.
// The caller holds g.mu.
func (g *UnixPeerCredGuard) recordAudit(connID, action, detail string) {
	g.auditSeq++
	g.audit = append(g.audit, AuditEvent{
		Seq:    g.auditSeq,
		ConnID: connID,
		Action: action,
		Detail: detail,
		At:     g.now,
	})
}

// rejectSend records one message-level rejection and returns the cause.
// The caller holds g.mu.
func (g *UnixPeerCredGuard) rejectSend(connID string, cause error, detail string) (Receipt, error) {
	g.rejected++
	g.recordAudit(connID, auditReject, detail)
	return Receipt{}, cause
}

// admitDescriptors validates the whole descriptor group against the fixed
// connection credential snapshot. It returns independent copies and never
// partially applies the group. The caller holds g.mu.
func (g *UnixPeerCredGuard) admitDescriptors(peer PeerCred, descs []Descriptor) ([]Descriptor, error) {
	admitted := make([]Descriptor, 0, len(descs))
	seenFDs := make(map[int]struct{}, len(descs))

	for _, descriptor := range descs {
		if descriptor.FD < 0 {
			return nil, fmt.Errorf("%w: fd=%d is negative", ErrDescriptorDenied, descriptor.FD)
		}
		if _, allowed := g.allowedKnd[descriptor.Kind]; !allowed {
			return nil, fmt.Errorf("%w: kind=%d is not allowed for fd=%d", ErrDescriptorDenied, descriptor.Kind, descriptor.FD)
		}
		if descriptor.OwnerUID != peer.UID {
			return nil, fmt.Errorf("%w: fd=%d owner uid=%d does not match fixed connection uid=%d", ErrDescriptorDenied, descriptor.FD, descriptor.OwnerUID, peer.UID)
		}
		if _, duplicate := seenFDs[descriptor.FD]; duplicate {
			return nil, fmt.Errorf("%w: duplicate descriptor fd=%d within one message", ErrDescriptorDenied, descriptor.FD)
		}
		seenFDs[descriptor.FD] = struct{}{}
		admitted = append(admitted, Descriptor{
			FD:       descriptor.FD,
			Kind:     descriptor.Kind,
			OwnerUID: descriptor.OwnerUID,
		})
	}
	return admitted, nil
}

func peerCredValid(peer PeerCred) bool {
	if peer.PID <= 0 || peer.GID < 0 {
		return false
	}
	for _, groupID := range peer.Groups {
		if groupID < 0 {
			return false
		}
	}
	return true
}

func validateSnapshot(snapshot *guardSnapshot) error {
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return errors.New("unrecognized snapshot payload")
	}
	if snapshot.NextSeq < 1 || snapshot.Accepted < 0 || snapshot.Rejected < 0 ||
		snapshot.DescCount < 0 || snapshot.AuditSeq < 0 {
		return errors.New("snapshot counters out of range")
	}
	if len(snapshot.Audit) > snapshot.AuditSeq {
		return errors.New("audit sequence shorter than event log")
	}
	for index, event := range snapshot.Audit {
		if event.Seq != index+1 {
			return errors.New("audit event sequence is not contiguous")
		}
	}
	connectionIDs := make(map[string]struct{}, len(snapshot.Conns))
	for _, entry := range snapshot.Conns {
		if entry.ID == "" {
			return errors.New("snapshot contains a connection with empty id")
		}
		if _, exists := connectionIDs[entry.ID]; exists {
			return errors.New("snapshot contains duplicate connection id")
		}
		connectionIDs[entry.ID] = struct{}{}
		if !peerCredValid(entry.Peer) {
			return errors.New("snapshot contains invalid peer credential")
		}
		for _, message := range entry.Pending {
			if message.Seq < 1 {
				return errors.New("snapshot contains a message without a sequence")
			}
		}
	}
	return nil
}

func cloneConfig(cfg GuardConfig) GuardConfig {
	cfg.AllowedUIDs = append([]int(nil), cfg.AllowedUIDs...)
	cfg.AllowedKinds = append([]DescriptorKind(nil), cfg.AllowedKinds...)
	return cfg
}

func clonePeer(peer PeerCred) PeerCred {
	peer.Groups = append([]int(nil), peer.Groups...)
	return peer
}

func cloneBytes(payload []byte) []byte {
	if payload == nil {
		return nil
	}
	cloned := make([]byte, len(payload))
	copy(cloned, payload)
	return cloned
}

func cloneDescriptors(descriptors []Descriptor) []Descriptor {
	if descriptors == nil {
		return nil
	}
	cloned := make([]Descriptor, len(descriptors))
	copy(cloned, descriptors)
	return cloned
}

func cloneMessage(message *Message) *Message {
	return &Message{
		Seq:         message.Seq,
		Payload:     cloneBytes(message.Payload),
		Descriptors: cloneDescriptors(message.Descriptors),
	}
}

func cloneAudit(events []AuditEvent) []AuditEvent {
	if events == nil {
		return nil
	}
	cloned := make([]AuditEvent, len(events))
	copy(cloned, events)
	return cloned
}
