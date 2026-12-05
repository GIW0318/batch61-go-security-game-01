package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-07"
)

var arbiterNow = time.Date(2026, 11, 2, 10, 0, 0, 0, time.UTC)

func newArbiter(t *testing.T, recipient string) *impl.SubjectConfirmationArbiter {
	t.Helper()
	a, err := impl.NewSubjectConfirmationArbiter(impl.ArbiterConfig{Recipient: recipient})
	if err != nil {
		t.Fatalf("NewSubjectConfirmationArbiter(%q) failed: %v", recipient, err)
	}
	a.SetNow(arbiterNow)
	return a
}

func validBearer(method, recipient string) impl.SubjectConfirmation {
	return impl.SubjectConfirmation{
		Method:       method,
		Recipient:    recipient,
		NotBefore:    arbiterNow.Add(-time.Minute),
		NotOnOrAfter: arbiterNow.Add(time.Minute),
	}
}

func TestNewValidatesRecipientAndReportsKnownMethods(t *testing.T) {
	if _, err := impl.NewSubjectConfirmationArbiter(impl.ArbiterConfig{Recipient: " "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipient error = %v, want ErrInvalidRequest", err)
	}
	a := newArbiter(t, "https://sp.example/acs")
	if a.Config().Recipient != "https://sp.example/acs" {
		t.Fatalf("Config = %+v, want the local recipient", a.Config())
	}
	methods := a.KnownMethods()
	if len(methods) != 3 || methods[0] != impl.MethodHolderOfKey {
		t.Fatalf("KnownMethods = %v, want three methods starting with holder-of-key", methods)
	}
}

func TestRankOrdersConfirmationMethods(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	holder, ok := a.Rank(impl.MethodHolderOfKey)
	if !ok || holder != 3 {
		t.Fatalf("Rank(holder-of-key) = %d/%v, want 3/true", holder, ok)
	}
	sender, ok := a.Rank(impl.MethodSenderVouches)
	if !ok || sender != 2 {
		t.Fatalf("Rank(sender-vouches) = %d/%v, want 2/true", sender, ok)
	}
	bearer, ok := a.Rank(impl.MethodBearer)
	if !ok || bearer != 1 {
		t.Fatalf("Rank(bearer) = %d/%v, want 1/true", bearer, ok)
	}
	if rank, ok := a.Rank("x509"); ok || rank != 0 {
		t.Fatalf("Rank(x509) = %d/%v, want 0/false", rank, ok)
	}
}

func TestRegisterAndRevokeKeys(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank key error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("repeated RegisterKey failed: %v", err)
	}
	if stats := a.Stats(); stats.RegisteredKeys != 1 {
		t.Fatalf("registered keys = %d, want 1", stats.RegisteredKeys)
	}
	if err := a.RevokeKey("key-ghost"); !errors.Is(err, impl.ErrKeyNotRegistered) {
		t.Fatalf("revoke unknown key error = %v, want ErrKeyNotRegistered", err)
	}
	if err := a.RevokeKey("key-1"); err != nil {
		t.Fatalf("RevokeKey failed: %v", err)
	}
	if stats := a.Stats(); stats.RegisteredKeys != 0 {
		t.Fatalf("registered keys after revoke = %d, want 0", stats.RegisteredKeys)
	}
}

func TestConfirmChoosesStrongestUsableCandidate(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	assertion := impl.Assertion{
		AssertionID: "assertion-1",
		Issuer:      "idp.example",
		SubjectID:   "subject-1",
		Confirmations: []impl.SubjectConfirmation{
			validBearer(impl.MethodBearer, "https://sp.example/acs"),
			{
				Method:       impl.MethodHolderOfKey,
				Recipient:    "https://sp.example/acs",
				NotBefore:    arbiterNow.Add(-time.Minute),
				NotOnOrAfter: arbiterNow.Add(time.Minute),
				KeyID:        "key-1",
			},
		},
	}
	decision, err := a.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	if !decision.Confirmed || decision.Method != impl.MethodHolderOfKey || decision.KeyID != "key-1" {
		t.Fatalf("decision = %+v, want a confirmed holder-of-key result with key-1", decision)
	}
	if decision.CandidateIndex != 1 || decision.SubjectID != "subject-1" {
		t.Fatalf("decision identity = %+v, want candidate 1 and subject-1", decision)
	}
	if !decision.ConfirmedAt.Equal(arbiterNow) || decision.Reason != impl.ReasonConfirmed {
		t.Fatalf("decision metadata = %+v, want the module clock and confirmed reason", decision)
	}
}

func TestConfirmFallsBackToSenderVouches(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	assertion := impl.Assertion{
		AssertionID:   "assertion-2",
		Issuer:        "idp.example",
		SubjectID:     "subject-2",
		Confirmations: []impl.SubjectConfirmation{validBearer(impl.MethodSenderVouches, "https://sp.example/acs")},
	}
	decision, err := a.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	if !decision.Confirmed || decision.Method != impl.MethodSenderVouches || decision.KeyID != "" {
		t.Fatalf("decision = %+v, want a confirmed sender-vouches result", decision)
	}
	if decision.CandidateIndex != 0 {
		t.Fatalf("candidate index = %d, want 0", decision.CandidateIndex)
	}
}

func TestConfirmRejectsHolderCandidateWithoutKeyMaterial(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	assertion := impl.Assertion{
		AssertionID: "assertion-3",
		Issuer:      "idp.example",
		SubjectID:   "subject-3",
		Confirmations: []impl.SubjectConfirmation{
			validBearer(impl.MethodBearer, "https://sp.example/acs"),
			{
				Method:       impl.MethodHolderOfKey,
				Recipient:    "https://sp.example/acs",
				NotBefore:    arbiterNow.Add(-time.Minute),
				NotOnOrAfter: arbiterNow.Add(time.Minute),
			},
		},
	}
	if _, err := a.Confirm(assertion); !errors.Is(err, impl.ErrDowngradeRisk) {
		t.Fatalf("missing key material error = %v, want ErrDowngradeRisk", err)
	}
	if stats := a.Stats(); stats.Confirmed != 0 || stats.Rejected != 1 {
		t.Fatalf("stats after downgrade rejection = %+v, want zero confirmed and one rejected", stats)
	}
}

func TestConfirmRejectsHolderCandidateWithUnregisteredKey(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	assertion := impl.Assertion{
		AssertionID: "assertion-4",
		Issuer:      "idp.example",
		SubjectID:   "subject-4",
		Confirmations: []impl.SubjectConfirmation{
			validBearer(impl.MethodBearer, "https://sp.example/acs"),
			{
				Method:       impl.MethodHolderOfKey,
				Recipient:    "https://sp.example/acs",
				NotBefore:    arbiterNow.Add(-time.Minute),
				NotOnOrAfter: arbiterNow.Add(time.Minute),
				KeyID:        "key-ghost",
			},
		},
	}
	if _, err := a.Confirm(assertion); !errors.Is(err, impl.ErrKeyNotRegistered) {
		t.Fatalf("unregistered key error = %v, want ErrKeyNotRegistered", err)
	}
}

func TestConfirmRequiresExactRecipient(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	assertion := impl.Assertion{
		AssertionID:   "assertion-5",
		Issuer:        "idp.example",
		SubjectID:     "subject-5",
		Confirmations: []impl.SubjectConfirmation{validBearer(impl.MethodBearer, "https://sp.example/acs/")},
	}
	decision, err := a.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	if decision.Confirmed || decision.Reason != impl.ReasonNoUsableCandidate {
		t.Fatalf("decision = %+v, want rejection with %q", decision, impl.ReasonNoUsableCandidate)
	}
}

func TestConfirmChecksCandidateWindows(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	expired := impl.Assertion{
		AssertionID: "assertion-6",
		Issuer:      "idp.example",
		SubjectID:   "subject-6",
		Confirmations: []impl.SubjectConfirmation{{
			Method:       impl.MethodBearer,
			Recipient:    "https://sp.example/acs",
			NotBefore:    arbiterNow.Add(-2 * time.Minute),
			NotOnOrAfter: arbiterNow,
		}},
	}
	decision, err := a.Confirm(expired)
	if err != nil {
		t.Fatalf("Confirm expired failed: %v", err)
	}
	if decision.Confirmed || decision.Reason != impl.ReasonNoUsableCandidate {
		t.Fatalf("expired decision = %+v, want rejection with %q", decision, impl.ReasonNoUsableCandidate)
	}
	future := impl.Assertion{
		AssertionID: "assertion-7",
		Issuer:      "idp.example",
		SubjectID:   "subject-7",
		Confirmations: []impl.SubjectConfirmation{{
			Method:       impl.MethodBearer,
			Recipient:    "https://sp.example/acs",
			NotBefore:    arbiterNow.Add(time.Minute),
			NotOnOrAfter: arbiterNow.Add(2 * time.Minute),
		}},
	}
	if decision, err = a.Confirm(future); err != nil {
		t.Fatalf("Confirm future failed: %v", err)
	}
	if decision.Confirmed {
		t.Fatalf("future decision = %+v, want rejection", decision)
	}
	open := impl.Assertion{
		AssertionID:   "assertion-8",
		Issuer:        "idp.example",
		SubjectID:     "subject-8",
		Confirmations: []impl.SubjectConfirmation{{Method: impl.MethodBearer, Recipient: "https://sp.example/acs"}},
	}
	decision, err = a.Confirm(open)
	if err != nil {
		t.Fatalf("Confirm open window failed: %v", err)
	}
	if !decision.Confirmed || !decision.ConfirmedAt.Equal(arbiterNow) {
		t.Fatalf("open-window decision = %+v, want a confirmation at the module clock", decision)
	}
}

func TestConfirmRejectsMalformedAssertion(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	candidate := validBearer(impl.MethodBearer, "https://sp.example/acs")
	if _, err := a.Confirm(impl.Assertion{Issuer: "idp.example", SubjectID: "subject-1", Confirmations: []impl.SubjectConfirmation{candidate}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank assertion id error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Confirm(impl.Assertion{AssertionID: "a", Issuer: " ", SubjectID: "subject-1", Confirmations: []impl.SubjectConfirmation{candidate}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Confirm(impl.Assertion{AssertionID: "a", Issuer: "idp.example", SubjectID: " ", Confirmations: []impl.SubjectConfirmation{candidate}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	if _, err := a.Confirm(impl.Assertion{AssertionID: "a", Issuer: "idp.example", SubjectID: "subject-1"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty candidate list error = %v, want ErrInvalidRequest", err)
	}
}

func TestConfirmIgnoresUnknownMethodWithMismatchedRecipient(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	assertion := impl.Assertion{
		AssertionID:   "assertion-9",
		Issuer:        "idp.example",
		SubjectID:     "subject-9",
		Confirmations: []impl.SubjectConfirmation{validBearer("x509", "https://other.example/acs")},
	}
	decision, err := a.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm failed: %v", err)
	}
	if decision.Confirmed {
		t.Fatalf("decision = %+v, want a rejection", decision)
	}
}

func TestConfirmResultIsOrderIndependent(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	holder := impl.SubjectConfirmation{
		Method:       impl.MethodHolderOfKey,
		Recipient:    "https://sp.example/acs",
		NotBefore:    arbiterNow.Add(-time.Minute),
		NotOnOrAfter: arbiterNow.Add(time.Minute),
		KeyID:        "key-1",
	}
	bearer := validBearer(impl.MethodBearer, "https://sp.example/acs")
	forward := impl.Assertion{AssertionID: "assertion-10", Issuer: "idp.example", SubjectID: "subject-10", Confirmations: []impl.SubjectConfirmation{bearer, holder}}
	reverse := impl.Assertion{AssertionID: "assertion-10", Issuer: "idp.example", SubjectID: "subject-10", Confirmations: []impl.SubjectConfirmation{holder, bearer}}
	first, err := a.Confirm(forward)
	if err != nil {
		t.Fatalf("Confirm forward failed: %v", err)
	}
	second, err := a.Confirm(reverse)
	if err != nil {
		t.Fatalf("Confirm reverse failed: %v", err)
	}
	if first.Method != second.Method || first.KeyID != second.KeyID || !first.Confirmed || !second.Confirmed {
		t.Fatalf("decisions diverged: %+v vs %+v", first, second)
	}
	if first.Method != impl.MethodHolderOfKey {
		t.Fatalf("selected method = %q, want holder-of-key", first.Method)
	}
}

func TestConfirmAtomicallyCountsConcurrentConfirmations(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	assertion := impl.Assertion{
		AssertionID: "assertion-11",
		Issuer:      "idp.example",
		SubjectID:   "subject-11",
		Confirmations: []impl.SubjectConfirmation{{
			Method:       impl.MethodHolderOfKey,
			Recipient:    "https://sp.example/acs",
			NotBefore:    arbiterNow.Add(-time.Minute),
			NotOnOrAfter: arbiterNow.Add(time.Minute),
			KeyID:        "key-1",
		}},
	}
	const workers = 16
	var wg sync.WaitGroup
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := a.Confirm(assertion)
			if err != nil {
				failures <- err
				return
			}
			if !decision.Confirmed || decision.Method != impl.MethodHolderOfKey {
				failures <- impl.ErrInvalidRequest
			}
		}()
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent confirm failed: %v", err)
	}
	stats := a.Stats()
	if stats.Evaluations != workers || stats.Confirmed != workers {
		t.Fatalf("stats = %+v, want %d evaluations and confirmations", stats, workers)
	}
}

func TestStatsCountConfirmationOutcomes(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	holder := impl.Assertion{
		AssertionID: "assertion-12",
		Issuer:      "idp.example",
		SubjectID:   "subject-12",
		Confirmations: []impl.SubjectConfirmation{{
			Method:       impl.MethodHolderOfKey,
			Recipient:    "https://sp.example/acs",
			NotBefore:    arbiterNow.Add(-time.Minute),
			NotOnOrAfter: arbiterNow.Add(time.Minute),
			KeyID:        "key-1",
		}},
	}
	if _, err := a.Confirm(holder); err != nil {
		t.Fatalf("holder confirmation failed: %v", err)
	}
	bearer := impl.Assertion{AssertionID: "assertion-13", Issuer: "idp.example", SubjectID: "subject-13", Confirmations: []impl.SubjectConfirmation{validBearer(impl.MethodBearer, "https://sp.example/acs")}}
	if _, err := a.Confirm(bearer); err != nil {
		t.Fatalf("bearer confirmation failed: %v", err)
	}
	mismatch := impl.Assertion{AssertionID: "assertion-14", Issuer: "idp.example", SubjectID: "subject-14", Confirmations: []impl.SubjectConfirmation{validBearer(impl.MethodBearer, "https://other.example/acs")}}
	if _, err := a.Confirm(mismatch); err != nil {
		t.Fatalf("mismatched confirmation failed: %v", err)
	}
	stats := a.Stats()
	if stats.Evaluations != 3 || stats.Confirmed != 2 || stats.Rejected != 1 || stats.RegisteredKeys != 1 {
		t.Fatalf("stats = %+v, want 3 evaluations, 2 confirmed, 1 rejected, 1 key", stats)
	}
	if stats.MethodUses[impl.MethodHolderOfKey] != 1 || stats.MethodUses[impl.MethodBearer] != 1 {
		t.Fatalf("method uses = %v, want one holder-of-key and one bearer", stats.MethodUses)
	}
}

func TestSnapshotRestorePreservesArbiter(t *testing.T) {
	a := newArbiter(t, "https://sp.example/acs")
	if err := a.RegisterKey("key-1"); err != nil {
		t.Fatalf("RegisterKey failed: %v", err)
	}
	assertion := impl.Assertion{
		AssertionID: "assertion-15",
		Issuer:      "idp.example",
		SubjectID:   "subject-15",
		Confirmations: []impl.SubjectConfirmation{{
			Method:       impl.MethodHolderOfKey,
			Recipient:    "https://sp.example/acs",
			NotBefore:    arbiterNow.Add(-time.Minute),
			NotOnOrAfter: arbiterNow.Add(time.Minute),
			KeyID:        "key-1",
		}},
	}
	if _, err := a.Confirm(assertion); err != nil {
		t.Fatalf("Confirm before snapshot failed: %v", err)
	}
	before := a.Stats()
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newArbiter(t, "https://other.example/acs")
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().Recipient != "https://sp.example/acs" {
		t.Fatalf("restored recipient = %q, want the snapshot recipient", restored.Config().Recipient)
	}
	restoredStats := restored.Stats()
	if restoredStats.Evaluations != before.Evaluations || restoredStats.Confirmed != before.Confirmed || restoredStats.Rejected != before.Rejected || restoredStats.RegisteredKeys != before.RegisteredKeys {
		t.Fatalf("restored stats = %+v, want %+v", restoredStats, before)
	}
	decision, err := restored.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm after restore failed: %v", err)
	}
	if !decision.Confirmed || decision.KeyID != "key-1" {
		t.Fatalf("restored decision = %+v, want a confirmed holder-of-key result", decision)
	}
	if err := restored.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	again, err := restored.Confirm(assertion)
	if err != nil {
		t.Fatalf("Confirm after bad restore failed: %v", err)
	}
	if !again.Confirmed {
		t.Fatalf("decision after bad restore = %+v, want confirmed", again)
	}
}
