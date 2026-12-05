package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-12"
)

var hybridNow = time.Date(2026, 11, 19, 10, 15, 0, 0, time.UTC)

func hybridConfig() impl.HybridConfig {
	return impl.HybridConfig{
		FrontTokenTTL: 45 * time.Minute,
		CodeTTL:       time.Hour,
		CredentialTTL: 2 * time.Hour,
	}
}

func newHybridBinder() *impl.HybridFlowBinder {
	b := impl.NewHybridFlowBinder(hybridConfig())
	b.SetNow(hybridNow)
	return b
}

func mustStartFlow(t *testing.T, b *impl.HybridFlowBinder) impl.Flow {
	t.Helper()
	flow, err := b.StartFlow("client-1", "subject-1", 30*time.Minute)
	if err != nil {
		t.Fatalf("StartFlow failed: %v", err)
	}
	return flow
}

func mustIssueFront(t *testing.T, b *impl.HybridFlowBinder, flowID, digest string) impl.FrontToken {
	t.Helper()
	token, err := b.IssueFrontToken(flowID, digest)
	if err != nil {
		t.Fatalf("IssueFrontToken(%q) failed: %v", flowID, err)
	}
	return token
}

func TestStartFlowValidatesInput(t *testing.T) {
	b := newHybridBinder()
	if _, err := b.StartFlow("", "subject-1", time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank caller error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.StartFlow("client-1", " ", time.Minute); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.StartFlow("client-1", "subject-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero lifetime error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.Flows != 0 || stats.FrontIssued != 0 {
		t.Fatalf("stats after rejected starts = %+v, want empty binder", stats)
	}
}

func TestStartFlowCreatesCodeAndPendingRecord(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	if flow.FlowID == "" || flow.Code == "" {
		t.Fatalf("flow = %+v, want non-empty flow id and code", flow)
	}
	if flow.State != "pending" {
		t.Fatalf("flow state = %q, want pending", flow.State)
	}
	if !flow.CreatedAt.Equal(hybridNow) || !flow.ExpiresAt.Equal(hybridNow.Add(30*time.Minute)) {
		t.Fatalf("flow validity = %v..%v, want now..now+30m", flow.CreatedAt, flow.ExpiresAt)
	}
	record, ok := b.Status(flow.FlowID)
	if !ok || record.State != "pending" || record.FrontIssued || record.Redeemed {
		t.Fatalf("status = %+v/%v, want pending without front token", record, ok)
	}
	if stats := b.Stats(); stats.Flows != 1 || stats.FrontIssued != 0 || stats.Redeemed != 0 {
		t.Fatalf("stats = %+v, want one pending flow", stats)
	}
}

func TestIssueFrontTokenOnlyOnce(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	token := mustIssueFront(t, b, flow.FlowID, "digest-1")
	if token.Token == "" || token.FlowID != flow.FlowID || token.Digest != "digest-1" {
		t.Fatalf("front token = %+v, want token bound to flow and digest", token)
	}
	if !token.IssuedAt.Equal(hybridNow) {
		t.Fatalf("issued at = %v, want %v", token.IssuedAt, hybridNow)
	}
	if !token.ExpiresAt.After(hybridNow) {
		t.Fatalf("expires at = %v, want after %v", token.ExpiresAt, hybridNow)
	}
	if _, err := b.IssueFrontToken(flow.FlowID, "digest-2"); !errors.Is(err, impl.ErrTokenAlreadyIssued) {
		t.Fatalf("second issue error = %v, want ErrTokenAlreadyIssued", err)
	}
	if _, err := b.IssueFrontToken("flow-missing", "digest-2"); !errors.Is(err, impl.ErrFlowUnknown) {
		t.Fatalf("unknown flow issue error = %v, want ErrFlowUnknown", err)
	}
}

func TestIssueFrontTokenRejectsBlankAndRevokedFlow(t *testing.T) {
	b := newHybridBinder()
	if _, err := b.IssueFrontToken("", "digest-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank flow error = %v, want ErrInvalidRequest", err)
	}
	flow := mustStartFlow(t, b)
	if err := b.Revoke(flow.FlowID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := b.IssueFrontToken(flow.FlowID, "digest-1"); !errors.Is(err, impl.ErrFlowRevoked) {
		t.Fatalf("revoked flow issue error = %v, want ErrFlowRevoked", err)
	}
}

func TestRedeemRequiresKnownFlowAndCorrectCode(t *testing.T) {
	b := newHybridBinder()
	if _, err := b.RedeemCode("flow-missing", "code-1", "digest-1"); !errors.Is(err, impl.ErrFlowUnknown) {
		t.Fatalf("unknown flow redeem error = %v, want ErrFlowUnknown", err)
	}
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	if _, err := b.RedeemCode(flow.FlowID, "code-wrong", "digest-1"); !errors.Is(err, impl.ErrCodeInvalid) {
		t.Fatalf("wrong code error = %v, want ErrCodeInvalid", err)
	}
	record, ok := b.Status(flow.FlowID)
	if !ok || record.State != "pending" || !record.FrontIssued || record.Redeemed {
		t.Fatalf("status after wrong code = %+v/%v, want pending front-issued flow", record, ok)
	}
}

func TestRedeemSucceedsAfterFrontToken(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	token := mustIssueFront(t, b, flow.FlowID, "digest-1")
	cred, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1")
	if err != nil {
		t.Fatalf("RedeemCode failed: %v", err)
	}
	if cred.Credential == "" || cred.FlowID != flow.FlowID || cred.Subject != "subject-1" {
		t.Fatalf("credential = %+v, want backend credential of subject-1", cred)
	}
	if !cred.ExpiresAt.After(hybridNow) {
		t.Fatalf("credential expires at = %v, want after %v", cred.ExpiresAt, hybridNow)
	}
	record, ok := b.Status(flow.FlowID)
	if !ok || !record.Redeemed {
		t.Fatalf("status after redeem = %+v/%v, want redeemed", record, ok)
	}
	pairing, err := b.Pairing(flow.FlowID)
	if err != nil {
		t.Fatalf("Pairing failed: %v", err)
	}
	if !pairing.Valid || pairing.FrontToken != token.Token || pairing.BackendCredential != cred.Credential {
		t.Fatalf("pairing = %+v, want valid binding to front token and credential", pairing)
	}
	if pairing.Digest != "digest-1" || pairing.Subject != "subject-1" {
		t.Fatalf("pairing identity = %+v, want digest-1 and subject-1", pairing)
	}
}

func TestAuthorizationCodeIsSingleUse(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	first, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1")
	if err != nil {
		t.Fatalf("first redeem failed: %v", err)
	}
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrCodeUsed) {
		t.Fatalf("second redeem error = %v, want ErrCodeUsed", err)
	}
	pairing, err := b.Pairing(flow.FlowID)
	if err != nil || pairing.BackendCredential != first.Credential {
		t.Fatalf("pairing after reuse = %+v/%v, want first credential", pairing, err)
	}
}

func TestDigestMismatchRevokesFlow(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-2"); !errors.Is(err, impl.ErrPairingMismatch) {
		t.Fatalf("mismatch error = %v, want ErrPairingMismatch", err)
	}
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrFlowRevoked) {
		t.Fatalf("redeem after mismatch error = %v, want ErrFlowRevoked", err)
	}
	record, ok := b.Status(flow.FlowID)
	if !ok || record.State != "revoked" || record.Redeemed {
		t.Fatalf("status after mismatch = %+v/%v, want revoked", record, ok)
	}
}

func TestConcurrentRedeemYieldsOneCredential(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	creds := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cred, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1")
			errs <- err
			creds <- cred.Credential
		}()
	}
	wg.Wait()
	close(errs)
	close(creds)
	success := 0
	used := 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrCodeUsed):
			used++
		default:
			t.Fatalf("unexpected concurrent redeem error = %v", err)
		}
	}
	if success != 1 || used != workers-1 {
		t.Fatalf("concurrent redeem = %d success/%d used, want 1/%d", success, used, workers-1)
	}
	var credential string
	for c := range creds {
		if c != "" {
			if credential != "" && credential != c {
				t.Fatalf("two different credentials returned: %q and %q", credential, c)
			}
			credential = c
		}
	}
	if stats := b.Stats(); stats.Redeemed != 1 {
		t.Fatalf("stats after concurrent redeem = %+v, want one redemption", stats)
	}
}

func TestRevokeBlocksRedemption(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	if err := b.Revoke(flow.FlowID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrFlowRevoked) {
		t.Fatalf("redeem after revoke error = %v, want ErrFlowRevoked", err)
	}
	if err := b.Revoke(flow.FlowID); err != nil {
		t.Fatalf("second Revoke failed: %v", err)
	}
	if err := b.Revoke("flow-missing"); !errors.Is(err, impl.ErrFlowUnknown) {
		t.Fatalf("unknown revoke error = %v, want ErrFlowUnknown", err)
	}
	if stats := b.Stats(); stats.Revoked != 1 {
		t.Fatalf("revoked count = %d, want 1", stats.Revoked)
	}
}

func TestStatsCountsFlows(t *testing.T) {
	b := newHybridBinder()
	flow1 := mustStartFlow(t, b)
	mustIssueFront(t, b, flow1.FlowID, "digest-1")
	if _, err := b.RedeemCode(flow1.FlowID, flow1.Code, "digest-1"); err != nil {
		t.Fatalf("RedeemCode failed: %v", err)
	}
	flow2 := mustStartFlow(t, b)
	if err := b.Revoke(flow2.FlowID); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	stats := b.Stats()
	if stats.Flows != 2 || stats.FrontIssued != 1 || stats.Redeemed != 1 || stats.Revoked != 1 {
		t.Fatalf("stats = %+v, want 2 flows, 1 front token, 1 redeemed, 1 revoked", stats)
	}
}

func TestSnapshotRestorePreservesPairing(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	cred, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1")
	if err != nil {
		t.Fatalf("RedeemCode failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHybridBinder()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	pairing, err := restored.Pairing(flow.FlowID)
	if err != nil {
		t.Fatalf("Pairing after restore failed: %v", err)
	}
	if !pairing.Valid || pairing.BackendCredential != cred.Credential || pairing.Digest != "digest-1" {
		t.Fatalf("restored pairing = %+v, want the original binding", pairing)
	}
	if _, err := restored.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrCodeUsed) {
		t.Fatalf("redeem after restore error = %v, want ErrCodeUsed", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
}

func TestSnapshotRestorePreservesRevocation(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-2"); !errors.Is(err, impl.ErrPairingMismatch) {
		t.Fatalf("mismatch error = %v, want ErrPairingMismatch", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHybridBinder()
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	record, ok := restored.Status(flow.FlowID)
	if !ok || record.State != "revoked" {
		t.Fatalf("restored status = %+v/%v, want revoked", record, ok)
	}
	if _, err := restored.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrFlowRevoked) {
		t.Fatalf("redeem of restored revoked flow error = %v, want ErrFlowRevoked", err)
	}
	if _, err := restored.Pairing(flow.FlowID); !errors.Is(err, impl.ErrFlowRevoked) {
		t.Fatalf("pairing of restored revoked flow error = %v, want ErrFlowRevoked", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newHybridBinder()
	flow := mustStartFlow(t, b)
	mustIssueFront(t, b, flow.FlowID, "digest-1")
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := b.Status(flow.FlowID)
	if !ok || record.State != "pending" || !record.FrontIssued {
		t.Fatalf("status after bad restore = %+v/%v, want pending front-issued flow", record, ok)
	}
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1"); err != nil {
		t.Fatalf("redeem after bad restore failed: %v", err)
	}
}

func TestConfigClockAndCodeExpiry(t *testing.T) {
	cfg := hybridConfig()
	b := impl.NewHybridFlowBinder(cfg)
	if b.Config().FrontTokenTTL != 45*time.Minute || b.Config().CodeTTL != time.Hour || b.Config().CredentialTTL != 2*time.Hour {
		t.Fatalf("Config = %+v, want the configured lifetimes", b.Config())
	}
	b.SetNow(hybridNow)
	flow, err := b.StartFlow("client-1", "subject-1", 30*time.Minute)
	if err != nil {
		t.Fatalf("StartFlow failed: %v", err)
	}
	if _, err := b.IssueFrontToken(flow.FlowID, "digest-1"); err != nil {
		t.Fatalf("IssueFrontToken failed: %v", err)
	}
	b.SetNow(hybridNow.Add(31 * time.Minute))
	if _, err := b.RedeemCode(flow.FlowID, flow.Code, "digest-1"); !errors.Is(err, impl.ErrFlowExpired) {
		t.Fatalf("expired code error = %v, want ErrFlowExpired", err)
	}
	if stats := b.Stats(); stats.Redeemed != 0 {
		t.Fatalf("stats after expired redeem = %+v, want no redemption", stats)
	}
}
