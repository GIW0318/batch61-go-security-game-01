package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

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

type handleKey struct {
	Peer   string
	Handle string
}

type channelKey struct {
	From string
	To   string
}

type offerKey struct {
	Sender   HandleRef
	Receiver string
}

type peerState struct {
	id          string
	caps        Rights
	openHandles int
}

type handleRecord struct {
	ref    HandleRef
	rights Rights
	status string
	depth  int
	parent HandleRef
}

type handoffRecord struct {
	id        string
	key       offerKey
	requested Rights
	effective Rights
	status    string
	depth     int
	receipt   Receipt
}

func (p *peerState) view() Peer {
	return Peer{ID: p.id, Caps: p.caps, OpenHandles: p.openHandles}
}

func (h *handleRecord) view() Handle {
	return Handle{
		Peer:   h.ref.Peer,
		Handle: h.ref.Handle,
		Gen:    h.ref.Gen,
		Rights: h.rights,
		Status: h.status,
		Depth:  h.depth,
	}
}

func (h *handoffRecord) view() Handoff {
	return Handoff{
		ID:        h.id,
		Sender:    h.key.Sender,
		Receiver:  h.key.Receiver,
		Requested: h.requested,
		Effective: h.effective,
		Status:    h.status,
		Depth:     h.depth,
	}
}

// FdPassRightsArbiter mediates descriptor handoff between peers: it narrows
// rights, validates receiver capabilities, tracks handle generations and
// invalidates descendant handles when a lineage root is closed.
type FdPassRightsArbiter struct {
	mu                sync.Mutex
	cfg               ArbiterConfig
	peers             map[string]*peerState
	handles           map[HandleRef]*handleRecord
	currentGeneration map[handleKey]uint64
	channels          map[channelKey]Channel
	handoffs          map[string]*handoffRecord
	offerIndex        map[offerKey]string
	nextHandoffID     uint64
}

// NewFdPassRightsArbiter builds an empty arbiter with the given budgets.
func NewFdPassRightsArbiter(cfg ArbiterConfig) *FdPassRightsArbiter {
	return &FdPassRightsArbiter{
		cfg:               cfg,
		peers:             make(map[string]*peerState),
		handles:           make(map[HandleRef]*handleRecord),
		currentGeneration: make(map[handleKey]uint64),
		channels:          make(map[channelKey]Channel),
		handoffs:          make(map[string]*handoffRecord),
		offerIndex:        make(map[offerKey]string),
	}
}

func (a *FdPassRightsArbiter) initLocked() {
	if a.peers == nil {
		a.peers = make(map[string]*peerState)
	}
	if a.handles == nil {
		a.handles = make(map[HandleRef]*handleRecord)
	}
	if a.currentGeneration == nil {
		a.currentGeneration = make(map[handleKey]uint64)
	}
	if a.channels == nil {
		a.channels = make(map[channelKey]Channel)
	}
	if a.handoffs == nil {
		a.handoffs = make(map[string]*handoffRecord)
	}
	if a.offerIndex == nil {
		a.offerIndex = make(map[offerKey]string)
	}
}

// Config returns the budgets the arbiter was built with.
func (a *FdPassRightsArbiter) Config() ArbiterConfig {
	return a.cfg
}

// RegisterPeer registers one process and its capability ceiling.
func (a *FdPassRightsArbiter) RegisterPeer(peerID string, caps Rights) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if peerID == "" || caps == 0 {
		return ErrInvalidRequest
	}
	if _, exists := a.peers[peerID]; exists {
		return ErrPeerExists
	}
	if a.cfg.MaxPeers > 0 && len(a.peers) >= a.cfg.MaxPeers {
		return ErrPeerLimit
	}

	a.peers[peerID] = &peerState{id: peerID, caps: caps}
	return nil
}

// PeerState returns one registered peer.
func (a *FdPassRightsArbiter) PeerState(peerID string) (Peer, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	peer, ok := a.peers[peerID]
	if !ok {
		return Peer{}, false
	}
	return peer.view(), true
}

// OpenHandle opens a handle for one peer. Reopening a closed identifier
// advances its generation.
func (a *FdPassRightsArbiter) OpenHandle(peerID, handleID string, rights Rights) (HandleRef, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if peerID == "" || handleID == "" || rights == 0 {
		return HandleRef{}, ErrInvalidRequest
	}
	peer, ok := a.peers[peerID]
	if !ok {
		return HandleRef{}, ErrPeerNotFound
	}
	if rights&^peer.caps != 0 {
		return HandleRef{}, ErrRightsEscalation
	}

	return a.createHandleLocked(peer, handleID, rights, 0, HandleRef{})
}

func (a *FdPassRightsArbiter) createHandleLocked(peer *peerState, handleID string, rights Rights, depth int, parent HandleRef) (HandleRef, error) {
	key := handleKey{Peer: peer.id, Handle: handleID}
	generation := a.currentGeneration[key]
	if generation != 0 {
		current := a.handles[HandleRef{Peer: peer.id, Handle: handleID, Gen: generation}]
		if current != nil && current.status == HandleOpen {
			return HandleRef{}, ErrHandleExists
		}
	}
	if a.cfg.MaxHandlesPerPeer > 0 && peer.openHandles >= a.cfg.MaxHandlesPerPeer {
		return HandleRef{}, ErrHandleLimit
	}

	generation++
	ref := HandleRef{Peer: peer.id, Handle: handleID, Gen: generation}
	a.handles[ref] = &handleRecord{
		ref:    ref,
		rights: rights,
		status: HandleOpen,
		depth:  depth,
		parent: parent,
	}
	a.currentGeneration[key] = generation
	peer.openHandles++
	return ref, nil
}

func (a *FdPassRightsArbiter) currentHandleLocked(ref HandleRef) (*handleRecord, error) {
	key := handleKey{Peer: ref.Peer, Handle: ref.Handle}
	currentGeneration, exists := a.currentGeneration[key]
	if !exists {
		return nil, ErrHandleNotFound
	}
	if currentGeneration != ref.Gen {
		return nil, ErrStaleGeneration
	}
	record, ok := a.handles[ref]
	if !ok {
		return nil, ErrHandleNotFound
	}
	return record, nil
}

func availableHandleLocked(record *handleRecord) error {
	switch record.status {
	case HandleOpen:
		return nil
	case HandleRevoked:
		return ErrStaleHandle
	default:
		return ErrHandleClosed
	}
}

// CloseHandle closes one handle instance. Closing a lineage root also
// invalidates all of its descendants and voids their pending transfers.
func (a *FdPassRightsArbiter) CloseHandle(ref HandleRef) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	peer, ok := a.peers[ref.Peer]
	if !ok {
		return ErrPeerNotFound
	}
	record, err := a.currentHandleLocked(ref)
	if err != nil {
		return err
	}

	affected := make(map[HandleRef]struct{})
	queue := []HandleRef{ref}
	affected[ref] = struct{}{}

	for len(queue) > 0 {
		parent := queue[0]
		queue = queue[1:]
		for childRef, child := range a.handles {
			if child.parent != parent {
				continue
			}
			if _, seen := affected[childRef]; seen {
				continue
			}
			affected[childRef] = struct{}{}
			queue = append(queue, childRef)
		}
	}

	if record.status == HandleOpen {
		record.status = HandleClosed
		if peer.openHandles > 0 {
			peer.openHandles--
		}
	}

	for affectedRef := range affected {
		if affectedRef == ref {
			continue
		}
		child := a.handles[affectedRef]
		if child == nil || child.status != HandleOpen {
			continue
		}
		child.status = HandleRevoked
		if owner := a.peers[child.ref.Peer]; owner != nil && owner.openHandles > 0 {
			owner.openHandles--
		}
	}

	for _, handoff := range a.handoffs {
		if handoff.status != HandoffPending {
			continue
		}
		if _, ok := affected[handoff.key.Sender]; ok {
			handoff.status = HandoffVoid
		}
	}

	return nil
}

// HandleState returns the observable state of one handle instance.
func (a *FdPassRightsArbiter) HandleState(ref HandleRef) (Handle, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	record, err := a.currentHandleLocked(ref)
	if err != nil {
		return Handle{}, err
	}
	return record.view(), nil
}

// Duplicate opens an independently rooted handle that carries a narrowed
// subset of the source rights.
func (a *FdPassRightsArbiter) Duplicate(ref HandleRef, handleID string, rights Rights) (HandleRef, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if ref.Peer == "" || ref.Handle == "" || handleID == "" || rights == 0 {
		return HandleRef{}, ErrInvalidRequest
	}
	peer, ok := a.peers[ref.Peer]
	if !ok {
		return HandleRef{}, ErrPeerNotFound
	}
	source, err := a.currentHandleLocked(ref)
	if err != nil {
		return HandleRef{}, err
	}
	if err := availableHandleLocked(source); err != nil {
		return HandleRef{}, err
	}
	if source.rights&RightDup == 0 {
		return HandleRef{}, ErrDupDenied
	}
	if rights&^source.rights != 0 {
		return HandleRef{}, ErrRightsEscalation
	}

	return a.createHandleLocked(peer, handleID, rights, 0, HandleRef{})
}

// OpenChannel registers a one-way transfer policy from one peer to another.
func (a *FdPassRightsArbiter) OpenChannel(from, to string, policy Rights) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if from == "" || to == "" || from == to || policy == 0 {
		return ErrInvalidRequest
	}
	if _, ok := a.peers[from]; !ok {
		return ErrPeerNotFound
	}
	if _, ok := a.peers[to]; !ok {
		return ErrPeerNotFound
	}

	key := channelKey{From: from, To: to}
	if _, exists := a.channels[key]; exists {
		return ErrChannelExists
	}
	if a.cfg.MaxChannels > 0 && len(a.channels) >= a.cfg.MaxChannels {
		return ErrChannelLimit
	}

	a.channels[key] = Channel{From: from, To: to, Policy: policy}
	return nil
}

// ChannelState returns one registered channel.
func (a *FdPassRightsArbiter) ChannelState(from, to string) (Channel, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	channel, ok := a.channels[channelKey{From: from, To: to}]
	return channel, ok
}

// Offer registers a pending transfer with the effective rights already
// narrowed to the intersection of the request, the channel policy and the
// receiver capabilities.
func (a *FdPassRightsArbiter) Offer(req OfferRequest) (Handoff, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	if req.Sender.Peer == "" || req.Sender.Handle == "" || req.Receiver == "" || req.Rights == 0 {
		return Handoff{}, ErrInvalidRequest
	}
	if _, ok := a.peers[req.Sender.Peer]; !ok {
		return Handoff{}, ErrPeerNotFound
	}
	source, err := a.currentHandleLocked(req.Sender)
	if err != nil {
		return Handoff{}, err
	}
	key := offerKey{Sender: req.Sender, Receiver: req.Receiver}
	if existingID, exists := a.offerIndex[key]; exists {
		existing := a.handoffs[existingID]
		if existing.requested == req.Rights {
			return existing.view(), nil
		}
		return Handoff{}, ErrHandoffConflict
	}

	if err := availableHandleLocked(source); err != nil {
		return Handoff{}, err
	}

	if req.Rights&^source.rights != 0 {
		return Handoff{}, ErrRightsEscalation
	}
	if source.rights&RightPass == 0 {
		return Handoff{}, ErrPassDenied
	}

	channel, ok := a.channels[channelKey{From: req.Sender.Peer, To: req.Receiver}]
	if !ok {
		return Handoff{}, ErrNoChannel
	}
	receiver, ok := a.peers[req.Receiver]
	if !ok {
		return Handoff{}, ErrPeerNotFound
	}

	effective := req.Rights & channel.Policy & receiver.caps
	if effective == 0 {
		return Handoff{}, ErrRightsDenied
	}

	depth := source.depth + 1
	if a.cfg.MaxLineageDepth > 0 && depth > a.cfg.MaxLineageDepth {
		return Handoff{}, ErrLineageDepth
	}

	pending := 0
	for _, handoff := range a.handoffs {
		if handoff.status == HandoffPending && handoff.key.Sender.Peer == req.Sender.Peer {
			pending++
		}
	}
	if a.cfg.MaxPendingPerPeer > 0 && pending >= a.cfg.MaxPendingPerPeer {
		return Handoff{}, ErrPendingLimit
	}

	a.nextHandoffID++
	handoffID := fmt.Sprintf("handoff-%d", a.nextHandoffID)
	handoff := &handoffRecord{
		id:        handoffID,
		key:       key,
		requested: req.Rights,
		effective: effective,
		status:    HandoffPending,
		depth:     depth,
	}
	a.handoffs[handoffID] = handoff
	a.offerIndex[key] = handoffID
	return handoff.view(), nil
}

// Accept materializes the receiving handle of one pending transfer. A
// repeated acceptance returns the original receipt.
func (a *FdPassRightsArbiter) Accept(handoffID, handleID string) (Receipt, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	handoff, ok := a.handoffs[handoffID]
	if !ok {
		return Receipt{}, ErrHandoffNotFound
	}
	if handoff.status == HandoffAccepted {
		return handoff.receipt, nil
	}
	if handoff.status != HandoffPending {
		return Receipt{}, ErrHandoffClosed
	}
	if handleID == "" {
		return Receipt{}, ErrInvalidRequest
	}

	source, err := a.currentHandleLocked(handoff.key.Sender)
	if err != nil {
		return Receipt{}, ErrHandoffClosed
	}
	if source.status != HandleOpen {
		return Receipt{}, ErrHandoffClosed
	}
	receiver, ok := a.peers[handoff.key.Receiver]
	if !ok {
		return Receipt{}, ErrHandoffClosed
	}
	if a.cfg.MaxLineageDepth > 0 && handoff.depth > a.cfg.MaxLineageDepth {
		return Receipt{}, ErrLineageDepth
	}

	child, err := a.createHandleLocked(receiver, handleID, handoff.effective, handoff.depth, handoff.key.Sender)
	if err != nil {
		return Receipt{}, err
	}

	handoff.status = HandoffAccepted
	handoff.receipt = Receipt{
		HandoffID: handoff.id,
		Sender:    handoff.key.Sender,
		Receiver:  handoff.key.Receiver,
		Child:     child,
		Rights:    handoff.effective,
		Depth:     handoff.depth,
	}
	return handoff.receipt, nil
}

// Decline closes one pending transfer without producing a receiving handle.
func (a *FdPassRightsArbiter) Decline(handoffID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	handoff, ok := a.handoffs[handoffID]
	if !ok {
		return ErrHandoffNotFound
	}
	switch handoff.status {
	case HandoffPending:
		handoff.status = HandoffDeclined
		return nil
	case HandoffDeclined:
		return nil
	default:
		return ErrHandoffClosed
	}
}

// HandoffState returns one transfer record.
func (a *FdPassRightsArbiter) HandoffState(handoffID string) (Handoff, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	handoff, ok := a.handoffs[handoffID]
	if !ok {
		return Handoff{}, false
	}
	return handoff.view(), true
}

// Stats reports peer, channel, handle and transfer occupancy.
func (a *FdPassRightsArbiter) Stats() ArbiterStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	var stats ArbiterStats
	stats.Peers = len(a.peers)
	stats.Channels = len(a.channels)
	for _, peer := range a.peers {
		stats.OpenHandles += peer.openHandles
	}
	for _, record := range a.handles {
		if record.status == HandleRevoked {
			stats.Revoked++
		}
	}
	for _, handoff := range a.handoffs {
		stats.Handoffs++
		switch handoff.status {
		case HandoffPending:
			stats.Pending++
		case HandoffAccepted:
			stats.Accepted++
		case HandoffDeclined:
			stats.Declined++
		case HandoffVoid:
			stats.Void++
		}
	}
	return stats
}

const snapshotMagic = "gsb/batch61-go-safety-other-02/fd-pass-rights-arbiter/v1"
const snapshotVersion = 1

type snapshotPeer struct {
	ID   string `json:"id"`
	Caps Rights `json:"caps"`
}

type snapshotGeneration struct {
	Peer       string `json:"peer"`
	Handle     string `json:"handle"`
	Generation uint64 `json:"generation"`
}

type snapshotHandle struct {
	Ref    HandleRef `json:"ref"`
	Rights Rights    `json:"rights"`
	Status string    `json:"status"`
	Depth  int       `json:"depth"`
	Parent HandleRef `json:"parent"`
}

type snapshotChannel struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Policy Rights `json:"policy"`
}

type snapshotHandoff struct {
	ID        string    `json:"id"`
	Sender    HandleRef `json:"sender"`
	Receiver  string    `json:"receiver"`
	Requested Rights    `json:"requested"`
	Effective Rights    `json:"effective"`
	Status    string    `json:"status"`
	Depth     int       `json:"depth"`
	Receipt   Receipt   `json:"receipt"`
}

type snapshotOfferIndex struct {
	Sender    HandleRef `json:"sender"`
	Receiver  string    `json:"receiver"`
	HandoffID string    `json:"handoff_id"`
}

type snapshotPayload struct {
	Magic         string               `json:"magic"`
	Version       int                  `json:"version"`
	NextHandoffID uint64               `json:"next_handoff_id"`
	Peers         []snapshotPeer       `json:"peers"`
	Generations   []snapshotGeneration `json:"generations"`
	Handles       []snapshotHandle     `json:"handles"`
	Channels      []snapshotChannel    `json:"channels"`
	Handoffs      []snapshotHandoff    `json:"handoffs"`
	OfferIndex    []snapshotOfferIndex `json:"offer_index"`
}

type restoredState struct {
	peers             map[string]*peerState
	handles           map[HandleRef]*handleRecord
	currentGeneration map[handleKey]uint64
	channels          map[channelKey]Channel
	handoffs          map[string]*handoffRecord
	offerIndex        map[offerKey]string
}

// Snapshot exports peers, channels, handle generations, lineage links,
// transfer records and counters.
func (a *FdPassRightsArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.initLocked()

	snapshot := snapshotPayload{
		Magic:         snapshotMagic,
		Version:       snapshotVersion,
		NextHandoffID: a.nextHandoffID,
	}
	for _, peer := range a.peers {
		snapshot.Peers = append(snapshot.Peers, snapshotPeer{ID: peer.id, Caps: peer.caps})
	}
	for key, generation := range a.currentGeneration {
		snapshot.Generations = append(snapshot.Generations, snapshotGeneration{
			Peer:       key.Peer,
			Handle:     key.Handle,
			Generation: generation,
		})
	}
	for _, record := range a.handles {
		snapshot.Handles = append(snapshot.Handles, snapshotHandle{
			Ref:    record.ref,
			Rights: record.rights,
			Status: record.status,
			Depth:  record.depth,
			Parent: record.parent,
		})
	}
	for _, channel := range a.channels {
		snapshot.Channels = append(snapshot.Channels, snapshotChannel{
			From:   channel.From,
			To:     channel.To,
			Policy: channel.Policy,
		})
	}
	for _, handoff := range a.handoffs {
		snapshot.Handoffs = append(snapshot.Handoffs, snapshotHandoff{
			ID:        handoff.id,
			Sender:    handoff.key.Sender,
			Receiver:  handoff.key.Receiver,
			Requested: handoff.requested,
			Effective: handoff.effective,
			Status:    handoff.status,
			Depth:     handoff.depth,
			Receipt:   handoff.receipt,
		})
	}
	for key, handoffID := range a.offerIndex {
		snapshot.OfferIndex = append(snapshot.OfferIndex, snapshotOfferIndex{
			Sender:    key.Sender,
			Receiver:  key.Receiver,
			HandoffID: handoffID,
		})
	}

	data, err := json.Marshal(&snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole arbiter state from a snapshot. Malformed input
// leaves the current state untouched.
func (a *FdPassRightsArbiter) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	state, err := decodeSnapshot(&payload)
	if err != nil {
		return ErrBadSnapshot
	}

	a.peers = state.peers
	a.handles = state.handles
	a.currentGeneration = state.currentGeneration
	a.channels = state.channels
	a.handoffs = state.handoffs
	a.offerIndex = state.offerIndex
	a.nextHandoffID = payload.NextHandoffID
	return nil
}

func validHandleStatus(status string) bool {
	return status == HandleOpen || status == HandleClosed || status == HandleRevoked
}

func validHandoffStatus(status string) bool {
	return status == HandoffPending || status == HandoffAccepted ||
		status == HandoffDeclined || status == HandoffVoid
}

func decodeSnapshot(payload *snapshotPayload) (*restoredState, error) {
	state := &restoredState{
		peers:             make(map[string]*peerState),
		handles:           make(map[HandleRef]*handleRecord),
		currentGeneration: make(map[handleKey]uint64),
		channels:          make(map[channelKey]Channel),
		handoffs:          make(map[string]*handoffRecord),
		offerIndex:        make(map[offerKey]string),
	}

	for _, peerSnapshot := range payload.Peers {
		if peerSnapshot.ID == "" || peerSnapshot.Caps == 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.peers[peerSnapshot.ID]; exists {
			return nil, ErrBadSnapshot
		}
		state.peers[peerSnapshot.ID] = &peerState{id: peerSnapshot.ID, caps: peerSnapshot.Caps}
	}

	generations := make(map[handleKey]uint64)
	for _, generationSnapshot := range payload.Generations {
		key := handleKey{Peer: generationSnapshot.Peer, Handle: generationSnapshot.Handle}
		if key.Peer == "" || key.Handle == "" || generationSnapshot.Generation == 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := generations[key]; exists {
			return nil, ErrBadSnapshot
		}
		generations[key] = generationSnapshot.Generation
	}

	handleRefs := make(map[HandleRef]struct{})
	maxGenerations := make(map[handleKey]uint64)
	for _, handleSnapshot := range payload.Handles {
		ref := handleSnapshot.Ref
		key := handleKey{Peer: ref.Peer, Handle: ref.Handle}
		if key.Peer == "" || key.Handle == "" || ref.Gen == 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.peers[key.Peer]; !exists {
			return nil, ErrBadSnapshot
		}
		if _, exists := handleRefs[ref]; exists {
			return nil, ErrBadSnapshot
		}
		if handleSnapshot.Rights == 0 || !validHandleStatus(handleSnapshot.Status) || handleSnapshot.Depth < 0 {
			return nil, ErrBadSnapshot
		}

		handleRefs[ref] = struct{}{}
		state.handles[ref] = &handleRecord{
			ref:    ref,
			rights: handleSnapshot.Rights,
			status: handleSnapshot.Status,
			depth:  handleSnapshot.Depth,
			parent: handleSnapshot.Parent,
		}
		if ref.Gen > maxGenerations[key] {
			maxGenerations[key] = ref.Gen
		}
	}

	for key, maxGeneration := range maxGenerations {
		currentGeneration, exists := generations[key]
		if !exists || currentGeneration != maxGeneration {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.handles[HandleRef{Peer: key.Peer, Handle: key.Handle, Gen: currentGeneration}]; !exists {
			return nil, ErrBadSnapshot
		}
		state.currentGeneration[key] = currentGeneration
	}
	for key := range generations {
		if _, exists := maxGenerations[key]; !exists {
			return nil, ErrBadSnapshot
		}
	}

	for _, record := range state.handles {
		if record.parent == (HandleRef{}) {
			if record.depth != 0 {
				return nil, ErrBadSnapshot
			}
			continue
		}
		parent, exists := state.handles[record.parent]
		if !exists || record.depth != parent.depth+1 {
			return nil, ErrBadSnapshot
		}
	}

	for _, record := range state.handles {
		if record.status == HandleOpen {
			state.peers[record.ref.Peer].openHandles++
		}
	}

	channelKeys := make(map[channelKey]struct{})
	for _, channelSnapshot := range payload.Channels {
		key := channelKey{From: channelSnapshot.From, To: channelSnapshot.To}
		if key.From == "" || key.To == "" || key.From == key.To || channelSnapshot.Policy == 0 {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.peers[key.From]; !exists {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.peers[key.To]; !exists {
			return nil, ErrBadSnapshot
		}
		if _, exists := channelKeys[key]; exists {
			return nil, ErrBadSnapshot
		}
		channelKeys[key] = struct{}{}
		state.channels[key] = Channel{From: key.From, To: key.To, Policy: channelSnapshot.Policy}
	}

	handoffIDs := make(map[string]struct{})
	for _, handoffSnapshot := range payload.Handoffs {
		if handoffSnapshot.ID == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := handoffIDs[handoffSnapshot.ID]; exists {
			return nil, ErrBadSnapshot
		}
		handoffIDs[handoffSnapshot.ID] = struct{}{}

		sender := handoffSnapshot.Sender
		senderKey := handleKey{Peer: sender.Peer, Handle: sender.Handle}
		source, exists := state.handles[sender]
		if !exists {
			return nil, ErrBadSnapshot
		}
		receiver, exists := state.peers[handoffSnapshot.Receiver]
		if !exists {
			return nil, ErrBadSnapshot
		}
		channel, exists := state.channels[channelKey{From: sender.Peer, To: handoffSnapshot.Receiver}]
		if !exists {
			return nil, ErrBadSnapshot
		}
		if handoffSnapshot.Requested == 0 || handoffSnapshot.Effective == 0 ||
			!validHandoffStatus(handoffSnapshot.Status) || handoffSnapshot.Depth != source.depth+1 {
			return nil, ErrBadSnapshot
		}
		expectedEffective := handoffSnapshot.Requested & channel.Policy & receiver.caps
		if handoffSnapshot.Effective != expectedEffective {
			return nil, ErrBadSnapshot
		}

		handoff := &handoffRecord{
			id:        handoffSnapshot.ID,
			key:       offerKey{Sender: sender, Receiver: handoffSnapshot.Receiver},
			requested: handoffSnapshot.Requested,
			effective: handoffSnapshot.Effective,
			status:    handoffSnapshot.Status,
			depth:     handoffSnapshot.Depth,
			receipt:   handoffSnapshot.Receipt,
		}

		switch handoff.status {
		case HandoffPending:
			if handoff.receipt != (Receipt{}) || generations[senderKey] != sender.Gen || source.status != HandleOpen {
				return nil, ErrBadSnapshot
			}
		case HandoffAccepted:
			receipt := handoff.receipt
			child, childExists := state.handles[receipt.Child]
			if receipt.HandoffID != handoff.id || receipt.Sender != sender ||
				receipt.Receiver != handoff.key.Receiver || receipt.Rights != handoff.effective ||
				receipt.Depth != handoff.depth || !childExists ||
				child.ref.Peer != handoff.key.Receiver || child.rights != handoff.effective ||
				child.depth != handoff.depth || child.parent != sender {
				return nil, ErrBadSnapshot
			}
		case HandoffDeclined, HandoffVoid:
			if handoff.receipt != (Receipt{}) {
				return nil, ErrBadSnapshot
			}
		}

		state.handoffs[handoff.id] = handoff
	}

	for _, indexSnapshot := range payload.OfferIndex {
		key := offerKey{Sender: indexSnapshot.Sender, Receiver: indexSnapshot.Receiver}
		if key.Sender.Peer == "" || key.Sender.Handle == "" || key.Sender.Gen == 0 || key.Receiver == "" || indexSnapshot.HandoffID == "" {
			return nil, ErrBadSnapshot
		}
		if _, exists := state.offerIndex[key]; exists {
			return nil, ErrBadSnapshot
		}
		handoff, exists := state.handoffs[indexSnapshot.HandoffID]
		if !exists || handoff.key != key {
			return nil, ErrBadSnapshot
		}
		state.offerIndex[key] = indexSnapshot.HandoffID
	}
	if len(state.offerIndex) != len(state.handoffs) || payload.NextHandoffID < uint64(len(state.handoffs)) {
		return nil, ErrBadSnapshot
	}

	return state, nil
}
