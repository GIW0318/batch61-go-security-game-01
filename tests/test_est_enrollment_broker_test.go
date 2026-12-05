package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-auth-11"
)

var estNow = time.Date(2026, 11, 18, 9, 0, 0, 0, time.UTC)

func estConfig() impl.EstConfig {
	return impl.EstConfig{
		IssuerName:         "issuer-1",
		RootName:           "root-1",
		CertValidity:       24 * time.Hour,
		PasscodeValidity:   time.Hour,
		SuspendTTL:         time.Hour,
		AllowedSANPrefixes: []string{"dns:"},
	}
}

func newEstBroker(cfg impl.EstConfig) *impl.EstEnrollmentBroker {
	b := impl.NewEstEnrollmentBroker(cfg)
	b.SetNow(estNow)
	return b
}

func estRequest() impl.EnrollmentRequest {
	return impl.EnrollmentRequest{
		DeviceID: "dev-1",
		Subject:  "device-1",
		SANs:     []string{"dns:dev-1.example"},
		Passcode: "pass-1",
	}
}

func issueEstPasscode(t *testing.T, b *impl.EstEnrollmentBroker, deviceID, passcode string, expiresAt time.Time) {
	t.Helper()
	if err := b.IssuePasscode(deviceID, passcode, expiresAt); err != nil {
		t.Fatalf("IssuePasscode(%q, %q) failed: %v", deviceID, passcode, err)
	}
}

func mustEnroll(t *testing.T, b *impl.EstEnrollmentBroker, req impl.EnrollmentRequest) impl.EnrollmentResult {
	t.Helper()
	res, err := b.Submit(req)
	if err != nil {
		t.Fatalf("Submit(%+v) failed: %v", req, err)
	}
	return res
}

func TestSubmitValidatesRequest(t *testing.T) {
	b := newEstBroker(estConfig())
	if _, err := b.Submit(impl.EnrollmentRequest{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty request error = %v, want ErrInvalidRequest", err)
	}
	bad := estRequest()
	bad.Subject = " "
	if _, err := b.Submit(bad); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank subject error = %v, want ErrInvalidRequest", err)
	}
	bad = estRequest()
	bad.SANs = []string{"dns:dev-1.example", ""}
	if _, err := b.Submit(bad); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device name error = %v, want ErrInvalidRequest", err)
	}
	if stats := b.Stats(); stats.Devices != 0 || stats.Issued != 0 {
		t.Fatalf("stats after invalid submissions = %+v, want empty broker", stats)
	}
}

func TestIssuePasscodeValidationAndDuplicates(t *testing.T) {
	b := newEstBroker(estConfig())
	if err := b.IssuePasscode("", "pass-1", estNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank device error = %v, want ErrInvalidRequest", err)
	}
	if err := b.IssuePasscode("dev-1", " ", estNow.Add(time.Hour)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank passcode error = %v, want ErrInvalidRequest", err)
	}
	if err := b.IssuePasscode("dev-1", "pass-1", estNow); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("past expiry error = %v, want ErrInvalidRequest", err)
	}
	if err := b.IssuePasscode("dev-1", "pass-1", estNow.Add(time.Hour)); err != nil {
		t.Fatalf("first IssuePasscode failed: %v", err)
	}
	if err := b.IssuePasscode("dev-1", "pass-1", estNow.Add(2*time.Hour)); !errors.Is(err, impl.ErrPasscodeExists) {
		t.Fatalf("duplicate passcode error = %v, want ErrPasscodeExists", err)
	}
	if err := b.IssuePasscode("dev-1", "pass-2", estNow.Add(time.Hour)); err != nil {
		t.Fatalf("second IssuePasscode failed: %v", err)
	}
	if stats := b.Stats(); stats.PasscodesIssued != 2 || stats.PasscodesSpent != 0 {
		t.Fatalf("passcode stats = %+v, want two issued and none spent", stats)
	}
}

func TestFirstEnrollmentRequiresValidPasscode(t *testing.T) {
	b := newEstBroker(estConfig())
	if _, err := b.Submit(estRequest()); !errors.Is(err, impl.ErrPasscodeInvalid) {
		t.Fatalf("missing passcode error = %v, want ErrPasscodeInvalid", err)
	}
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(10*time.Minute))
	b.SetNow(estNow.Add(20 * time.Minute))
	if _, err := b.Submit(estRequest()); !errors.Is(err, impl.ErrPasscodeInvalid) {
		t.Fatalf("expired passcode error = %v, want ErrPasscodeInvalid", err)
	}
	if stats := b.Stats(); stats.Issued != 0 || stats.PasscodesSpent != 0 {
		t.Fatalf("stats after rejected enrollment = %+v, want no issue", stats)
	}
}

func TestFirstEnrollmentIssuesGenerationOne(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	res := mustEnroll(t, b, estRequest())
	if res.Generation != 1 || res.Serial == "" {
		t.Fatalf("result = %+v, want generation 1 with a serial", res)
	}
	if res.Subject != "device-1" || res.Issuer != "issuer-1" {
		t.Fatalf("result identity = %+v, want device-1 issued by issuer-1", res)
	}
	if len(res.Chain) != 2 || res.Chain[0] != "issuer-1" || res.Chain[1] != "root-1" {
		t.Fatalf("issuer chain = %v, want issuer-1 then root-1", res.Chain)
	}
	if !res.NotBefore.Equal(estNow) || !res.NotAfter.Equal(estNow.Add(24*time.Hour)) {
		t.Fatalf("validity = %v..%v, want now..now+24h", res.NotBefore, res.NotAfter)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.State != "issued" || record.ActiveSerial != res.Serial || record.Generation != 1 {
		t.Fatalf("status = %+v/%v, want issued generation 1", record, ok)
	}
	cert, ok := b.Cert(res.Serial)
	if !ok || cert.Status != "active" || cert.Generation != 1 || cert.DeviceID != "dev-1" {
		t.Fatalf("cert = %+v/%v, want active generation 1 of dev-1", cert, ok)
	}
	stats := b.Stats()
	if stats.Devices != 1 || stats.Issued != 1 || stats.PasscodesIssued != 1 || stats.PasscodesSpent != 1 {
		t.Fatalf("stats = %+v, want one device issued with one spent passcode", stats)
	}
}

func TestPasscodeIsSingleUse(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	if _, err := b.Submit(estRequest()); !errors.Is(err, impl.ErrPasscodeSpent) {
		t.Fatalf("second submit error = %v, want ErrPasscodeSpent", err)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.ActiveSerial != first.Serial || record.Generation != 1 {
		t.Fatalf("status after reuse = %+v/%v, want unchanged generation 1", record, ok)
	}
	if stats := b.Stats(); stats.Issued != 1 || stats.PasscodesSpent != 1 {
		t.Fatalf("stats after reuse = %+v, want one issued and one spent", stats)
	}
}

func TestReenrollmentAdvancesGeneration(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial
	second := mustEnroll(t, b, req)
	if second.Generation != 2 || second.Serial == first.Serial {
		t.Fatalf("re-enrollment = %+v, want generation 2 with a fresh serial", second)
	}
	old, ok := b.Cert(first.Serial)
	if !ok || old.Status != "replaced" {
		t.Fatalf("old cert = %+v/%v, want replaced", old, ok)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.Generation != 2 || record.ActiveSerial != second.Serial {
		t.Fatalf("status = %+v/%v, want generation 2", record, ok)
	}
	if _, err := b.Submit(req); !errors.Is(err, impl.ErrCertReplaced) {
		t.Fatalf("reuse of replaced cert error = %v, want ErrCertReplaced", err)
	}
}

func TestReenrollmentRejectsMismatchedOldCertificate(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	issueEstPasscode(t, b, "dev-2", "pass-2", estNow.Add(time.Hour))
	otherReq := impl.EnrollmentRequest{
		DeviceID: "dev-2",
		Subject:  "device-2",
		SANs:     []string{"dns:dev-2.example"},
		Passcode: "pass-2",
	}
	other := mustEnroll(t, b, otherReq)
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = "serial-missing"
	if _, err := b.Submit(req); !errors.Is(err, impl.ErrCertUnknown) {
		t.Fatalf("unknown old cert error = %v, want ErrCertUnknown", err)
	}
	req.OldSerial = other.Serial
	if _, err := b.Submit(req); !errors.Is(err, impl.ErrOldCertMismatch) {
		t.Fatalf("foreign cert error = %v, want ErrOldCertMismatch", err)
	}
	req.OldSerial = first.Serial
	req.Subject = "device-other"
	if _, err := b.Submit(req); !errors.Is(err, impl.ErrOldCertMismatch) {
		t.Fatalf("subject mismatch error = %v, want ErrOldCertMismatch", err)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.Generation != 1 || record.ActiveSerial != first.Serial {
		t.Fatalf("status after rejected re-enrollments = %+v/%v, want generation 1", record, ok)
	}
}

func TestRevokedCertificateForcesFirstTimePath(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	if err := b.Revoke(first.Serial); err != nil {
		t.Fatalf("Revoke failed: %v", err)
	}
	if _, ok := b.Cert(first.Serial); !ok {
		t.Fatal("revoked certificate disappeared")
	}
	if err := b.Revoke("serial-missing"); !errors.Is(err, impl.ErrCertUnknown) {
		t.Fatalf("unknown revoke error = %v, want ErrCertUnknown", err)
	}
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial
	if _, err := b.Submit(req); !errors.Is(err, impl.ErrCertRevoked) {
		t.Fatalf("revoked old cert error = %v, want ErrCertRevoked", err)
	}
	issueEstPasscode(t, b, "dev-1", "pass-2", estNow.Add(time.Hour))
	fresh := estRequest()
	fresh.Passcode = "pass-2"
	res := mustEnroll(t, b, fresh)
	if res.Generation != 2 {
		t.Fatalf("first-time path generation = %d, want 2", res.Generation)
	}
}

func TestRollbackOnlyAcceptsActiveCertificate(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial
	second := mustEnroll(t, b, req)
	if err := b.Rollback("dev-1", first.Serial); !errors.Is(err, impl.ErrGenerationRollback) {
		t.Fatalf("rollback to old generation error = %v, want ErrGenerationRollback", err)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.ActiveSerial != second.Serial || record.Generation != 2 {
		t.Fatalf("status after rejected rollback = %+v/%v, want generation 2", record, ok)
	}
	if err := b.Rollback("dev-1", second.Serial); err != nil {
		t.Fatalf("rollback to active certificate failed: %v", err)
	}
	if err := b.Rollback("dev-missing", second.Serial); !errors.Is(err, impl.ErrDeviceUnknown) {
		t.Fatalf("unknown device rollback error = %v, want ErrDeviceUnknown", err)
	}
	if err := b.Rollback("dev-1", "serial-missing"); !errors.Is(err, impl.ErrCertUnknown) {
		t.Fatalf("unknown cert rollback error = %v, want ErrCertUnknown", err)
	}
}

func TestConcurrentPasscodeSubmissionIssuesOnce(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))

	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.Submit(estRequest())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	success := 0
	spent := 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrPasscodeSpent):
			spent++
		default:
			t.Fatalf("unexpected concurrent submit error = %v", err)
		}
	}
	if success != 1 || spent != workers-1 {
		t.Fatalf("concurrent results = %d success/%d spent, want 1/%d", success, spent, workers-1)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.Generation != 1 || record.State != "issued" {
		t.Fatalf("status after concurrent submit = %+v/%v, want generation 1", record, ok)
	}
	if stats := b.Stats(); stats.Issued != 1 || stats.PasscodesSpent != 1 {
		t.Fatalf("stats after concurrent submit = %+v, want one issue", stats)
	}
}

func TestConcurrentReenrollmentIssuesOnce(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	serial := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := b.Submit(req)
			errs <- err
			serial <- res.Serial
		}()
	}
	wg.Wait()
	close(errs)
	close(serial)
	success := 0
	replaced := 0
	for err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, impl.ErrCertReplaced):
			replaced++
		default:
			t.Fatalf("unexpected concurrent re-enrollment error = %v", err)
		}
	}
	if success != 1 || replaced != workers-1 {
		t.Fatalf("concurrent re-enrollment = %d success/%d replaced, want 1/%d", success, replaced, workers-1)
	}
	var issued string
	for s := range serial {
		if s != "" {
			if issued != "" && issued != s {
				t.Fatalf("two different serials issued: %q and %q", issued, s)
			}
			issued = s
		}
	}
	record, ok := b.Status("dev-1")
	if !ok || record.Generation != 2 || record.ActiveSerial != issued {
		t.Fatalf("status after concurrent re-enrollment = %+v/%v, want generation 2", record, ok)
	}
}

func TestSnapshotRestorePreservesEnrollmentState(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial
	second := mustEnroll(t, b, req)
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEstBroker(estConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	record, ok := restored.Status("dev-1")
	if !ok || record.Generation != 2 || record.ActiveSerial != second.Serial {
		t.Fatalf("restored status = %+v/%v, want generation 2", record, ok)
	}
	old, ok := restored.Cert(first.Serial)
	if !ok || old.Status != "replaced" {
		t.Fatalf("restored old cert = %+v/%v, want replaced", old, ok)
	}
	retry := estRequest()
	retry.Passcode = ""
	retry.OldSerial = first.Serial
	if _, err := restored.Submit(retry); !errors.Is(err, impl.ErrCertReplaced) {
		t.Fatalf("replaced cert after restore error = %v, want ErrCertReplaced", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	next := mustEnroll(t, restored, req)
	if next.Generation != 3 {
		t.Fatalf("generation after restore = %d, want 3", next.Generation)
	}
}

func TestSnapshotRestoreKeepsSpentPasscode(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	mustEnroll(t, b, estRequest())
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newEstBroker(estConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if _, err := restored.Submit(estRequest()); !errors.Is(err, impl.ErrPasscodeSpent) {
		t.Fatalf("spent passcode after restore error = %v, want ErrPasscodeSpent", err)
	}
	if stats := restored.Stats(); stats.PasscodesSpent != 1 || stats.Issued != 1 {
		t.Fatalf("restored stats = %+v, want one issued and one spent", stats)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	b := newEstBroker(estConfig())
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	first := mustEnroll(t, b, estRequest())
	if err := b.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := b.Status("dev-1")
	if !ok || record.ActiveSerial != first.Serial || record.Generation != 1 {
		t.Fatalf("status after bad restore = %+v/%v, want generation 1", record, ok)
	}
	if cert, ok := b.Cert(first.Serial); !ok || cert.Status != "active" {
		t.Fatalf("cert after bad restore = %+v/%v, want active", cert, ok)
	}
	req := estRequest()
	req.Passcode = ""
	req.OldSerial = first.Serial
	second := mustEnroll(t, b, req)
	if second.Generation != 2 {
		t.Fatalf("generation after bad restore = %d, want 2", second.Generation)
	}
}

func TestConfigClockAndIssuerRegistration(t *testing.T) {
	cfg := estConfig()
	b := impl.NewEstEnrollmentBroker(cfg)
	if b.Config().IssuerName != "issuer-1" || b.Config().RootName != "root-1" {
		t.Fatalf("Config = %+v, want issuer-1 and root-1", b.Config())
	}
	if b.Config().CertValidity != 24*time.Hour || b.Config().SuspendTTL != time.Hour {
		t.Fatalf("Config durations = %+v, want 24h and 1h", b.Config())
	}
	b.SetNow(estNow)
	if err := b.RegisterIssuer(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank issuer error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterIssuer("issuer-2"); err != nil {
		t.Fatalf("RegisterIssuer failed: %v", err)
	}
	if err := b.IssuePasscode("dev-1", "pass-1", estNow); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("expiry equal to now error = %v, want ErrInvalidRequest", err)
	}
	issueEstPasscode(t, b, "dev-1", "pass-1", estNow.Add(time.Hour))
	res := mustEnroll(t, b, estRequest())
	if !res.NotBefore.Equal(estNow) || !res.NotAfter.Equal(estNow.Add(24*time.Hour)) {
		t.Fatalf("validity = %v..%v, want clock-based 24h", res.NotBefore, res.NotAfter)
	}
}
