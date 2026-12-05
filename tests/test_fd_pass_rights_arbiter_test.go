package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-other-02"
)

const (
	read  = impl.RightRead
	write = impl.RightWrite
	dup   = impl.RightDup
	pass  = impl.RightPass
	all   = read | write | dup | pass
)

func newArbiter(cfg impl.ArbiterConfig) *impl.FdPassRightsArbiter {
	return impl.NewFdPassRightsArbiter(cfg)
}

func mustPeer(t *testing.T, g *impl.FdPassRightsArbiter, id string, caps impl.Rights) {
	t.Helper()
	if err := g.RegisterPeer(id, caps); err != nil {
		t.Fatalf("RegisterPeer(%q) failed: %v", id, err)
	}
}

func mustHandle(t *testing.T, g *impl.FdPassRightsArbiter, peer, id string, rights impl.Rights) impl.HandleRef {
	t.Helper()
	ref, err := g.OpenHandle(peer, id, rights)
	if err != nil {
		t.Fatalf("OpenHandle(%q, %q) failed: %v", peer, id, err)
	}
	return ref
}

func mustChannel(t *testing.T, g *impl.FdPassRightsArbiter, from, to string, policy impl.Rights) {
	t.Helper()
	if err := g.OpenChannel(from, to, policy); err != nil {
		t.Fatalf("OpenChannel(%q, %q) failed: %v", from, to, err)
	}
}

func mustOffer(t *testing.T, g *impl.FdPassRightsArbiter, sender impl.HandleRef, receiver string, rights impl.Rights) impl.Handoff {
	t.Helper()
	handoff, err := g.Offer(impl.OfferRequest{Sender: sender, Receiver: receiver, Rights: rights})
	if err != nil {
		t.Fatalf("Offer(%+v, %q) failed: %v", sender, receiver, err)
	}
	return handoff
}

func mustAccept(t *testing.T, g *impl.FdPassRightsArbiter, handoffID, handleID string) impl.Receipt {
	t.Helper()
	receipt, err := g.Accept(handoffID, handleID)
	if err != nil {
		t.Fatalf("Accept(%q, %q) failed: %v", handoffID, handleID, err)
	}
	return receipt
}

func TestConfigAndPeerRegistration(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxPeers: 2})
	if cfg := g.Config(); cfg.MaxPeers != 2 {
		t.Fatalf("Config().MaxPeers = %d, want 2", cfg.MaxPeers)
	}
	if err := g.RegisterPeer("", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank peer error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterPeer("p0", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty capability error = %v, want ErrInvalidRequest", err)
	}
	mustPeer(t, g, "p1", read|write)
	mustPeer(t, g, "p2", all)
	if err := g.RegisterPeer("p1", read); !errors.Is(err, impl.ErrPeerExists) {
		t.Fatalf("duplicate peer error = %v, want ErrPeerExists", err)
	}
	if err := g.RegisterPeer("p3", read); !errors.Is(err, impl.ErrPeerLimit) {
		t.Fatalf("peer budget error = %v, want ErrPeerLimit", err)
	}
	peer, ok := g.PeerState("p1")
	if !ok || peer.ID != "p1" || peer.Caps != read|write || peer.OpenHandles != 0 {
		t.Fatalf("PeerState(p1) = %+v/%v, want caps read|write and no handles", peer, ok)
	}
	if _, ok := g.PeerState("p-missing"); ok {
		t.Fatal("unknown peer unexpectedly found")
	}
	if stats := g.Stats(); stats.Peers != 2 {
		t.Fatalf("peer count = %d, want 2", stats.Peers)
	}
}

func TestOpenHandleValidationAndLimits(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxHandlesPerPeer: 2})
	mustPeer(t, g, "p", all)
	mustPeer(t, g, "q", read)
	if _, err := g.OpenHandle("", "h", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank peer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OpenHandle("p", "", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank handle error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OpenHandle("p", "h", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty rights error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.OpenHandle("p-missing", "h", read); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("unknown peer error = %v, want ErrPeerNotFound", err)
	}
	if _, err := g.OpenHandle("q", "h", read|write); !errors.Is(err, impl.ErrRightsEscalation) {
		t.Fatalf("capability escalation error = %v, want ErrRightsEscalation", err)
	}
	first := mustHandle(t, g, "p", "h1", read|write)
	if first.Gen != 1 || first.Peer != "p" || first.Handle != "h1" {
		t.Fatalf("first handle = %+v, want gen 1 for p/h1", first)
	}
	state, err := g.HandleState(first)
	if err != nil || state.Status != impl.HandleOpen || state.Depth != 0 || state.Rights != read|write {
		t.Fatalf("HandleState = %+v/%v, want an open depth-0 handle", state, err)
	}
	if _, err := g.OpenHandle("p", "h1", read); !errors.Is(err, impl.ErrHandleExists) {
		t.Fatalf("duplicate open error = %v, want ErrHandleExists", err)
	}
	second := mustHandle(t, g, "p", "h2", read)
	if _, err := g.OpenHandle("p", "h3", read); !errors.Is(err, impl.ErrHandleLimit) {
		t.Fatalf("handle budget error = %v, want ErrHandleLimit", err)
	}
	if err := g.CloseHandle(second); err != nil {
		t.Fatalf("CloseHandle failed: %v", err)
	}
	third := mustHandle(t, g, "p", "h3", read)
	if third.Gen != 1 {
		t.Fatalf("new handle gen = %d, want 1", third.Gen)
	}
}

func TestCloseHandleGenerationReuse(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "p", all)
	first := mustHandle(t, g, "p", "h", read|write)
	if err := g.CloseHandle(first); err != nil {
		t.Fatalf("first close failed: %v", err)
	}
	if err := g.CloseHandle(first); err != nil {
		t.Fatalf("repeated close failed: %v", err)
	}
	if state, err := g.HandleState(first); err != nil || state.Status != impl.HandleClosed {
		t.Fatalf("closed state = %+v/%v, want closed", state, err)
	}
	second := mustHandle(t, g, "p", "h", read)
	if second.Gen != 2 {
		t.Fatalf("reopened gen = %d, want 2", second.Gen)
	}
	if _, err := g.HandleState(first); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale state error = %v, want ErrStaleGeneration", err)
	}
	if err := g.CloseHandle(first); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale close error = %v, want ErrStaleGeneration", err)
	}
	if state, err := g.HandleState(second); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("new handle = %+v/%v, want still open", state, err)
	}
	if err := g.CloseHandle(impl.HandleRef{Peer: "p", Handle: "h-missing", Gen: 1}); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("unknown handle error = %v, want ErrHandleNotFound", err)
	}
	if err := g.CloseHandle(impl.HandleRef{Peer: "p-missing", Handle: "h", Gen: 2}); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("unknown peer error = %v, want ErrPeerNotFound", err)
	}
	if stats := g.Stats(); stats.OpenHandles != 1 {
		t.Fatalf("open handles = %d, want 1", stats.OpenHandles)
	}
}

func TestCloseRevokesDescendantsAndKeepsSiblings(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustPeer(t, g, "c", all)
	mustChannel(t, g, "a", "b", all)
	mustChannel(t, g, "a", "c", all)
	mustChannel(t, g, "c", "a", all)
	root := mustHandle(t, g, "a", "root", all)
	offerB := mustOffer(t, g, root, "b", read|write|pass)
	childB := mustAccept(t, g, offerB.ID, "childB").Child
	offerC := mustOffer(t, g, root, "c", read|pass)
	childC := mustAccept(t, g, offerC.ID, "childC").Child
	if err := g.CloseHandle(childB); err != nil {
		t.Fatalf("CloseHandle(childB) failed: %v", err)
	}
	if state, err := g.HandleState(childB); err != nil || state.Status != impl.HandleClosed {
		t.Fatalf("childB = %+v/%v, want closed", state, err)
	}
	if state, err := g.HandleState(root); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("root = %+v/%v, want open", state, err)
	}
	if state, err := g.HandleState(childC); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("sibling childC = %+v/%v, want open", state, err)
	}
	pending := mustOffer(t, g, childC, "a", read)
	if pending.Status != impl.HandoffPending || pending.Depth != 2 {
		t.Fatalf("pending = %+v, want pending at depth 2", pending)
	}
	if err := g.CloseHandle(root); err != nil {
		t.Fatalf("CloseHandle(root) failed: %v", err)
	}
	if state, err := g.HandleState(childC); err != nil || state.Status != impl.HandleRevoked {
		t.Fatalf("childC after root close = %+v/%v, want revoked", state, err)
	}
	handoff, ok := g.HandoffState(pending.ID)
	if !ok || handoff.Status != impl.HandoffVoid {
		t.Fatalf("pending handoff after root close = %+v/%v, want void", handoff, ok)
	}
	if _, err := g.Accept(pending.ID, "late"); !errors.Is(err, impl.ErrHandoffClosed) {
		t.Fatalf("accept voided handoff error = %v, want ErrHandoffClosed", err)
	}
	stats := g.Stats()
	if stats.Revoked != 1 || stats.Void != 1 || stats.Pending != 0 || stats.Accepted != 2 {
		t.Fatalf("stats = %+v, want one revoked, one void, no pending and two accepted", stats)
	}
}

func TestDuplicateRightsAndIndependence(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxHandlesPerPeer: 2})
	mustPeer(t, g, "p", all)
	full := mustHandle(t, g, "p", "full", all)
	noPass := mustHandle(t, g, "p", "nopass", read|write)
	if _, err := g.Duplicate(noPass, "d0", read); !errors.Is(err, impl.ErrDupDenied) {
		t.Fatalf("missing duplicate right error = %v, want ErrDupDenied", err)
	}
	if _, err := g.Duplicate(full, "", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank duplicate id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Duplicate(full, "d1", write); !errors.Is(err, impl.ErrHandleLimit) {
		t.Fatalf("handle budget error = %v, want ErrHandleLimit", err)
	}
	if err := g.CloseHandle(noPass); err != nil {
		t.Fatalf("CloseHandle(noPass) failed: %v", err)
	}
	independent, err := g.Duplicate(full, "d1", write|dup)
	if err != nil {
		t.Fatalf("Duplicate failed: %v", err)
	}
	if independent.Gen != 1 {
		t.Fatalf("duplicate gen = %d, want 1", independent.Gen)
	}
	state, err := g.HandleState(independent)
	if err != nil || state.Rights != write|dup || state.Depth != 0 || state.Status != impl.HandleOpen {
		t.Fatalf("duplicate state = %+v/%v, want open depth 0 with write|dup", state, err)
	}
	if _, err := g.Duplicate(full, "d2", read); !errors.Is(err, impl.ErrHandleLimit) {
		t.Fatalf("second duplicate budget error = %v, want ErrHandleLimit", err)
	}
	if err := g.CloseHandle(full); err != nil {
		t.Fatalf("CloseHandle(full) failed: %v", err)
	}
	if state, err := g.HandleState(independent); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("duplicate after source close = %+v/%v, want open", state, err)
	}
	if _, err := g.Duplicate(full, "d3", read); !errors.Is(err, impl.ErrHandleClosed) {
		t.Fatalf("duplicate from closed source error = %v, want ErrHandleClosed", err)
	}
	if _, err := g.Duplicate(independent, "d3", read|write); !errors.Is(err, impl.ErrRightsEscalation) {
		t.Fatalf("duplicate escalation error = %v, want ErrRightsEscalation", err)
	}
}

func TestChannelRegistrationAndPolicy(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxChannels: 2})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustPeer(t, g, "c", all)
	if err := g.OpenChannel("", "b", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if err := g.OpenChannel("a", "a", read); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("self channel error = %v, want ErrInvalidRequest", err)
	}
	if err := g.OpenChannel("a", "b", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty policy error = %v, want ErrInvalidRequest", err)
	}
	if err := g.OpenChannel("a", "ghost", read); !errors.Is(err, impl.ErrPeerNotFound) {
		t.Fatalf("unknown receiver error = %v, want ErrPeerNotFound", err)
	}
	mustChannel(t, g, "a", "b", read)
	if err := g.OpenChannel("a", "b", write); !errors.Is(err, impl.ErrChannelExists) {
		t.Fatalf("duplicate channel error = %v, want ErrChannelExists", err)
	}
	mustChannel(t, g, "b", "a", write)
	if err := g.OpenChannel("a", "c", read); !errors.Is(err, impl.ErrChannelLimit) {
		t.Fatalf("channel budget error = %v, want ErrChannelLimit", err)
	}
	forward, ok := g.ChannelState("a", "b")
	if !ok || forward.Policy != read || forward.From != "a" || forward.To != "b" {
		t.Fatalf("forward channel = %+v/%v, want a->b with read", forward, ok)
	}
	backward, ok := g.ChannelState("b", "a")
	if !ok || backward.Policy != write {
		t.Fatalf("backward channel = %+v/%v, want b->a with write", backward, ok)
	}
	if _, ok := g.ChannelState("b", "c"); ok {
		t.Fatal("unregistered channel unexpectedly found")
	}
	if stats := g.Stats(); stats.Channels != 2 {
		t.Fatalf("channel count = %d, want 2", stats.Channels)
	}
}

func TestOfferValidationAndCeilings(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxLineageDepth: 1, MaxPendingPerPeer: 1})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustPeer(t, g, "c", write)
	mustChannel(t, g, "a", "b", all)
	mustChannel(t, g, "b", "a", all)
	mustChannel(t, g, "a", "c", read)
	full := mustHandle(t, g, "a", "full", all)
	noPass := mustHandle(t, g, "a", "nopass", read|write|dup)
	narrow := mustHandle(t, g, "a", "narrow", read|pass)
	if _, err := g.Offer(impl.OfferRequest{Sender: impl.HandleRef{Peer: "a", Handle: "ghost", Gen: 1}, Receiver: "b", Rights: read}); !errors.Is(err, impl.ErrHandleNotFound) {
		t.Fatalf("unknown handle error = %v, want ErrHandleNotFound", err)
	}
	if _, err := g.Offer(impl.OfferRequest{Sender: noPass, Receiver: "b", Rights: read}); !errors.Is(err, impl.ErrPassDenied) {
		t.Fatalf("missing pass right error = %v, want ErrPassDenied", err)
	}
	if _, err := g.Offer(impl.OfferRequest{Sender: narrow, Receiver: "b", Rights: read | pass | write}); !errors.Is(err, impl.ErrRightsEscalation) {
		t.Fatalf("escalation error = %v, want ErrRightsEscalation", err)
	}
	if _, err := g.Offer(impl.OfferRequest{Sender: narrow, Receiver: "c", Rights: read}); !errors.Is(err, impl.ErrRightsDenied) {
		t.Fatalf("empty intersection error = %v, want ErrRightsDenied", err)
	}
	first := mustOffer(t, g, full, "b", read)
	if _, err := g.Offer(impl.OfferRequest{Sender: narrow, Receiver: "b", Rights: read | pass}); !errors.Is(err, impl.ErrPendingLimit) {
		t.Fatalf("pending budget error = %v, want ErrPendingLimit", err)
	}
	if err := g.CloseHandle(full); err != nil {
		t.Fatalf("CloseHandle(full) failed: %v", err)
	}
	reopened := mustHandle(t, g, "a", "full", all)
	if _, err := g.Offer(impl.OfferRequest{Sender: full, Receiver: "b", Rights: read}); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale generation offer error = %v, want ErrStaleGeneration", err)
	}
	second := mustOffer(t, g, reopened, "b", read|pass)
	child := mustAccept(t, g, second.ID, "child").Child
	if _, err := g.Offer(impl.OfferRequest{Sender: child, Receiver: "a", Rights: read}); !errors.Is(err, impl.ErrLineageDepth) {
		t.Fatalf("lineage depth error = %v, want ErrLineageDepth", err)
	}
	if handoff, ok := g.HandoffState(first.ID); !ok || handoff.Status != impl.HandoffVoid {
		t.Fatalf("closed sender handoff = %+v/%v, want void", handoff, ok)
	}
}

func TestOfferEffectiveRightsDowngrade(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", read|dup)
	mustChannel(t, g, "a", "b", all)
	source := mustHandle(t, g, "a", "source", all)
	handoff, err := g.Offer(impl.OfferRequest{Sender: source, Receiver: "b", Rights: all})
	if err != nil {
		t.Fatalf("Offer failed: %v", err)
	}
	if handoff.Requested != all || handoff.Effective != read|dup || handoff.Depth != 1 {
		t.Fatalf("handoff = %+v, want requested all, effective read|dup at depth 1", handoff)
	}
	receipt := mustAccept(t, g, handoff.ID, "kid")
	if receipt.Rights != read|dup || receipt.Depth != 1 {
		t.Fatalf("receipt = %+v, want read|dup at depth 1", receipt)
	}
	state, err := g.HandleState(receipt.Child)
	if err != nil || state.Rights != read|dup || state.Depth != 1 {
		t.Fatalf("child state = %+v/%v, want read|dup at depth 1", state, err)
	}
	if _, err := g.Duplicate(receipt.Child, "kid2", read|write); !errors.Is(err, impl.ErrRightsEscalation) {
		t.Fatalf("child escalation error = %v, want ErrRightsEscalation", err)
	}
	if _, err := g.Duplicate(receipt.Child, "kid3", read); err != nil {
		t.Fatalf("child narrowing failed: %v", err)
	}
	sourceState, err := g.HandleState(source)
	if err != nil || sourceState.Rights != all {
		t.Fatalf("source after handoff = %+v/%v, want unchanged rights", sourceState, err)
	}
}

func TestOfferIdempotentAndConflict(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustChannel(t, g, "a", "b", all)
	first := mustHandle(t, g, "a", "first", all)
	second := mustHandle(t, g, "a", "second", all)
	handoff := mustOffer(t, g, first, "b", read|write)
	replay, err := g.Offer(impl.OfferRequest{Sender: first, Receiver: "b", Rights: read | write})
	if err != nil {
		t.Fatalf("idempotent offer failed: %v", err)
	}
	if replay.ID != handoff.ID || replay.Effective != handoff.Effective || replay.Status != impl.HandoffPending {
		t.Fatalf("replay = %+v, want original %+v", replay, handoff)
	}
	if stats := g.Stats(); stats.Handoffs != 1 || stats.Pending != 1 {
		t.Fatalf("stats after replay = %+v, want one pending record", stats)
	}
	if _, err := g.Offer(impl.OfferRequest{Sender: first, Receiver: "b", Rights: read}); !errors.Is(err, impl.ErrHandoffConflict) {
		t.Fatalf("conflicting offer error = %v, want ErrHandoffConflict", err)
	}
	if err := g.Decline(handoff.ID); err != nil {
		t.Fatalf("Decline failed: %v", err)
	}
	replay, err = g.Offer(impl.OfferRequest{Sender: first, Receiver: "b", Rights: read | write})
	if err != nil {
		t.Fatalf("offer after decline failed: %v", err)
	}
	if replay.ID != handoff.ID || replay.Status != impl.HandoffDeclined {
		t.Fatalf("offer after decline = %+v, want the declined original", replay)
	}
	if stats := g.Stats(); stats.Handoffs != 1 || stats.Pending != 0 || stats.Declined != 1 {
		t.Fatalf("stats after decline = %+v, want one declined record", stats)
	}
	other := mustOffer(t, g, second, "b", read)
	if other.ID == handoff.ID || other.Status != impl.HandoffPending {
		t.Fatalf("second handle offer = %+v, want a new pending record", other)
	}
	if stats := g.Stats(); stats.Handoffs != 2 || stats.Pending != 1 {
		t.Fatalf("stats with second handle = %+v, want two records and one pending", stats)
	}
}

func TestAcceptIdempotentAndDeclineRules(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustChannel(t, g, "a", "b", all)
	first := mustHandle(t, g, "a", "first", all)
	if _, err := g.Accept("handoff-missing", "child"); !errors.Is(err, impl.ErrHandoffNotFound) {
		t.Fatalf("unknown accept error = %v, want ErrHandoffNotFound", err)
	}
	declined := mustOffer(t, g, first, "b", read)
	if err := g.Decline(declined.ID); err != nil {
		t.Fatalf("Decline failed: %v", err)
	}
	if err := g.Decline(declined.ID); err != nil {
		t.Fatalf("repeated decline failed: %v", err)
	}
	if _, err := g.Accept(declined.ID, "child"); !errors.Is(err, impl.ErrHandoffClosed) {
		t.Fatalf("accept declined error = %v, want ErrHandoffClosed", err)
	}
	second := mustHandle(t, g, "a", "second", all)
	pending := mustOffer(t, g, second, "b", read|write)
	receipt := mustAccept(t, g, pending.ID, "child")
	replay, err := g.Accept(pending.ID, "other-child")
	if err != nil {
		t.Fatalf("repeated accept failed: %v", err)
	}
	if replay != receipt {
		t.Fatalf("repeated receipt = %+v, want %+v", replay, receipt)
	}
	if err := g.Decline(pending.ID); !errors.Is(err, impl.ErrHandoffClosed) {
		t.Fatalf("decline accepted error = %v, want ErrHandoffClosed", err)
	}
	stats := g.Stats()
	if stats.Accepted != 1 || stats.Declined != 1 || stats.Pending != 0 || stats.OpenHandles != 3 {
		t.Fatalf("stats = %+v, want one accepted, one declined and three open handles", stats)
	}
	third := mustHandle(t, g, "a", "third", all)
	another := mustOffer(t, g, third, "b", read)
	if _, err := g.Accept(another.ID, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank child id error = %v, want ErrInvalidRequest", err)
	}
	if handoff, ok := g.HandoffState(another.ID); !ok || handoff.Status != impl.HandoffPending {
		t.Fatalf("handoff after blank accept = %+v/%v, want pending", handoff, ok)
	}
	if got := mustAccept(t, g, another.ID, "third-child"); got.Rights != read {
		t.Fatalf("late accept rights = %v, want read", got.Rights)
	}
}

func TestAcceptHandleLimitKeepsPending(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxHandlesPerPeer: 1})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustChannel(t, g, "a", "b", all)
	source := mustHandle(t, g, "a", "source", all)
	mustHandle(t, g, "b", "b1", read)
	pending := mustOffer(t, g, source, "b", read|write)
	if _, err := g.Accept(pending.ID, "b2"); !errors.Is(err, impl.ErrHandleLimit) {
		t.Fatalf("receiver handle limit error = %v, want ErrHandleLimit", err)
	}
	if handoff, ok := g.HandoffState(pending.ID); !ok || handoff.Status != impl.HandoffPending {
		t.Fatalf("handoff at limit = %+v/%v, want pending", handoff, ok)
	}
	if peer, ok := g.PeerState("b"); !ok || peer.OpenHandles != 1 {
		t.Fatalf("receiver peer = %+v/%v, want one open handle", peer, ok)
	}
	b1 := impl.HandleRef{Peer: "b", Handle: "b1", Gen: 1}
	if err := g.CloseHandle(b1); err != nil {
		t.Fatalf("CloseHandle(b1) failed: %v", err)
	}
	receipt := mustAccept(t, g, pending.ID, "b2")
	if receipt.Child.Peer != "b" || receipt.Rights != read|write {
		t.Fatalf("receipt = %+v, want b child with read|write", receipt)
	}
	if stats := g.Stats(); stats.Pending != 0 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want the pending record accepted", stats)
	}
	replay := mustAccept(t, g, pending.ID, "b9")
	if replay != receipt {
		t.Fatalf("replay = %+v, want %+v", replay, receipt)
	}
	if peer, ok := g.PeerState("b"); !ok || peer.OpenHandles != 1 {
		t.Fatalf("receiver after replay = %+v/%v, want one open handle", peer, ok)
	}
}

func TestConcurrentAcceptSingleChild(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustChannel(t, g, "a", "b", all)
	source := mustHandle(t, g, "a", "source", all)
	pending := mustOffer(t, g, source, "b", read|write)
	const workers = 24
	receipts := make(chan impl.Receipt, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, err := g.Accept(pending.ID, "child")
			if err != nil {
				errs <- err
				return
			}
			receipts <- receipt
		}()
	}
	wg.Wait()
	close(receipts)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent accept error = %v, want success", err)
	}
	count := 0
	var first impl.Receipt
	for receipt := range receipts {
		count++
		if count == 1 {
			first = receipt
			continue
		}
		if receipt != first {
			t.Fatalf("receipts diverged: %+v vs %+v", receipt, first)
		}
	}
	if count != workers {
		t.Fatalf("successful accepts = %d, want %d", count, workers)
	}
	if stats := g.Stats(); stats.Accepted != 1 || stats.Pending != 0 || stats.Handoffs != 1 {
		t.Fatalf("stats = %+v, want one accepted record", stats)
	}
	if peer, ok := g.PeerState("b"); !ok || peer.OpenHandles != 1 {
		t.Fatalf("receiver peer = %+v/%v, want one open child", peer, ok)
	}
}

func TestCloseAcceptInterleavingNoUsableChild(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustChannel(t, g, "a", "b", all)
	source := mustHandle(t, g, "a", "source", all)
	pending := mustOffer(t, g, source, "b", read|pass)
	if err := g.CloseHandle(source); err != nil {
		t.Fatalf("CloseHandle failed: %v", err)
	}
	if handoff, ok := g.HandoffState(pending.ID); !ok || handoff.Status != impl.HandoffVoid {
		t.Fatalf("handoff after close = %+v/%v, want void", handoff, ok)
	}
	if _, err := g.Accept(pending.ID, "child"); !errors.Is(err, impl.ErrHandoffClosed) {
		t.Fatalf("accept after close error = %v, want ErrHandoffClosed", err)
	}
	if stats := g.Stats(); stats.Accepted != 0 || stats.Void != 1 || stats.OpenHandles != 0 {
		t.Fatalf("stats after close = %+v, want one void and no handles", stats)
	}

	settled := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, settled, "a", all)
	mustPeer(t, settled, "b", all)
	mustChannel(t, settled, "a", "b", all)
	settledSource := mustHandle(t, settled, "a", "source", all)
	settledPending := mustOffer(t, settled, settledSource, "b", read|pass)
	settledReceipt := mustAccept(t, settled, settledPending.ID, "child")
	if err := settled.CloseHandle(settledSource); err != nil {
		t.Fatalf("CloseHandle after accept failed: %v", err)
	}
	if state, err := settled.HandleState(settledReceipt.Child); err != nil || state.Status != impl.HandleRevoked {
		t.Fatalf("child after source close = %+v/%v, want revoked", state, err)
	}
	replay := mustAccept(t, settled, settledPending.ID, "child")
	if replay != settledReceipt {
		t.Fatalf("replay after close = %+v, want %+v", replay, settledReceipt)
	}
	if stats := settled.Stats(); stats.Accepted != 1 || stats.Revoked != 1 || stats.OpenHandles != 0 {
		t.Fatalf("stats = %+v, want one accepted, one revoked and no open handles", stats)
	}

	raced := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, raced, "a", all)
	mustPeer(t, raced, "b", all)
	mustChannel(t, raced, "a", "b", all)
	racedSource := mustHandle(t, raced, "a", "source", all)
	racedPending := mustOffer(t, raced, racedSource, "b", read|pass)
	const workers = 32
	var wg sync.WaitGroup
	receipts := make(chan impl.Receipt, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipt, err := raced.Accept(racedPending.ID, "child")
			if err != nil {
				errs <- err
				return
			}
			receipts <- receipt
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		if err := raced.CloseHandle(racedSource); err != nil {
			errs <- err
		}
	}()
	wg.Wait()
	close(receipts)
	close(errs)
	var children []impl.HandleRef
	for receipt := range receipts {
		children = append(children, receipt.Child)
	}
	for err := range errs {
		if !errors.Is(err, impl.ErrHandoffClosed) {
			t.Fatalf("interleaved error = %v, want ErrHandoffClosed", err)
		}
	}
	for _, child := range children[min(1, len(children)):] {
		if child != children[0] {
			t.Fatalf("children diverged: %+v vs %+v", child, children[0])
		}
	}
	for _, child := range children {
		state, err := raced.HandleState(child)
		if err != nil {
			t.Fatalf("HandleState(child) failed: %v", err)
		}
		if state.Status == impl.HandleOpen {
			t.Fatalf("child %+v is still open after the sender closed", child)
		}
	}
	stats := raced.Stats()
	if stats.Handoffs != 1 || stats.Pending != 0 || stats.Accepted > 1 {
		t.Fatalf("stats = %+v, want one closed record", stats)
	}
	if stats.Accepted == 0 && stats.Void != 1 {
		t.Fatalf("stats = %+v, want one void when no accept succeeded", stats)
	}
	if state, err := raced.HandleState(racedSource); err != nil || state.Status != impl.HandleClosed {
		t.Fatalf("sender after interleaving = %+v/%v, want closed", state, err)
	}
}

func TestSnapshotRestorePreservesArbiter(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{MaxHandlesPerPeer: 4, MaxLineageDepth: 3})
	mustPeer(t, g, "a", all)
	mustPeer(t, g, "b", all)
	mustPeer(t, g, "c", all)
	mustChannel(t, g, "a", "b", all)
	mustChannel(t, g, "b", "a", all)
	mustChannel(t, g, "c", "a", all)
	source := mustHandle(t, g, "a", "source", all)
	accepted := mustOffer(t, g, source, "b", read|pass)
	acceptedReceipt := mustAccept(t, g, accepted.ID, "child")
	pending := mustOffer(t, g, acceptedReceipt.Child, "a", read)
	declined := mustOffer(t, g, mustHandle(t, g, "c", "c1", all), "a", read)
	if err := g.Decline(declined.ID); err != nil {
		t.Fatalf("Decline failed: %v", err)
	}
	closed := mustHandle(t, g, "a", "closed", all)
	staleRef := closed
	if err := g.CloseHandle(closed); err != nil {
		t.Fatalf("CloseHandle(closed) failed: %v", err)
	}
	reopened := mustHandle(t, g, "a", "closed", read|write)
	revokedRoot := mustHandle(t, g, "a", "revoked-root", all)
	revokedOffer := mustOffer(t, g, revokedRoot, "b", read)
	revokedChild := mustAccept(t, g, revokedOffer.ID, "revoked-child").Child
	if err := g.CloseHandle(revokedRoot); err != nil {
		t.Fatalf("CloseHandle(revokedRoot) failed: %v", err)
	}
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(impl.ArbiterConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("stats after restore = %+v, want %+v", after, before)
	}
	peer, ok := restored.PeerState("a")
	if !ok || peer.Caps != all || peer.OpenHandles != 2 {
		t.Fatalf("restored peer = %+v/%v, want caps all and two open handles", peer, ok)
	}
	channel, ok := restored.ChannelState("a", "b")
	if !ok || channel.Policy != all {
		t.Fatalf("restored channel = %+v/%v, want a->b with all rights", channel, ok)
	}
	acceptedState, ok := restored.HandoffState(accepted.ID)
	if !ok || acceptedState.Status != impl.HandoffAccepted || acceptedState.Effective != read|pass {
		t.Fatalf("restored accepted handoff = %+v/%v", acceptedState, ok)
	}
	pendingState, ok := restored.HandoffState(pending.ID)
	if !ok || pendingState.Status != impl.HandoffPending || pendingState.Depth != 2 {
		t.Fatalf("restored pending handoff = %+v/%v", pendingState, ok)
	}
	if state, err := restored.HandleState(acceptedReceipt.Child); err != nil || state.Status != impl.HandleOpen || state.Rights != read|pass {
		t.Fatalf("restored child = %+v/%v, want open with read|pass", state, err)
	}
	if state, err := restored.HandleState(revokedChild); err != nil || state.Status != impl.HandleRevoked {
		t.Fatalf("restored revoked child = %+v/%v, want revoked", state, err)
	}
	if err := restored.CloseHandle(staleRef); !errors.Is(err, impl.ErrStaleGeneration) {
		t.Fatalf("stale close after restore error = %v, want ErrStaleGeneration", err)
	}
	if state, err := restored.HandleState(reopened); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("reopened handle after restore = %+v/%v, want open", state, err)
	}
	replay, err := restored.Accept(accepted.ID, "another")
	if err != nil || replay != acceptedReceipt {
		t.Fatalf("replay after restore = %+v/%v, want %+v", replay, err, acceptedReceipt)
	}
	late := mustAccept(t, restored, pending.ID, "late-child")
	if late.Depth != 2 || late.Rights != read {
		t.Fatalf("late receipt = %+v, want depth 2 with read", late)
	}
	if stats := restored.Stats(); stats.Pending != 0 || stats.Accepted != before.Accepted+1 {
		t.Fatalf("stats after late accept = %+v, want the pending record accepted", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, g, "a", all)
	handle := mustHandle(t, g, "a", "h", all)
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore([]byte("{}")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("missing magic restore error = %v, want ErrBadSnapshot", err)
	}
	if state, err := g.HandleState(handle); err != nil || state.Status != impl.HandleOpen {
		t.Fatalf("handle after rejected restore = %+v/%v, want open", state, err)
	}
	if stats := g.Stats(); stats.Peers != 1 || stats.OpenHandles != 1 || stats.Handoffs != 0 {
		t.Fatalf("stats after rejected restore = %+v, want unchanged", stats)
	}
	if _, err := g.OpenHandle("a", "h2", read); err != nil {
		t.Fatalf("OpenHandle after rejected restore failed: %v", err)
	}
	other := newArbiter(impl.ArbiterConfig{})
	mustPeer(t, other, "z", read)
	data, err := other.Snapshot()
	if err != nil {
		t.Fatalf("other Snapshot failed: %v", err)
	}
	if err := g.Restore(data); err != nil {
		t.Fatalf("valid restore failed: %v", err)
	}
	if _, ok := g.PeerState("z"); !ok {
		t.Fatal("restored peer z missing")
	}
	if _, ok := g.PeerState("a"); ok {
		t.Fatal("previous peer a survived a full restore")
	}
	if stats := g.Stats(); stats.Peers != 1 || stats.OpenHandles != 0 {
		t.Fatalf("stats after replacement = %+v, want the other state", stats)
	}
	if err := g.Restore(data[:len(data)/2]); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("truncated restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := g.PeerState("z"); !ok {
		t.Fatal("peer z lost after a rejected restore")
	}
}
