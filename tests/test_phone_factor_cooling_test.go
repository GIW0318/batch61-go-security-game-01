package task

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-18"
)

var phoneNow = time.Date(2026, 8, 12, 10, 0, 0, 0, time.UTC)

const phoneCooling = 30 * time.Minute

func newPhone(maxCodes int) *impl.PhoneFactorCooling {
	p := impl.NewPhoneFactorCooling(impl.PhoneFactorConfig{CoolingPeriod: phoneCooling, MaxActiveCodes: maxCodes})
	p.SetNow(phoneNow)
	return p
}

func mustSession(t *testing.T, p *impl.PhoneFactorCooling, userID, sessionID string) {
	t.Helper()
	if err := p.RegisterSession(userID, sessionID); err != nil {
		t.Fatalf("RegisterSession(%q, %q) failed: %v", userID, sessionID, err)
	}
}

func mustBind(t *testing.T, p *impl.PhoneFactorCooling, userID, sessionID, phone string, confirmed, trusted bool) impl.PhoneBinding {
	t.Helper()
	binding, err := p.Bind(userID, sessionID, phone, confirmed, trusted)
	if err != nil {
		t.Fatalf("Bind(%q, %q, %q) failed: %v", userID, sessionID, phone, err)
	}
	return binding
}

func TestRegisterSessionValidatesAndRejectsDuplicates(t *testing.T) {
	p := newPhone(4)
	if err := p.RegisterSession("", "session-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	if err := p.RegisterSession("user-1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	mustSession(t, p, "user-1", "session-1")
	if err := p.RegisterSession("user-1", "session-1"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if _, err := p.Bind("user-1", "session-missing", "+8613800000001", true, false); !errors.Is(err, impl.ErrSessionUnknown) {
		t.Fatalf("unknown session error = %v, want ErrSessionUnknown", err)
	}
	mustSession(t, p, "user-2", "session-2")
	if _, err := p.Bind("user-2", "session-1", "+8613800000001", true, false); !errors.Is(err, impl.ErrSessionMismatch) {
		t.Fatalf("foreign session error = %v, want ErrSessionMismatch", err)
	}
}

func TestBindRequiresExplicitConfirmation(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	if _, err := p.Bind("user-1", "session-1", "+8613800000001", false, false); !errors.Is(err, impl.ErrConfirmationRequired) {
		t.Fatalf("unconfirmed bind error = %v, want ErrConfirmationRequired", err)
	}
	if _, err := p.Bind("user-1", "session-1", " ", true, false); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank phone error = %v, want ErrInvalidRequest", err)
	}
}

func TestFirstBindStartsCoolingAndStoresFingerprintOnly(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	phone := "+8613800000001"
	binding := mustBind(t, p, "user-1", "session-1", phone, true, true)
	if binding.Generation != 1 || !binding.Active || !binding.Trusted {
		t.Fatalf("first binding = %+v, want active generation 1 and trusted", binding)
	}
	if binding.Fingerprint == "" || binding.Fingerprint == phone {
		t.Fatalf("fingerprint = %q, want an irreversible value distinct from the number", binding.Fingerprint)
	}
	if !binding.BoundAt.Equal(phoneNow) {
		t.Fatalf("bound at = %v, want %v", binding.BoundAt, phoneNow)
	}
	if !binding.CoolingUntil.Equal(phoneNow.Add(phoneCooling)) {
		t.Fatalf("cooling until = %v, want %v", binding.CoolingUntil, phoneNow.Add(phoneCooling))
	}
	stored, ok := p.Lookup("user-1")
	if !ok || stored.Fingerprint != binding.Fingerprint || stored.Generation != 1 {
		t.Fatalf("Lookup = %+v/%v, want the stored first generation", stored, ok)
	}
}

func TestIssueCodeRejectedDuringCooling(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	if _, err := p.IssueCode("user-1", "+8613800000001"); !errors.Is(err, impl.ErrCooling) {
		t.Fatalf("issue during cooling error = %v, want ErrCooling", err)
	}
	if _, err := p.VerifyCode("user-1", "+8613800000001", "otp-1"); !errors.Is(err, impl.ErrCooling) {
		t.Fatalf("verify during cooling error = %v, want ErrCooling", err)
	}
	verdict, err := p.AuthenticateWithPhone("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("AuthenticateWithPhone failed: %v", err)
	}
	if verdict.Usable || verdict.Reason != impl.ReasonCooling {
		t.Fatalf("cooling verdict = %+v, want cooling rejection", verdict)
	}
}

func TestIssueAndVerifyCodeAfterCooling(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	binding := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	p.SetNow(binding.CoolingUntil)
	code, err := p.IssueCode("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("IssueCode after cooling failed: %v", err)
	}
	if code == "" {
		t.Fatal("IssueCode returned an empty code")
	}
	verdict, err := p.VerifyCode("user-1", "+8613800000001", code)
	if err != nil {
		t.Fatalf("VerifyCode failed: %v", err)
	}
	if !verdict.Usable || verdict.Reason != impl.ReasonUsable || verdict.Generation != 1 {
		t.Fatalf("verified verdict = %+v, want usable generation 1", verdict)
	}
	stats := p.Stats()
	if stats.CodesIssued != 1 || stats.CodesVerified != 1 {
		t.Fatalf("code stats = %+v, want one issued and one verified", stats)
	}
}

func TestVerifyCodeRejectsWrongAndReusedCode(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	binding := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	p.SetNow(binding.CoolingUntil)
	code, err := p.IssueCode("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("IssueCode failed: %v", err)
	}
	if _, err := p.VerifyCode("user-1", "+8613800000001", "wrong-code"); !errors.Is(err, impl.ErrCodeMismatch) {
		t.Fatalf("wrong code error = %v, want ErrCodeMismatch", err)
	}
	if _, err := p.VerifyCode("user-1", "+8613800000001", code); err != nil {
		t.Fatalf("first valid verification failed: %v", err)
	}
	if _, err := p.VerifyCode("user-1", "+8613800000001", code); !errors.Is(err, impl.ErrCodeUsed) {
		t.Fatalf("second verification error = %v, want ErrCodeUsed", err)
	}
}

func TestAuthenticateWithPhoneAtCoolingBoundary(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	binding := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	p.SetNow(binding.CoolingUntil.Add(-time.Second))
	early, err := p.AuthenticateWithPhone("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("early authentication failed: %v", err)
	}
	if early.Usable || early.Reason != impl.ReasonCooling {
		t.Fatalf("early verdict = %+v, want cooling rejection", early)
	}
	p.SetNow(binding.CoolingUntil)
	boundary, err := p.AuthenticateWithPhone("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("boundary authentication failed: %v", err)
	}
	if !boundary.Usable || boundary.Reason != impl.ReasonUsable || boundary.Generation != 1 {
		t.Fatalf("boundary verdict = %+v, want usable generation 1", boundary)
	}
}

func TestRebindAdvancesGenerationAndRetiresOldNumber(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	first := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	p.SetNow(first.CoolingUntil.Add(10 * time.Minute))
	second := mustBind(t, p, "user-1", "session-1", "+8613800000002", true, true)
	if second.Generation != 2 || !second.Active || !second.Trusted {
		t.Fatalf("second binding = %+v, want active generation 2 and trusted", second)
	}
	if !second.CoolingUntil.Equal(phoneNow.Add(phoneCooling).Add(10 * time.Minute).Add(phoneCooling)) {
		t.Fatalf("rebind cooling until = %v, want a fresh cooling window", second.CoolingUntil)
	}
	if _, err := p.AuthenticateWithPhone("user-1", "+8613800000001"); !errors.Is(err, impl.ErrBindingUnknown) {
		t.Fatalf("old number error = %v, want ErrBindingUnknown", err)
	}
	verdict, err := p.AuthenticateWithPhone("user-1", "+8613800000002")
	if err != nil {
		t.Fatalf("new number authentication failed: %v", err)
	}
	if verdict.Usable || verdict.Reason != impl.ReasonCooling {
		t.Fatalf("new number verdict = %+v, want cooling", verdict)
	}
	if stats := p.Stats(); stats.Rebinds != 1 || stats.Bindings != 2 {
		t.Fatalf("rebind stats = %+v, want one rebind and two binding records", stats)
	}
}

func TestRemoveBindingDeactivatesBinding(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	if err := p.RemoveBinding("user-1"); err != nil {
		t.Fatalf("RemoveBinding failed: %v", err)
	}
	stored, ok := p.Lookup("user-1")
	if !ok || stored.Active || stored.Generation != 1 {
		t.Fatalf("binding after removal = %+v/%v, want inactive generation 1", stored, ok)
	}
	if _, err := p.AuthenticateWithPhone("user-1", "+8613800000001"); !errors.Is(err, impl.ErrUserUnbound) {
		t.Fatalf("authentication after removal error = %v, want ErrUserUnbound", err)
	}
	if _, err := p.IssueCode("user-1", "+8613800000001"); !errors.Is(err, impl.ErrUserUnbound) {
		t.Fatalf("issue after removal error = %v, want ErrUserUnbound", err)
	}
	if err := p.RemoveBinding("user-2"); !errors.Is(err, impl.ErrUserUnbound) {
		t.Fatalf("remove unknown user error = %v, want ErrUserUnbound", err)
	}
}

func TestTrustedAffectsPriorityAfterCooling(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	mustSession(t, p, "user-2", "session-2")
	first := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, true)
	mustBind(t, p, "user-2", "session-2", "+8613800000002", true, false)
	p.SetNow(first.CoolingUntil)
	recovery, err := p.RequestRecovery("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("RequestRecovery after cooling failed: %v", err)
	}
	if !recovery.Usable || recovery.Reason != impl.ReasonUsable {
		t.Fatalf("recovery verdict = %+v, want usable", recovery)
	}
	if priority := p.RecoveryPriority("user-1"); priority != 2 {
		t.Fatalf("trusted priority = %d, want 2", priority)
	}
	if priority := p.RecoveryPriority("user-2"); priority != 1 {
		t.Fatalf("untrusted priority = %d, want 1", priority)
	}
	if priority := p.RecoveryPriority("user-missing"); priority != 0 {
		t.Fatalf("unknown priority = %d, want 0", priority)
	}
}

func TestStatsCountsCoolingAndVerifications(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	mustSession(t, p, "user-2", "session-2")
	first := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	mustBind(t, p, "user-2", "session-2", "+8613800000002", true, false)
	stats := p.Stats()
	if stats.Users != 2 || stats.Bindings != 2 || stats.Active != 2 || stats.Cooling != 2 {
		t.Fatalf("cooling stats = %+v, want two active cooling bindings", stats)
	}
	p.SetNow(first.CoolingUntil)
	code, err := p.IssueCode("user-1", "+8613800000001")
	if err != nil {
		t.Fatalf("IssueCode failed: %v", err)
	}
	if _, err := p.VerifyCode("user-1", "+8613800000001", code); err != nil {
		t.Fatalf("VerifyCode failed: %v", err)
	}
	if _, err := p.Bind("user-2", "session-2", "+8613800000003", true, false); err != nil {
		t.Fatalf("rebind failed: %v", err)
	}
	stats = p.Stats()
	if stats.Users != 2 || stats.Bindings != 3 || stats.Active != 2 || stats.Cooling != 1 {
		t.Fatalf("final stats = %+v, want two users, three records, two active and one cooling", stats)
	}
	if stats.Rebinds != 1 || stats.CodesIssued != 1 || stats.CodesVerified != 1 {
		t.Fatalf("counter stats = %+v, want one rebind and one verified code", stats)
	}
}

func TestSnapshotRestorePreservesGenerationAndDeadlines(t *testing.T) {
	cfg := impl.PhoneFactorConfig{CoolingPeriod: phoneCooling, MaxActiveCodes: 4}
	p := impl.NewPhoneFactorCooling(cfg)
	p.SetNow(phoneNow)
	mustSession(t, p, "user-1", "session-1")
	binding := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, true)
	p.SetNow(phoneNow.Add(10 * time.Minute))
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewPhoneFactorCooling(cfg)
	restored.SetNow(phoneNow.Add(20 * time.Minute))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	kept, ok := restored.Lookup("user-1")
	if !ok || kept.Generation != 1 || kept.Fingerprint != binding.Fingerprint || !kept.CoolingUntil.Equal(binding.CoolingUntil) {
		t.Fatalf("restored binding = %+v/%v, want generation 1 with the absolute deadline %v", kept, ok, binding.CoolingUntil)
	}
	if verdict, err := restored.AuthenticateWithPhone("user-1", "+8613800000001"); err != nil || verdict.Usable {
		t.Fatalf("restored cooling verdict = %+v/%v, want cooling", verdict, err)
	}
	restored.SetNow(binding.CoolingUntil)
	if verdict, err := restored.AuthenticateWithPhone("user-1", "+8613800000001"); err != nil || !verdict.Usable {
		t.Fatalf("restored boundary verdict = %+v/%v, want usable", verdict, err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	if err := p.Restore([]byte("not-a-phone-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	stored, ok := p.Lookup("user-1")
	if !ok || stored.Generation != 1 || !stored.Active {
		t.Fatalf("binding after rejected restore = %+v/%v, want the original binding", stored, ok)
	}
}

func TestConfigAndClockRecordBindingTime(t *testing.T) {
	cfg := impl.PhoneFactorConfig{CoolingPeriod: 45 * time.Minute, MaxActiveCodes: 2}
	p := impl.NewPhoneFactorCooling(cfg)
	if p.Config() != cfg {
		t.Fatalf("Config = %+v, want %+v", p.Config(), cfg)
	}
	p.SetNow(phoneNow)
	mustSession(t, p, "user-1", "session-1")
	first := mustBind(t, p, "user-1", "session-1", "+8613800000001", true, false)
	if !first.BoundAt.Equal(phoneNow) {
		t.Fatalf("first bound at = %v, want %v", first.BoundAt, phoneNow)
	}
	later := phoneNow.Add(time.Hour)
	p.SetNow(later)
	second := mustBind(t, p, "user-1", "session-1", "+8613800000002", true, false)
	if !second.BoundAt.Equal(later) {
		t.Fatalf("second bound at = %v, want %v", second.BoundAt, later)
	}
}

func TestConcurrentBindsAdvanceGenerationsAtomically(t *testing.T) {
	p := newPhone(4)
	mustSession(t, p, "user-1", "session-1")
	const workers = 12
	var wg sync.WaitGroup
	generations := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			binding, err := p.Bind("user-1", "session-1", fmt.Sprintf("+861380000%03d", i), true, false)
			if err != nil {
				errs <- err
				return
			}
			generations <- binding.Generation
		}()
	}
	wg.Wait()
	close(generations)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent bind error = %v, want nil", err)
	}
	seen := make(map[int]bool)
	for generation := range generations {
		seen[generation] = true
	}
	for generation := 1; generation <= workers; generation++ {
		if !seen[generation] {
			t.Fatalf("generation %d missing from %v", generation, seen)
		}
	}
	stored, ok := p.Lookup("user-1")
	if !ok || stored.Generation != workers || !stored.Active {
		t.Fatalf("binding after concurrent rebinds = %+v/%v, want active generation %d", stored, ok, workers)
	}
	stats := p.Stats()
	if stats.Bindings != workers || stats.Rebinds != workers-1 || stats.Users != 1 || stats.Active != 1 {
		t.Fatalf("stats after concurrent rebinds = %+v, want %d records and one active", stats, workers)
	}
}
