package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-12"
)

func newArbiter(maxUsers int, window int64) *impl.SnmpUsmArbiter {
	return impl.NewSnmpUsmArbiter(impl.UsmConfig{MaxUsersPerEngine: maxUsers, TimeWindow: window})
}

func registerEngine(t *testing.T, a *impl.SnmpUsmArbiter, engineID string) {
	t.Helper()
	if err := a.RegisterEngine(engineID); err != nil {
		t.Fatalf("RegisterEngine(%q) failed: %v", engineID, err)
	}
}

func addUser(t *testing.T, a *impl.SnmpUsmArbiter, engineID, user, secret string) int {
	t.Helper()
	generation, err := a.AddUser(engineID, user, secret)
	if err != nil {
		t.Fatalf("AddUser(%q, %q) failed: %v", engineID, user, err)
	}
	return generation
}

func userDigest(t *testing.T, a *impl.SnmpUsmArbiter, engineID, user string) string {
	t.Helper()
	digest, err := a.LocalizedDigest(engineID, user)
	if err != nil {
		t.Fatalf("LocalizedDigest(%q, %q) failed: %v", engineID, user, err)
	}
	if digest == "" {
		t.Fatalf("LocalizedDigest(%q, %q) returned an empty digest", engineID, user)
	}
	return digest
}

func TestRegisterEngineValidatesAndStartsAtOne(t *testing.T) {
	a := newArbiter(4, 5)
	if err := a.RegisterEngine(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank engine error = %v, want ErrInvalidRequest", err)
	}
	registerEngine(t, a, "engine-1")
	if err := a.RegisterEngine("engine-1"); !errors.Is(err, impl.ErrEngineExists) {
		t.Fatalf("duplicate engine error = %v, want ErrEngineExists", err)
	}
	state, ok := a.EngineState("engine-1")
	if !ok || state.Boots != 1 || state.EngineTime != 0 || state.Users != 0 {
		t.Fatalf("engine state = %+v/%v, want boots 1 and time 0", state, ok)
	}
	if stats := a.Stats(); stats.Engines != 1 || stats.Users != 0 {
		t.Fatalf("stats = %+v, want one engine and no users", stats)
	}
}

func TestAddUserValidatesAndEnforcesBound(t *testing.T) {
	a := newArbiter(2, 5)
	if _, err := a.AddUser("engine-missing", "user-1", "secret-1"); !errors.Is(err, impl.ErrEngineNotFound) {
		t.Fatalf("unknown engine error = %v, want ErrEngineNotFound", err)
	}
	registerEngine(t, a, "engine-1")
	if _, err := a.AddUser("engine-1", " ", "secret-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.AddUser("engine-1", "user-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank secret error = %v, want ErrInvalidRequest", err)
	}
	if generation := addUser(t, a, "engine-1", "user-1", "secret-1"); generation != 1 {
		t.Fatalf("initial generation = %d, want 1", generation)
	}
	if _, err := a.AddUser("engine-1", "user-1", "secret-1"); !errors.Is(err, impl.ErrUserExists) {
		t.Fatalf("duplicate user error = %v, want ErrUserExists", err)
	}
	addUser(t, a, "engine-1", "user-2", "secret-2")
	if _, err := a.AddUser("engine-1", "user-3", "secret-3"); !errors.Is(err, impl.ErrUserLimit) {
		t.Fatalf("third user error = %v, want ErrUserLimit", err)
	}
	if stats := a.Stats(); stats.Users != 2 {
		t.Fatalf("users = %d, want 2", stats.Users)
	}
}

func TestAddUserIsVisibleThroughLookup(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	user, ok := a.LookupUser("engine-1", "user-1")
	if !ok || user.Name != "user-1" || user.KeyGeneration != 1 || !user.Active {
		t.Fatalf("LookupUser = %+v/%v, want an active generation 1 user", user, ok)
	}
	if _, ok := a.LookupUser("engine-1", "user-ghost"); ok {
		t.Fatal("unknown user was reported as present")
	}
	if state, ok := a.EngineState("engine-1"); !ok || state.Users != 1 {
		t.Fatalf("engine state = %+v/%v, want one user", state, ok)
	}
}

func TestAdvanceEngineTimeValidatesAndMovesForward(t *testing.T) {
	a := newArbiter(4, 5)
	if _, err := a.AdvanceEngineTime("engine-missing", 10); !errors.Is(err, impl.ErrEngineNotFound) {
		t.Fatalf("unknown engine advance error = %v, want ErrEngineNotFound", err)
	}
	registerEngine(t, a, "engine-1")
	if _, err := a.AdvanceEngineTime("engine-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero advance error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.AdvanceEngineTime("engine-1", -3); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative advance error = %v, want ErrInvalidRequest", err)
	}
	if now, err := a.AdvanceEngineTime("engine-1", 30); err != nil || now != 30 {
		t.Fatalf("advance = %d/%v, want 30", now, err)
	}
	if now, err := a.AdvanceEngineTime("engine-1", 20); err != nil || now != 50 {
		t.Fatalf("second advance = %d/%v, want 50", now, err)
	}
	if state, _ := a.EngineState("engine-1"); state.EngineTime != 50 {
		t.Fatalf("engine time = %d, want 50", state.EngineTime)
	}
}

func TestAuthenticateAcceptsAlignedRequest(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 100); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-1")
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 100, Digest: digest}); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if stats := a.Stats(); stats.Accepted != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one acceptance", stats)
	}
}

func TestAuthenticateRejectsStaleBootCount(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 50); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-1")
	boots, err := a.RestartEngine("engine-1")
	if err != nil || boots != 2 {
		t.Fatalf("RestartEngine = %d/%v, want boots 2", boots, err)
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 0, Digest: digest}); !errors.Is(err, impl.ErrBootMismatch) {
		t.Fatalf("stale boot request error = %v, want ErrBootMismatch", err)
	}
	if stats := a.Stats(); stats.BootMismatch != 1 || stats.Accepted != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one boot mismatch and no acceptance", stats)
	}
	state, _ := a.EngineState("engine-1")
	if state.Boots != 2 || state.EngineTime != 0 {
		t.Fatalf("engine state = %+v, want boots 2 and time 0", state)
	}
}

func TestRestartEngineInvalidatesPreviousTimeWindow(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 100); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-1")
	if _, err := a.RestartEngine("engine-1"); err != nil {
		t.Fatalf("RestartEngine failed: %v", err)
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 2, EngineTime: 100, Digest: digest}); !errors.Is(err, impl.ErrTimeWindow) {
		t.Fatalf("old window request error = %v, want ErrTimeWindow", err)
	}
	if stats := a.Stats(); stats.TimeRejected != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one time rejection", stats)
	}
}

func TestAuthenticateRejectsTimeOutsideWindow(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 100); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-1")
	for _, at := range []int64{94, 106} {
		if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: at, Digest: digest}); !errors.Is(err, impl.ErrTimeWindow) {
			t.Fatalf("request at %d error = %v, want ErrTimeWindow", at, err)
		}
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 100, Digest: digest}); err != nil {
		t.Fatalf("request at the watermark failed: %v", err)
	}
	if stats := a.Stats(); stats.TimeRejected != 2 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want two time rejections and one acceptance", stats)
	}
}

func TestAuthenticateRejectsWrongDigest(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 10); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 10, Digest: "deadbeef"}); !errors.Is(err, impl.ErrUsmRejected) {
		t.Fatalf("wrong digest error = %v, want ErrUsmRejected", err)
	}
	if stats := a.Stats(); stats.Accepted != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestAuthenticateRejectsUnknownUser(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-ghost", Boots: 1, EngineTime: 0, Digest: "whatever"}); err == nil {
		t.Fatal("unknown user request was accepted")
	}
	if stats := a.Stats(); stats.Accepted != 0 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
	if _, ok := a.LookupUser("engine-1", "user-ghost"); ok {
		t.Fatal("unknown user was localized")
	}
}

func TestRotateUserKeyInvalidatesOldDigest(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 10); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	oldDigest := userDigest(t, a, "engine-1", "user-1")
	generation, err := a.RotateUserKey("engine-1", "user-1")
	if err != nil || generation != 2 {
		t.Fatalf("RotateUserKey = %d/%v, want generation 2", generation, err)
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 10, Digest: oldDigest}); !errors.Is(err, impl.ErrUsmRejected) {
		t.Fatalf("old digest error = %v, want ErrUsmRejected", err)
	}
	newDigest := userDigest(t, a, "engine-1", "user-1")
	if newDigest == oldDigest {
		t.Fatal("key rotation did not change the localized digest")
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 10, Digest: newDigest}); err != nil {
		t.Fatalf("new digest failed: %v", err)
	}
	if stats := a.Stats(); stats.KeyRotations != 1 || stats.Accepted != 1 {
		t.Fatalf("stats = %+v, want one rotation and one acceptance", stats)
	}
}

func TestConcurrentAddUserRespectsBound(t *testing.T) {
	a := newArbiter(5, 5)
	registerEngine(t, a, "engine-1")
	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := a.AddUser("engine-1", "user-"+string(rune('a'+i)), "secret")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	added := 0
	limited := 0
	for err := range errs {
		switch {
		case err == nil:
			added++
		case errors.Is(err, impl.ErrUserLimit):
			limited++
		default:
			t.Fatalf("unexpected add error = %v", err)
		}
	}
	if added != 5 || limited != 15 {
		t.Fatalf("added/limited = %d/%d, want 5/15", added, limited)
	}
	if stats := a.Stats(); stats.Users != 5 {
		t.Fatalf("users = %d, want 5", stats.Users)
	}
}

func TestConcurrentAuthenticateDistinctUsers(t *testing.T) {
	a := newArbiter(10, 5)
	registerEngine(t, a, "engine-1")
	const workers = 8
	digests := make([]string, workers)
	for i := 0; i < workers; i++ {
		user := "user-" + string(rune('a'+i))
		addUser(t, a, "engine-1", user, "secret-"+user)
		digests[i] = userDigest(t, a, "engine-1", user)
	}
	if _, err := a.AdvanceEngineTime("engine-1", 10); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			user := "user-" + string(rune('a'+i))
			errs <- a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: user, Boots: 1, EngineTime: 10, Digest: digests[i]})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent authentication error = %v, want nil", err)
		}
	}
	if stats := a.Stats(); stats.Accepted != workers || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want %d acceptances", stats, workers)
	}
}

func TestSnapshotRestorePreservesEngineAndKeys(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	addUser(t, a, "engine-1", "user-2", "secret-2")
	if _, err := a.AdvanceEngineTime("engine-1", 40); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	if _, err := a.RotateUserKey("engine-1", "user-2"); err != nil {
		t.Fatalf("RotateUserKey failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-2")
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-2", Boots: 1, EngineTime: 40, Digest: digest}); err != nil {
		t.Fatalf("Authenticate before snapshot failed: %v", err)
	}
	beforeState, _ := a.EngineState("engine-1")
	beforeStats := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(4, 5)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	state, ok := restored.EngineState("engine-1")
	if !ok || state != beforeState {
		t.Fatalf("restored engine state = %+v/%v, want %+v", state, ok, beforeState)
	}
	user, ok := restored.LookupUser("engine-1", "user-2")
	if !ok || user.KeyGeneration != 2 {
		t.Fatalf("restored user = %+v/%v, want generation 2", user, ok)
	}
	restoredDigest, err := restored.LocalizedDigest("engine-1", "user-2")
	if err != nil || restoredDigest != digest {
		t.Fatalf("restored digest = %q/%v, want %q", restoredDigest, err, digest)
	}
	if stats := restored.Stats(); stats != beforeStats {
		t.Fatalf("restored stats = %+v, want %+v", stats, beforeStats)
	}
	if err := restored.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-2", Boots: 1, EngineTime: 40, Digest: digest}); err != nil {
		t.Fatalf("authentication after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedSnapshotAndKeepsState(t *testing.T) {
	a := newArbiter(4, 5)
	registerEngine(t, a, "engine-1")
	addUser(t, a, "engine-1", "user-1", "secret-1")
	if _, err := a.AdvanceEngineTime("engine-1", 12); err != nil {
		t.Fatalf("AdvanceEngineTime failed: %v", err)
	}
	digest := userDigest(t, a, "engine-1", "user-1")
	beforeState, _ := a.EngineState("engine-1")
	beforeStats := a.Stats()
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := a.EngineState("engine-1")
	if !ok || state != beforeState {
		t.Fatalf("engine state after rejected restore = %+v/%v, want %+v", state, ok, beforeState)
	}
	if stats := a.Stats(); stats != beforeStats {
		t.Fatalf("stats after rejected restore = %+v, want %+v", stats, beforeStats)
	}
	if err := a.Authenticate(impl.UsmRequest{EngineID: "engine-1", User: "user-1", Boots: 1, EngineTime: 12, Digest: digest}); err != nil {
		t.Fatalf("authentication after rejected restore failed: %v", err)
	}
}
