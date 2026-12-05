package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-14"
)

var pivNow = time.Date(2026, 11, 21, 8, 45, 0, 0, time.UTC)

func pivConfig() impl.SlotConfig {
	return impl.SlotConfig{
		Slots: map[string]impl.SlotSpec{
			"slot-auth": {Purpose: "authentication", RequireVerification: true, MaxOperations: 100},
			"slot-sign": {Purpose: "signature", RequireVerification: true, MaxOperations: 100},
			"slot-key":  {Purpose: "key-management", RequireVerification: true, MaxOperations: 100},
		},
		MaxPINAttempts: 3,
		CacheTTL:       10 * time.Minute,
	}
}

func newPivPolicy(cfg impl.SlotConfig) *impl.PivSlotPolicy {
	p := impl.NewPivSlotPolicy(cfg)
	p.SetNow(pivNow)
	return p
}

func insertPivCard(t *testing.T, p *impl.PivSlotPolicy, cardID string) {
	t.Helper()
	if err := p.InsertCard(cardID); err != nil {
		t.Fatalf("InsertCard(%q) failed: %v", cardID, err)
	}
}

func verifyPivPIN(t *testing.T, p *impl.PivSlotPolicy) impl.PINStatus {
	t.Helper()
	status, err := p.VerifyPIN("1234")
	if err != nil {
		t.Fatalf("VerifyPIN failed: %v", err)
	}
	return status
}

func TestInsertCardValidation(t *testing.T) {
	p := newPivPolicy(pivConfig())
	if err := p.InsertCard(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank card error = %v, want ErrInvalidRequest", err)
	}
	insertPivCard(t, p, "card-1")
	if err := p.InsertCard("card-1"); !errors.Is(err, impl.ErrCardPresent) {
		t.Fatalf("duplicate insert error = %v, want ErrCardPresent", err)
	}
	stats := p.Stats()
	if !stats.CardPresent || stats.Insertions != 1 {
		t.Fatalf("stats after insert = %+v, want present card and one insertion", stats)
	}
	if err := p.RemoveCard(); err != nil {
		t.Fatalf("RemoveCard failed: %v", err)
	}
	if err := p.RemoveCard(); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("second remove error = %v, want ErrNoCard", err)
	}
	if stats := p.Stats(); stats.CardPresent {
		t.Fatalf("stats after remove = %+v, want no card", stats)
	}
}

func TestOperationsRequireCard(t *testing.T) {
	p := newPivPolicy(pivConfig())
	if _, err := p.VerifyPIN("1234"); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("verify without card error = %v, want ErrNoCard", err)
	}
	if _, err := p.Authenticate("slot-auth"); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("authenticate without card error = %v, want ErrNoCard", err)
	}
	if _, err := p.Sign("slot-sign", "digest-1"); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("sign without card error = %v, want ErrNoCard", err)
	}
	if err := p.ManageKey("slot-key", "generate"); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("key management without card error = %v, want ErrNoCard", err)
	}
	stats := p.Stats()
	if stats.Authentications != 0 || stats.Signatures != 0 || stats.KeyOperations != 0 {
		t.Fatalf("stats without card = %+v, want no operations", stats)
	}
}

func TestPINFailureAndBlock(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	for i := 0; i < 2; i++ {
		status, err := p.VerifyPIN("9999")
		if !errors.Is(err, impl.ErrPINInvalid) {
			t.Fatalf("wrong pin %d error = %v, want ErrPINInvalid", i, err)
		}
		if status.Verified || status.Blocked || status.Remaining != 2-i {
			t.Fatalf("wrong pin %d status = %+v, want %d remaining", i, status, 2-i)
		}
	}
	status, err := p.VerifyPIN("9999")
	if !errors.Is(err, impl.ErrPINBlocked) || !status.Blocked || status.Remaining != 0 {
		t.Fatalf("blocking attempt = %+v/%v, want blocked with no remaining", status, err)
	}
	if _, err := p.VerifyPIN("1234"); !errors.Is(err, impl.ErrPINBlocked) {
		t.Fatalf("correct pin after block error = %v, want ErrPINBlocked", err)
	}
	stats := p.Stats()
	if stats.PINFailures != 3 || !stats.Blocked {
		t.Fatalf("stats after block = %+v, want three failures and blocked", stats)
	}
}

func TestPINSuccessCachesVerification(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	status := verifyPivPIN(t, p)
	if !status.Verified || status.Blocked || status.Remaining != 3 {
		t.Fatalf("success status = %+v, want verified with three remaining attempts", status)
	}
	result, err := p.Authenticate("slot-auth")
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if result.Slot != "slot-auth" || result.CardID != "card-1" || result.Operations != 1 {
		t.Fatalf("auth result = %+v, want first operation on card-1", result)
	}
	if stats := p.Stats(); stats.Verifications != 1 || stats.Authentications != 1 {
		t.Fatalf("stats = %+v, want one verification and one authentication", stats)
	}
}

func TestVerificationCacheExpires(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	p.SetNow(pivNow.Add(11 * time.Minute))
	if _, err := p.Authenticate("slot-auth"); !errors.Is(err, impl.ErrNotVerified) {
		t.Fatalf("expired cache error = %v, want ErrNotVerified", err)
	}
	verifyPivPIN(t, p)
	if _, err := p.Authenticate("slot-auth"); err != nil {
		t.Fatalf("authenticate after re-verify failed: %v", err)
	}
}

func TestCrossSlotPurposeRejected(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if _, err := p.Authenticate("slot-sign"); !errors.Is(err, impl.ErrSlotPurpose) {
		t.Fatalf("authentication on signature slot error = %v, want ErrSlotPurpose", err)
	}
	if _, err := p.Sign("slot-auth", "digest-1"); !errors.Is(err, impl.ErrSlotPurpose) {
		t.Fatalf("signature on authentication slot error = %v, want ErrSlotPurpose", err)
	}
	stats := p.Stats()
	if stats.Authentications != 0 || stats.Signatures != 0 {
		t.Fatalf("stats after cross-slot attempts = %+v, want no operations", stats)
	}
}

func TestSignRequiresDigest(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if _, err := p.Sign("slot-sign", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank digest error = %v, want ErrInvalidRequest", err)
	}
	if state, err := p.SlotStatus("slot-sign"); err != nil || state.Operations != 0 {
		t.Fatalf("slot state after blank digest = %+v/%v, want zero operations", state, err)
	}
	sig, err := p.Sign("slot-sign", "digest-1")
	if err != nil {
		t.Fatalf("Sign failed: %v", err)
	}
	if sig.Value == "" || sig.Digest != "digest-1" || sig.Operations != 1 {
		t.Fatalf("signature = %+v, want digest-1 and first operation", sig)
	}
	if stats := p.Stats(); stats.Signatures != 1 {
		t.Fatalf("signature count = %d, want 1", stats.Signatures)
	}
}

func TestManageKeyUsesKeyManagementSlot(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if err := p.ManageKey("slot-key", "generate"); err != nil {
		t.Fatalf("ManageKey failed: %v", err)
	}
	if err := p.ManageKey("slot-key", "bogus"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown action error = %v, want ErrInvalidRequest", err)
	}
	if err := p.ManageKey("slot-auth", "generate"); !errors.Is(err, impl.ErrSlotPurpose) {
		t.Fatalf("key management on authentication slot error = %v, want ErrSlotPurpose", err)
	}
	if stats := p.Stats(); stats.KeyOperations != 1 {
		t.Fatalf("key operation count = %d, want 1", stats.KeyOperations)
	}
}

func TestSlotOperationBudget(t *testing.T) {
	cfg := pivConfig()
	cfg.Slots["slot-sign"] = impl.SlotSpec{Purpose: "signature", RequireVerification: true, MaxOperations: 2}
	p := newPivPolicy(cfg)
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	for i := 0; i < 2; i++ {
		if _, err := p.Sign("slot-sign", "digest-1"); err != nil {
			t.Fatalf("signature %d failed: %v", i, err)
		}
	}
	if _, err := p.Sign("slot-sign", "digest-2"); !errors.Is(err, impl.ErrSlotBudget) {
		t.Fatalf("over-budget signature error = %v, want ErrSlotBudget", err)
	}
	state, err := p.SlotStatus("slot-sign")
	if err != nil || state.Operations != 2 || state.Remaining != 0 {
		t.Fatalf("slot state = %+v/%v, want two operations and no remaining budget", state, err)
	}
	if stats := p.Stats(); stats.Signatures != 2 {
		t.Fatalf("signature count = %d, want 2", stats.Signatures)
	}
}

func TestSlotStatusReportsUsage(t *testing.T) {
	p := newPivPolicy(pivConfig())
	if _, err := p.SlotStatus("slot-missing"); !errors.Is(err, impl.ErrSlotUnknown) {
		t.Fatalf("unknown slot error = %v, want ErrSlotUnknown", err)
	}
	state, err := p.SlotStatus("slot-auth")
	if err != nil {
		t.Fatalf("SlotStatus failed: %v", err)
	}
	if state.Purpose != "authentication" || state.Operations != 0 || state.Remaining != 100 {
		t.Fatalf("initial state = %+v, want authentication with 100 remaining", state)
	}
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if _, err := p.Authenticate("slot-auth"); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	state, err = p.SlotStatus("slot-auth")
	if err != nil || state.Operations != 1 || state.Remaining != 99 {
		t.Fatalf("state after authentication = %+v/%v, want one operation and 99 remaining", state, err)
	}
}

func TestRemoveCardClearsVerificationCache(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if err := p.RemoveCard(); err != nil {
		t.Fatalf("RemoveCard failed: %v", err)
	}
	if _, err := p.Authenticate("slot-auth"); !errors.Is(err, impl.ErrNoCard) {
		t.Fatalf("authenticate after remove error = %v, want ErrNoCard", err)
	}
	insertPivCard(t, p, "card-2")
	verifyPivPIN(t, p)
	if _, err := p.Authenticate("slot-auth"); err != nil {
		t.Fatalf("authenticate after re-verify failed: %v", err)
	}
	if stats := p.Stats(); stats.Insertions != 2 || stats.Authentications != 1 {
		t.Fatalf("stats = %+v, want two insertions and one authentication", stats)
	}
}

func TestConcurrentSlotOperationsCountAtomically(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)

	const workers = 40
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := p.Authenticate("slot-auth")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent authentication error = %v", err)
		}
	}
	state, err := p.SlotStatus("slot-auth")
	if err != nil || state.Operations != workers {
		t.Fatalf("slot state = %+v/%v, want %d operations", state, err, workers)
	}
	if stats := p.Stats(); stats.Authentications != workers {
		t.Fatalf("authentication count = %d, want %d", stats.Authentications, workers)
	}
}

func TestSnapshotRestorePreservesSlotState(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if _, err := p.Sign("slot-sign", "digest-1"); err != nil {
		t.Fatalf("Sign failed: %v", err)
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPivPolicy(pivConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != p.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), p.Stats())
	}
	state, err := restored.SlotStatus("slot-sign")
	if err != nil || state.Operations != 1 {
		t.Fatalf("restored slot state = %+v/%v, want one signature", state, err)
	}
	if _, err := restored.Sign("slot-sign", "digest-2"); err != nil {
		t.Fatalf("sign after restore failed: %v", err)
	}
}

func TestSnapshotRestorePreservesBlockedPIN(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	for i := 0; i < 3; i++ {
		if _, err := p.VerifyPIN("9999"); err == nil {
			t.Fatalf("wrong pin %d unexpectedly succeeded", i)
		}
	}
	data, err := p.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newPivPolicy(pivConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.VerifyPIN("1234"); !errors.Is(err, impl.ErrPINBlocked) {
		t.Fatalf("correct pin after restore error = %v, want ErrPINBlocked", err)
	}
	if stats := restored.Stats(); !stats.Blocked {
		t.Fatalf("restored stats = %+v, want blocked card", stats)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	p := newPivPolicy(pivConfig())
	insertPivCard(t, p, "card-1")
	verifyPivPIN(t, p)
	if err := p.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := p.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, err := p.Authenticate("slot-auth"); err != nil {
		t.Fatalf("authenticate after bad restore failed: %v", err)
	}
	if stats := p.Stats(); stats.Authentications != 1 {
		t.Fatalf("authentication count = %d, want 1", stats.Authentications)
	}
}
