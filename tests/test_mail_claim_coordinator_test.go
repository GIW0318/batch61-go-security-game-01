package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-02"
)

func newMailCoordinator(slots, claimsPerFrame int) *impl.MailClaimCoordinator {
	return impl.NewMailClaimCoordinator(impl.MailConfig{
		MaxSlots:          slots,
		MaxClaimsPerFrame: claimsPerFrame,
	})
}

func deliverMail(t *testing.T, c *impl.MailClaimCoordinator, mailID string, expireFrame uint64, specs ...impl.AttachmentSpec) impl.MailItem {
	t.Helper()
	item, err := c.Deliver(mailID, "sender-1", "recipient-1", expireFrame, specs)
	if err != nil {
		t.Fatalf("Deliver(%q) failed: %v", mailID, err)
	}
	return item
}

func TestDeliverValidatesMailAndAttachments(t *testing.T) {
	c := newMailCoordinator(2, 10)
	if _, err := c.Deliver("", "sender-1", "recipient-1", 5, []impl.AttachmentSpec{{AttachmentID: "a", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank mail error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "", "recipient-1", 5, []impl.AttachmentSpec{{AttachmentID: "a", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank sender error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "", 5, []impl.AttachmentSpec{{AttachmentID: "a", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank recipient error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "recipient-1", 5, nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty attachment list error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "recipient-1", 5, []impl.AttachmentSpec{
		{AttachmentID: "a", Quantity: 1},
		{AttachmentID: "a", Quantity: 2},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate attachment error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "recipient-1", 5, []impl.AttachmentSpec{
		{AttachmentID: "a", Quantity: 1},
		{AttachmentID: "b", Quantity: 1},
		{AttachmentID: "c", Quantity: 1},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("slot overflow error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "recipient-1", 5, []impl.AttachmentSpec{{AttachmentID: "a", Quantity: 0}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Deliver("mail-1", "sender-1", "recipient-1", 0, []impl.AttachmentSpec{{AttachmentID: "a", Quantity: 1}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("non-future expiry error = %v, want ErrInvalidRequest", err)
	}
	if stats := c.Stats(); stats.Mails != 0 {
		t.Fatalf("stats after rejected deliveries = %+v, want no mails", stats)
	}
}

func TestDeliverRejectsDuplicateMailID(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 5, impl.AttachmentSpec{AttachmentID: "a", Quantity: 1})
	if _, err := c.Deliver("mail-1", "sender-2", "recipient-2", 6, []impl.AttachmentSpec{{AttachmentID: "b", Quantity: 1}}); !errors.Is(err, impl.ErrMailExists) {
		t.Fatalf("duplicate mail error = %v, want ErrMailExists", err)
	}
	item, ok := c.Inspect("mail-1")
	if !ok || item.SenderID != "sender-1" || len(item.Attachments) != 1 || item.Attachments[0].AttachmentID != "a" {
		t.Fatalf("mail after duplicate delivery = %+v/%v, want original contents", item, ok)
	}
}

func TestMarkReadTransitionsAndErrors(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 5, impl.AttachmentSpec{AttachmentID: "a", Quantity: 1})
	if err := c.MarkRead(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank mark-read error = %v, want ErrInvalidRequest", err)
	}
	if err := c.MarkRead("mail-1"); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
	item, ok := c.Inspect("mail-1")
	if !ok || item.State != impl.MailRead {
		t.Fatalf("mail after MarkRead = %+v/%v, want read", item, ok)
	}
	if err := c.MarkRead("mail-1"); err != nil {
		t.Fatalf("repeated MarkRead failed: %v", err)
	}
	if err := c.MarkRead("mail-missing"); !errors.Is(err, impl.ErrMailNotFound) {
		t.Fatalf("unknown mark-read error = %v, want ErrMailNotFound", err)
	}
}

func TestClaimRejectsBlankAndUnknownTargets(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 5, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	if _, err := c.Claim("", "mail-1", "a", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := c.Claim("req-1", "mail-missing", "a", 1); !errors.Is(err, impl.ErrMailNotFound) {
		t.Fatalf("unknown mail error = %v, want ErrMailNotFound", err)
	}
	if _, err := c.Claim("req-1", "mail-1", "attachment-missing", 1); !errors.Is(err, impl.ErrAttachmentNotFound) {
		t.Fatalf("unknown attachment error = %v, want ErrAttachmentNotFound", err)
	}
	if _, err := c.Claim("req-1", "mail-1", "a", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidRequest", err)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 0 || item.Attachments[0].Remaining != 5 {
		t.Fatalf("attachment after rejected claims = %+v, want untouched", item.Attachments[0])
	}
}

func TestClaimDeductsSlotsAndAdvancesState(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10,
		impl.AttachmentSpec{AttachmentID: "a", Quantity: 5},
		impl.AttachmentSpec{AttachmentID: "b", Quantity: 2},
	)
	first, err := c.Claim("req-1", "mail-1", "a", 2)
	if err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	if first.State != impl.MailPartial || first.Remaining != 3 {
		t.Fatalf("first claim = %+v, want partial with three left", first)
	}
	second, err := c.Claim("req-2", "mail-1", "a", 3)
	if err != nil {
		t.Fatalf("second claim failed: %v", err)
	}
	if second.State != impl.MailPartial || second.Remaining != 0 {
		t.Fatalf("second claim = %+v, want partial with empty slot", second)
	}
	third, err := c.Claim("req-3", "mail-1", "b", 2)
	if err != nil {
		t.Fatalf("third claim failed: %v", err)
	}
	if third.State != impl.MailClaimed || third.Remaining != 0 {
		t.Fatalf("third claim = %+v, want fully claimed", third)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 5 || item.Attachments[1].Claimed != 2 || item.State != impl.MailClaimed {
		t.Fatalf("mail after claims = %+v, want all slots claimed", item)
	}
	if stats := c.Stats(); stats.ClaimedQuantity != 7 {
		t.Fatalf("claimed quantity = %d, want 7", stats.ClaimedQuantity)
	}
}

func TestClaimOverRemainingLeavesMailUnchanged(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	if _, err := c.Claim("req-1", "mail-1", "a", 6); !errors.Is(err, impl.ErrInsufficientQuantity) {
		t.Fatalf("over-claim error = %v, want ErrInsufficientQuantity", err)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 0 || item.Attachments[0].Remaining != 5 || item.State != impl.MailUnread {
		t.Fatalf("mail after over-claim = %+v, want untouched", item)
	}
	if stats := c.Stats(); stats.ClaimedQuantity != 0 {
		t.Fatalf("claimed quantity = %d, want 0", stats.ClaimedQuantity)
	}
}

func TestDuplicateClaimRequestSettlesOnce(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	first, err := c.Claim("req-1", "mail-1", "a", 2)
	if err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	replay, err := c.Claim("req-1", "mail-1", "a", 4)
	if err != nil {
		t.Fatalf("replayed claim failed: %v", err)
	}
	if !replay.Replay || replay.Quantity != first.Quantity || replay.Remaining != first.Remaining {
		t.Fatalf("replayed claim = %+v, want first result %+v", replay, first)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 2 || item.Attachments[0].Remaining != 3 {
		t.Fatalf("attachment after replay = %+v, want only the first two claimed", item.Attachments[0])
	}
	if stats := c.Stats(); stats.ClaimedQuantity != 2 {
		t.Fatalf("claimed quantity = %d, want 2", stats.ClaimedQuantity)
	}
}

func TestFrameClaimBudgetResetsOnNextFrame(t *testing.T) {
	c := newMailCoordinator(2, 1)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 10})
	if _, err := c.Claim("req-1", "mail-1", "a", 1); err != nil {
		t.Fatalf("first claim failed: %v", err)
	}
	if _, err := c.Claim("req-2", "mail-1", "a", 1); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("second same-frame claim error = %v, want ErrFrameBudget", err)
	}
	c.SetFrame(1)
	if _, err := c.Claim("req-3", "mail-1", "a", 1); err != nil {
		t.Fatalf("claim on next frame failed: %v", err)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 2 || item.Attachments[0].Remaining != 8 {
		t.Fatalf("attachment after budget reset = %+v, want two claimed", item.Attachments[0])
	}
}

func TestReturnExpiredReturnsUnclaimedMail(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 2, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	c.SetFrame(3)
	if returned := c.ReturnExpired(); returned != 1 {
		t.Fatalf("ReturnExpired = %d, want 1", returned)
	}
	item, _ := c.Inspect("mail-1")
	if item.State != impl.MailReturned {
		t.Fatalf("mail state after expiry = %+v, want returned", item)
	}
	stats := c.Stats()
	if stats.ReturnedQuantity != 5 || stats.Returned != 1 {
		t.Fatalf("stats after expiry = %+v, want five returned units", stats)
	}
	if again := c.ReturnExpired(); again != 0 {
		t.Fatalf("second ReturnExpired = %d, want 0", again)
	}
}

func TestReturnedMailRejectsClaim(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 2, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	c.SetFrame(3)
	c.ReturnExpired()
	if _, err := c.Claim("req-1", "mail-1", "a", 1); !errors.Is(err, impl.ErrMailReturned) {
		t.Fatalf("claim on returned mail error = %v, want ErrMailReturned", err)
	}
	if err := c.MarkRead("mail-1"); !errors.Is(err, impl.ErrMailReturned) {
		t.Fatalf("mark-read on returned mail error = %v, want ErrMailReturned", err)
	}
}

func TestInspectReportsAttachmentSlots(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10,
		impl.AttachmentSpec{AttachmentID: "a", Quantity: 5},
		impl.AttachmentSpec{AttachmentID: "b", Quantity: 2},
	)
	item, ok := c.Inspect("mail-1")
	if !ok || len(item.Attachments) != 2 {
		t.Fatalf("Inspect = %+v/%v, want two slots", item, ok)
	}
	if item.Attachments[0] != (impl.AttachmentSlot{AttachmentID: "a", Total: 5, Claimed: 0, Remaining: 5}) {
		t.Fatalf("first slot = %+v, want five remaining", item.Attachments[0])
	}
	if _, err := c.Claim("req-1", "mail-1", "a", 2); err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	item, _ = c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 2 || item.Attachments[0].Remaining != 3 {
		t.Fatalf("slot after claim = %+v, want two claimed and three remaining", item.Attachments[0])
	}
	if _, ok := c.Inspect("mail-missing"); ok {
		t.Fatal("Inspect reported an unknown mail")
	}
}

func TestStatsReportMailStates(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 1})
	deliverMail(t, c, "mail-2", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	deliverMail(t, c, "mail-3", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 1})
	if err := c.MarkRead("mail-1"); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
	if _, err := c.Claim("req-1", "mail-2", "a", 2); err != nil {
		t.Fatalf("partial claim failed: %v", err)
	}
	if _, err := c.Claim("req-2", "mail-3", "a", 1); err != nil {
		t.Fatalf("full claim failed: %v", err)
	}
	stats := c.Stats()
	if stats.Mails != 3 || stats.Read != 1 || stats.Partial != 1 || stats.Claimed != 1 {
		t.Fatalf("stats = %+v, want three mails with read, partial and claimed states", stats)
	}
	if stats.Unread != 0 || stats.Returned != 0 {
		t.Fatalf("stats = %+v, want no unread and no returned mails", stats)
	}
	if stats.ClaimedQuantity != 3 || stats.Frame != 0 {
		t.Fatalf("stats = %+v, want three claimed units on frame 0", stats)
	}
}

func TestSnapshotRestorePreservesClaims(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	if err := c.MarkRead("mail-1"); err != nil {
		t.Fatalf("MarkRead failed: %v", err)
	}
	c.SetFrame(2)
	if _, err := c.Claim("req-1", "mail-1", "a", 2); err != nil {
		t.Fatalf("claim failed: %v", err)
	}
	data, err := c.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newMailCoordinator(2, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != c.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), c.Stats())
	}
	item, ok := restored.Inspect("mail-1")
	if !ok || item.State != impl.MailPartial || item.Attachments[0].Claimed != 2 || item.Attachments[0].Remaining != 3 {
		t.Fatalf("restored mail = %+v/%v, want partial with two claimed", item, ok)
	}
	replay, err := restored.Claim("req-1", "mail-1", "a", 1)
	if err != nil {
		t.Fatalf("replayed claim after restore failed: %v", err)
	}
	if !replay.Replay || replay.Quantity != 2 || replay.Remaining != 3 {
		t.Fatalf("replayed claim after restore = %+v, want first settlement", replay)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	c := newMailCoordinator(2, 10)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})
	if err := c.Restore([]byte("not-a-mail-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := c.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	item, ok := c.Inspect("mail-1")
	if !ok || item.State != impl.MailUnread || item.Attachments[0].Remaining != 5 {
		t.Fatalf("mail after bad restore = %+v/%v, want untouched", item, ok)
	}
	if stats := c.Stats(); stats.Mails != 1 {
		t.Fatalf("stats after bad restore = %+v, want one mail", stats)
	}
}

func TestConcurrentClaimsDoNotOversell(t *testing.T) {
	c := newMailCoordinator(2, 0)
	deliverMail(t, c, "mail-1", 10, impl.AttachmentSpec{AttachmentID: "a", Quantity: 5})

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := c.Claim("req-"+string(rune('a'+index)), "mail-1", "a", 1)
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	succeeded := 0
	insufficient := 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, impl.ErrInsufficientQuantity):
			insufficient++
		default:
			t.Fatalf("concurrent claim error = %v, want nil or ErrInsufficientQuantity", err)
		}
	}
	if succeeded != 5 || insufficient != workers-5 {
		t.Fatalf("succeeded/insufficient = %d/%d, want 5/%d", succeeded, insufficient, workers-5)
	}
	item, _ := c.Inspect("mail-1")
	if item.Attachments[0].Claimed != 5 || item.Attachments[0].Remaining != 0 || item.State != impl.MailClaimed {
		t.Fatalf("mail after concurrent claims = %+v, want five claimed", item)
	}
}
