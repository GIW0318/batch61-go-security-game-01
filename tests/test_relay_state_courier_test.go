package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-03"
)

func newCourier(maxValueBytes, maxRecords int) *impl.RelayStateCourier {
	return impl.NewRelayStateCourier(impl.CourierConfig{MaxValueBytes: maxValueBytes, MaxRecords: maxRecords})
}

func mustWhitelist(t *testing.T, c *impl.RelayStateCourier, targets ...string) {
	t.Helper()
	if err := c.SetWhitelist(targets); err != nil {
		t.Fatalf("SetWhitelist(%v) failed: %v", targets, err)
	}
}

func mustRegister(t *testing.T, c *impl.RelayStateCourier, requestID, value, target string, ttl int) impl.RelayRecord {
	t.Helper()
	record, err := c.Register(requestID, value, target, ttl)
	if err != nil {
		t.Fatalf("Register(%q, %q, %q, %d) failed: %v", requestID, value, target, ttl, err)
	}
	return record
}

func TestConfigStepAndWhitelist(t *testing.T) {
	c := newCourier(64, 4)
	cfg := c.Config()
	if cfg.MaxValueBytes != 64 || cfg.MaxRecords != 4 {
		t.Fatalf("Config = %+v, want 64 bytes and four records", cfg)
	}
	if c.Step() != 0 {
		t.Fatalf("initial step = %d, want 0", c.Step())
	}
	c.SetStep(3)
	if c.Step() != 3 {
		t.Fatalf("step after SetStep = %d, want 3", c.Step())
	}
	mustWhitelist(t, c, "/sso/a", "/sso/b")
	got := c.Whitelist()
	if len(got) != 2 || got[0] != "/sso/a" || got[1] != "/sso/b" {
		t.Fatalf("Whitelist = %v, want [/sso/a /sso/b]", got)
	}
	stats := c.Stats()
	if stats.Step != 3 || stats.Records != 0 || stats.Pending != 0 || stats.StoredBytes != 0 {
		t.Fatalf("stats = %+v, want an empty courier at step 3", stats)
	}
}

func TestSetWhitelistRejectsBadEntries(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a", "/sso/b")
	if err := c.SetWhitelist(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty whitelist error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetWhitelist([]string{" "}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if err := c.SetWhitelist([]string{"/sso/a", "/sso/a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate target error = %v, want ErrInvalidRequest", err)
	}
	if got := c.Whitelist(); len(got) != 2 {
		t.Fatalf("Whitelist after rejected updates = %v, want the original two targets", got)
	}
}

func TestRegisterValidatesIdentifiers(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	if _, err := c.Register("", "value", "/sso/a", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request identifier error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Register("request-1", "value", " ", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank target error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Register("request-1", "value", "/sso/a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero ttl error = %v, want ErrInvalidRequest", err)
	}
	if stats := c.Stats(); stats.Records != 0 || stats.Pending != 0 {
		t.Fatalf("stats after rejected registrations = %+v, want no records", stats)
	}
}

func TestRegisterRejectsTargetOutsideWhitelist(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	if _, err := c.Register("request-1", "value", "/sso/b", 1); !errors.Is(err, impl.ErrTargetNotAllowed) {
		t.Fatalf("unknown target error = %v, want ErrTargetNotAllowed", err)
	}
	if _, ok := c.Inspect("request-1"); ok {
		t.Fatal("rejected registration still created a record")
	}
	if stats := c.Stats(); stats.Records != 0 {
		t.Fatalf("stats = %+v, want no records", stats)
	}
}

func TestRegisterRejectsOverlongValue(t *testing.T) {
	c := newCourier(8, 4)
	mustWhitelist(t, c, "/sso/a")
	accepted := mustRegister(t, c, "request-1", "12345678", "/sso/a", 2)
	if len(accepted.Value) != 8 {
		t.Fatalf("accepted value length = %d, want 8", len(accepted.Value))
	}
	if _, err := c.Register("request-2", "123456789", "/sso/a", 2); !errors.Is(err, impl.ErrRelayValueTooLong) {
		t.Fatalf("overlong value error = %v, want ErrRelayValueTooLong", err)
	}
	if _, ok := c.Inspect("request-2"); ok {
		t.Fatal("overlong value was truncated and stored")
	}
	if stats := c.Stats(); stats.Records != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want exactly one stored record", stats)
	}
}

func TestRegisterStoresValueAndSteps(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	c.SetStep(4)
	const value = "a b%2F中"
	record := mustRegister(t, c, "request-1", value, "/sso/a", 3)
	if record.RequestID != "request-1" || record.Target != "/sso/a" {
		t.Fatalf("record identity = %+v, want request-1 and /sso/a", record)
	}
	if record.Value != value {
		t.Fatalf("record value = %q, want %q", record.Value, value)
	}
	if record.Phase != impl.RelayPending || record.RegisteredStep != 4 || record.ExpiresAtStep != 7 {
		t.Fatalf("record state = %+v, want pending at step 4 expiring at 7", record)
	}
	info, ok := c.Inspect("request-1")
	if !ok || info.Value != value || info.ExpiresAtStep != 7 {
		t.Fatalf("Inspect = %+v/%v, want the stored record", info, ok)
	}
	stats := c.Stats()
	if stats.Pending != 1 || stats.Records != 1 || stats.StoredBytes != len(value) || stats.Step != 4 {
		t.Fatalf("stats = %+v, want one pending record with %d bytes", stats, len(value))
	}
}

func TestDuplicateRegistrationKeepsOriginal(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	mustRegister(t, c, "request-1", "original", "/sso/a", 2)
	if _, err := c.Register("request-1", "replacement", "/sso/a", 2); !errors.Is(err, impl.ErrRequestExists) {
		t.Fatalf("duplicate registration error = %v, want ErrRequestExists", err)
	}
	info, ok := c.Inspect("request-1")
	if !ok || info.Value != "original" {
		t.Fatalf("record after duplicate = %+v/%v, want the original value", info, ok)
	}
	if stats := c.Stats(); stats.Records != 1 {
		t.Fatalf("stats = %+v, want one record", stats)
	}
}

func TestConsumeReturnsValueAndMarksConsumed(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	mustRegister(t, c, "request-1", "value-1", "/sso/a", 5)
	record, err := c.Consume("request-1", "/sso/a", true)
	if err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	if record.Value != "value-1" || record.Phase != impl.RelayConsumed {
		t.Fatalf("consumed record = %+v, want value-1 marked consumed", record)
	}
	info, ok := c.Inspect("request-1")
	if !ok || info.Phase != impl.RelayConsumed {
		t.Fatalf("record after consume = %+v/%v, want consumed", info, ok)
	}
	stats := c.Stats()
	if stats.Pending != 0 || stats.Consumed != 1 || stats.Records != 1 {
		t.Fatalf("stats = %+v, want one consumed record", stats)
	}
}

func TestConsumeRejectsUnknownAndTargetMismatch(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a", "/sso/b")
	if _, err := c.Consume("request-missing", "/sso/a", true); !errors.Is(err, impl.ErrRequestNotFound) {
		t.Fatalf("unknown consume error = %v, want ErrRequestNotFound", err)
	}
	mustRegister(t, c, "request-1", "value-1", "/sso/a", 5)
	if _, err := c.Consume("request-1", "/sso/b", true); !errors.Is(err, impl.ErrTargetMismatch) {
		t.Fatalf("target mismatch error = %v, want ErrTargetMismatch", err)
	}
	info, ok := c.Inspect("request-1")
	if !ok || info.Phase != impl.RelayPending {
		t.Fatalf("record after mismatch = %+v/%v, want pending", info, ok)
	}
	if stats := c.Stats(); stats.Pending != 1 || stats.Consumed != 0 {
		t.Fatalf("stats = %+v, want one pending record", stats)
	}
}

func TestExpiryFollowsLogicalStep(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	c.SetStep(1)
	mustRegister(t, c, "request-1", "value-1", "/sso/a", 2)
	c.SetStep(2)
	if info, ok := c.Inspect("request-1"); !ok || info.Phase != impl.RelayPending {
		t.Fatalf("record before expiry = %+v/%v, want pending", info, ok)
	}
	c.SetStep(3)
	info, ok := c.Inspect("request-1")
	if !ok || info.Phase != impl.RelayExpired {
		t.Fatalf("record at expiry = %+v/%v, want expired", info, ok)
	}
	if _, err := c.Consume("request-1", "/sso/a", true); !errors.Is(err, impl.ErrRelayExpired) {
		t.Fatalf("consume at expiry error = %v, want ErrRelayExpired", err)
	}
	if stats := c.Stats(); stats.Expired != 1 || stats.Pending != 0 {
		t.Fatalf("stats = %+v, want one expired record", stats)
	}
}

func TestPurgeExpiredRemovesRecords(t *testing.T) {
	c := newCourier(64, 4)
	mustWhitelist(t, c, "/sso/a")
	mustRegister(t, c, "request-1", "short", "/sso/a", 1)
	mustRegister(t, c, "request-2", "long", "/sso/a", 5)
	c.SetStep(1)
	if removed := c.PurgeExpired(); removed != 1 {
		t.Fatalf("PurgeExpired = %d, want 1", removed)
	}
	if _, ok := c.Inspect("request-1"); ok {
		t.Fatal("expired record survived the purge")
	}
	if info, ok := c.Inspect("request-2"); !ok || info.Phase != impl.RelayPending {
		t.Fatalf("live record after purge = %+v/%v, want pending", info, ok)
	}
	stats := c.Stats()
	if stats.Records != 1 || stats.Expired != 1 || stats.Pending != 1 {
		t.Fatalf("stats after purge = %+v, want one pending record and one expired counter", stats)
	}
}

func TestRecordBudgetReleasesOnConsume(t *testing.T) {
	c := newCourier(64, 1)
	mustWhitelist(t, c, "/sso/a")
	mustRegister(t, c, "request-1", "value-1", "/sso/a", 5)
	if _, err := c.Register("request-2", "value-2", "/sso/a", 5); !errors.Is(err, impl.ErrRelayBudget) {
		t.Fatalf("over-budget registration error = %v, want ErrRelayBudget", err)
	}
	if _, ok := c.Inspect("request-2"); ok {
		t.Fatal("over-budget registration still created a record")
	}
	if _, err := c.Consume("request-1", "/sso/a", true); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	mustRegister(t, c, "request-2", "value-2", "/sso/a", 5)
	stats := c.Stats()
	if stats.Records != 2 || stats.Pending != 1 || stats.Consumed != 1 {
		t.Fatalf("stats = %+v, want one pending and one consumed record", stats)
	}
}

func TestStatsReportStateCounts(t *testing.T) {
	c := newCourier(64, 8)
	mustWhitelist(t, c, "/sso/a")
	mustRegister(t, c, "request-1", "aa", "/sso/a", 10)
	mustRegister(t, c, "request-2", "bbb", "/sso/a", 10)
	mustRegister(t, c, "request-3", "c", "/sso/a", 1)
	if _, err := c.Consume("request-1", "/sso/a", true); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	c.SetStep(1)
	stats := c.Stats()
	if stats.Pending != 1 || stats.Consumed != 1 || stats.Expired != 1 || stats.Discarded != 0 {
		t.Fatalf("stats phases = %+v, want one pending, one consumed and one expired", stats)
	}
	if stats.Records != 3 || stats.StoredBytes != 6 || stats.Step != 1 {
		t.Fatalf("stats totals = %+v, want three records, six bytes and step 1", stats)
	}
}

func TestSnapshotRestorePreservesRecords(t *testing.T) {
	c := newCourier(64, 5)
	mustWhitelist(t, c, "/sso/a", "/sso/b")
	c.SetStep(2)
	mustRegister(t, c, "request-1", "value-1", "/sso/a", 5)
	mustRegister(t, c, "request-2", "value-2", "/sso/a", 5)
	if _, err := c.Consume("request-1", "/sso/a", true); err != nil {
		t.Fatalf("Consume failed: %v", err)
	}
	before := c.Stats()
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewRelayStateCourier(impl.CourierConfig{MaxValueBytes: 1, MaxRecords: 1})
	restored.SetStep(99)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	cfg := restored.Config()
	if cfg.MaxValueBytes != 64 || cfg.MaxRecords != 5 {
		t.Fatalf("restored config = %+v, want 64 bytes and five records", cfg)
	}
	if restored.Step() != 2 {
		t.Fatalf("restored step = %d, want 2", restored.Step())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	if got := restored.Whitelist(); len(got) != 2 || got[0] != "/sso/a" || got[1] != "/sso/b" {
		t.Fatalf("restored whitelist = %v, want [/sso/a /sso/b]", got)
	}
	consumed, ok := restored.Inspect("request-1")
	if !ok || consumed.Phase != impl.RelayConsumed || consumed.Value != "value-1" {
		t.Fatalf("restored consumed record = %+v/%v", consumed, ok)
	}
	pending, ok := restored.Inspect("request-2")
	if !ok || pending.Phase != impl.RelayPending || pending.Value != "value-2" {
		t.Fatalf("restored pending record = %+v/%v", pending, ok)
	}
	after := restored.Stats()
	if err := restored.Restore([]byte("broken-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if restored.Stats() != after || restored.Step() != 2 {
		t.Fatalf("state after malformed restore = stats %+v step %d, want %+v and step 2", restored.Stats(), restored.Step(), after)
	}
}

func TestConcurrentRegisterSameRequest(t *testing.T) {
	c := newCourier(64, 8)
	mustWhitelist(t, c, "/sso/a")

	const workers = 24
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Register("request-1", "value-1", "/sso/a", 5)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	successes := 0
	exists := 0
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, impl.ErrRequestExists):
			exists++
		default:
			t.Fatalf("concurrent registration error = %v, want nil or ErrRequestExists", err)
		}
	}
	if successes != 1 || exists != workers-1 {
		t.Fatalf("registration outcomes = %d successes and %d duplicates, want 1 and %d", successes, exists, workers-1)
	}
	if stats := c.Stats(); stats.Records != 1 || stats.Pending != 1 {
		t.Fatalf("stats = %+v, want one pending record", stats)
	}
}
