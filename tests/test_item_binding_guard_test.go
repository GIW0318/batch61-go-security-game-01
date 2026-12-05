package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-17"
)

func newBindingGuard(t *testing.T) *impl.ItemBindingGuard {
	t.Helper()
	return impl.NewItemBindingGuard(impl.BindingConfig{MaxOfferItems: 2, MaxMailItems: 2})
}

func mustRegisterItem(t *testing.T, g *impl.ItemBindingGuard, itemID, ownerID string) {
	t.Helper()
	if err := g.RegisterItem(itemID, ownerID); err != nil {
		t.Fatalf("RegisterItem(%q, %q) failed: %v", itemID, ownerID, err)
	}
}

func mustBindItem(t *testing.T, g *impl.ItemBindingGuard, itemID, source, requestID string) impl.BindingRecord {
	t.Helper()
	record, err := g.Bind(itemID, source, requestID)
	if err != nil {
		t.Fatalf("Bind(%q, %q, %q) failed: %v", itemID, source, requestID, err)
	}
	return record
}

func TestConfigAndRegisterItem(t *testing.T) {
	g := newBindingGuard(t)
	cfg := g.Config()
	if cfg.MaxOfferItems != 2 || cfg.MaxMailItems != 2 {
		t.Fatalf("Config = %+v, want MaxOfferItems 2 and MaxMailItems 2", cfg)
	}
	if err := g.RegisterItem(" ", "player-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if err := g.RegisterItem("item-a", " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank owner error = %v, want ErrInvalidRequest", err)
	}
	mustRegisterItem(t, g, "item-a", "player-1")
	if err := g.RegisterItem("item-a", "player-1"); !errors.Is(err, impl.ErrItemExists) {
		t.Fatalf("duplicate item error = %v, want ErrItemExists", err)
	}
	if stats := g.Stats(); stats.Items != 1 {
		t.Fatalf("Items = %d, want 1", stats.Items)
	}
}

func TestBindValidation(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	if _, err := g.Bind("item-a", impl.BindPickup, " "); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Bind("item-a", " ", "req-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Bind("item-a", "vault", "req-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown source error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.Bind("item-ghost", impl.BindPickup, "req-1"); !errors.Is(err, impl.ErrItemUnknown) {
		t.Fatalf("unknown item error = %v, want ErrItemUnknown", err)
	}
	if stats := g.Stats(); stats.BoundItems != 0 {
		t.Fatalf("BoundItems = %d, want 0", stats.BoundItems)
	}
}

func TestBindPickupAndTradeEligibility(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	record := mustBindItem(t, g, "item-a", impl.BindPickup, "req-pickup")
	if record.ItemID != "item-a" || record.Source != impl.BindPickup || record.RequestID != "req-pickup" {
		t.Fatalf("record = %+v, want pickup binding of item-a", record)
	}
	if g.TradeEligible("item-a") {
		t.Fatal("bound item is still trade eligible")
	}
	got, ok := g.Binding("item-a")
	if !ok || got != record {
		t.Fatalf("Binding = %+v/%v, want %+v", got, ok, record)
	}
	owner, err := g.Owner("item-a")
	if err != nil || owner != "player-1" {
		t.Fatalf("Owner = %q/%v, want player-1", owner, err)
	}
	if stats := g.Stats(); stats.BoundItems != 1 {
		t.Fatalf("BoundItems = %d, want 1", stats.BoundItems)
	}
}

func TestBindFirstWins(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	first := mustBindItem(t, g, "item-a", impl.BindEquip, "req-equip")
	second := mustBindItem(t, g, "item-a", impl.BindPickup, "req-pickup")
	if second != first {
		t.Fatalf("second binding = %+v, want the first record %+v", second, first)
	}
	if second.Source != impl.BindEquip || second.RequestID != "req-equip" {
		t.Fatalf("binding source = %q/%q, want equip/req-equip", second.Source, second.RequestID)
	}
}

func TestBindIdempotentRequest(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	first := mustBindItem(t, g, "item-a", impl.BindTrade, "req-trade")
	second := mustBindItem(t, g, "item-a", impl.BindTrade, "req-trade")
	if second != first {
		t.Fatalf("repeated request record = %+v, want %+v", second, first)
	}
	if stats := g.Stats(); stats.BoundItems != 1 {
		t.Fatalf("BoundItems = %d, want 1", stats.BoundItems)
	}
}

func TestUnbindForbidden(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	record := mustBindItem(t, g, "item-a", impl.BindEquip, "req-equip")
	if err := g.Unbind("item-a"); !errors.Is(err, impl.ErrUnbindForbidden) {
		t.Fatalf("Unbind error = %v, want ErrUnbindForbidden", err)
	}
	got, ok := g.Binding("item-a")
	if !ok || got != record {
		t.Fatalf("binding after unlock attempt = %+v/%v, want %+v", got, ok, record)
	}
	if g.TradeEligible("item-a") {
		t.Fatal("unbind attempt restored trade eligibility")
	}
}

func TestBindFrameSingleSource(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	record, err := g.BindFrame("item-a", []string{impl.BindTrade}, 42, "req-frame")
	if err != nil {
		t.Fatalf("BindFrame failed: %v", err)
	}
	if record.Source != impl.BindTrade || record.Frame != 42 || record.RequestID != "req-frame" {
		t.Fatalf("frame binding = %+v, want trade at frame 42", record)
	}
	again, err := g.BindFrame("item-a", []string{impl.BindPickup}, 43, "req-later")
	if err != nil {
		t.Fatalf("later BindFrame failed: %v", err)
	}
	if again != record {
		t.Fatalf("later frame binding = %+v, want the first record %+v", again, record)
	}
}

func TestCreateOfferValidation(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	mustRegisterItem(t, g, "item-b", "player-1")
	mustRegisterItem(t, g, "item-c", "player-2")
	if _, err := g.CreateOffer(" ", "player-1", "player-2", []string{"item-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank offer error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateOffer("offer-1", " ", "player-2", []string{"item-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank from owner error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", " ", []string{"item-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank to owner error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty item list error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a", "item-b", "item-c"}); !errors.Is(err, impl.ErrOfferLimit) {
		t.Fatalf("over limit error = %v, want ErrOfferLimit", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a", "item-a"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate item error = %v, want ErrInvalidRequest", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-ghost"}); !errors.Is(err, impl.ErrItemUnknown) {
		t.Fatalf("unknown item error = %v, want ErrItemUnknown", err)
	}
	if _, err := g.CreateOffer("offer-1", "player-2", "player-1", []string{"item-a"}); !errors.Is(err, impl.ErrOwnerMismatch) {
		t.Fatalf("owner mismatch error = %v, want ErrOwnerMismatch", err)
	}
	mustBindItem(t, g, "item-b", impl.BindEquip, "req-b")
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-b"}); !errors.Is(err, impl.ErrItemBound) {
		t.Fatalf("bound item offer error = %v, want ErrItemBound", err)
	}
	if stats := g.Stats(); stats.Offers != 0 {
		t.Fatalf("Offers = %d, want 0", stats.Offers)
	}
}

func TestCreateOfferDuplicateAndStats(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	mustRegisterItem(t, g, "item-b", "player-1")
	offer, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a", "item-b"})
	if err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	if offer.OfferID != "offer-1" || offer.FromOwner != "player-1" || offer.ToOwner != "player-2" || offer.State != "open" {
		t.Fatalf("offer = %+v, want an open player-1 to player-2 offer", offer)
	}
	if len(offer.Items) != 2 {
		t.Fatalf("offer items = %v, want two items", offer.Items)
	}
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a"}); !errors.Is(err, impl.ErrOfferExists) {
		t.Fatalf("duplicate offer error = %v, want ErrOfferExists", err)
	}
	stats := g.Stats()
	if stats.Offers != 1 || stats.OpenOffers != 1 || stats.CommittedOffers != 0 {
		t.Fatalf("stats = %+v, want one open offer", stats)
	}
}

func TestCommitOfferBindsAndTransfers(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	mustRegisterItem(t, g, "item-b", "player-1")
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a", "item-b"}); err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	offer, err := g.CommitOffer("offer-1")
	if err != nil {
		t.Fatalf("CommitOffer failed: %v", err)
	}
	if offer.State != "committed" {
		t.Fatalf("offer state = %q, want committed", offer.State)
	}
	for _, itemID := range []string{"item-a", "item-b"} {
		owner, err := g.Owner(itemID)
		if err != nil || owner != "player-2" {
			t.Fatalf("Owner(%q) = %q/%v, want player-2", itemID, owner, err)
		}
		record, ok := g.Binding(itemID)
		if !ok || record.Source != impl.BindTrade {
			t.Fatalf("binding of %q = %+v/%v, want a trade binding", itemID, record, ok)
		}
		if g.TradeEligible(itemID) {
			t.Fatalf("%q remained trade eligible after commit", itemID)
		}
	}
	stats := g.Stats()
	if stats.CommittedOffers != 1 || stats.OpenOffers != 0 || stats.BoundItems != 2 {
		t.Fatalf("stats = %+v, want one committed offer and two bound items", stats)
	}
}

func TestCommitOfferClosedAndUnknown(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a"}); err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	if err := g.CancelOffer("offer-1"); err != nil {
		t.Fatalf("CancelOffer failed: %v", err)
	}
	if _, err := g.CommitOffer("offer-1"); !errors.Is(err, impl.ErrOfferClosed) {
		t.Fatalf("commit cancelled offer error = %v, want ErrOfferClosed", err)
	}
	if _, err := g.CommitOffer("offer-ghost"); !errors.Is(err, impl.ErrOfferUnknown) {
		t.Fatalf("commit unknown offer error = %v, want ErrOfferUnknown", err)
	}
	if err := g.CancelOffer("offer-ghost"); !errors.Is(err, impl.ErrOfferUnknown) {
		t.Fatalf("cancel unknown offer error = %v, want ErrOfferUnknown", err)
	}
}

func TestCancelOfferKeepsOwnership(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-a"}); err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	if err := g.CancelOffer("offer-1"); err != nil {
		t.Fatalf("CancelOffer failed: %v", err)
	}
	owner, err := g.Owner("item-a")
	if err != nil || owner != "player-1" {
		t.Fatalf("Owner after cancel = %q/%v, want player-1", owner, err)
	}
	if !g.TradeEligible("item-a") {
		t.Fatal("cancelled offer bound the item")
	}
	stats := g.Stats()
	if stats.OpenOffers != 0 || stats.CommittedOffers != 0 {
		t.Fatalf("stats after cancel = %+v, want no open or committed offers", stats)
	}
}

func TestAttachToMailUnbound(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	if err := g.AttachToMail("mail-1", "item-a"); err != nil {
		t.Fatalf("AttachToMail failed: %v", err)
	}
	if err := g.AttachToMail("mail-1", "item-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate attachment error = %v, want ErrInvalidRequest", err)
	}
	stats := g.Stats()
	if stats.Mails != 1 || stats.MailItems != 1 {
		t.Fatalf("mail stats = %+v, want one mail and one attachment", stats)
	}
	if !g.TradeEligible("item-a") {
		t.Fatal("mail attachment bound the item")
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	mustRegisterItem(t, g, "item-b", "player-1")
	mustRegisterItem(t, g, "item-c", "player-1")
	mustBindItem(t, g, "item-a", impl.BindPickup, "req-a")
	if _, err := g.CreateOffer("offer-1", "player-1", "player-2", []string{"item-b"}); err != nil {
		t.Fatalf("CreateOffer failed: %v", err)
	}
	if err := g.AttachToMail("mail-1", "item-c"); err != nil {
		t.Fatalf("AttachToMail failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewItemBindingGuard(impl.BindingConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != g.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), g.Config())
	}
	if restored.Stats() != g.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), g.Stats())
	}
	record, ok := restored.Binding("item-a")
	if !ok || record.Source != impl.BindPickup {
		t.Fatalf("restored binding = %+v/%v, want a pickup binding", record, ok)
	}
	if restored.TradeEligible("item-a") {
		t.Fatal("restored bound item is trade eligible")
	}
	offer, err := restored.CommitOffer("offer-1")
	if err != nil {
		t.Fatalf("commit on restored guard failed: %v", err)
	}
	if offer.State != "committed" {
		t.Fatalf("restored offer state = %q, want committed", offer.State)
	}
	owner, err := restored.Owner("item-b")
	if err != nil || owner != "player-2" {
		t.Fatalf("restored owner = %q/%v, want player-2", owner, err)
	}
}

func TestConcurrentBindSameRequest(t *testing.T) {
	g := newBindingGuard(t)
	mustRegisterItem(t, g, "item-a", "player-1")
	const workers = 16
	var wg sync.WaitGroup
	records := make(chan impl.BindingRecord, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			record, err := g.Bind("item-a", impl.BindPickup, "req-bind")
			records <- record
			errs <- err
		}()
	}
	wg.Wait()
	close(records)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent bind error = %v, want nil", err)
		}
	}
	count := 0
	var first impl.BindingRecord
	for record := range records {
		if count == 0 {
			first = record
		}
		count++
		if record != first {
			t.Fatalf("concurrent records diverged: %+v vs %+v", record, first)
		}
	}
	if count != workers {
		t.Fatalf("records = %d, want %d", count, workers)
	}
	if stats := g.Stats(); stats.BoundItems != 1 {
		t.Fatalf("BoundItems = %d, want 1", stats.BoundItems)
	}
}
