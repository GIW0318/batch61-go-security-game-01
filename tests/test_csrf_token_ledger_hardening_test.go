package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-vuln-04"
)

// TestExtraRequestOriginMustMatchRegisteredSet proves the source check compares
// the request's actual origin against the registered set rather than merely
// whether any source was ever registered.
func TestExtraRequestOriginMustMatchRegisteredSet(t *testing.T) {
	l := newLedger(4, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://a.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")

	foreign := impl.VerifyRequest{
		SessionID: "session-a", Action: "transfer", Origin: "https://b.example.com",
		Method: "GET", FormToken: token.ID,
	}
	if _, err := l.VerifyToken(foreign); !errors.Is(err, impl.ErrSourceNotRegistered) {
		t.Fatalf("foreign origin error = %v, want ErrSourceNotRegistered", err)
	}
	if looked, ok := l.LookupToken("session-a", token.ID); !ok || looked.Consumed {
		t.Fatalf("foreign-origin rejection changed token state: %+v ok=%v", looked, ok)
	}

	home := foreign
	home.Origin = "https://a.example.com"
	if _, err := l.VerifyToken(home); err != nil {
		t.Fatalf("registered origin verification failed: %v", err)
	}
}

// TestExtraConcurrentIssuanceRespectsCap proves the per-session budget is
// enforced atomically under concurrent issuance: exactly MaxTokensPerSession
// tokens are created and every further attempt fails with ErrTokenLimit.
func TestExtraConcurrentIssuanceRespectsCap(t *testing.T) {
	const cap = 10
	const workers = 100
	l := newLedger(cap, time.Hour)
	mustLedgerSession(t, l, "session-a")

	var wg sync.WaitGroup
	start := make(chan struct{})
	errs := make(chan error, workers)
	ids := make(chan string, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			token, err := l.IssueToken("session-a", "transfer")
			errs <- err
			if err == nil {
				ids <- token.ID
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	close(ids)

	issued, limited := 0, 0
	for err := range errs {
		switch {
		case err == nil:
			issued++
		case errors.Is(err, impl.ErrTokenLimit):
			limited++
		default:
			t.Fatalf("unexpected issuance error: %v", err)
		}
	}
	seen := make(map[string]struct{}, cap)
	for id := range ids {
		if _, duplicate := seen[id]; duplicate {
			t.Fatalf("concurrent issuance reused token id %q", id)
		}
		seen[id] = struct{}{}
	}
	if issued != cap || limited != workers-cap {
		t.Fatalf("concurrent cap: issued=%d limited=%d, want %d/%d", issued, limited, cap, workers-cap)
	}
	if stats := l.Stats(); stats.ActiveTokens != cap {
		t.Fatalf("ActiveTokens = %d, want %d", stats.ActiveTokens, cap)
	}
}

// TestExtraMixedConcurrentAccessRaceFree hammers verify/lookup/stats/snapshot
// from multiple goroutines; under -race it guards the shared state.
func TestExtraMixedConcurrentAccessRaceFree(t *testing.T) {
	l := newLedger(100, time.Hour)
	mustLedgerSession(t, l, "session-a")
	mustLedgerSource(t, l, "session-a", "https://app.example.com")
	token := mustLedgerToken(t, l, "session-a", "transfer")
	req := extraPostRequest("session-a", "transfer", "https://app.example.com", token.ID)

	var wg sync.WaitGroup
	stop := make(chan struct{})
	for goroutine := 0; goroutine < 8; goroutine++ {
		wg.Add(1)
		go func(kind int) {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				switch kind % 4 {
				case 0:
					_, _ = l.VerifyToken(req)
				case 1:
					_, _ = l.LookupToken("session-a", token.ID)
				case 2:
					_ = l.Stats()
				case 3:
					_, _ = l.Snapshot()
				}
			}
		}(goroutine)
	}
	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
}
