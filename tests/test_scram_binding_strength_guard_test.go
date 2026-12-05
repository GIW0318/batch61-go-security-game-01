package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-safety-auth-09"
)

func newScram(t *testing.T, min, max int, binding bool) *impl.ScramBindingStrengthGuard {
	t.Helper()
	s, err := impl.NewScramBindingStrengthGuard(impl.ScramConfig{MinIterations: min, MaxIterations: max, SupportsChannelBinding: binding})
	if err != nil {
		t.Fatalf("NewScramBindingStrengthGuard(%d, %d, %v) failed: %v", min, max, binding, err)
	}
	return s
}

func mustBegin(t *testing.T, s *impl.ScramBindingStrengthGuard, nonce string, binding []byte) impl.ScramExchange {
	t.Helper()
	exchange, err := s.Begin(nonce, binding)
	if err != nil {
		t.Fatalf("Begin(%q) failed: %v", nonce, err)
	}
	return exchange
}

func TestNewValidatesIterationBounds(t *testing.T) {
	if _, err := impl.NewScramBindingStrengthGuard(impl.ScramConfig{MinIterations: 0, MaxIterations: 4096}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero minimum error = %v, want ErrInvalidRequest", err)
	}
	if _, err := impl.NewScramBindingStrengthGuard(impl.ScramConfig{MinIterations: 4096, MaxIterations: 2048}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("inverted bounds error = %v, want ErrInvalidRequest", err)
	}
	s := newScram(t, 100, 5000, true)
	if s.Config().MinIterations != 100 || s.Config().MaxIterations != 5000 || !s.Config().SupportsChannelBinding {
		t.Fatalf("Config = %+v, want 100/5000 with channel binding", s.Config())
	}
}

func TestBeginCreatesActiveExchange(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	first := mustBegin(t, s, "client-nonce-1", []byte("tls-binding"))
	if first.ID == "" || first.State != impl.StateClientFirst {
		t.Fatalf("first exchange = %+v, want a non-empty id in client-first-sent", first)
	}
	if first.ClientNonce != "client-nonce-1" || string(first.BindingData) != "tls-binding" {
		t.Fatalf("exchange context = %+v, want the client nonce and binding data", first)
	}
	if first.Mechanism != "" || first.Iterations != 0 {
		t.Fatalf("new exchange = %+v, want no selected mechanism or iteration count", first)
	}
	second := mustBegin(t, s, "client-nonce-2", []byte("tls-binding"))
	if second.ID == first.ID {
		t.Fatalf("two exchanges share the id %q", first.ID)
	}
	stats := s.Stats()
	if stats.Exchanges != 2 || stats.Active != 2 || stats.Completed != 0 || stats.Terminated != 0 {
		t.Fatalf("stats = %+v, want two active exchanges", stats)
	}
}

func TestBeginRequiresNonceAndBindingData(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	if _, err := s.Begin(" ", []byte("tls-binding")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank nonce error = %v, want ErrInvalidRequest", err)
	}
	if _, err := s.Begin("client-nonce", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing binding data error = %v, want ErrInvalidRequest", err)
	}
	plain := newScram(t, 100, 5000, false)
	if _, err := plain.Begin("client-nonce", []byte("tls-binding")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("binding data without support error = %v, want ErrInvalidRequest", err)
	}
}

func TestServerFirstSelectsChannelBindingMechanism(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	updated, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256, impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt-1")
	if err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	if updated.State != impl.StateServerFirst || updated.Mechanism != impl.MechanismSHA256Plus {
		t.Fatalf("updated exchange = %+v, want server-first-received with the plus mechanism", updated)
	}
	if updated.ServerNonce != "client-nonce-server" || updated.Iterations != 4096 || updated.Salt != "salt-1" {
		t.Fatalf("server parameters = %+v, want the offered nonce, iterations and salt", updated)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateServerFirst || stored.Mechanism != impl.MechanismSHA256Plus {
		t.Fatalf("stored exchange = %+v/%v, want the server-first context", stored, ok)
	}
}

func TestServerFirstSelectsBaseWhenBindingUnsupported(t *testing.T) {
	s := newScram(t, 100, 5000, false)
	exchange := mustBegin(t, s, "client-nonce", nil)
	updated, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256}, "client-nonce-server", 4096, "salt-2")
	if err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	if updated.State != impl.StateServerFirst || updated.Mechanism != impl.MechanismSHA256 {
		t.Fatalf("updated exchange = %+v, want server-first-received with the base mechanism", updated)
	}
}

func TestServerFirstRejectsNoncePrefixMismatch(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "other-server", 4096, "salt"); !errors.Is(err, impl.ErrNonceMismatch) {
		t.Fatalf("nonce mismatch error = %v, want ErrNonceMismatch", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateTerminated || stored.Reason == "" {
		t.Fatalf("stored exchange = %+v/%v, want a terminated context with a reason", stored, ok)
	}
	if stats := s.Stats(); stats.Terminated != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one terminated exchange", stats)
	}
}

func TestServerFirstRejectsIterationsAboveMax(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 5001, "salt"); !errors.Is(err, impl.ErrIterationOutOfRange) {
		t.Fatalf("iteration above max error = %v, want ErrIterationOutOfRange", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateTerminated {
		t.Fatalf("stored exchange = %+v/%v, want a terminated context", stored, ok)
	}
}

func TestClientFinalRequiresMatchingBindingData(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt"); err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	if _, err := s.ClientFinal(exchange.ID, "proof", []byte("other-binding")); !errors.Is(err, impl.ErrBindingMismatch) {
		t.Fatalf("binding mismatch error = %v, want ErrBindingMismatch", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateTerminated || stored.Mechanism != impl.MechanismSHA256Plus {
		t.Fatalf("stored exchange = %+v/%v, want a terminated plus-mechanism context", stored, ok)
	}
}

func TestClientFinalAndServerFinalCompleteExchange(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt"); err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	afterFinal, err := s.ClientFinal(exchange.ID, "proof", []byte("tls-binding"))
	if err != nil {
		t.Fatalf("ClientFinal failed: %v", err)
	}
	if afterFinal.State != impl.StateClientFinal {
		t.Fatalf("state after client final = %q, want %q", afterFinal.State, impl.StateClientFinal)
	}
	completed, err := s.ServerFinal(exchange.ID, "verifier")
	if err != nil {
		t.Fatalf("ServerFinal failed: %v", err)
	}
	if completed.State != impl.StateCompleted {
		t.Fatalf("state after server final = %q, want %q", completed.State, impl.StateCompleted)
	}
	stats := s.Stats()
	if stats.Completed != 1 || stats.Active != 0 || stats.Terminated != 0 {
		t.Fatalf("stats = %+v, want one completed exchange", stats)
	}
}

func TestClientFinalRejectsWrongState(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ClientFinal(exchange.ID, "proof", []byte("tls-binding")); !errors.Is(err, impl.ErrUnexpectedState) {
		t.Fatalf("client final early error = %v, want ErrUnexpectedState", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateClientFirst {
		t.Fatalf("stored exchange = %+v/%v, want the context unchanged", stored, ok)
	}
}

func TestServerFinalRejectsWrongState(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt"); err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	if _, err := s.ServerFinal(exchange.ID, "verifier"); !errors.Is(err, impl.ErrUnexpectedState) {
		t.Fatalf("server final early error = %v, want ErrUnexpectedState", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateServerFirst {
		t.Fatalf("stored exchange = %+v/%v, want the server-first context", stored, ok)
	}
}

func TestTerminateMarksExchange(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if err := s.Terminate(exchange.ID, "peer-abort"); err != nil {
		t.Fatalf("Terminate failed: %v", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateTerminated || stored.Reason != "peer-abort" {
		t.Fatalf("stored exchange = %+v/%v, want a terminated context with the reason", stored, ok)
	}
	if stats := s.Stats(); stats.Terminated != 1 || stats.Active != 0 {
		t.Fatalf("stats = %+v, want one terminated exchange", stats)
	}
	if err := s.Terminate("exchange-ghost", "peer-abort"); !errors.Is(err, impl.ErrExchangeNotFound) {
		t.Fatalf("unknown exchange error = %v, want ErrExchangeNotFound", err)
	}
}

func TestSnapshotRestoreResumesExchange(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if _, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt"); err != nil {
		t.Fatalf("ServerFirst failed: %v", err)
	}
	before := s.Stats()
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newScram(t, 1, 2, false)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != s.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), s.Config())
	}
	if restored.Stats() != before {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), before)
	}
	stored, ok := restored.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateServerFirst || stored.Mechanism != impl.MechanismSHA256Plus {
		t.Fatalf("restored exchange = %+v/%v, want the server-first context", stored, ok)
	}
	if _, err := restored.ClientFinal(exchange.ID, "proof", []byte("tls-binding")); err != nil {
		t.Fatalf("ClientFinal after restore failed: %v", err)
	}
	if _, err := restored.ServerFinal(exchange.ID, "verifier"); err != nil {
		t.Fatalf("ServerFinal after restore failed: %v", err)
	}
	stats := restored.Stats()
	if stats.Completed != 1 || stats.Active != 0 {
		t.Fatalf("stats after resume = %+v, want one completed exchange", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsContexts(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	exchange := mustBegin(t, s, "client-nonce", []byte("tls-binding"))
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore([]byte("not-a-scram-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	stored, ok := s.Exchange(exchange.ID)
	if !ok || stored.State != impl.StateClientFirst {
		t.Fatalf("stored exchange = %+v/%v, want the context unchanged", stored, ok)
	}
	updated, err := s.ServerFirst(exchange.ID, []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt")
	if err != nil {
		t.Fatalf("ServerFirst after bad restore failed: %v", err)
	}
	if updated.State != impl.StateServerFirst {
		t.Fatalf("state after bad restore = %q, want server-first-received", updated.State)
	}
}

func TestConcurrentExchangesAdvanceIndependently(t *testing.T) {
	s := newScram(t, 100, 5000, true)
	const workers = 12
	ids := make([]string, workers)
	for i := range ids {
		ids[i] = mustBegin(t, s, "client-nonce", []byte("tls-binding")).ID
	}
	var wg sync.WaitGroup
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			if _, err := s.ServerFirst(ids[index], []string{impl.MechanismSHA256Plus}, "client-nonce-server", 4096, "salt"); err != nil {
				failures <- err
				return
			}
			if _, err := s.ClientFinal(ids[index], "proof", []byte("tls-binding")); err != nil {
				failures <- err
				return
			}
			if _, err := s.ServerFinal(ids[index], "verifier"); err != nil {
				failures <- err
			}
		}(i)
	}
	wg.Wait()
	close(failures)
	for err := range failures {
		t.Fatalf("concurrent exchange failed: %v", err)
	}
	stats := s.Stats()
	if stats.Exchanges != workers || stats.Completed != workers || stats.Active != 0 {
		t.Fatalf("stats = %+v, want %d completed exchanges", stats, workers)
	}
}
