package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-01"
)

func newTokenStore(maxActive int) *impl.CtapPinUvToken {
	return impl.NewCtapPinUvToken(impl.UvTokenConfig{MaxActiveTokens: maxActive})
}

func mustBegin(t *testing.T, store *impl.CtapPinUvToken, rpID string, granted, requested impl.TokenPermission, uses, ttl int) impl.UvTokenGrant {
	t.Helper()
	grant, err := store.BeginUserVerification(rpID, granted, requested, uses, ttl)
	if err != nil {
		t.Fatalf("BeginUserVerification(%q, %d, %d, %d, %d) failed: %v", rpID, granted, requested, uses, ttl, err)
	}
	return grant
}

func TestConfigStepAndEmptyStats(t *testing.T) {
	store := newTokenStore(3)
	if got := store.Config(); got.MaxActiveTokens != 3 {
		t.Fatalf("Config = %+v, want three active tokens", got)
	}
	if store.Step() != 0 {
		t.Fatalf("initial step = %d, want 0", store.Step())
	}
	store.SetStep(4)
	if store.Step() != 4 {
		t.Fatalf("step after SetStep = %d, want 4", store.Step())
	}
	stats := store.Stats()
	if stats.Step != 4 || stats.Generation != 1 || stats.Total != 0 || stats.Active != 0 || stats.Exhausted != 0 || stats.Expired != 0 || stats.Revoked != 0 {
		t.Fatalf("stats = %+v, want an empty store at step 4 and generation 1", stats)
	}
}

func TestBeginUserVerificationValidates(t *testing.T) {
	store := newTokenStore(4)
	if _, err := store.BeginUserVerification(" ", impl.PermGetAssertion, impl.PermGetAssertion, 1, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank relying party error = %v, want ErrInvalidRequest", err)
	}
	if _, err := store.BeginUserVerification("rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 0, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero uses error = %v, want ErrInvalidRequest", err)
	}
	if _, err := store.BeginUserVerification("rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 1, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidRequest", err)
	}
	if _, err := store.BeginUserVerification("rp-a", impl.PermGetAssertion, impl.PermMakeCredential, 1, 1); !errors.Is(err, impl.ErrPermissionDenied) {
		t.Fatalf("permission widening error = %v, want ErrPermissionDenied", err)
	}
	if _, err := store.BeginUserVerification("rp-a", impl.PermGetAssertion, 0, 1, 1); !errors.Is(err, impl.ErrPermissionDenied) {
		t.Fatalf("empty request error = %v, want ErrPermissionDenied", err)
	}
	if stats := store.Stats(); stats.Total != 0 {
		t.Fatalf("stats after rejected grants = %+v, want no records", stats)
	}
}

func TestBeginBindsRelyingPartyPermissionsAndExpiry(t *testing.T) {
	store := newTokenStore(8)
	store.SetStep(2)
	grant := mustBegin(t, store, "rp-a", impl.PermMakeCredential|impl.PermGetAssertion, impl.PermGetAssertion, 4, 5)
	if grant.TokenID == "" {
		t.Fatal("issued token has an empty identifier")
	}
	if grant.RPID != "rp-a" || grant.Permissions != impl.PermGetAssertion || grant.Remaining != 4 {
		t.Fatalf("grant bindings = %+v, want rp-a, assertion only and four uses", grant)
	}
	if grant.IssuedAtStep != 2 || grant.ExpiresAtStep != 7 || grant.Generation != 1 || grant.Status != impl.TokenValid {
		t.Fatalf("grant steps = %+v, want issued at 2, expiring at 7, generation 1 and valid", grant)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info != grant {
		t.Fatalf("InspectToken = %+v/%v, want %+v", info, ok, grant)
	}
	stats := store.Stats()
	if stats.Active != 1 || stats.Total != 1 || stats.Step != 2 || stats.Generation != 1 {
		t.Fatalf("stats = %+v, want one active token at step 2", stats)
	}
}

func TestSubmitCommandConsumesUses(t *testing.T) {
	store := newTokenStore(8)
	store.SetStep(1)
	grant := mustBegin(t, store, "rp-a", impl.PermMakeCredential|impl.PermGetAssertion, impl.PermMakeCredential|impl.PermGetAssertion, 3, 5)
	updated, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion)
	if err != nil {
		t.Fatalf("first SubmitCommand failed: %v", err)
	}
	if updated.Remaining != 2 || updated.Status != impl.TokenValid {
		t.Fatalf("first command result = %+v, want two uses left and valid", updated)
	}
	updated, err = store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion)
	if err != nil {
		t.Fatalf("second SubmitCommand failed: %v", err)
	}
	if updated.Remaining != 1 || updated.Status != impl.TokenValid {
		t.Fatalf("second command result = %+v, want one use left and valid", updated)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Remaining != 1 || info.Status != impl.TokenValid {
		t.Fatalf("token after commands = %+v/%v, want one use left and valid", info, ok)
	}
	if stats := store.Stats(); stats.Active != 1 || stats.Total != 1 {
		t.Fatalf("stats = %+v, want one active token", stats)
	}
}

func TestSubmitCommandRejectsWrongRelyingParty(t *testing.T) {
	store := newTokenStore(8)
	grant := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	before := store.Stats()
	if _, err := store.SubmitCommand(grant.TokenID, "rp-b", impl.CommandGetAssertion); !errors.Is(err, impl.ErrRelyingPartyMismatch) {
		t.Fatalf("wrong relying party error = %v, want ErrRelyingPartyMismatch", err)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Remaining != 2 || info.Status != impl.TokenValid {
		t.Fatalf("token after rejected command = %+v/%v, want two uses left and valid", info, ok)
	}
	if after := store.Stats(); after != before {
		t.Fatalf("stats after rejected command = %+v, want %+v", after, before)
	}
}

func TestSubmitCommandRejectsUnknownToken(t *testing.T) {
	store := newTokenStore(8)
	store.SetStep(3)
	if _, err := store.SubmitCommand("token-missing", "rp-a", impl.CommandGetAssertion); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("unknown token error = %v, want ErrTokenNotFound", err)
	}
	if _, ok := store.InspectToken("token-missing"); ok {
		t.Fatal("unknown token was reported as present")
	}
	if stats := store.Stats(); stats.Total != 0 {
		t.Fatalf("stats = %+v, want no token records", stats)
	}
}

func TestSubmitCommandRejectsInvalidCommand(t *testing.T) {
	store := newTokenStore(8)
	grant := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	if _, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandKind(99)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown command error = %v, want ErrInvalidRequest", err)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Remaining != 2 || info.Status != impl.TokenValid {
		t.Fatalf("token after invalid command = %+v/%v, want two uses left and valid", info, ok)
	}
}

func TestRevokeTokenBlocksFurtherCommands(t *testing.T) {
	store := newTokenStore(8)
	grant := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	if err := store.RevokeToken(grant.TokenID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Status != impl.TokenRevoked {
		t.Fatalf("token after revoke = %+v/%v, want revoked", info, ok)
	}
	if _, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion); !errors.Is(err, impl.ErrTokenRevoked) {
		t.Fatalf("command on revoked token error = %v, want ErrTokenRevoked", err)
	}
	if err := store.RevokeToken(grant.TokenID); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("second revoke error = %v, want ErrTokenNotFound", err)
	}
	if err := store.RevokeToken("token-missing"); !errors.Is(err, impl.ErrTokenNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrTokenNotFound", err)
	}
	if stats := store.Stats(); stats.Revoked != 1 || stats.Active != 0 || stats.Total != 1 {
		t.Fatalf("stats after revoke = %+v, want one revoked record", stats)
	}
}

func TestRevokeRelyingPartyOnlyAffectsBoundTokens(t *testing.T) {
	store := newTokenStore(8)
	first := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	second := mustBegin(t, store, "rp-b", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	if got := store.RevokeRelyingParty("rp-a"); got != 1 {
		t.Fatalf("RevokeRelyingParty(rp-a) = %d, want 1", got)
	}
	if got := store.RevokeRelyingParty("rp-a"); got != 0 {
		t.Fatalf("second RevokeRelyingParty(rp-a) = %d, want 0", got)
	}
	if got := store.RevokeRelyingParty("rp-c"); got != 0 {
		t.Fatalf("RevokeRelyingParty(rp-c) = %d, want 0", got)
	}
	if _, err := store.SubmitCommand(first.TokenID, "rp-a", impl.CommandGetAssertion); !errors.Is(err, impl.ErrTokenRevoked) {
		t.Fatalf("rp-a command error = %v, want ErrTokenRevoked", err)
	}
	updated, err := store.SubmitCommand(second.TokenID, "rp-b", impl.CommandGetAssertion)
	if err != nil {
		t.Fatalf("rp-b command failed: %v", err)
	}
	if updated.Remaining != 1 || updated.Status != impl.TokenValid {
		t.Fatalf("rp-b token = %+v, want one use left and valid", updated)
	}
	if stats := store.Stats(); stats.Active != 1 || stats.Revoked != 1 || stats.Total != 2 {
		t.Fatalf("stats = %+v, want one active and one revoked token", stats)
	}
}

func TestUserVerificationFailureRevokesEveryActiveToken(t *testing.T) {
	store := newTokenStore(8)
	first := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	second := mustBegin(t, store, "rp-b", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	if got := store.NoteUserVerificationFailure(); got != 2 {
		t.Fatalf("NoteUserVerificationFailure = %d, want 2", got)
	}
	for _, tokenID := range []string{first.TokenID, second.TokenID} {
		info, ok := store.InspectToken(tokenID)
		if !ok || info.Status != impl.TokenRevoked {
			t.Fatalf("token %q after uv failure = %+v/%v, want revoked", tokenID, info, ok)
		}
	}
	if got := store.NoteUserVerificationFailure(); got != 0 {
		t.Fatalf("second NoteUserVerificationFailure = %d, want 0", got)
	}
	if stats := store.Stats(); stats.Active != 0 || stats.Revoked != 2 {
		t.Fatalf("stats after uv failure = %+v, want two revoked tokens", stats)
	}
	fresh := mustBegin(t, store, "rp-c", impl.PermGetAssertion, impl.PermGetAssertion, 1, 5)
	if fresh.TokenID == "" || fresh.Status != impl.TokenValid {
		t.Fatalf("grant after uv failure = %+v, want a fresh valid token", fresh)
	}
	if stats := store.Stats(); stats.Active != 1 || stats.Total != 3 {
		t.Fatalf("stats after fresh grant = %+v, want one active and three records", stats)
	}
}

func TestExpiryFollowsLogicalStep(t *testing.T) {
	store := newTokenStore(8)
	store.SetStep(5)
	grant := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 3, 2)
	store.SetStep(6)
	updated, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion)
	if err != nil {
		t.Fatalf("command before expiry failed: %v", err)
	}
	if updated.Remaining != 2 || updated.Status != impl.TokenValid {
		t.Fatalf("token before expiry = %+v, want two uses left and valid", updated)
	}
	store.SetStep(7)
	if _, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion); !errors.Is(err, impl.ErrTokenExpired) {
		t.Fatalf("command at expiry error = %v, want ErrTokenExpired", err)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Status != impl.TokenExpired {
		t.Fatalf("token at expiry = %+v/%v, want expired", info, ok)
	}
	if stats := store.Stats(); stats.Expired != 1 || stats.Active != 0 || stats.Total != 1 {
		t.Fatalf("stats at expiry = %+v, want one expired token", stats)
	}
}

func TestActiveTokenBudgetReleasesAfterRevoke(t *testing.T) {
	store := newTokenStore(2)
	first := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 1, 5)
	second := mustBegin(t, store, "rp-b", impl.PermGetAssertion, impl.PermGetAssertion, 1, 5)
	if _, err := store.BeginUserVerification("rp-c", impl.PermGetAssertion, impl.PermGetAssertion, 1, 5); !errors.Is(err, impl.ErrTokenBudget) {
		t.Fatalf("over-budget grant error = %v, want ErrTokenBudget", err)
	}
	if stats := store.Stats(); stats.Total != 2 || stats.Active != 2 {
		t.Fatalf("stats after rejected grant = %+v, want two active records", stats)
	}
	if err := store.RevokeToken(first.TokenID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	third := mustBegin(t, store, "rp-c", impl.PermGetAssertion, impl.PermGetAssertion, 1, 5)
	if third.TokenID == "" || third.TokenID == first.TokenID || third.TokenID == second.TokenID {
		t.Fatalf("third token identifier = %q, want a fresh identifier", third.TokenID)
	}
	if stats := store.Stats(); stats.Active != 2 || stats.Revoked != 1 || stats.Total != 3 {
		t.Fatalf("stats after budget release = %+v, want two active and one revoked", stats)
	}
}

func TestStatsClassifyTokenStates(t *testing.T) {
	store := newTokenStore(8)
	store.SetStep(0)
	first := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 1, 10)
	second := mustBegin(t, store, "rp-b", impl.PermGetAssertion, impl.PermGetAssertion, 2, 10)
	third := mustBegin(t, store, "rp-c", impl.PermGetAssertion, impl.PermGetAssertion, 2, 1)
	if err := store.RevokeToken(first.TokenID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	store.SetStep(1)
	stats := store.Stats()
	if stats.Active != 1 || stats.Revoked != 1 || stats.Expired != 1 || stats.Exhausted != 0 || stats.Total != 3 || stats.Step != 1 {
		t.Fatalf("stats = %+v, want one active, one revoked and one expired token", stats)
	}
	expired, ok := store.InspectToken(third.TokenID)
	if !ok || expired.Status != impl.TokenExpired {
		t.Fatalf("third token = %+v/%v, want expired", expired, ok)
	}
	active, ok := store.InspectToken(second.TokenID)
	if !ok || active.Status != impl.TokenValid || active.Remaining != 2 {
		t.Fatalf("second token = %+v/%v, want valid with two uses", active, ok)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	store := newTokenStore(4)
	store.SetStep(3)
	first := mustBegin(t, store, "rp-a", impl.PermMakeCredential|impl.PermGetAssertion, impl.PermGetAssertion, 3, 5)
	second := mustBegin(t, store, "rp-b", impl.PermGetAssertion, impl.PermGetAssertion, 2, 5)
	if err := store.RevokeToken(second.TokenID); err != nil {
		t.Fatalf("RevokeToken failed: %v", err)
	}
	store.SetStep(4)
	if _, err := store.SubmitCommand(first.TokenID, "rp-a", impl.CommandGetAssertion); err != nil {
		t.Fatalf("SubmitCommand failed: %v", err)
	}
	before := store.Stats()
	data, err := store.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewCtapPinUvToken(impl.UvTokenConfig{MaxActiveTokens: 1})
	restored.SetStep(99)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxActiveTokens != 4 {
		t.Fatalf("restored config = %+v, want four active tokens", restored.Config())
	}
	if restored.Step() != 4 {
		t.Fatalf("restored step = %d, want 4", restored.Step())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	firstInfo, ok := restored.InspectToken(first.TokenID)
	if !ok || firstInfo.Remaining != 2 || firstInfo.Status != impl.TokenValid {
		t.Fatalf("restored first token = %+v/%v, want two uses left and valid", firstInfo, ok)
	}
	secondInfo, ok := restored.InspectToken(second.TokenID)
	if !ok || secondInfo.Status != impl.TokenRevoked {
		t.Fatalf("restored second token = %+v/%v, want revoked", secondInfo, ok)
	}
	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Step() != 4 || restored.Stats() != before {
		t.Fatalf("state after malformed restore = step %d stats %+v, want step 4 and %+v", restored.Step(), restored.Stats(), before)
	}
}

func TestConcurrentSubmitHonorsUseBudget(t *testing.T) {
	store := newTokenStore(8)
	grant := mustBegin(t, store, "rp-a", impl.PermGetAssertion, impl.PermGetAssertion, 5, 5)

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := store.SubmitCommand(grant.TokenID, "rp-a", impl.CommandGetAssertion)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		}
	}
	if successes != 5 {
		t.Fatalf("successful commands = %d, want exactly 5", successes)
	}
	info, ok := store.InspectToken(grant.TokenID)
	if !ok || info.Remaining != 0 {
		t.Fatalf("token after concurrent commands = %+v/%v, want zero uses left", info, ok)
	}
	if stats := store.Stats(); stats.Total != 1 {
		t.Fatalf("stats after concurrent commands = %+v, want one record", stats)
	}
}
