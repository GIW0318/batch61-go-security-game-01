package task

import (
	"errors"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-07"
)

var trustNow = time.Date(2026, 9, 14, 9, 0, 0, 0, time.UTC)

func newArbiter(maxStatements, maxConditions int, ttl time.Duration) *impl.RoleTrustArbiter {
	a := impl.NewRoleTrustArbiter(impl.TrustConfig{
		MaxStatements: maxStatements,
		MaxConditions: maxConditions,
		CredentialTTL: ttl,
	})
	a.SetNow(trustNow)
	return a
}

func mustTrustRole(t *testing.T, a *impl.RoleTrustArbiter, roleID string) {
	t.Helper()
	if err := a.CreateRole(roleID); err != nil {
		t.Fatalf("CreateRole(%q) failed: %v", roleID, err)
	}
}

func mustDraftPolicy(t *testing.T, a *impl.RoleTrustArbiter, roleID string, statements []impl.TrustStatement) impl.TrustPolicy {
	t.Helper()
	policy, err := a.DraftPolicy(roleID, statements)
	if err != nil {
		t.Fatalf("DraftPolicy(%q) failed: %v", roleID, err)
	}
	return policy
}

func mustActivePolicy(t *testing.T, a *impl.RoleTrustArbiter, roleID string, statements []impl.TrustStatement) impl.TrustPolicy {
	t.Helper()
	policy := mustDraftPolicy(t, a, roleID, statements)
	if err := a.ActivatePolicy(roleID, policy.Version); err != nil {
		t.Fatalf("ActivatePolicy(%q, %d) failed: %v", roleID, policy.Version, err)
	}
	return policy
}

func TestCreateRoleValidatesAndRejectsDuplicates(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	if err := a.CreateRole(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank role error = %v, want ErrInvalidRequest", err)
	}
	mustTrustRole(t, a, "role-a")
	if err := a.CreateRole("role-a"); !errors.Is(err, impl.ErrRoleExists) {
		t.Fatalf("duplicate role error = %v, want ErrRoleExists", err)
	}
	if _, err := a.DraftPolicy("role-missing", []impl.TrustStatement{{Principal: "123456789012"}}); !errors.Is(err, impl.ErrRoleNotFound) {
		t.Fatalf("unknown role draft error = %v, want ErrRoleNotFound", err)
	}
	if _, ok := a.LookupPolicy("role-a", 1); ok {
		t.Fatal("LookupPolicy reported a policy before any draft")
	}
}

func TestDraftPolicyValidatesStatements(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	if _, err := a.DraftPolicy("role-a", nil); !errors.Is(err, impl.ErrStatementInvalid) {
		t.Fatalf("empty statements error = %v, want ErrStatementInvalid", err)
	}
	if _, err := a.DraftPolicy("role-a", []impl.TrustStatement{{}}); !errors.Is(err, impl.ErrStatementInvalid) {
		t.Fatalf("blank principal error = %v, want ErrStatementInvalid", err)
	}
	first := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if first.RoleID != "role-a" || first.Version != 1 || first.State != "draft" {
		t.Fatalf("first policy = %+v, want role-a version 1 draft", first)
	}
	if !first.CreatedAt.Equal(trustNow) {
		t.Fatalf("policy created at = %v, want %v", first.CreatedAt, trustNow)
	}
	second := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if second.Version != 2 || second.State != "draft" {
		t.Fatalf("second policy = %+v, want version 2 draft", second)
	}
	if got, ok := a.LookupPolicy("role-a", 1); !ok || got.Version != 1 {
		t.Fatalf("LookupPolicy = %+v/%v, want version 1", got, ok)
	}
	if _, ok := a.LookupPolicy("role-a", 99); ok {
		t.Fatal("LookupPolicy reported a missing version")
	}
}

func TestDraftPolicyEnforcesStatementBudget(t *testing.T) {
	a := newArbiter(1, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	statements := []impl.TrustStatement{
		{Principal: "123456789012"},
		{Principal: "123456789013"},
	}
	if _, err := a.DraftPolicy("role-a", statements); !errors.Is(err, impl.ErrPolicyLimit) {
		t.Fatalf("statement budget error = %v, want ErrPolicyLimit", err)
	}
	if stats := a.Stats(); stats.Policies != 0 {
		t.Fatalf("policies after budget rejection = %d, want 0", stats.Policies)
	}
	mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
}

func TestDraftPolicyEnforcesConditionBudget(t *testing.T) {
	a := newArbiter(4, 1, time.Hour)
	mustTrustRole(t, a, "role-a")
	tooMany := []impl.TrustStatement{{
		Principal:     "123456789012",
		ExternalID:    "ext-1",
		SourceAccount: "111122223333",
	}}
	if _, err := a.DraftPolicy("role-a", tooMany); !errors.Is(err, impl.ErrPolicyLimit) {
		t.Fatalf("condition budget error = %v, want ErrPolicyLimit", err)
	}
	policy := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "123456789012",
		SourceAccount: "111122223333",
	}})
	if policy.Version != 1 {
		t.Fatalf("policy version = %d, want 1", policy.Version)
	}
}

func TestActivatePolicySelectsCurrentVersion(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	first := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if err := a.ActivatePolicy("role-a", first.Version); err != nil {
		t.Fatalf("ActivatePolicy v1 failed: %v", err)
	}
	current, ok := a.CurrentPolicy("role-a")
	if !ok || current.Version != 1 || current.State != "active" {
		t.Fatalf("current policy = %+v/%v, want active version 1", current, ok)
	}
	second := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if err := a.ActivatePolicy("role-a", second.Version); err != nil {
		t.Fatalf("ActivatePolicy v2 failed: %v", err)
	}
	old, ok := a.LookupPolicy("role-a", 1)
	if !ok || old.State != "retired" {
		t.Fatalf("previous policy = %+v/%v, want retired", old, ok)
	}
	current, ok = a.CurrentPolicy("role-a")
	if !ok || current.Version != 2 || current.State != "active" {
		t.Fatalf("current policy = %+v/%v, want active version 2", current, ok)
	}
	if err := a.ActivatePolicy("role-a", 99); !errors.Is(err, impl.ErrPolicyNotFound) {
		t.Fatalf("unknown activation error = %v, want ErrPolicyNotFound", err)
	}
	if err := a.ActivatePolicy("role-a", 2); !errors.Is(err, impl.ErrPolicyState) {
		t.Fatalf("reactivation error = %v, want ErrPolicyState", err)
	}
	if stats := a.Stats(); stats.Policies != 2 || stats.ActivePolicies != 1 {
		t.Fatalf("stats = %+v, want two policies and one active", stats)
	}
}

func TestRetirePolicyLeavesNoCurrentPolicy(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	policy := mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if err := a.RetirePolicy("role-a", policy.Version); err != nil {
		t.Fatalf("RetirePolicy failed: %v", err)
	}
	if _, ok := a.CurrentPolicy("role-a"); ok {
		t.Fatal("CurrentPolicy reported a policy after retirement")
	}
	req := impl.AssumeRequest{
		RoleID:    "role-a",
		Principal: "123456789012",
	}
	if _, err := a.AssumeRole(req); !errors.Is(err, impl.ErrTrustDenied) {
		t.Fatalf("assumption without policy error = %v, want ErrTrustDenied", err)
	}
	if err := a.RetirePolicy("role-a", policy.Version); !errors.Is(err, impl.ErrPolicyState) {
		t.Fatalf("second retirement error = %v, want ErrPolicyState", err)
	}
	draft := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	if err := a.RetirePolicy("role-a", draft.Version); !errors.Is(err, impl.ErrPolicyState) {
		t.Fatalf("draft retirement error = %v, want ErrPolicyState", err)
	}
}

func TestAssumeRoleIssuesCredentialBoundToVersion(t *testing.T) {
	a := newArbiter(4, 4, 30*time.Minute)
	mustTrustRole(t, a, "role-a")
	policy := mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "123456789012",
		SourceAccount: "123456789012",
	}})
	req := impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "123456789012",
		SourceAccount: "123456789012",
		SessionName:   "deploy",
	}
	credential, err := a.AssumeRole(req)
	if err != nil {
		t.Fatalf("AssumeRole failed: %v", err)
	}
	if credential.ID == "" || credential.RoleID != "role-a" || credential.Principal != "123456789012" {
		t.Fatalf("credential = %+v, want an identified credential for the request principal", credential)
	}
	if credential.PolicyVersion != policy.Version {
		t.Fatalf("credential policy version = %d, want %d", credential.PolicyVersion, policy.Version)
	}
	if !credential.IssuedAt.Equal(trustNow) || !credential.ExpiresAt.Equal(trustNow.Add(30*time.Minute)) {
		t.Fatalf("credential times = %v/%v, want issuance and a thirty minute lifetime", credential.IssuedAt, credential.ExpiresAt)
	}
	if err := a.ValidateCredential(credential.ID); err != nil {
		t.Fatalf("ValidateCredential failed: %v", err)
	}
	if looked, ok := a.LookupCredential(credential.ID); !ok || looked.PolicyVersion != policy.Version || looked.Revoked {
		t.Fatalf("LookupCredential = %+v/%v, want the active credential", looked, ok)
	}
	stats := a.Stats()
	if stats.Roles != 1 || stats.Assumptions != 1 || stats.Credentials != 1 || stats.ActiveCredentials != 1 {
		t.Fatalf("stats = %+v, want one role and one active credential", stats)
	}
}

func TestAssumeRoleRejectsPrincipalMismatch(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	req := impl.AssumeRequest{
		RoleID:    "role-a",
		Principal: "999999999999",
	}
	if _, err := a.AssumeRole(req); !errors.Is(err, impl.ErrTrustDenied) {
		t.Fatalf("principal mismatch error = %v, want ErrTrustDenied", err)
	}
	if stats := a.Stats(); stats.Denials != 1 || stats.Credentials != 0 {
		t.Fatalf("stats after denial = %+v, want one denial and no credential", stats)
	}
}

func TestAssumeRoleRejectsExternalIDMismatch(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:  "arn:aws:iam::123456789012:role/deploy",
		ExternalID: "ext-1",
	}})
	req := impl.AssumeRequest{
		RoleID:     "role-a",
		Principal:  "arn:aws:iam::123456789012:role/deploy",
		ExternalID: "ext-2",
	}
	if _, err := a.AssumeRole(req); !errors.Is(err, impl.ErrTrustDenied) {
		t.Fatalf("external id mismatch error = %v, want ErrTrustDenied", err)
	}
	req.ExternalID = "ext-1"
	if _, err := a.AssumeRole(req); err != nil {
		t.Fatalf("AssumeRole with matching external id failed: %v", err)
	}
}

func TestAssumeRoleRejectsSourceAccountMismatch(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "123456789012",
		SourceAccount: "111122223333",
	}})
	req := impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "123456789012",
		SourceAccount: "444455556666",
	}
	if _, err := a.AssumeRole(req); !errors.Is(err, impl.ErrTrustDenied) {
		t.Fatalf("source account mismatch error = %v, want ErrTrustDenied", err)
	}
	req.SourceAccount = "111122223333"
	if _, err := a.AssumeRole(req); err != nil {
		t.Fatalf("AssumeRole with matching source account failed: %v", err)
	}
}

func TestAssumeRoleAllowsWildcardPrincipalWithFullRestrictions(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	policy := mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "*",
		ExternalID:    "ext-1",
		SourceAccount: "111122223333",
	}})
	req := impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "999988887777",
		ExternalID:    "ext-1",
		SourceAccount: "111122223333",
	}
	credential, err := a.AssumeRole(req)
	if err != nil {
		t.Fatalf("wildcard assumption failed: %v", err)
	}
	if credential.PolicyVersion != policy.Version {
		t.Fatalf("credential version = %d, want %d", credential.PolicyVersion, policy.Version)
	}
}

func TestCredentialExpiresAtDeadline(t *testing.T) {
	a := newArbiter(4, 4, 15*time.Minute)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	credential, err := a.AssumeRole(impl.AssumeRequest{RoleID: "role-a", Principal: "123456789012"})
	if err != nil {
		t.Fatalf("AssumeRole failed: %v", err)
	}
	a.SetNow(trustNow.Add(15 * time.Minute))
	if err := a.ValidateCredential(credential.ID); !errors.Is(err, impl.ErrCredentialExpired) {
		t.Fatalf("expired credential error = %v, want ErrCredentialExpired", err)
	}
	a.SetNow(trustNow.Add(14 * time.Minute))
	if err := a.ValidateCredential(credential.ID); err != nil {
		t.Fatalf("ValidateCredential before expiry failed: %v", err)
	}
}

func TestRevokeCredentialFailsValidation(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "123456789012"}})
	credential, err := a.AssumeRole(impl.AssumeRequest{RoleID: "role-a", Principal: "123456789012"})
	if err != nil {
		t.Fatalf("AssumeRole failed: %v", err)
	}
	if err := a.RevokeCredential(credential.ID); err != nil {
		t.Fatalf("RevokeCredential failed: %v", err)
	}
	if err := a.ValidateCredential(credential.ID); !errors.Is(err, impl.ErrCredentialRevoked) {
		t.Fatalf("revoked credential error = %v, want ErrCredentialRevoked", err)
	}
	looked, ok := a.LookupCredential(credential.ID)
	if !ok || !looked.Revoked {
		t.Fatalf("revoked credential = %+v/%v, want revoked true", looked, ok)
	}
	if err := a.RevokeCredential("credential-missing"); !errors.Is(err, impl.ErrCredentialNotFound) {
		t.Fatalf("unknown revoke error = %v, want ErrCredentialNotFound", err)
	}
	if stats := a.Stats(); stats.Revoked != 1 {
		t.Fatalf("revoked count = %d, want 1", stats.Revoked)
	}
}

func TestPolicyAdvanceKeepsIssuedCredential(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "alice",
		SourceAccount: "111122223333",
	}})
	credential, err := a.AssumeRole(impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "alice",
		SourceAccount: "111122223333",
	})
	if err != nil {
		t.Fatalf("first AssumeRole failed: %v", err)
	}
	second := mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "bob",
		SourceAccount: "111122223333",
	}})
	if err := a.ActivatePolicy("role-a", second.Version); err != nil {
		t.Fatalf("ActivatePolicy v2 failed: %v", err)
	}
	if err := a.ValidateCredential(credential.ID); err != nil {
		t.Fatalf("issued credential became invalid after policy advance: %v", err)
	}
	if _, err := a.AssumeRole(impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "alice",
		SourceAccount: "111122223333",
	}); !errors.Is(err, impl.ErrTrustDenied) {
		t.Fatalf("old principal under new policy error = %v, want ErrTrustDenied", err)
	}
	fresh, err := a.AssumeRole(impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "bob",
		SourceAccount: "111122223333",
	})
	if err != nil || fresh.PolicyVersion != second.Version {
		t.Fatalf("new assumption = %+v/%v, want policy version %d", fresh, err, second.Version)
	}
}

func TestSnapshotRestorePreservesTrustState(t *testing.T) {
	a := newArbiter(4, 4, time.Hour)
	mustTrustRole(t, a, "role-a")
	policy := mustActivePolicy(t, a, "role-a", []impl.TrustStatement{{
		Principal:     "alice",
		SourceAccount: "111122223333",
	}})
	credential, err := a.AssumeRole(impl.AssumeRequest{
		RoleID:        "role-a",
		Principal:     "alice",
		SourceAccount: "111122223333",
	})
	if err != nil {
		t.Fatalf("AssumeRole failed: %v", err)
	}
	mustDraftPolicy(t, a, "role-a", []impl.TrustStatement{{Principal: "bob"}})
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(4, 4, time.Hour)
	restored.SetNow(trustNow)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	current, ok := restored.CurrentPolicy("role-a")
	if !ok || current.Version != policy.Version || current.State != "active" {
		t.Fatalf("restored current policy = %+v/%v, want active version %d", current, ok, policy.Version)
	}
	if err := restored.ValidateCredential(credential.ID); err != nil {
		t.Fatalf("restored credential validation failed: %v", err)
	}
	if got, ok := restored.LookupCredential(credential.ID); !ok || got.PolicyVersion != policy.Version {
		t.Fatalf("restored credential = %+v/%v, want policy version %d", got, ok, policy.Version)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	if err := restored.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if current, ok := restored.CurrentPolicy("role-a"); !ok || current.Version != policy.Version {
		t.Fatalf("current policy after bad restore = %+v/%v, want version %d", current, ok, policy.Version)
	}
}
