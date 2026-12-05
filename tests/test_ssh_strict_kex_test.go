package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-06"
)

func newStrictKex(maxRekeys int) *impl.SshStrictKex {
	return impl.NewSshStrictKex(impl.StrictKexConfig{MaxRekeys: maxRekeys})
}

func mustStartVersion(t *testing.T, s *impl.SshStrictKex) {
	t.Helper()
	if err := s.StartVersion("SSH-2.0-local", "SSH-2.0-peer"); err != nil {
		t.Fatalf("StartVersion failed: %v", err)
	}
}

func mustNegotiate(t *testing.T, s *impl.SshStrictKex) impl.Negotiated {
	t.Helper()
	got, err := s.Negotiate(
		[]string{"curve25519-sha256", "diffie-hellman-group14-sha256"},
		[]string{"diffie-hellman-group14-sha256", "curve25519-sha256"},
	)
	if err != nil {
		t.Fatalf("Negotiate failed: %v", err)
	}
	return got
}

func readyStrictKex(t *testing.T, maxRekeys int, strict bool) *impl.SshStrictKex {
	t.Helper()
	s := newStrictKex(maxRekeys)
	mustStartVersion(t, s)
	mustNegotiate(t, s)
	if _, err := s.SetStrictSupport(strict); err != nil {
		t.Fatalf("SetStrictSupport failed: %v", err)
	}
	return s
}

func mustSend(t *testing.T, s *impl.SshStrictKex, size int) impl.PacketRecord {
	t.Helper()
	rec, err := s.SendPacket(size)
	if err != nil {
		t.Fatalf("SendPacket(%d) failed: %v", size, err)
	}
	return rec
}

func mustReceive(t *testing.T, s *impl.SshStrictKex, size int) impl.PacketRecord {
	t.Helper()
	rec, err := s.ReceivePacket(size)
	if err != nil {
		t.Fatalf("ReceivePacket(%d) failed: %v", size, err)
	}
	return rec
}

func TestStartVersionValidatesAndOrdersPhases(t *testing.T) {
	s := newStrictKex(3)
	if err := s.StartVersion("", "SSH-2.0-peer"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank local version error = %v, want ErrInvalidRequest", err)
	}
	if err := s.StartVersion("SSH-1.5-local", "SSH-2.0-peer"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("old local version error = %v, want ErrInvalidRequest", err)
	}
	if err := s.StartVersion("SSH-2.0-local", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank peer version error = %v, want ErrInvalidRequest", err)
	}
	if err := s.StartVersion("SSH-2.0-local", "SSH-2.0-peer"); err != nil {
		t.Fatalf("valid version exchange failed: %v", err)
	}
	if err := s.StartVersion("SSH-2.0-local", "SSH-2.0-peer"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second version exchange error = %v, want ErrInvalidState", err)
	}
}

func TestNegotiateRequiresVersionAndPicksPriority(t *testing.T) {
	s := newStrictKex(3)
	if _, err := s.Negotiate([]string{"curve25519-sha256"}, []string{"curve25519-sha256"}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("negotiate before version error = %v, want ErrInvalidState", err)
	}
	mustStartVersion(t, s)
	got := mustNegotiate(t, s)
	if got.Algorithm != "curve25519-sha256" || got.LocalIndex != 0 || got.PeerIndex != 1 {
		t.Fatalf("negotiated = %+v, want local index 0 and peer index 1", got)
	}
	if _, err := s.Negotiate([]string{"curve25519-sha256"}, []string{"curve25519-sha256"}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second negotiate error = %v, want ErrInvalidState", err)
	}
	other := newStrictKex(3)
	mustStartVersion(t, other)
	if _, err := other.Negotiate([]string{"algo-a"}, []string{"algo-b"}); !errors.Is(err, impl.ErrNoCommonAlgorithm) {
		t.Fatalf("disjoint algorithm error = %v, want ErrNoCommonAlgorithm", err)
	}
	if _, err := other.Negotiate(nil, []string{"algo-b"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty local list error = %v, want ErrInvalidRequest", err)
	}
}

func TestStrictSupportAfterNegotiation(t *testing.T) {
	s := newStrictKex(3)
	mustStartVersion(t, s)
	if _, err := s.SetStrictSupport(true); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("strict before negotiation error = %v, want ErrInvalidState", err)
	}
	mustNegotiate(t, s)
	status, err := s.SetStrictSupport(true)
	if err != nil {
		t.Fatalf("SetStrictSupport(true) failed: %v", err)
	}
	if !status.Strict || status.Weakened {
		t.Fatalf("strict status = %+v, want strict without weakening", status)
	}
	if _, err := s.SetStrictSupport(true); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second strict confirmation error = %v, want ErrInvalidState", err)
	}
	st := s.Status()
	if !st.Strict || st.Weakened || st.Phase != "data" {
		t.Fatalf("status after strict confirmation = %+v, want strict data phase", st)
	}
}

func TestPacketSequencePerDirection(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	first := mustSend(t, s, 120)
	if first.Direction != "out" || first.Sequence != 0 || first.Generation != 1 || first.Size != 120 {
		t.Fatalf("first sent packet = %+v, want out/0/1/120", first)
	}
	second := mustSend(t, s, 80)
	if second.Sequence != 1 {
		t.Fatalf("second sent sequence = %d, want 1", second.Sequence)
	}
	inFirst := mustReceive(t, s, 60)
	if inFirst.Direction != "in" || inFirst.Sequence != 0 || inFirst.Generation != 1 {
		t.Fatalf("first received packet = %+v, want in/0/1", inFirst)
	}
	inSecond := mustReceive(t, s, 40)
	if inSecond.Sequence != 1 {
		t.Fatalf("second received sequence = %d, want 1", inSecond.Sequence)
	}
	out, err := s.Sequence("out")
	if err != nil || out != 2 {
		t.Fatalf("out sequence = %d/%v, want 2", out, err)
	}
	in, err := s.Sequence("in")
	if err != nil || in != 2 {
		t.Fatalf("in sequence = %d/%v, want 2", in, err)
	}
	if _, err := s.Sequence("sideways"); !errors.Is(err, impl.ErrUnknownDirection) {
		t.Fatalf("unknown direction error = %v, want ErrUnknownDirection", err)
	}
	st := s.Status()
	if st.OutSequence != 2 || st.InSequence != 2 {
		t.Fatalf("status sequences = %d/%d, want 2/2", st.OutSequence, st.InSequence)
	}
}

func TestPacketSizeAndStateValidation(t *testing.T) {
	s := newStrictKex(3)
	if _, err := s.SendPacket(1); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("send before ready error = %v, want ErrInvalidState", err)
	}
	s = readyStrictKex(t, 3, true)
	if _, err := s.SendPacket(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero size error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.SendPacket(65537); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("oversized send error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.ReceivePacket(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero receive size error = %v, want ErrInvalidRequest", err)
	}
	st := s.Status()
	if st.OutSequence != 0 || st.InSequence != 0 {
		t.Fatalf("sequences after rejected packets = %d/%d, want 0/0", st.OutSequence, st.InSequence)
	}
}

func TestRekeyRequiresDataPhaseAndPermit(t *testing.T) {
	s := newStrictKex(3)
	if _, err := s.BeginRekey(); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("rekey before ready error = %v, want ErrInvalidState", err)
	}
	s = readyStrictKex(t, 3, true)
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	if permit.TargetGeneration != 2 {
		t.Fatalf("permit target = %d, want 2", permit.TargetGeneration)
	}
	if st := s.Status(); st.Phase != "rekey" || st.Generation != 1 {
		t.Fatalf("status during rekey = %+v, want rekey phase at generation 1", st)
	}
	if _, err := s.BeginRekey(); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second rekey error = %v, want ErrInvalidState", err)
	}
	if _, err := s.FinishRekey(impl.RekeyPermit{TargetGeneration: 99}); !errors.Is(err, impl.ErrBadPermit) {
		t.Fatalf("mismatched permit error = %v, want ErrBadPermit", err)
	}
	if st := s.Status(); st.Phase != "rekey" || st.Generation != 1 {
		t.Fatalf("status after bad permit = %+v, want unchanged", st)
	}
	res, err := s.FinishRekey(permit)
	if err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	if res.Generation != 2 || !res.SequenceReset {
		t.Fatalf("rekey result = %+v, want generation 2 with reset", res)
	}
	if st := s.Status(); st.Phase != "data" || st.Generation != 2 {
		t.Fatalf("status after rekey = %+v, want data phase at generation 2", st)
	}
}

func TestStrictRekeyResetsSequences(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	for i := 0; i < 3; i++ {
		mustSend(t, s, 10)
	}
	mustReceive(t, s, 10)
	mustReceive(t, s, 10)
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	res, err := s.FinishRekey(permit)
	if err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	if !res.SequenceReset || res.OutSequence != 0 || res.InSequence != 0 {
		t.Fatalf("strict rekey result = %+v, want both sequences reset", res)
	}
	packet := mustSend(t, s, 10)
	if packet.Sequence != 0 || packet.Generation != 2 {
		t.Fatalf("packet after rekey = %+v, want sequence 0 at generation 2", packet)
	}
	in := mustReceive(t, s, 10)
	if in.Sequence != 0 || in.Generation != 2 {
		t.Fatalf("receive after rekey = %+v, want sequence 0 at generation 2", in)
	}
}

func TestNonStrictRekeyKeepsSequences(t *testing.T) {
	s := readyStrictKex(t, 3, false)
	mustSend(t, s, 10)
	mustSend(t, s, 10)
	mustReceive(t, s, 10)
	mustReceive(t, s, 10)
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	res, err := s.FinishRekey(permit)
	if err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	if res.SequenceReset || res.OutSequence != 2 || res.InSequence != 2 {
		t.Fatalf("non-strict rekey result = %+v, want continued 2/2 sequences", res)
	}
	packet := mustSend(t, s, 10)
	if packet.Sequence != 2 || packet.Generation != 2 {
		t.Fatalf("packet after non-strict rekey = %+v, want sequence 2 at generation 2", packet)
	}
}

func TestRekeyBudget(t *testing.T) {
	s := readyStrictKex(t, 2, true)
	for i := 0; i < 2; i++ {
		permit, err := s.BeginRekey()
		if err != nil {
			t.Fatalf("rekey %d failed: %v", i+1, err)
		}
		if _, err := s.FinishRekey(permit); err != nil {
			t.Fatalf("finish rekey %d failed: %v", i+1, err)
		}
	}
	if _, err := s.BeginRekey(); !errors.Is(err, impl.ErrRekeyBudget) {
		t.Fatalf("third rekey error = %v, want ErrRekeyBudget", err)
	}
	st := s.Status()
	if st.Phase != "data" || st.Generation != 3 {
		t.Fatalf("status at rekey budget = %+v, want data phase at generation 3", st)
	}
}

func TestPermitValidation(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	if _, err := s.FinishRekey(impl.RekeyPermit{TargetGeneration: 2}); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("finish outside rekey error = %v, want ErrInvalidState", err)
	}
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	if _, err := s.FinishRekey(impl.RekeyPermit{TargetGeneration: 3}); !errors.Is(err, impl.ErrBadPermit) {
		t.Fatalf("wrong permit error = %v, want ErrBadPermit", err)
	}
	if _, err := s.FinishRekey(permit); err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	if _, err := s.FinishRekey(permit); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("reused permit error = %v, want ErrInvalidState", err)
	}
	next, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("second BeginRekey failed: %v", err)
	}
	if _, err := s.FinishRekey(permit); !errors.Is(err, impl.ErrBadPermit) {
		t.Fatalf("stale permit error = %v, want ErrBadPermit", err)
	}
	if _, err := s.FinishRekey(next); err != nil {
		t.Fatalf("finish with current permit failed: %v", err)
	}
}

func TestStatsCounters(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	mustSend(t, s, 100)
	mustSend(t, s, 50)
	mustReceive(t, s, 30)
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	if _, err := s.FinishRekey(permit); err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	mustSend(t, s, 10)
	stats := s.Stats()
	if stats.PacketsOut != 3 || stats.BytesOut != 160 {
		t.Fatalf("out counters = %+v, want 3 packets and 160 bytes", stats)
	}
	if stats.PacketsIn != 1 || stats.BytesIn != 30 {
		t.Fatalf("in counters = %+v, want 1 packet and 30 bytes", stats)
	}
	if stats.Rekeys != 1 {
		t.Fatalf("rekey counter = %d, want 1", stats.Rekeys)
	}
}

func TestConcurrentSendUniqueSequences(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	const workers = 64
	var wg sync.WaitGroup
	records := make(chan impl.PacketRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec, err := s.SendPacket(8)
			if err != nil {
				errs <- err
				return
			}
			records <- rec
		}()
	}
	wg.Wait()
	close(errs)
	close(records)
	for err := range errs {
		t.Fatalf("concurrent send error = %v, want nil", err)
	}
	seen := make(map[uint64]bool, workers)
	count := 0
	for rec := range records {
		if seen[rec.Sequence] {
			t.Fatalf("duplicate sequence %d", rec.Sequence)
		}
		seen[rec.Sequence] = true
		count++
	}
	if count != workers {
		t.Fatalf("sent packets = %d, want %d", count, workers)
	}
	if stats := s.Stats(); stats.PacketsOut != workers || stats.BytesOut != workers*8 {
		t.Fatalf("stats after concurrent send = %+v, want %d packets", stats, workers)
	}
}

func TestSnapshotRestorePreservesSession(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	mustSend(t, s, 10)
	mustSend(t, s, 10)
	mustReceive(t, s, 10)
	permit, err := s.BeginRekey()
	if err != nil {
		t.Fatalf("BeginRekey failed: %v", err)
	}
	if _, err := s.FinishRekey(permit); err != nil {
		t.Fatalf("FinishRekey failed: %v", err)
	}
	mustSend(t, s, 10)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newStrictKex(9)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Status() != s.Status() {
		t.Fatalf("restored status = %+v, want %+v", restored.Status(), s.Status())
	}
	packet := mustSend(t, restored, 5)
	if packet.Sequence != 1 || packet.Generation != 2 {
		t.Fatalf("send after restore = %+v, want sequence 1 at generation 2", packet)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := readyStrictKex(t, 3, true)
	mustSend(t, s, 10)
	before := s.Status()
	if err := s.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Status() != before {
		t.Fatalf("status after bad restore = %+v, want %+v", s.Status(), before)
	}
	packet := mustSend(t, s, 10)
	if packet.Sequence != 1 {
		t.Fatalf("sequence after bad restore = %d, want 1", packet.Sequence)
	}
}

func TestStatusTransitions(t *testing.T) {
	s := newStrictKex(3)
	st := s.Status()
	if st.Phase != "init" || st.VersionDone || st.Negotiated || st.Generation != 0 {
		t.Fatalf("initial status = %+v, want init phase", st)
	}
	mustStartVersion(t, s)
	st = s.Status()
	if !st.VersionDone || st.Negotiated || st.Phase != "version" {
		t.Fatalf("status after version = %+v, want version phase", st)
	}
	mustNegotiate(t, s)
	st = s.Status()
	if !st.Negotiated || st.Algorithm != "curve25519-sha256" || st.Phase != "negotiated" {
		t.Fatalf("status after negotiation = %+v, want negotiated phase", st)
	}
	if _, err := s.SetStrictSupport(true); err != nil {
		t.Fatalf("SetStrictSupport failed: %v", err)
	}
	st = s.Status()
	if st.Phase != "data" || !st.Strict || st.Generation != 1 {
		t.Fatalf("status after strict confirmation = %+v, want data phase", st)
	}
}
