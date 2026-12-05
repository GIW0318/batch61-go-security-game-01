package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-10"
)

func newPowerGrid(budget, maxConsumers int) *impl.PowerGridSupervisor {
	return impl.NewPowerGridSupervisor(impl.GridConfig{LoadBudget: budget, MaxConsumers: maxConsumers})
}

func mustAddGridConsumer(t *testing.T, g *impl.PowerGridSupervisor, consumerID string, priority, load int) {
	t.Helper()
	if err := g.AddConsumer(consumerID, priority, load); err != nil {
		t.Fatalf("AddConsumer(%q, %d, %d) failed: %v", consumerID, priority, load, err)
	}
}

func mustTripGrid(t *testing.T, g *impl.PowerGridSupervisor) {
	t.Helper()
	if err := g.Trip(); err != nil {
		t.Fatalf("Trip failed: %v", err)
	}
}

func mustResetGrid(t *testing.T, g *impl.PowerGridSupervisor, requestID string) impl.ResetResult {
	t.Helper()
	result, err := g.Reset(requestID)
	if err != nil {
		t.Fatalf("Reset(%q) failed: %v", requestID, err)
	}
	return result
}

func mustResumeGrid(t *testing.T, g *impl.PowerGridSupervisor) impl.Consumer {
	t.Helper()
	consumer, err := g.ResumeNext()
	if err != nil {
		t.Fatalf("ResumeNext failed: %v", err)
	}
	return consumer
}

func TestAddConsumerValidatesAndPowersWithinBudget(t *testing.T) {
	g := newPowerGrid(100, 3)
	if err := g.AddConsumer(" ", 1, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank consumer error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddConsumer("consumer-1", -1, 10); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative priority error = %v, want ErrInvalidRequest", err)
	}
	if err := g.AddConsumer("consumer-1", 1, -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative load error = %v, want ErrInvalidRequest", err)
	}
	mustAddGridConsumer(t, g, "consumer-1", 1, 40)
	record, ok := g.Consumer("consumer-1")
	if !ok || !record.Connected || !record.Powered || record.Shed || record.Load != 40 {
		t.Fatalf("consumer = %+v/%v, want a powered consumer with load 40", record, ok)
	}
	if err := g.AddConsumer("consumer-1", 2, 10); !errors.Is(err, impl.ErrConsumerExists) {
		t.Fatalf("duplicate consumer error = %v, want ErrConsumerExists", err)
	}
	stats := g.Stats()
	if stats.Consumers != 1 || stats.Connected != 1 || stats.Powered != 1 || stats.Shed != 0 {
		t.Fatalf("stats = %+v, want one powered consumer", stats)
	}
	if stats.TotalLoad != 40 || stats.PoweredLoad != 40 || stats.State != impl.GridSupplying {
		t.Fatalf("load stats = %+v, want 40/40 in supplying state", stats)
	}
}

func TestAddConsumerEnforcesConsumerBudget(t *testing.T) {
	g := newPowerGrid(100, 2)
	mustAddGridConsumer(t, g, "consumer-1", 1, 10)
	mustAddGridConsumer(t, g, "consumer-2", 1, 10)
	if err := g.AddConsumer("consumer-3", 1, 10); !errors.Is(err, impl.ErrConsumerBudget) {
		t.Fatalf("third consumer error = %v, want ErrConsumerBudget", err)
	}
	if stats := g.Stats(); stats.Consumers != 2 || stats.Powered != 2 {
		t.Fatalf("stats after rejected consumer = %+v, want two powered consumers", stats)
	}
}

func TestSetLoadAndSetOnlineSettleImmediately(t *testing.T) {
	g := newPowerGrid(100, 3)
	mustAddGridConsumer(t, g, "consumer-1", 1, 20)
	mustAddGridConsumer(t, g, "consumer-2", 2, 30)
	if err := g.SetLoad("consumer-ghost", 10); !errors.Is(err, impl.ErrConsumerNotFound) {
		t.Fatalf("unknown load error = %v, want ErrConsumerNotFound", err)
	}
	if err := g.SetLoad("consumer-1", -5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative load error = %v, want ErrInvalidRequest", err)
	}
	if err := g.SetLoad("consumer-1", 50); err != nil {
		t.Fatalf("SetLoad failed: %v", err)
	}
	stats := g.Stats()
	if stats.TotalLoad != 80 || stats.PoweredLoad != 80 || stats.Powered != 2 {
		t.Fatalf("stats after load change = %+v, want 80/80 with two powered consumers", stats)
	}
	if err := g.SetOnline("consumer-ghost", true); !errors.Is(err, impl.ErrConsumerNotFound) {
		t.Fatalf("unknown online error = %v, want ErrConsumerNotFound", err)
	}
	if err := g.SetOnline("consumer-1", false); err != nil {
		t.Fatalf("SetOnline failed: %v", err)
	}
	record, ok := g.Consumer("consumer-1")
	if !ok || record.Connected || record.Powered || record.Shed {
		t.Fatalf("offline consumer = %+v/%v, want disconnected and unpowered", record, ok)
	}
	stats = g.Stats()
	if stats.TotalLoad != 30 || stats.PoweredLoad != 30 || stats.Connected != 1 {
		t.Fatalf("stats after disconnect = %+v, want only the 30 load consumer", stats)
	}
	if err := g.SetOnline("consumer-1", true); err != nil {
		t.Fatalf("SetOnline reconnect failed: %v", err)
	}
	if stats := g.Stats(); stats.TotalLoad != 80 || stats.PoweredLoad != 80 {
		t.Fatalf("stats after reconnect = %+v, want 80/80", stats)
	}
}

func TestSheddingStartsAtLowestPriority(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "low", 1, 40)
	mustAddGridConsumer(t, g, "mid", 2, 30)
	mustAddGridConsumer(t, g, "high", 3, 80)
	stats := g.Stats()
	if stats.State != impl.GridShedding || stats.TotalLoad != 150 || stats.PoweredLoad != 80 {
		t.Fatalf("stats under overload = %+v, want shedding with 80 powered", stats)
	}
	if stats.Powered != 1 || stats.Shed != 2 {
		t.Fatalf("powered/shed = %d/%d, want one powered and two shed", stats.Powered, stats.Shed)
	}
	high, ok := g.Consumer("high")
	if !ok || !high.Powered || high.Shed {
		t.Fatalf("high priority = %+v/%v, want powered", high, ok)
	}
	low, ok := g.Consumer("low")
	if !ok || low.Powered || !low.Shed {
		t.Fatalf("low priority = %+v/%v, want shed", low, ok)
	}
	mid, ok := g.Consumer("mid")
	if !ok || mid.Powered || !mid.Shed {
		t.Fatalf("mid priority = %+v/%v, want shed", mid, ok)
	}
}

func TestBaseLoadIsNeverShed(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 90)
	mustAddGridConsumer(t, g, "low", 1, 40)
	stats := g.Stats()
	if stats.State != impl.GridShedding || stats.PoweredLoad != 90 || stats.Powered != 1 || stats.Shed != 1 {
		t.Fatalf("stats with base load = %+v, want base powered and low shed", stats)
	}
	base, ok := g.Consumer("base")
	if !ok || !base.Powered || base.Shed {
		t.Fatalf("base = %+v/%v, want powered and not shed", base, ok)
	}
	low, ok := g.Consumer("low")
	if !ok || low.Powered || !low.Shed {
		t.Fatalf("low = %+v/%v, want shed", low, ok)
	}
}

func TestBaseOverBudgetTripsTheGrid(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 120)
	stats := g.Stats()
	if stats.State != impl.GridTripped || stats.Powered != 0 || stats.Shed != 1 || stats.Trips != 1 {
		t.Fatalf("stats after base overload = %+v, want a tripped grid", stats)
	}
	record, ok := g.Consumer("base")
	if !ok || record.Powered || !record.Shed {
		t.Fatalf("base after trip = %+v/%v, want unpowered and shed", record, ok)
	}
}

func TestLoadChangeWhileTrippedDoesNotRestore(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 120)
	if err := g.SetLoad("base", 90); err != nil {
		t.Fatalf("SetLoad while tripped failed: %v", err)
	}
	stats := g.Stats()
	if stats.State != impl.GridTripped || stats.Powered != 0 || stats.Trips != 1 {
		t.Fatalf("stats after tripped load change = %+v, want the grid to stay tripped", stats)
	}
	mustAddGridConsumer(t, g, "low", 1, 10)
	stats = g.Stats()
	if stats.State != impl.GridTripped || stats.Powered != 0 || stats.Consumers != 2 {
		t.Fatalf("stats after tripped add = %+v, want two consumers and no power", stats)
	}
	low, ok := g.Consumer("low")
	if !ok || !low.Connected || low.Powered || !low.Shed {
		t.Fatalf("new consumer on tripped grid = %+v/%v, want connected but unpowered", low, ok)
	}
}

func TestResetRequiresTripAndRequestID(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 20)
	if _, err := g.Reset(" "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank reset error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Reset("request-1"); !errors.Is(err, impl.ErrResetNotRequired) {
		t.Fatalf("reset while supplying error = %v, want ErrResetNotRequired", err)
	}
	mustTripGrid(t, g)
	result := mustResetGrid(t, g, "request-1")
	if !result.Accepted || result.State != impl.GridRestoring {
		t.Fatalf("reset result = %+v, want an accepted restore", result)
	}
	stats := g.Stats()
	if stats.State != impl.GridRestoring || stats.Resets != 1 || stats.Powered != 0 {
		t.Fatalf("stats after reset = %+v, want restoring with one reset", stats)
	}
}

func TestResetRequestIsSettledOnce(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 20)
	mustTripGrid(t, g)
	mustResetGrid(t, g, "request-1")
	if _, err := g.Reset("request-1"); !errors.Is(err, impl.ErrResetReplayed) {
		t.Fatalf("replayed reset error = %v, want ErrResetReplayed", err)
	}
	if _, err := g.Reset("request-2"); !errors.Is(err, impl.ErrResetNotRequired) {
		t.Fatalf("second request error = %v, want ErrResetNotRequired", err)
	}
	if stats := g.Stats(); stats.Resets != 1 || stats.State != impl.GridRestoring {
		t.Fatalf("stats after replay = %+v, want one reset and restoring", stats)
	}
}

func TestResumeNextRestoresInPriorityOrder(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 20)
	mustAddGridConsumer(t, g, "first", 1, 30)
	mustAddGridConsumer(t, g, "second", 2, 40)
	mustTripGrid(t, g)
	mustResetGrid(t, g, "request-1")
	base := mustResumeGrid(t, g)
	if base.ConsumerID != "base" || !base.Powered {
		t.Fatalf("first restored = %+v, want base", base)
	}
	first := mustResumeGrid(t, g)
	if first.ConsumerID != "first" || !first.Powered {
		t.Fatalf("second restored = %+v, want first", first)
	}
	second := mustResumeGrid(t, g)
	if second.ConsumerID != "second" || !second.Powered {
		t.Fatalf("third restored = %+v, want second", second)
	}
	stats := g.Stats()
	if stats.State != impl.GridSupplying || stats.Restored != 3 || stats.PoweredLoad != 90 {
		t.Fatalf("stats after restore = %+v, want supplying with 90 powered", stats)
	}
	if _, err := g.ResumeNext(); !errors.Is(err, impl.ErrRestoreComplete) {
		t.Fatalf("resume after completion error = %v, want ErrRestoreComplete", err)
	}
}

func TestResumeNextRespectsBudget(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 60)
	mustAddGridConsumer(t, g, "first", 1, 50)
	mustAddGridConsumer(t, g, "second", 2, 10)
	mustTripGrid(t, g)
	mustResetGrid(t, g, "request-1")
	base := mustResumeGrid(t, g)
	if base.ConsumerID != "base" {
		t.Fatalf("first restored = %+v, want base", base)
	}
	if _, err := g.ResumeNext(); !errors.Is(err, impl.ErrLoadBudget) {
		t.Fatalf("over budget restore error = %v, want ErrLoadBudget", err)
	}
	stats := g.Stats()
	if stats.State != impl.GridRestoring || stats.PoweredLoad != 60 || stats.Powered != 1 {
		t.Fatalf("stats after budget stop = %+v, want base only and restoring", stats)
	}
	if err := g.SetLoad("first", 30); err != nil {
		t.Fatalf("SetLoad during restore failed: %v", err)
	}
	first := mustResumeGrid(t, g)
	if first.ConsumerID != "first" || !first.Powered {
		t.Fatalf("restored after load drop = %+v, want first", first)
	}
	second := mustResumeGrid(t, g)
	if second.ConsumerID != "second" || !second.Powered {
		t.Fatalf("last restored = %+v, want second", second)
	}
	if stats := g.Stats(); stats.State != impl.GridSupplying || stats.PoweredLoad != 100 {
		t.Fatalf("stats after full restore = %+v, want supplying at the exact budget", stats)
	}
	if _, err := g.ResumeNext(); !errors.Is(err, impl.ErrRestoreComplete) {
		t.Fatalf("resume after completion error = %v, want ErrRestoreComplete", err)
	}
}

func TestDisconnectFreesBudgetAndRepowers(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "high", 3, 80)
	mustAddGridConsumer(t, g, "low", 1, 40)
	if stats := g.Stats(); stats.State != impl.GridShedding || stats.Shed != 1 {
		t.Fatalf("stats before disconnect = %+v, want one shed consumer", stats)
	}
	if err := g.SetOnline("high", false); err != nil {
		t.Fatalf("SetOnline failed: %v", err)
	}
	stats := g.Stats()
	if stats.State != impl.GridSupplying || stats.TotalLoad != 40 || stats.PoweredLoad != 40 || stats.Shed != 0 {
		t.Fatalf("stats after disconnect = %+v, want the low consumer powered", stats)
	}
	low, ok := g.Consumer("low")
	if !ok || !low.Powered || low.Shed {
		t.Fatalf("low after disconnect = %+v/%v, want powered", low, ok)
	}
	if err := g.SetOnline("high", true); err != nil {
		t.Fatalf("SetOnline reconnect failed: %v", err)
	}
	if stats := g.Stats(); stats.State != impl.GridShedding || stats.PoweredLoad != 80 {
		t.Fatalf("stats after reconnect = %+v, want high powered and shedding", stats)
	}
	if err := g.SetOnline("low", false); err != nil {
		t.Fatalf("SetOnline low failed: %v", err)
	}
	if stats := g.Stats(); stats.State != impl.GridSupplying || stats.PoweredLoad != 80 || stats.Connected != 1 {
		t.Fatalf("stats after low disconnect = %+v, want only high connected", stats)
	}
}

func TestSnapshotRestoreKeepsGridStateAndResetIDs(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 60)
	mustAddGridConsumer(t, g, "first", 1, 50)
	if err := g.SetFrame(5); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustTripGrid(t, g)
	mustResetGrid(t, g, "request-1")
	before := g.Stats()
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewPowerGridSupervisor(impl.GridConfig{LoadBudget: 1})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	if restored.Frame() != 5 {
		t.Fatalf("restored frame = %d, want 5", restored.Frame())
	}
	if _, err := restored.Reset("request-1"); !errors.Is(err, impl.ErrResetReplayed) {
		t.Fatalf("restored replay error = %v, want ErrResetReplayed", err)
	}
	base := mustResumeGrid(t, restored)
	if base.ConsumerID != "base" || !base.Powered {
		t.Fatalf("restored first resume = %+v, want base", base)
	}
	if _, err := restored.ResumeNext(); !errors.Is(err, impl.ErrLoadBudget) {
		t.Fatalf("restored over budget error = %v, want ErrLoadBudget", err)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	g := newPowerGrid(100, 3)
	mustAddGridConsumer(t, g, "consumer-1", 1, 20)
	if err := g.SetFrame(2); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	record, ok := g.Consumer("consumer-1")
	if !ok || !record.Powered {
		t.Fatalf("consumer after rejected restore = %+v/%v, want the original powered consumer", record, ok)
	}
	status := g.Status()
	if status.State != impl.GridSupplying || status.TotalLoad != 20 {
		t.Fatalf("status after rejected restore = %+v, want the original supply", status)
	}
}

func TestConcurrentResetSettlesOneRequest(t *testing.T) {
	g := newPowerGrid(100, 4)
	mustAddGridConsumer(t, g, "base", 0, 20)
	mustTripGrid(t, g)
	const workers = 32
	var wg sync.WaitGroup
	successes := make(chan impl.ResetResult, workers)
	failures := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := g.Reset("request-1")
			if err != nil {
				failures <- err
				return
			}
			successes <- result
		}()
	}
	wg.Wait()
	close(successes)
	close(failures)
	for err := range failures {
		if !errors.Is(err, impl.ErrResetReplayed) {
			t.Fatalf("concurrent reset error = %v, want ErrResetReplayed", err)
		}
	}
	count := 0
	for result := range successes {
		count++
		if !result.Accepted || result.State != impl.GridRestoring {
			t.Fatalf("concurrent reset result = %+v, want an accepted restore", result)
		}
	}
	if count != 1 {
		t.Fatalf("successful resets = %d, want exactly 1", count)
	}
	if stats := g.Stats(); stats.Resets != 1 || stats.State != impl.GridRestoring {
		t.Fatalf("stats after concurrent reset = %+v, want one reset and restoring", stats)
	}
}
