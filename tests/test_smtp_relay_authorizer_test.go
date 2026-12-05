package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-net-10"
)

func newRelay(maxRecipients int) *impl.SmtpRelayAuthorizer {
	return impl.NewSmtpRelayAuthorizer(impl.RelayConfig{MaxRecipientsPerSession: maxRecipients})
}

func mustAddLocal(t *testing.T, a *impl.SmtpRelayAuthorizer, domain string) {
	t.Helper()
	if err := a.AddLocalDomain(domain); err != nil {
		t.Fatalf("AddLocalDomain(%q) failed: %v", domain, err)
	}
}

func mustOpenSession(t *testing.T, a *impl.SmtpRelayAuthorizer, id, client string) impl.SessionState {
	t.Helper()
	state, err := a.OpenSession(id, client)
	if err != nil {
		t.Fatalf("OpenSession(%q) failed: %v", id, err)
	}
	return state
}

func mustDeclareSender(t *testing.T, a *impl.SmtpRelayAuthorizer, id, sender string) impl.SenderVerdict {
	t.Helper()
	verdict, err := a.DeclareSender(id, sender)
	if err != nil {
		t.Fatalf("DeclareSender(%q, %q) failed: %v", id, sender, err)
	}
	return verdict
}

func mustAddRecipient(t *testing.T, a *impl.SmtpRelayAuthorizer, id, recipient string) impl.RecipientVerdict {
	t.Helper()
	verdict, err := a.AddRecipient(id, recipient)
	if err != nil {
		t.Fatalf("AddRecipient(%q, %q) failed: %v", id, recipient, err)
	}
	return verdict
}

func TestAddLocalDomainValidation(t *testing.T) {
	a := newRelay(4)
	if err := a.AddLocalDomain(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank domain error = %v, want ErrInvalidRequest", err)
	}
	mustAddLocal(t, a, "Example.ORG.")
	mustAddLocal(t, a, "example.org")
	mustAddLocal(t, a, "corp.example")
	domains := a.LocalDomains()
	want := []string{"corp.example", "example.org"}
	if len(domains) != len(want) {
		t.Fatalf("LocalDomains = %v, want %v", domains, want)
	}
	for i := range want {
		if domains[i] != want[i] {
			t.Fatalf("LocalDomains[%d] = %q, want %q", i, domains[i], want[i])
		}
	}
}

func TestOpenSessionValidation(t *testing.T) {
	a := newRelay(4)
	if _, err := a.OpenSession("", "client-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank session error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.OpenSession("s1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank client error = %v, want ErrInvalidRequest", err)
	}
	state := mustOpenSession(t, a, "s1", "client-1")
	if state.ID != "s1" || state.Client != "client-1" || state.Phase != "connected" {
		t.Fatalf("opened session = %+v, want connected s1", state)
	}
	if _, err := a.OpenSession("s1", "client-2"); !errors.Is(err, impl.ErrSessionExists) {
		t.Fatalf("duplicate session error = %v, want ErrSessionExists", err)
	}
	if _, ok := a.Session("s1"); !ok {
		t.Fatal("Session missed the opened session")
	}
}

func TestDeclareSenderValidation(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	if _, err := a.DeclareSender("missing", "user@local.example"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("sender on unknown session error = %v, want ErrSessionNotFound", err)
	}
	mustOpenSession(t, a, "s1", "client-1")
	if _, err := a.DeclareSender("s1", "user"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("sender without domain error = %v, want ErrInvalidRequest", err)
	}
	verdict := mustDeclareSender(t, a, "s1", "User@Local.Example.")
	if verdict.Sender != "user@local.example" || verdict.Domain != "local.example" || !verdict.Local {
		t.Fatalf("sender verdict = %+v, want normalized local sender", verdict)
	}
	if _, err := a.DeclareSender("s1", "user@local.example"); err != nil {
		t.Fatalf("repeated sender declaration failed: %v", err)
	}
	if _, err := a.DeclareSender("s1", "other@local.example"); !errors.Is(err, impl.ErrSenderAlreadySet) {
		t.Fatalf("sender replacement error = %v, want ErrSenderAlreadySet", err)
	}
}

func TestAuthenticateRequiresSender(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	if _, err := a.Authenticate("s1", "assertion-1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("authenticate before sender error = %v, want ErrInvalidState", err)
	}
	mustDeclareSender(t, a, "s1", "user@remote.example")
	if _, err := a.Authenticate("s1", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank assertion error = %v, want ErrInvalidRequest", err)
	}
	state, err := a.Authenticate("s1", "assertion-1")
	if err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	if !state.Authenticated {
		t.Fatalf("auth state = %+v, want authenticated", state)
	}
	if _, err := a.Authenticate("s1", "assertion-2"); err != nil {
		t.Fatalf("repeated authentication failed: %v", err)
	}
	if stats := a.Stats(); stats.Authenticated != 1 {
		t.Fatalf("authenticated count = %d, want 1", stats.Authenticated)
	}
}

func TestUnauthenticatedExternalRecipientRejected(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	verdict := mustAddRecipient(t, a, "s1", "target@remote.example")
	if verdict.Accepted || verdict.Duplicate {
		t.Fatalf("external recipient verdict = %+v, want rejected", verdict)
	}
	if verdict.Reason == "" {
		t.Fatalf("rejected recipient missing a reason: %+v", verdict)
	}
	recipients, err := a.Recipients("s1")
	if err != nil {
		t.Fatalf("Recipients failed: %v", err)
	}
	if len(recipients) != 1 || recipients[0] != "target@remote.example" {
		t.Fatalf("recipients = %v, want the rejected address recorded once", recipients)
	}
	if stats := a.Stats(); stats.Rejected != 1 || stats.Accepted != 0 {
		t.Fatalf("stats = %+v, want one rejection", stats)
	}
}

func TestUnauthenticatedLocalRecipientAccepted(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	verdict := mustAddRecipient(t, a, "s1", "Dest@Local.Example.")
	if !verdict.Accepted || verdict.Duplicate {
		t.Fatalf("local recipient verdict = %+v, want accepted", verdict)
	}
	if verdict.Domain != "local.example" {
		t.Fatalf("recipient domain = %q, want local.example", verdict.Domain)
	}
	if stats := a.Stats(); stats.Accepted != 1 || stats.Rejected != 0 {
		t.Fatalf("stats = %+v, want one acceptance", stats)
	}
}

func TestAuthenticatedExternalRecipientAccepted(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	if _, err := a.Authenticate("s1", "assertion-1"); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	verdict := mustAddRecipient(t, a, "s1", "target@remote.example")
	if !verdict.Accepted {
		t.Fatalf("authenticated external recipient = %+v, want accepted", verdict)
	}
	if stats := a.Stats(); stats.Accepted != 1 {
		t.Fatalf("accepted count = %d, want 1", stats.Accepted)
	}
}

func TestPerRecipientDecisionsIndependent(t *testing.T) {
	a := newRelay(8)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	first := mustAddRecipient(t, a, "s1", "one@local.example")
	second := mustAddRecipient(t, a, "s1", "two@remote.example")
	third := mustAddRecipient(t, a, "s1", "three@local.example")
	if !first.Accepted || second.Accepted || !third.Accepted {
		t.Fatalf("per-recipient verdicts = %+v/%+v/%+v, want accept/reject/accept", first, second, third)
	}
	stats := a.Stats()
	if stats.Accepted != 2 || stats.Rejected != 1 {
		t.Fatalf("stats = %+v, want two accepted and one rejected", stats)
	}
	permit, err := a.BeginData("s1")
	if err != nil {
		t.Fatalf("BeginData failed: %v", err)
	}
	if len(permit.Recipients) != 2 || permit.Recipients[0] != "one@local.example" || permit.Recipients[1] != "three@local.example" {
		t.Fatalf("permit recipients = %v, want the two accepted addresses", permit.Recipients)
	}
}

func TestDuplicateRecipientNotDoubleCounted(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	mustAddRecipient(t, a, "s1", "dest@local.example")
	duplicate := mustAddRecipient(t, a, "s1", "DEST@local.example")
	if !duplicate.Duplicate || duplicate.Accepted {
		t.Fatalf("duplicate verdict = %+v, want duplicate", duplicate)
	}
	recipients, err := a.Recipients("s1")
	if err != nil {
		t.Fatalf("Recipients failed: %v", err)
	}
	if len(recipients) != 1 {
		t.Fatalf("recipients = %v, want one distinct address", recipients)
	}
	stats := a.Stats()
	if stats.Accepted != 1 || stats.Duplicates != 1 {
		t.Fatalf("stats = %+v, want one accepted and one duplicate", stats)
	}
}

func TestRecipientBudget(t *testing.T) {
	a := newRelay(2)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	mustAddRecipient(t, a, "s1", "one@local.example")
	mustAddRecipient(t, a, "s1", "two@local.example")
	if _, err := a.AddRecipient("s1", "three@local.example"); !errors.Is(err, impl.ErrRecipientBudget) {
		t.Fatalf("third recipient error = %v, want ErrRecipientBudget", err)
	}
	recipients, err := a.Recipients("s1")
	if err != nil {
		t.Fatalf("Recipients failed: %v", err)
	}
	if len(recipients) != 2 {
		t.Fatalf("recipients at budget = %v, want two", recipients)
	}
	if stats := a.Stats(); stats.Accepted != 2 {
		t.Fatalf("accepted at budget = %d, want 2", stats.Accepted)
	}
}

func TestBeginDataRequiresAcceptedRecipient(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	if _, err := a.BeginData("s1"); !errors.Is(err, impl.ErrNoRecipients) {
		t.Fatalf("empty begin data error = %v, want ErrNoRecipients", err)
	}
	mustAddRecipient(t, a, "s1", "dest@local.example")
	permit, err := a.BeginData("s1")
	if err != nil {
		t.Fatalf("BeginData failed: %v", err)
	}
	if len(permit.Recipients) != 1 || permit.Recipients[0] != "dest@local.example" {
		t.Fatalf("permit = %+v, want the accepted recipient", permit)
	}
	state, ok := a.Session("s1")
	if !ok || !state.DataPermitted || state.Phase != "data" {
		t.Fatalf("session after begin data = %+v/%v, want data phase", state, ok)
	}
	if _, err := a.BeginData("s1"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("second begin data error = %v, want ErrInvalidState", err)
	}
	if _, err := a.AddRecipient("s1", "late@local.example"); !errors.Is(err, impl.ErrInvalidState) {
		t.Fatalf("recipient after data error = %v, want ErrInvalidState", err)
	}
}

func TestCloseSessionClearsState(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	if err := a.CloseSession("s1"); err != nil {
		t.Fatalf("CloseSession failed: %v", err)
	}
	if _, ok := a.Session("s1"); ok {
		t.Fatal("closed session is still returned")
	}
	if err := a.CloseSession("s1"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("second close error = %v, want ErrSessionNotFound", err)
	}
	if _, err := a.AddRecipient("s1", "dest@local.example"); !errors.Is(err, impl.ErrSessionNotFound) {
		t.Fatalf("recipient after close error = %v, want ErrSessionNotFound", err)
	}
}

func TestConcurrentAddRecipientsAtomic(t *testing.T) {
	a := newRelay(32)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustDeclareSender(t, a, "s1", "user@remote.example")
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			recipient := "dest" + string(rune('a'+i)) + "@local.example"
			_, err := a.AddRecipient("s1", recipient)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent recipient error = %v, want nil", err)
		}
	}
	recipients, err := a.Recipients("s1")
	if err != nil {
		t.Fatalf("Recipients failed: %v", err)
	}
	if len(recipients) != workers {
		t.Fatalf("recipients = %d, want %d", len(recipients), workers)
	}
	if stats := a.Stats(); stats.Accepted != workers {
		t.Fatalf("accepted = %d, want %d", stats.Accepted, workers)
	}
}

func TestSnapshotRestorePreservesSessions(t *testing.T) {
	a := newRelay(8)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	mustOpenSession(t, a, "s2", "client-2")
	mustDeclareSender(t, a, "s1", "user@local.example")
	if _, err := a.Authenticate("s1", "assertion-1"); err != nil {
		t.Fatalf("Authenticate failed: %v", err)
	}
	mustAddRecipient(t, a, "s1", "one@local.example")
	mustAddRecipient(t, a, "s1", "two@remote.example")
	mustDeclareSender(t, a, "s2", "user@remote.example")
	mustAddRecipient(t, a, "s2", "three@remote.example")
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newRelay(2)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if domains := restored.LocalDomains(); len(domains) != 1 || domains[0] != "local.example" {
		t.Fatalf("restored local domains = %v, want local.example", domains)
	}
	first, ok := restored.Session("s1")
	if !ok || !first.Authenticated || len(first.Accepted) != 2 {
		t.Fatalf("restored s1 = %+v/%v, want authenticated with two accepted", first, ok)
	}
	second, ok := restored.Session("s2")
	if !ok || second.Authenticated || len(second.Accepted) != 0 {
		t.Fatalf("restored s2 = %+v/%v, want unauthenticated with no accepted recipients", second, ok)
	}
	permit, err := restored.BeginData("s1")
	if err != nil {
		t.Fatalf("BeginData after restore failed: %v", err)
	}
	if len(permit.Recipients) != 2 {
		t.Fatalf("permit after restore = %+v, want two recipients", permit)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newRelay(4)
	mustAddLocal(t, a, "local.example")
	mustOpenSession(t, a, "s1", "client-1")
	if err := a.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if _, ok := a.Session("s1"); !ok {
		t.Fatal("bad restore removed the existing session")
	}
	if domains := a.LocalDomains(); len(domains) != 1 {
		t.Fatalf("local domains after bad restore = %v, want one", domains)
	}
}
