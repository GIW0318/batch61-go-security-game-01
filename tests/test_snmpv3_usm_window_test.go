package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-safety-net-02"
)

func newUsmEngine(window uint32, maxUsers int) *impl.Snmpv3UsmWindow {
	return impl.NewSnmpv3UsmWindow(impl.UsmConfig{TimeWindow: window, MaxUsers: maxUsers})
}

func usmUser(name string) impl.UsmUser {
	return impl.UsmUser{
		UserName:     name,
		AuthProtocol: "SHA256",
		PrivProtocol: "AES128",
	}
}

func mustStartEngine(t *testing.T, w *impl.Snmpv3UsmWindow, engineID string, boots int) {
	t.Helper()
	if err := w.StartEngine(engineID, boots); err != nil {
		t.Fatalf("StartEngine(%q, %d) failed: %v", engineID, boots, err)
	}
}

func mustAddUsmUser(t *testing.T, w *impl.Snmpv3UsmWindow, user impl.UsmUser) {
	t.Helper()
	if err := w.AddUser(user); err != nil {
		t.Fatalf("AddUser(%q) failed: %v", user.UserName, err)
	}
}

func mustAdvanceEngine(t *testing.T, w *impl.Snmpv3UsmWindow, seconds uint32) uint32 {
	t.Helper()
	now, err := w.Advance(seconds)
	if err != nil {
		t.Fatalf("Advance(%d) failed: %v", seconds, err)
	}
	return now
}

func usmRequest(engineID string, boots int, at uint32, name string) impl.UsmRequest {
	return impl.UsmRequest{
		EngineID:     engineID,
		Boots:        boots,
		Time:         at,
		UserName:     name,
		AuthProtocol: "SHA256",
		PrivProtocol: "AES128",
	}
}

func TestStartEngineValidatesAndSetsIdentity(t *testing.T) {
	w := newUsmEngine(5, 4)
	if err := w.StartEngine(" ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank engine error = %v, want ErrInvalidRequest", err)
	}
	if err := w.StartEngine("engine-a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero boots error = %v, want ErrInvalidRequest", err)
	}
	mustStartEngine(t, w, "engine-a", 3)
	engine := w.Engine()
	if engine.EngineID != "engine-a" || engine.Boots != 3 || engine.EngineTime != 0 || engine.Users != 0 {
		t.Fatalf("engine = %+v, want engine-a boots 3 time 0", engine)
	}
}

func TestStartEngineBootTransitions(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	if got := mustAdvanceEngine(t, w, 10); got != 10 {
		t.Fatalf("engine time = %d, want 10", got)
	}
	if err := w.StartEngine("engine-a", 1); err != nil {
		t.Fatalf("idempotent start failed: %v", err)
	}
	if got := w.Engine().EngineTime; got != 10 {
		t.Fatalf("engine time after idempotent start = %d, want 10", got)
	}
	if err := w.StartEngine("engine-a", 2); err != nil {
		t.Fatalf("next boot start failed: %v", err)
	}
	engine := w.Engine()
	if engine.Boots != 2 || engine.EngineTime != 0 {
		t.Fatalf("engine after boot 2 = %+v, want boots 2 and time 0", engine)
	}
	if err := w.StartEngine("engine-a", 1); !errors.Is(err, impl.ErrBootsRollback) {
		t.Fatalf("lower boots error = %v, want ErrBootsRollback", err)
	}
}

func TestAdvanceRequiresEngine(t *testing.T) {
	w := newUsmEngine(5, 4)
	if _, err := w.Advance(1); !errors.Is(err, impl.ErrEngineNotReady) {
		t.Fatalf("advance before start error = %v, want ErrEngineNotReady", err)
	}
	mustStartEngine(t, w, "engine-a", 1)
	if got := mustAdvanceEngine(t, w, 5); got != 5 {
		t.Fatalf("engine time = %d, want 5", got)
	}
	if got := mustAdvanceEngine(t, w, 0); got != 5 {
		t.Fatalf("engine time after zero advance = %d, want 5", got)
	}
}

func TestAddUserRequiresEngineAndValidProtocols(t *testing.T) {
	w := newUsmEngine(5, 4)
	if err := w.AddUser(usmUser("alice")); !errors.Is(err, impl.ErrEngineNotReady) {
		t.Fatalf("user before engine error = %v, want ErrEngineNotReady", err)
	}
	mustStartEngine(t, w, "engine-a", 1)
	blank := usmUser(" ")
	if err := w.AddUser(blank); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	badAuth := usmUser("alice")
	badAuth.AuthProtocol = "ROT13"
	if err := w.AddUser(badAuth); !errors.Is(err, impl.ErrUnsupportedProtocol) {
		t.Fatalf("bad auth protocol error = %v, want ErrUnsupportedProtocol", err)
	}
	badPriv := usmUser("alice")
	badPriv.PrivProtocol = "PLAINTEXT"
	if err := w.AddUser(badPriv); !errors.Is(err, impl.ErrUnsupportedProtocol) {
		t.Fatalf("bad privacy protocol error = %v, want ErrUnsupportedProtocol", err)
	}
}

func TestAddUserDuplicateAndBudget(t *testing.T) {
	w := newUsmEngine(5, 1)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	if err := w.AddUser(usmUser("alice")); !errors.Is(err, impl.ErrUserExists) {
		t.Fatalf("duplicate user error = %v, want ErrUserExists", err)
	}
	if err := w.AddUser(usmUser("bob")); !errors.Is(err, impl.ErrUserBudget) {
		t.Fatalf("over-budget user error = %v, want ErrUserBudget", err)
	}
	if err := w.RemoveUser("alice"); err != nil {
		t.Fatalf("RemoveUser failed: %v", err)
	}
	mustAddUsmUser(t, w, usmUser("bob"))
	if stats := w.Stats(); stats.Users != 1 {
		t.Fatalf("users = %d, want 1", stats.Users)
	}
}

func TestUserLifecycle(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 2)
	mustAddUsmUser(t, w, usmUser("alice"))
	user, ok := w.LookupUser("alice")
	if !ok || user.UserName != "alice" || user.EngineID != "engine-a" || user.AuthProtocol != "SHA256" || user.PrivProtocol != "AES128" {
		t.Fatalf("LookupUser = %+v/%v, want alice bound to engine-a", user, ok)
	}
	if err := w.RemoveUser("alice"); err != nil {
		t.Fatalf("RemoveUser failed: %v", err)
	}
	if _, ok := w.LookupUser("alice"); ok {
		t.Fatal("removed user is still present")
	}
	if err := w.RemoveUser("alice"); !errors.Is(err, impl.ErrUserNotFound) {
		t.Fatalf("second remove error = %v, want ErrUserNotFound", err)
	}
}

func TestAuthenticateAcceptsFreshRequest(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 2)
	mustAddUsmUser(t, w, usmUser("alice"))
	mustAdvanceEngine(t, w, 10)
	result, err := w.Authenticate(usmRequest("engine-a", 2, 11, "alice"))
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if !result.Accepted || result.UserName != "alice" || result.EngineID != "engine-a" || result.Boots != 2 || result.Time != 11 {
		t.Fatalf("result = %+v, want an accepted alice request", result)
	}
	stats := w.Stats()
	if stats.Users != 1 || stats.Checks != 1 || stats.Accepted != 1 || stats.Rejected != 0 || stats.Boots != 2 || stats.EngineTime != 10 {
		t.Fatalf("stats = %+v, want one accepted check", stats)
	}
}

func TestAuthenticateRejectsUnknownUser(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	if _, err := w.Authenticate(usmRequest("engine-a", 1, 0, "ghost")); !errors.Is(err, impl.ErrUnknownUser) {
		t.Fatalf("unknown user error = %v, want ErrUnknownUser", err)
	}
	stats := w.Stats()
	if stats.Checks != 1 || stats.Rejected != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one rejected check", stats)
	}
}

func TestAuthenticateRejectsEngineMismatch(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	if _, err := w.Authenticate(usmRequest("engine-b", 1, 0, "alice")); !errors.Is(err, impl.ErrEngineMismatch) {
		t.Fatalf("engine mismatch error = %v, want ErrEngineMismatch", err)
	}
	if stats := w.Stats(); stats.Rejected != 1 {
		t.Fatalf("rejected = %d, want 1", stats.Rejected)
	}
}

func TestAuthenticateRejectsBootsMismatch(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	if _, err := w.Authenticate(usmRequest("engine-a", 2, 0, "alice")); !errors.Is(err, impl.ErrNotFresh) {
		t.Fatalf("future boots error = %v, want ErrNotFresh", err)
	}
	if _, err := w.Authenticate(usmRequest("engine-a", 0, 0, "alice")); !errors.Is(err, impl.ErrNotFresh) {
		t.Fatalf("zero boots error = %v, want ErrNotFresh", err)
	}
}

func TestAuthenticateRejectsOutsideWindow(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	mustAdvanceEngine(t, w, 10)
	if _, err := w.Authenticate(usmRequest("engine-a", 1, 16, "alice")); !errors.Is(err, impl.ErrNotInWindow) {
		t.Fatalf("future time error = %v, want ErrNotInWindow", err)
	}
	if _, err := w.Authenticate(usmRequest("engine-a", 1, 4, "alice")); !errors.Is(err, impl.ErrNotInWindow) {
		t.Fatalf("past time error = %v, want ErrNotInWindow", err)
	}
	if _, err := w.Authenticate(usmRequest("engine-a", 1, 14, "alice")); err != nil {
		t.Fatalf("in-window request failed: %v", err)
	}
}

func TestAuthenticateRejectsParameterMismatch(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	wrongAuth := usmRequest("engine-a", 1, 0, "alice")
	wrongAuth.AuthProtocol = "MD5"
	if _, err := w.Authenticate(wrongAuth); !errors.Is(err, impl.ErrAuthParamMismatch) {
		t.Fatalf("auth parameter error = %v, want ErrAuthParamMismatch", err)
	}
	wrongPriv := usmRequest("engine-a", 1, 0, "alice")
	wrongPriv.PrivProtocol = "DES"
	if _, err := w.Authenticate(wrongPriv); !errors.Is(err, impl.ErrAuthParamMismatch) {
		t.Fatalf("privacy parameter error = %v, want ErrAuthParamMismatch", err)
	}
}

func TestAuthenticateValidationOrder(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	unknown := usmRequest("engine-b", 9, 99, "ghost")
	if _, err := w.Authenticate(unknown); !errors.Is(err, impl.ErrUnknownUser) {
		t.Fatalf("unknown user order error = %v, want ErrUnknownUser", err)
	}
	wrongEngine := usmRequest("engine-b", 9, 99, "alice")
	if _, err := w.Authenticate(wrongEngine); !errors.Is(err, impl.ErrEngineMismatch) {
		t.Fatalf("engine order error = %v, want ErrEngineMismatch", err)
	}
	wrongBoots := usmRequest("engine-a", 9, 99, "alice")
	if _, err := w.Authenticate(wrongBoots); !errors.Is(err, impl.ErrNotFresh) {
		t.Fatalf("boots order error = %v, want ErrNotFresh", err)
	}
	wrongParams := usmRequest("engine-a", 1, 99, "alice")
	wrongParams.AuthProtocol = "MD5"
	if _, err := w.Authenticate(wrongParams); !errors.Is(err, impl.ErrNotInWindow) {
		t.Fatalf("window order error = %v, want ErrNotInWindow", err)
	}
	if stats := w.Stats(); stats.Checks != 4 || stats.Rejected != 4 {
		t.Fatalf("stats = %+v, want four rejected checks", stats)
	}
}

func TestSnapshotRestorePreservesEngineAndUsers(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 2)
	mustAdvanceEngine(t, w, 7)
	mustAddUsmUser(t, w, usmUser("alice"))
	if _, err := w.Authenticate(usmRequest("engine-a", 2, 7, "alice")); err != nil {
		t.Fatalf("Authenticate before snapshot failed: %v", err)
	}
	before := w.Stats()
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newUsmEngine(5, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), w.Config())
	}
	if restored.Engine() != w.Engine() {
		t.Fatalf("restored engine = %+v, want %+v", restored.Engine(), w.Engine())
	}
	user, ok := restored.LookupUser("alice")
	if !ok || user.UserName != "alice" || user.EngineID != "engine-a" || user.AuthProtocol != "SHA256" || user.PrivProtocol != "AES128" {
		t.Fatalf("restored user = %+v/%v, want alice bound to engine-a", user, ok)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if _, err := restored.Authenticate(usmRequest("engine-a", 2, 7, "alice")); err != nil {
		t.Fatalf("Authenticate after restore failed: %v", err)
	}
}

func TestRestoreRejectsMalformedKeepingState(t *testing.T) {
	w := newUsmEngine(5, 4)
	mustStartEngine(t, w, "engine-a", 1)
	mustAddUsmUser(t, w, usmUser("alice"))
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if engine := w.Engine(); engine.EngineID != "engine-a" || engine.Boots != 1 {
		t.Fatalf("engine after bad restore = %+v, want engine-a boots 1", engine)
	}
	if _, ok := w.LookupUser("alice"); !ok {
		t.Fatal("user disappeared after a rejected restore")
	}
	if _, err := w.Authenticate(usmRequest("engine-a", 1, 0, "alice")); err != nil {
		t.Fatalf("Authenticate after rejected restore failed: %v", err)
	}
}
