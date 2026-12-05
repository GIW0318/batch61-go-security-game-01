package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering peers, admitting handles, transferring
// rights and restoring snapshots.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPeerExists       = errors.New("peer already registered")
	ErrPeerLimit        = errors.New("peer budget exhausted")
	ErrPeerNotFound     = errors.New("peer not found")
	ErrHandleExists     = errors.New("handle already open")
	ErrHandleNotFound   = errors.New("handle not found")
	ErrHandleLimit      = errors.New("open handle budget exhausted")
	ErrHandleClosed     = errors.New("handle is closed")
	ErrStaleGeneration  = errors.New("stale handle generation")
	ErrStaleHandle      = errors.New("handle was invalidated with its lineage")
	ErrRightsEscalation = errors.New("requested rights exceed the source rights")
	ErrRightsDenied     = errors.New("effective rights are empty")
	ErrDupDenied        = errors.New("source handle lacks the duplicate right")
	ErrPassDenied       = errors.New("source handle lacks the pass right")
	ErrChannelExists    = errors.New("channel already registered")
	ErrChannelLimit     = errors.New("channel budget exhausted")
	ErrNoChannel        = errors.New("no channel registered for the direction")
	ErrHandoffNotFound  = errors.New("transfer record not found")
	ErrHandoffClosed    = errors.New("transfer record is closed")
	ErrHandoffConflict  = errors.New("transfer record exists with different rights")
	ErrPendingLimit     = errors.New("pending transfer budget exhausted")
	ErrLineageDepth     = errors.New("lineage depth exhausted")
	ErrBadSnapshot      = errors.New("malformed arbiter snapshot")
)

// Rights is a bit set of descriptor capabilities.
type Rights uint32

// Individual descriptor capabilities.
const (
	RightRead Rights = 1 << iota
	RightWrite
	RightDup
	RightPass
)

// Handle states.
const (
	HandleOpen    = "open"
	HandleClosed  = "closed"
	HandleRevoked = "revoked"
)

// Transfer record states.
const (
	HandoffPending  = "pending"
	HandoffAccepted = "accepted"
	HandoffDeclined = "declined"
	HandoffVoid     = "void"
)

// ArbiterConfig carries the peer, handle, channel, pending and lineage
// budgets. Non-positive values mean no bound.
type ArbiterConfig struct {
	MaxPeers          int
	MaxHandlesPerPeer int
	MaxChannels       int
	MaxPendingPerPeer int
	MaxLineageDepth   int
}

// Peer is one registered process with its capability ceiling.
type Peer struct {
	ID          string
	Caps        Rights
	OpenHandles int
}

// HandleRef identifies one handle instance. The generation distinguishes
// instances that reuse the same handle identifier.
type HandleRef struct {
	Peer   string
	Handle string
	Gen    uint64
}

// Handle is the observable state of one handle instance.
type Handle struct {
	Peer   string
	Handle string
	Gen    uint64
	Rights Rights
	Status string
	Depth  int
}

// Channel is a one-way transfer policy between two peers.
type Channel struct {
	From   string
	To     string
	Policy Rights
}

// OfferRequest asks to transfer one handle to another peer.
type OfferRequest struct {
	Sender   HandleRef
	Receiver string
	Rights   Rights
}

// Handoff is one transfer record.
type Handoff struct {
	ID        string
	Sender    HandleRef
	Receiver  string
	Requested Rights
	Effective Rights
	Status    string
	Depth     int
}

// Receipt is returned when a pending transfer is accepted.
type Receipt struct {
	HandoffID string
	Sender    HandleRef
	Receiver  string
	Child     HandleRef
	Rights    Rights
	Depth     int
}

// ArbiterStats reports peer, channel, handle and transfer occupancy.
type ArbiterStats struct {
	Peers       int
	Channels    int
	OpenHandles int
	Handoffs    int
	Pending     int
	Accepted    int
	Declined    int
	Void        int
	Revoked     int
}

// FdPassRightsArbiter mediates descriptor handoff between peers: it narrows
// rights, validates receiver capabilities, tracks handle generations and
// invalidates descendant handles when a lineage root is closed.
type FdPassRightsArbiter struct {
	cfg ArbiterConfig
}

// NewFdPassRightsArbiter builds an empty arbiter with the given budgets.
func NewFdPassRightsArbiter(cfg ArbiterConfig) *FdPassRightsArbiter {
	return &FdPassRightsArbiter{cfg: cfg}
}

// Config returns the budgets the arbiter was built with.
func (a *FdPassRightsArbiter) Config() ArbiterConfig {
	return a.cfg
}

// RegisterPeer registers one process and its capability ceiling.
func (a *FdPassRightsArbiter) RegisterPeer(peerID string, caps Rights) error {
	return errNotImplemented
}

// PeerState returns one registered peer.
func (a *FdPassRightsArbiter) PeerState(peerID string) (Peer, bool) {
	return Peer{}, false
}

// OpenHandle opens a handle for one peer. Reopening a closed identifier
// advances its generation.
func (a *FdPassRightsArbiter) OpenHandle(peerID, handleID string, rights Rights) (HandleRef, error) {
	return HandleRef{}, errNotImplemented
}

// CloseHandle closes one handle instance. Closing a lineage root also
// invalidates all of its descendants and voids their pending transfers.
func (a *FdPassRightsArbiter) CloseHandle(ref HandleRef) error {
	return errNotImplemented
}

// HandleState returns the observable state of one handle instance.
func (a *FdPassRightsArbiter) HandleState(ref HandleRef) (Handle, error) {
	return Handle{}, errNotImplemented
}

// Duplicate opens an independently rooted handle that carries a narrowed
// subset of the source rights.
func (a *FdPassRightsArbiter) Duplicate(ref HandleRef, handleID string, rights Rights) (HandleRef, error) {
	return HandleRef{}, errNotImplemented
}

// OpenChannel registers a one-way transfer policy from one peer to another.
func (a *FdPassRightsArbiter) OpenChannel(from, to string, policy Rights) error {
	return errNotImplemented
}

// ChannelState returns one registered channel.
func (a *FdPassRightsArbiter) ChannelState(from, to string) (Channel, bool) {
	return Channel{}, false
}

// Offer registers a pending transfer with the effective rights already
// narrowed to the intersection of the request, the channel policy and the
// receiver capabilities.
func (a *FdPassRightsArbiter) Offer(req OfferRequest) (Handoff, error) {
	return Handoff{}, errNotImplemented
}

// Accept materializes the receiving handle of one pending transfer. A
// repeated acceptance returns the original receipt.
func (a *FdPassRightsArbiter) Accept(handoffID, handleID string) (Receipt, error) {
	return Receipt{}, errNotImplemented
}

// Decline closes one pending transfer without producing a receiving handle.
func (a *FdPassRightsArbiter) Decline(handoffID string) error {
	return errNotImplemented
}

// HandoffState returns one transfer record.
func (a *FdPassRightsArbiter) HandoffState(handoffID string) (Handoff, bool) {
	return Handoff{}, false
}

// Stats reports peer, channel, handle and transfer occupancy.
func (a *FdPassRightsArbiter) Stats() ArbiterStats {
	return ArbiterStats{}
}

// Snapshot exports peers, channels, handle generations, lineage links,
// transfer records and counters.
func (a *FdPassRightsArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole arbiter state from a snapshot. Malformed input
// leaves the current state untouched.
func (a *FdPassRightsArbiter) Restore(data []byte) error {
	return errNotImplemented
}
