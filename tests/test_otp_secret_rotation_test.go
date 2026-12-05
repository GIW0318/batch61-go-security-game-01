package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-10"
)

var otpNow = time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)

const otpOverlap = 2 * time.Minute

func newRotation(t *testing.T) *impl.OtpSecretRotation {
	t.Helper()
	r, err := impl.NewOtpSecretRotation(impl.OtpConfig{Overlap: otpOverlap})
	if err != nil {
		t.Fatalf("NewOtpSecretRotation failed: %v", err)
	}
	r.SetNow(otpNow)
	return r
}

func otpSecret(id string, generation int, codes map[int]string) impl.OtpSecret {
	return impl.OtpSecret{SecretID: id, Generation: generation, Codes: codes}
}

func registerRotation(t *testing.T, r *impl.OtpSecretRotation, user string, secret impl.OtpSecret) impl.RotationState {
	t.Helper()
	state, err := r.Register(user, secret)
	if err != nil {
		t.Fatalf("Register(%q) failed: %v", user, err)
	}
	return state
}

func TestNewValidatesOverlap(t *testing.T) {
	if _, err := impl.NewOtpSecretRotation(impl.OtpConfig{Overlap: 0}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero overlap error = %v, want ErrInvalidRequest", err)
	}
	if _, err := impl.NewOtpSecretRotation(impl.OtpConfig{Overlap: -time.Second}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative overlap error = %v, want ErrInvalidRequest", err)
	}
	r := newRotation(t)
	if r.Config().Overlap != otpOverlap {
		t.Fatalf("Config = %+v, want overlap %v", r.Config(), otpOverlap)
	}
}

func TestRegisterCreatesSingleGeneration(t *testing.T) {
	r := newRotation(t)
	state := registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	if state.Phase != impl.PhaseSingle || state.CurrentGeneration != 1 || state.CurrentSecretID != "secret-1" {
		t.Fatalf("state = %+v, want a single generation-1 secret", state)
	}
	if state.PendingSecretID != "" || !state.OverlapDeadline.IsZero() {
		t.Fatalf("state = %+v, want no pending secret and no deadline", state)
	}
	if _, err := r.Register("user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"})); !errors.Is(err, impl.ErrUserExists) {
		t.Fatalf("duplicate registration error = %v, want ErrUserExists", err)
	}
	if _, err := r.Register(" ", otpSecret("secret-1", 1, map[int]string{0: "111111"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank user error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Register("user-2", otpSecret(" ", 1, map[int]string{0: "111111"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank secret id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Register("user-2", otpSecret("secret", 0, map[int]string{0: "111111"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero generation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Register("user-2", otpSecret("secret", 1, map[int]string{})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty code table error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Register("user-2", otpSecret("secret", 1, map[int]string{-1: "111111"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative step error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Register("user-2", otpSecret("secret", 1, map[int]string{0: " "})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank code error = %v, want ErrInvalidRequest", err)
	}
	if stats := r.Stats(); stats.Users != 1 {
		t.Fatalf("users = %d, want 1", stats.Users)
	}
}

func TestAuthenticateUsesCurrentSecret(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	result, err := r.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if !result.Accepted || result.UsedGeneration != 1 || result.Code != "111111" {
		t.Fatalf("result = %+v, want an accepted generation-1 code", result)
	}
	mismatch, err := r.Authenticate("user-1", "999999", 1)
	if err != nil {
		t.Fatalf("Authenticate mismatch failed: %v", err)
	}
	if mismatch.Accepted || mismatch.Reason != impl.ReasonCodeMismatch {
		t.Fatalf("mismatch result = %+v, want rejection with %q", mismatch, impl.ReasonCodeMismatch)
	}
	if _, err := r.Authenticate("user-ghost", "111111", 0); !errors.Is(err, impl.ErrUserNotFound) {
		t.Fatalf("unknown user error = %v, want ErrUserNotFound", err)
	}
}

func TestBeginRotationKeepsOldSecretValid(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	state, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "333333", 1: "444444"}))
	if err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	if state.Phase != impl.PhaseOverlap || state.CurrentGeneration != 1 || state.CurrentSecretID != "secret-1" {
		t.Fatalf("state = %+v, want an overlap on generation 1", state)
	}
	if state.PendingSecretID != "secret-2" || !state.OverlapDeadline.Equal(otpNow.Add(otpOverlap)) {
		t.Fatalf("state = %+v, want pending secret-2 and a deadline two minutes out", state)
	}
	old, err := r.Authenticate("user-1", "222222", 1)
	if err != nil {
		t.Fatalf("old Authenticate failed: %v", err)
	}
	if !old.Accepted || old.UsedGeneration != 1 {
		t.Fatalf("old result = %+v, want an accepted generation-1 code", old)
	}
	pending, err := r.Authenticate("user-1", "333333", 0)
	if err != nil {
		t.Fatalf("pending Authenticate failed: %v", err)
	}
	if !pending.Accepted || pending.UsedGeneration != 2 {
		t.Fatalf("pending result = %+v, want an accepted generation-2 code", pending)
	}
}

func TestBeginRotationValidation(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-1", 1, map[int]string{0: "222222"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("same generation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.BeginRotation("user-1", otpSecret("secret-3", 3, map[int]string{0: "222222"})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("skipped generation error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: " "})); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid pending table error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "222222"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	if _, err := r.BeginRotation("user-1", otpSecret("secret-3", 3, map[int]string{0: "333333"})); !errors.Is(err, impl.ErrRotationInProgress) {
		t.Fatalf("second rotation error = %v, want ErrRotationInProgress", err)
	}
	if _, err := r.BeginRotation("user-ghost", otpSecret("secret-2", 2, map[int]string{0: "222222"})); !errors.Is(err, impl.ErrUserNotFound) {
		t.Fatalf("unknown user rotation error = %v, want ErrUserNotFound", err)
	}
}

func TestConfirmPromotesPendingSecret(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "222222"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	state, err := r.Confirm("user-1")
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	if state.Phase != impl.PhaseConfirmed || state.CurrentGeneration != 2 || state.CurrentSecretID != "secret-2" {
		t.Fatalf("state = %+v, want a confirmed generation-2 secret", state)
	}
	old, err := r.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("old Authenticate failed: %v", err)
	}
	if old.Accepted {
		t.Fatalf("old result = %+v, want the retired code to be rejected", old)
	}
	if old.Reason != impl.ReasonCodeMismatch {
		t.Fatalf("old rejection reason = %q, want %q", old.Reason, impl.ReasonCodeMismatch)
	}
	fresh, err := r.Authenticate("user-1", "222222", 0)
	if err != nil {
		t.Fatalf("new Authenticate failed: %v", err)
	}
	if !fresh.Accepted || fresh.UsedGeneration != 2 {
		t.Fatalf("new result = %+v, want an accepted generation-2 code", fresh)
	}
	if stats := r.Stats(); stats.Confirmed != 1 {
		t.Fatalf("confirmed count = %d, want 1", stats.Confirmed)
	}
}

func TestRollbackKeepsOldSecretValid(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "333333"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	if _, err := r.Rollback("user-1"); err != nil {
		t.Fatalf("Rollback failed: %v", err)
	}
	old, err := r.Authenticate("user-1", "222222", 1)
	if err != nil {
		t.Fatalf("old Authenticate failed: %v", err)
	}
	if !old.Accepted || old.UsedGeneration != 1 {
		t.Fatalf("old result = %+v, want an accepted generation-1 code", old)
	}
	if stats := r.Stats(); stats.RolledBack != 1 {
		t.Fatalf("rollback count = %d, want 1", stats.RolledBack)
	}
}

func TestDeadlineTriggersAutomaticRollback(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "333333"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	r.SetNow(otpNow.Add(otpOverlap))
	old, err := r.Authenticate("user-1", "222222", 1)
	if err != nil {
		t.Fatalf("Authenticate at deadline failed: %v", err)
	}
	if !old.Accepted || old.UsedGeneration != 1 {
		t.Fatalf("result at deadline = %+v, want the generation-1 code accepted", old)
	}
	if stats := r.Stats(); stats.RolledBack != 1 {
		t.Fatalf("rollback count = %d, want 1", stats.RolledBack)
	}
}

func TestAuthenticateRejectsReusedCodeWithinSecret(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	first, err := r.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("first Authenticate failed: %v", err)
	}
	if !first.Accepted {
		t.Fatalf("first result = %+v, want an accepted code", first)
	}
	second, err := r.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("second Authenticate failed: %v", err)
	}
	if second.Accepted || second.Reason != impl.ReasonCodeReused {
		t.Fatalf("second result = %+v, want rejection with %q", second, impl.ReasonCodeReused)
	}
	stats := r.Stats()
	if stats.Accepted != 1 || stats.Rejected != 1 || stats.UsedCodes != 1 {
		t.Fatalf("stats = %+v, want one accepted, one rejected and one used code", stats)
	}
}

func TestAuthenticateRejectsInvalidInput(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	if _, err := r.Authenticate("user-1", " ", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank code error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Authenticate("user-1", "111111", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative step error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Authenticate("user-ghost", "111111", 0); !errors.Is(err, impl.ErrUserNotFound) {
		t.Fatalf("unknown user error = %v, want ErrUserNotFound", err)
	}
}

func TestConfirmAfterDeadlineFailsAndRollsBack(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "333333"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	r.SetNow(otpNow.Add(otpOverlap))
	if _, err := r.Confirm("user-1"); !errors.Is(err, impl.ErrOverlapExpired) {
		t.Fatalf("confirm at deadline error = %v, want ErrOverlapExpired", err)
	}
	old, err := r.Authenticate("user-1", "222222", 1)
	if err != nil {
		t.Fatalf("old Authenticate failed: %v", err)
	}
	if !old.Accepted || old.UsedGeneration != 1 {
		t.Fatalf("old result = %+v, want the generation-1 code accepted", old)
	}
	if stats := r.Stats(); stats.RolledBack != 1 {
		t.Fatalf("rollback count = %d, want 1", stats.RolledBack)
	}
}

func TestStateTracksRegisteredUsers(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	state, ok := r.State("user-1")
	if !ok {
		t.Fatal("State missed a registered user")
	}
	if state.Phase != impl.PhaseSingle || state.CurrentGeneration != 1 || state.UserID != "user-1" {
		t.Fatalf("state = %+v, want the single generation-1 state", state)
	}
	if _, ok := r.State("user-ghost"); ok {
		t.Fatal("State reported an unknown user as registered")
	}
}

func TestConcurrentAuthenticateAcceptsOnce(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	const workers = 16
	var wg sync.WaitGroup
	failures := make(chan error, workers)
	accepted := make(chan bool, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := r.Authenticate("user-1", "111111", 0)
			if err != nil {
				failures <- err
				return
			}
			if !result.Accepted && result.Reason != impl.ReasonCodeReused {
				failures <- impl.ErrInvalidRequest
				return
			}
			accepted <- result.Accepted
		}()
	}
	wg.Wait()
	close(failures)
	close(accepted)
	for err := range failures {
		t.Fatalf("concurrent authentication failed: %v", err)
	}
	okCount := 0
	for result := range accepted {
		if result {
			okCount++
		}
	}
	if okCount != 1 {
		t.Fatalf("accepted authentications = %d, want exactly 1", okCount)
	}
	stats := r.Stats()
	if stats.Accepted != 1 || stats.Rejected != workers-1 || stats.UsedCodes != 1 {
		t.Fatalf("stats = %+v, want one accepted and %d rejected", stats, workers-1)
	}
}

func TestSnapshotRestorePreservesRotation(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111", 1: "222222"}))
	if _, err := r.BeginRotation("user-1", otpSecret("secret-2", 2, map[int]string{0: "333333", 1: "444444"})); err != nil {
		t.Fatalf("BeginRotation failed: %v", err)
	}
	if _, err := r.Authenticate("user-1", "111111", 0); err != nil {
		t.Fatalf("Authenticate before snapshot failed: %v", err)
	}
	before := r.Stats()
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored, err := impl.NewOtpSecretRotation(impl.OtpConfig{Overlap: time.Minute})
	if err != nil {
		t.Fatalf("NewOtpSecretRotation failed: %v", err)
	}
	restored.SetNow(otpNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().Overlap != otpOverlap {
		t.Fatalf("restored overlap = %v, want %v", restored.Config().Overlap, otpOverlap)
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	state, ok := restored.State("user-1")
	if !ok || state.Phase != impl.PhaseOverlap || state.PendingSecretID != "secret-2" {
		t.Fatalf("restored state = %+v/%v, want the overlap state", state, ok)
	}
	if !state.OverlapDeadline.Equal(otpNow.Add(otpOverlap)) {
		t.Fatalf("restored deadline = %v, want %v", state.OverlapDeadline, otpNow.Add(otpOverlap))
	}
	reuse, err := restored.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("reuse Authenticate failed: %v", err)
	}
	if reuse.Accepted || reuse.Reason != impl.ReasonCodeReused {
		t.Fatalf("reuse result = %+v, want rejection with %q", reuse, impl.ReasonCodeReused)
	}
	old, err := restored.Authenticate("user-1", "222222", 1)
	if err != nil {
		t.Fatalf("old Authenticate failed: %v", err)
	}
	if !old.Accepted || old.UsedGeneration != 1 {
		t.Fatalf("old result = %+v, want an accepted generation-1 code", old)
	}
	pending, err := restored.Authenticate("user-1", "333333", 0)
	if err != nil {
		t.Fatalf("pending Authenticate failed: %v", err)
	}
	if !pending.Accepted || pending.UsedGeneration != 2 {
		t.Fatalf("pending result = %+v, want an accepted generation-2 code", pending)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newRotation(t)
	registerRotation(t, r, "user-1", otpSecret("secret-1", 1, map[int]string{0: "111111"}))
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore([]byte("not-an-otp-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	result, err := r.Authenticate("user-1", "111111", 0)
	if err != nil {
		t.Fatalf("Authenticate after bad restore failed: %v", err)
	}
	if !result.Accepted || result.UsedGeneration != 1 {
		t.Fatalf("result after bad restore = %+v, want the generation-1 code accepted", result)
	}
}
