package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-13"
)

func newMacsec(maxPeers, overlap int) *impl.MacsecKeyArbiter {
	return impl.NewMacsecKeyArbiter(impl.MacsecConfig{MaxPeersPerCA: maxPeers, OverlapFrames: overlap})
}

func createCA(t *testing.T, a *impl.MacsecKeyArbiter, caID string) {
	t.Helper()
	if err := a.CreateCA(caID); err != nil {
		t.Fatalf("CreateCA(%q) failed: %v", caID, err)
	}
}

func addMacsecPeer(t *testing.T, a *impl.MacsecKeyArbiter, caID, peerID string, priority int, sci string) {
	t.Helper()
	if err := a.AddPeer(caID, peerID, priority, sci); err != nil {
		t.Fatalf("AddPeer(%q, %q) failed: %v", caID, peerID, err)
	}
}

func electServer(t *testing.T, a *impl.MacsecKeyArbiter, caID string) impl.SecureAssociation {
	t.Helper()
	sa, err := a.ElectKeyServer(caID)
	if err != nil {
		t.Fatalf("ElectKeyServer(%q) failed: %v", caID, err)
	}
	return sa
}

func TestCreateCAValidatesAndRejectsDuplicates(t *testing.T) {
	a := newMacsec(4, 2)
	if err := a.CreateCA(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank association error = %v, want ErrInvalidRequest", err)
	}
	createCA(t, a, "ca-1")
	if err := a.CreateCA("ca-1"); !errors.Is(err, impl.ErrCAExists) {
		t.Fatalf("duplicate association error = %v, want ErrCAExists", err)
	}
	ca, ok := a.LookupCA("ca-1")
	if !ok || ca.ID != "ca-1" || ca.Peers != 0 || ca.Keys != 0 {
		t.Fatalf("LookupCA = %+v/%v, want an empty association", ca, ok)
	}
	if stats := a.Stats(); stats.CAs != 1 {
		t.Fatalf("associations = %d, want 1", stats.CAs)
	}
}

func TestAddPeerValidatesPrioritySCIAndBound(t *testing.T) {
	a := newMacsec(2, 2)
	if err := a.AddPeer("ca-missing", "peer-1", 10, "00aa"); !errors.Is(err, impl.ErrCANotFound) {
		t.Fatalf("unknown association error = %v, want ErrCANotFound", err)
	}
	createCA(t, a, "ca-1")
	if err := a.AddPeer("ca-1", " ", 10, "00aa"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank peer error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddPeer("ca-1", "peer-1", -1, "00aa"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddPeer("ca-1", "peer-1", 10, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank SCI error = %v, want ErrInvalidRequest", err)
	}
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	if err := a.AddPeer("ca-1", "peer-1", 20, "00bb"); !errors.Is(err, impl.ErrPeerExists) {
		t.Fatalf("duplicate peer error = %v, want ErrPeerExists", err)
	}
	if err := a.AddPeer("ca-1", "peer-2", 20, "00aa"); !errors.Is(err, impl.ErrSCIExists) {
		t.Fatalf("duplicate SCI error = %v, want ErrSCIExists", err)
	}
	addMacsecPeer(t, a, "ca-1", "peer-2", 20, "00bb")
	if err := a.AddPeer("ca-1", "peer-3", 30, "00cc"); !errors.Is(err, impl.ErrPeerLimit) {
		t.Fatalf("third peer error = %v, want ErrPeerLimit", err)
	}
	ca, _ := a.LookupCA("ca-1")
	if ca.Peers != 2 {
		t.Fatalf("peers = %d, want 2", ca.Peers)
	}
	if stats := a.Stats(); stats.Peers != 2 {
		t.Fatalf("stats peers = %d, want 2", stats.Peers)
	}
}

func TestElectKeyServerChoosesHighestPriority(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 100, "00aa")
	addMacsecPeer(t, a, "ca-1", "peer-2", 10, "00bb")
	sa := electServer(t, a, "ca-1")
	if sa.ServerID != "peer-2" || sa.KeyNumber != 1 || !sa.Active || sa.Retired {
		t.Fatalf("election result = %+v, want peer-2 installing active key 1", sa)
	}
	ca, ok := a.LookupCA("ca-1")
	if !ok || ca.KeyServer != "peer-2" || ca.Keys != 1 || ca.ActiveKey != 1 {
		t.Fatalf("association = %+v/%v, want peer-2 with active key 1", ca, ok)
	}
	if stats := a.Stats(); stats.Elections != 1 || stats.Distributions != 0 {
		t.Fatalf("stats = %+v, want one election and no distribution", stats)
	}
}

func TestElectKeyServerRequiresPeers(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	if _, err := a.ElectKeyServer("ca-1"); !errors.Is(err, impl.ErrNoPeers) {
		t.Fatalf("empty election error = %v, want ErrNoPeers", err)
	}
	if stats := a.Stats(); stats.Elections != 0 {
		t.Fatalf("elections = %d, want 0", stats.Elections)
	}
}

func TestDistributeKeyRequiresElectedServer(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	addMacsecPeer(t, a, "ca-1", "peer-2", 20, "00bb")
	electServer(t, a, "ca-1")
	if _, err := a.DistributeKey("ca-1", "peer-2"); !errors.Is(err, impl.ErrNotKeyServer) {
		t.Fatalf("non-server distribution error = %v, want ErrNotKeyServer", err)
	}
	next, err := a.DistributeKey("ca-1", "peer-1")
	if err != nil || next.KeyNumber != 2 || !next.Active || next.ServerID != "peer-1" {
		t.Fatalf("distribution = %+v/%v, want active key 2 from peer-1", next, err)
	}
	old, ok := a.KeyState("ca-1", 1)
	if !ok || old.Active || old.Retired || old.OverlapRemaining != 2 {
		t.Fatalf("old key = %+v/%v, want an overlapping key with 2 frames left", old, ok)
	}
	current, ok := a.KeyState("ca-1", 2)
	if !ok || !current.Active || current.Retired {
		t.Fatalf("current key = %+v/%v, want active key 2", current, ok)
	}
	if stats := a.Stats(); stats.Distributions != 1 {
		t.Fatalf("distributions = %d, want 1", stats.Distributions)
	}
}

func TestDistributionNumbersAreMonotonic(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	for want := 2; want <= 3; want++ {
		sa, err := a.DistributeKey("ca-1", "peer-1")
		if err != nil || sa.KeyNumber != want {
			t.Fatalf("distribution = %+v/%v, want key %d", sa, err, want)
		}
	}
	ca, _ := a.LookupCA("ca-1")
	if ca.Keys != 3 || ca.ActiveKey != 3 {
		t.Fatalf("association = %+v, want three keys with active key 3", ca)
	}
	if stats := a.Stats(); stats.Distributions != 2 {
		t.Fatalf("distributions = %d, want 2", stats.Distributions)
	}
}

func TestReceiveAdvancesKeyHighWater(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 1); err != nil {
		t.Fatalf("Receive(seq 1) failed: %v", err)
	}
	if err := a.Receive("ca-1", 1, 2); err != nil {
		t.Fatalf("Receive(seq 2) failed: %v", err)
	}
	key, ok := a.KeyState("ca-1", 1)
	if !ok || key.HighWater != 2 || !key.Active {
		t.Fatalf("key state = %+v/%v, want high water 2 on an active key", key, ok)
	}
	if stats := a.Stats(); stats.Received != 2 || stats.Replays != 0 {
		t.Fatalf("stats = %+v, want two received frames", stats)
	}
}

func TestReceiveRejectsReplayedSequence(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 5); err != nil {
		t.Fatalf("Receive(seq 5) failed: %v", err)
	}
	if err := a.Receive("ca-1", 1, 5); !errors.Is(err, impl.ErrReplay) {
		t.Fatalf("replayed sequence error = %v, want ErrReplay", err)
	}
	if err := a.Receive("ca-1", 1, 4); !errors.Is(err, impl.ErrReplay) {
		t.Fatalf("older sequence error = %v, want ErrReplay", err)
	}
	key, _ := a.KeyState("ca-1", 1)
	if key.HighWater != 5 {
		t.Fatalf("high water = %d, want 5", key.HighWater)
	}
	if stats := a.Stats(); stats.Received != 1 || stats.Replays != 2 {
		t.Fatalf("stats = %+v, want one received and two replays", stats)
	}
}

func TestReceiveRejectsUnknownKey(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 99, 1); !errors.Is(err, impl.ErrKeyRetired) {
		t.Fatalf("unknown key error = %v, want ErrKeyRetired", err)
	}
	if stats := a.Stats(); stats.Received != 0 {
		t.Fatalf("received = %d, want 0", stats.Received)
	}
}

func TestOldKeyReceivesDuringOverlap(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 1); err != nil {
		t.Fatalf("Receive on key 1 failed: %v", err)
	}
	if _, err := a.DistributeKey("ca-1", "peer-1"); err != nil {
		t.Fatalf("DistributeKey failed: %v", err)
	}
	if err := a.Receive("ca-1", 1, 2); err != nil {
		t.Fatalf("Receive on overlapping key failed: %v", err)
	}
	old, ok := a.KeyState("ca-1", 1)
	if !ok || old.Active || old.Retired || old.OverlapRemaining != 1 || old.HighWater != 2 {
		t.Fatalf("overlapping key = %+v/%v, want one frame left and high water 2", old, ok)
	}
	if stats := a.Stats(); stats.Received != 2 {
		t.Fatalf("received = %d, want 2", stats.Received)
	}
}

func TestRetireKeyAllowsHistoricalDecryptionOnly(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 1); err != nil {
		t.Fatalf("Receive(seq 1) failed: %v", err)
	}
	if err := a.Receive("ca-1", 1, 2); err != nil {
		t.Fatalf("Receive(seq 2) failed: %v", err)
	}
	if _, err := a.DistributeKey("ca-1", "peer-1"); err != nil {
		t.Fatalf("DistributeKey failed: %v", err)
	}
	if err := a.RetireKey("ca-1", 1); err != nil {
		t.Fatalf("RetireKey failed: %v", err)
	}
	retired, ok := a.KeyState("ca-1", 1)
	if !ok || !retired.Retired || retired.Active || retired.OverlapRemaining != 0 {
		t.Fatalf("retired key = %+v/%v, want a retired key", retired, ok)
	}
	frame, err := a.DecryptHistorical("ca-1", 1, 1)
	if err != nil || frame.KeyNumber != 1 || frame.Sequence != 1 || frame.Payload == "" {
		t.Fatalf("historical frame = %+v/%v, want key 1 sequence 1", frame, err)
	}
	if _, err := a.DecryptHistorical("ca-1", 1, 3); !errors.Is(err, impl.ErrNotHistorical) {
		t.Fatalf("future sequence error = %v, want ErrNotHistorical", err)
	}
	if err := a.RetireKey("ca-1", 2); !errors.Is(err, impl.ErrCannotRetireActive) {
		t.Fatalf("active retirement error = %v, want ErrCannotRetireActive", err)
	}
	if stats := a.Stats(); stats.Retired != 1 || stats.HistoricalDecryptions != 1 || stats.Received != 2 {
		t.Fatalf("stats = %+v, want one retirement, one historical decryption and two receives", stats)
	}
}

func TestSnapshotRestorePreservesKeysAndCounters(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	addMacsecPeer(t, a, "ca-1", "peer-2", 20, "00bb")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 1); err != nil {
		t.Fatalf("Receive on key 1 failed: %v", err)
	}
	if _, err := a.DistributeKey("ca-1", "peer-1"); err != nil {
		t.Fatalf("DistributeKey failed: %v", err)
	}
	if err := a.Receive("ca-1", 2, 1); err != nil {
		t.Fatalf("Receive on key 2 failed: %v", err)
	}
	beforeCA, _ := a.LookupCA("ca-1")
	beforeOld, _ := a.KeyState("ca-1", 1)
	beforeNew, _ := a.KeyState("ca-1", 2)
	beforeStats := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMacsec(4, 2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	ca, ok := restored.LookupCA("ca-1")
	if !ok || ca != beforeCA {
		t.Fatalf("restored association = %+v/%v, want %+v", ca, ok, beforeCA)
	}
	old, ok := restored.KeyState("ca-1", 1)
	if !ok || old != beforeOld {
		t.Fatalf("restored old key = %+v/%v, want %+v", old, ok, beforeOld)
	}
	current, ok := restored.KeyState("ca-1", 2)
	if !ok || current != beforeNew {
		t.Fatalf("restored current key = %+v/%v, want %+v", current, ok, beforeNew)
	}
	if stats := restored.Stats(); stats != beforeStats {
		t.Fatalf("restored stats = %+v, want %+v", stats, beforeStats)
	}
	if err := restored.Receive("ca-1", 2, 2); err != nil {
		t.Fatalf("Receive after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	if err := a.Receive("ca-1", 1, 3); err != nil {
		t.Fatalf("Receive failed: %v", err)
	}
	beforeCA, _ := a.LookupCA("ca-1")
	beforeKey, _ := a.KeyState("ca-1", 1)
	beforeStats := a.Stats()
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	ca, ok := a.LookupCA("ca-1")
	if !ok || ca != beforeCA {
		t.Fatalf("association after rejected restore = %+v/%v, want %+v", ca, ok, beforeCA)
	}
	key, ok := a.KeyState("ca-1", 1)
	if !ok || key != beforeKey {
		t.Fatalf("key after rejected restore = %+v/%v, want %+v", key, ok, beforeKey)
	}
	if stats := a.Stats(); stats != beforeStats {
		t.Fatalf("stats after rejected restore = %+v, want %+v", stats, beforeStats)
	}
}

func TestConcurrentDistributionYieldsUniqueKeys(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	const workers = 20
	var wg sync.WaitGroup
	keys := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sa, err := a.DistributeKey("ca-1", "peer-1")
			keys <- sa.KeyNumber
			errs <- err
		}()
	}
	wg.Wait()
	close(keys)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent distribution error = %v, want nil", err)
		}
	}
	seen := make(map[int]bool)
	maxKey := 0
	for key := range keys {
		if seen[key] {
			t.Fatalf("key number %d was issued twice", key)
		}
		seen[key] = true
		if key > maxKey {
			maxKey = key
		}
	}
	if len(seen) != workers || maxKey != workers+1 {
		t.Fatalf("unique keys/max = %d/%d, want %d/%d", len(seen), maxKey, workers, workers+1)
	}
	ca, _ := a.LookupCA("ca-1")
	if ca.Keys != workers+1 || ca.ActiveKey != workers+1 {
		t.Fatalf("association = %+v, want %d keys with active key %d", ca, workers+1, workers+1)
	}
	if stats := a.Stats(); stats.Distributions != workers {
		t.Fatalf("distributions = %d, want %d", stats.Distributions, workers)
	}
}

func TestConcurrentReceiveAcceptsOneFramePerSequence(t *testing.T) {
	a := newMacsec(4, 2)
	createCA(t, a, "ca-1")
	addMacsecPeer(t, a, "ca-1", "peer-1", 10, "00aa")
	electServer(t, a, "ca-1")
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- a.Receive("ca-1", 1, 1)
		}()
	}
	wg.Wait()
	close(errs)
	accepted := 0
	replayed := 0
	for err := range errs {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, impl.ErrReplay):
			replayed++
		default:
			t.Fatalf("unexpected receive error = %v", err)
		}
	}
	if accepted != 1 || replayed != workers-1 {
		t.Fatalf("accepted/replayed = %d/%d, want 1/%d", accepted, replayed, workers-1)
	}
	if stats := a.Stats(); stats.Received != 1 || stats.Replays != workers-1 {
		t.Fatalf("stats = %+v, want one received frame and %d replays", stats, workers-1)
	}
}
