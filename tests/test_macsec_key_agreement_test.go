package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-05"
)

func newMacsecAssociation(maxParticipants int, window uint32, overlap int) *impl.MacsecKeyAgreement {
	return impl.NewMacsecKeyAgreement(impl.MacsecConfig{
		MaxParticipants: maxParticipants,
		SequenceWindow:  window,
		OverlapTicks:    overlap,
	})
}

func mustJoinMacsec(t *testing.T, m *impl.MacsecKeyAgreement, participantID, cakID string) {
	t.Helper()
	if err := m.Join(participantID, cakID); err != nil {
		t.Fatalf("Join(%q, %q) failed: %v", participantID, cakID, err)
	}
}

func mustDistributeMacsec(t *testing.T, m *impl.MacsecKeyAgreement, keyServerID string) impl.SessionKey {
	t.Helper()
	key, err := m.DistributeSessionKey(keyServerID)
	if err != nil {
		t.Fatalf("DistributeSessionKey(%q) failed: %v", keyServerID, err)
	}
	return key
}

func mustVerifyMacsec(t *testing.T, m *impl.MacsecKeyAgreement, participantID string, generation int, seq uint32) impl.VerifyResult {
	t.Helper()
	result, err := m.Verify(participantID, generation, seq)
	if err != nil {
		t.Fatalf("Verify(%q, %d, %d) failed: %v", participantID, generation, seq, err)
	}
	return result
}

func TestJoinValidatesAndBindsCak(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	if err := m.Join(" ", "cak-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank participant error = %v, want ErrInvalidRequest", err)
	}
	if err := m.Join("participant-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank cak error = %v, want ErrInvalidRequest", err)
	}
	mustJoinMacsec(t, m, "participant-1", "cak-1")
	participant, ok := m.Lookup("participant-1")
	if !ok || participant.ParticipantID != "participant-1" || participant.CAKID != "cak-1" || !participant.Online {
		t.Fatalf("participant = %+v/%v, want an online participant-1", participant, ok)
	}
	stats := m.Stats()
	if stats.Participants != 1 || stats.Online != 1 {
		t.Fatalf("stats = %+v, want one online participant", stats)
	}
}

func TestJoinRejectsDuplicateCakAndBudget(t *testing.T) {
	m := newMacsecAssociation(2, 4, 3)
	mustJoinMacsec(t, m, "participant-1", "cak-1")
	if err := m.Join("participant-1", "cak-1"); !errors.Is(err, impl.ErrParticipantExists) {
		t.Fatalf("duplicate participant error = %v, want ErrParticipantExists", err)
	}
	if err := m.Join("participant-2", "cak-2"); !errors.Is(err, impl.ErrCakMismatch) {
		t.Fatalf("wrong cak error = %v, want ErrCakMismatch", err)
	}
	mustJoinMacsec(t, m, "participant-2", "cak-1")
	if err := m.Join("participant-3", "cak-1"); !errors.Is(err, impl.ErrParticipantBudget) {
		t.Fatalf("over-budget participant error = %v, want ErrParticipantBudget", err)
	}
	if stats := m.Stats(); stats.Participants != 2 || stats.Online != 2 {
		t.Fatalf("stats = %+v, want two online participants", stats)
	}
}

func TestLeaveIsIdempotent(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	if err := m.Leave("participant-ghost"); !errors.Is(err, impl.ErrParticipantNotFound) {
		t.Fatalf("unknown leave error = %v, want ErrParticipantNotFound", err)
	}
	mustJoinMacsec(t, m, "participant-1", "cak-1")
	if err := m.Leave("participant-1"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	if err := m.Leave("participant-1"); err != nil {
		t.Fatalf("second Leave failed: %v", err)
	}
	participant, ok := m.Lookup("participant-1")
	if !ok || participant.Online {
		t.Fatalf("participant after leave = %+v/%v, want offline", participant, ok)
	}
	if stats := m.Stats(); stats.Online != 0 {
		t.Fatalf("online = %d, want 0", stats.Online)
	}
}

func TestElectKeyServerReturnsUniqueLowest(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	if _, err := m.ElectKeyServer(); !errors.Is(err, impl.ErrNoParticipants) {
		t.Fatalf("empty election error = %v, want ErrNoParticipants", err)
	}
	mustJoinMacsec(t, m, "participant-b", "cak-1")
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustJoinMacsec(t, m, "participant-c", "cak-1")
	server, err := m.ElectKeyServer()
	if err != nil || server != "participant-a" {
		t.Fatalf("ElectKeyServer = %q/%v, want participant-a", server, err)
	}
	if stats := m.Stats(); stats.KeyServer != "participant-a" {
		t.Fatalf("stats key server = %q, want participant-a", stats.KeyServer)
	}
}

func TestDistributeRequiresElectedServer(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	if _, err := m.DistributeSessionKey("participant-a"); !errors.Is(err, impl.ErrNoParticipants) {
		t.Fatalf("distribution without participants error = %v, want ErrNoParticipants", err)
	}
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustJoinMacsec(t, m, "participant-b", "cak-1")
	if _, err := m.DistributeSessionKey("participant-b"); !errors.Is(err, impl.ErrNotKeyServer) {
		t.Fatalf("non-server distribution error = %v, want ErrNotKeyServer", err)
	}
	key := mustDistributeMacsec(t, m, "participant-a")
	if key.Generation != 1 || key.KeyID == "" || key.KeyServer != "participant-a" || !key.Active {
		t.Fatalf("key = %+v, want generation 1 from participant-a", key)
	}
	current, ok := m.CurrentKey()
	if !ok || current != key {
		t.Fatalf("CurrentKey = %+v/%v, want %+v", current, ok, key)
	}
	if stats := m.Stats(); stats.Generation != 1 || stats.Rotations != 1 {
		t.Fatalf("stats = %+v, want generation 1 and one rotation", stats)
	}
}

func TestSessionKeyOverlapExpires(t *testing.T) {
	m := newMacsecAssociation(4, 4, 2)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustDistributeMacsec(t, m, "participant-a")
	second := mustDistributeMacsec(t, m, "participant-a")
	if second.Generation != 2 {
		t.Fatalf("second key generation = %d, want 2", second.Generation)
	}
	mustVerifyMacsec(t, m, "participant-a", 1, 1)
	if _, err := m.Tick(2); err != nil {
		t.Fatalf("Tick failed: %v", err)
	}
	if _, err := m.Verify("participant-a", 1, 2); !errors.Is(err, impl.ErrKeyExpired) {
		t.Fatalf("retired key error = %v, want ErrKeyExpired", err)
	}
	mustVerifyMacsec(t, m, "participant-a", 2, 2)
}

func TestVerifyRejectsReplayAndWindowOutliers(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustDistributeMacsec(t, m, "participant-a")
	mustVerifyMacsec(t, m, "participant-a", 1, 5)
	if _, err := m.Verify("participant-a", 1, 5); !errors.Is(err, impl.ErrReplay) {
		t.Fatalf("duplicate sequence error = %v, want ErrReplay", err)
	}
	mustVerifyMacsec(t, m, "participant-a", 1, 4)
	if _, err := m.Verify("participant-a", 1, 1); !errors.Is(err, impl.ErrReplay) {
		t.Fatalf("out-of-window sequence error = %v, want ErrReplay", err)
	}
	mustVerifyMacsec(t, m, "participant-a", 1, 9)
	mustVerifyMacsec(t, m, "participant-a", 1, 6)
	stats := m.Stats()
	if stats.Accepted != 4 || stats.Rejected != 2 {
		t.Fatalf("frame stats = %+v, want four accepted and two rejected", stats)
	}
}

func TestVerifyRejectsUnknownGeneration(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustDistributeMacsec(t, m, "participant-a")
	if _, err := m.Verify("participant-a", 2, 1); !errors.Is(err, impl.ErrKeyUnknown) {
		t.Fatalf("future generation error = %v, want ErrKeyUnknown", err)
	}
	if _, err := m.Verify("participant-a", 0, 1); !errors.Is(err, impl.ErrKeyUnknown) {
		t.Fatalf("zero generation error = %v, want ErrKeyUnknown", err)
	}
}

func TestVerifyRejectsParticipantErrors(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustDistributeMacsec(t, m, "participant-a")
	if _, err := m.Verify("participant-ghost", 1, 1); !errors.Is(err, impl.ErrParticipantNotFound) {
		t.Fatalf("unknown participant error = %v, want ErrParticipantNotFound", err)
	}
	if err := m.Leave("participant-a"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	if _, err := m.Verify("participant-a", 1, 1); !errors.Is(err, impl.ErrParticipantOffline) {
		t.Fatalf("offline participant error = %v, want ErrParticipantOffline", err)
	}
}

func TestVerifyRequiresSessionKey(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	if _, err := m.Verify("participant-a", 1, 1); !errors.Is(err, impl.ErrNoSessionKey) {
		t.Fatalf("missing key error = %v, want ErrNoSessionKey", err)
	}
	if _, ok := m.CurrentKey(); ok {
		t.Fatal("CurrentKey reported a key before distribution")
	}
}

func TestNonKeyServerLeaveKeepsDistribution(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustJoinMacsec(t, m, "participant-b", "cak-1")
	if err := m.Leave("participant-b"); err != nil {
		t.Fatalf("Leave failed: %v", err)
	}
	key := mustDistributeMacsec(t, m, "participant-a")
	if key.Generation != 1 || key.KeyServer != "participant-a" {
		t.Fatalf("key = %+v, want generation 1 from participant-a", key)
	}
}

func TestSnapshotRestorePreservesKeysAndWindows(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	mustJoinMacsec(t, m, "participant-b", "cak-1")
	mustDistributeMacsec(t, m, "participant-a")
	mustVerifyMacsec(t, m, "participant-a", 1, 1)
	mustVerifyMacsec(t, m, "participant-a", 1, 2)
	second := mustDistributeMacsec(t, m, "participant-a")
	mustVerifyMacsec(t, m, "participant-a", 1, 3)
	mustVerifyMacsec(t, m, "participant-a", 2, 5)
	before := m.Stats()
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMacsecAssociation(4, 4, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != m.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), m.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	current, ok := restored.CurrentKey()
	if !ok || current.Generation != 2 || current.KeyID != second.KeyID {
		t.Fatalf("restored current key = %+v/%v, want generation 2 %q", current, ok, second.KeyID)
	}
	if _, err := restored.Verify("participant-a", 1, 3); !errors.Is(err, impl.ErrReplay) {
		t.Fatalf("restored replay error = %v, want ErrReplay", err)
	}
	mustVerifyMacsec(t, restored, "participant-a", 1, 4)
}

func TestRestoreRejectsMalformedKeepingState(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	mustJoinMacsec(t, m, "participant-a", "cak-1")
	key := mustDistributeMacsec(t, m, "participant-a")
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	current, ok := m.CurrentKey()
	if !ok || current != key {
		t.Fatalf("current key after bad restore = %+v/%v, want %+v", current, ok, key)
	}
	mustVerifyMacsec(t, m, "participant-a", 1, 1)
}

func TestConcurrentJoinCreatesOneParticipant(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- m.Join("participant-1", "cak-1")
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	duplicates := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrParticipantExists):
			duplicates++
		default:
			t.Fatalf("concurrent join error = %v, want nil or ErrParticipantExists", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes/duplicates = %d/%d, want 1/%d", successes, duplicates, workers-1)
	}
	if stats := m.Stats(); stats.Participants != 1 || stats.Online != 1 {
		t.Fatalf("stats = %+v, want one online participant", stats)
	}
}

func TestTickValidation(t *testing.T) {
	m := newMacsecAssociation(4, 4, 3)
	if _, err := m.Tick(-1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative tick error = %v, want ErrInvalidRequest", err)
	}
	if tick, err := m.Tick(5); err != nil || tick != 5 {
		t.Fatalf("Tick(5) = %d/%v, want 5", tick, err)
	}
	if tick, err := m.Tick(0); err != nil || tick != 5 {
		t.Fatalf("Tick(0) = %d/%v, want 5", tick, err)
	}
	if stats := m.Stats(); stats.Generation != 0 {
		t.Fatalf("generation before distribution = %d, want 0", stats.Generation)
	}
}
