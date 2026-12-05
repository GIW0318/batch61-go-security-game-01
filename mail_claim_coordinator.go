package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while delivering mail, marking it read, claiming
// attachments and processing expiry.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrMailExists           = errors.New("mail already exists")
	ErrMailNotFound         = errors.New("mail not found")
	ErrMailReturned         = errors.New("mail already returned")
	ErrAttachmentNotFound   = errors.New("attachment not found")
	ErrInsufficientQuantity = errors.New("insufficient attachment quantity")
	ErrFrameBudget          = errors.New("per-frame claim budget exhausted")
	ErrBadSnapshot          = errors.New("malformed mail snapshot")
)

// MailConfig carries the attachment slot bound and the per-frame claim
// budget. A non-positive value means no bound.
type MailConfig struct {
	MaxSlots          int
	MaxClaimsPerFrame int
}

// MailState is the lifecycle state of one mail.
type MailState int

const (
	MailUnread MailState = iota
	MailRead
	MailPartial
	MailClaimed
	MailReturned
)

// AttachmentSpec is one attachment offered when a mail is delivered.
type AttachmentSpec struct {
	AttachmentID string
	Quantity     int
}

// AttachmentSlot reports one attachment slot after delivery or claims.
type AttachmentSlot struct {
	AttachmentID string
	Total        int
	Claimed      int
	Remaining    int
}

// MailItem describes one mail and all of its attachment slots.
type MailItem struct {
	MailID      string
	SenderID    string
	RecipientID string
	State       MailState
	ExpireFrame uint64
	Attachments []AttachmentSlot
}

// ClaimResult is returned by Claim for a fresh settlement or a replay.
type ClaimResult struct {
	RequestID    string
	MailID       string
	AttachmentID string
	Quantity     int
	Replay       bool
	State        MailState
	Remaining    int
}

// MailStats reports mail states and claimed or returned quantities.
type MailStats struct {
	Mails            int
	Unread           int
	Read             int
	Partial          int
	Claimed          int
	Returned         int
	ClaimedQuantity  int
	ReturnedQuantity int
	Frame            uint64
}

type mailRecord struct {
	item MailItem
}

// MailClaimCoordinator owns mails, their attachment slots and the claim
// request records.
type MailClaimCoordinator struct {
	cfg         MailConfig
	frame       uint64
	frameClaims int
	mails       map[string]*mailRecord
	claims      map[string]ClaimResult
	mu          sync.Mutex
}

// NewMailClaimCoordinator builds an empty coordinator with the given bounds.
func NewMailClaimCoordinator(cfg MailConfig) *MailClaimCoordinator {
	return &MailClaimCoordinator{
		cfg:    cfg,
		mails:  make(map[string]*mailRecord),
		claims: make(map[string]ClaimResult),
	}
}

// Config returns the bounds the coordinator was built with.
func (c *MailClaimCoordinator) Config() MailConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg
}

// SetFrame moves the logical frame used for expiry and the claim budget.
func (c *MailClaimCoordinator) SetFrame(frame uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frame = frame
	c.frameClaims = 0
}

// Frame returns the current logical frame.
func (c *MailClaimCoordinator) Frame() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.frame
}

// Deliver registers one mail with its attachments.
func (c *MailClaimCoordinator) Deliver(mailID, senderID, recipientID string, expireFrame uint64, attachments []AttachmentSpec) (MailItem, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if mailID == "" || senderID == "" || recipientID == "" {
		return MailItem{}, ErrInvalidRequest
	}
	if len(attachments) == 0 {
		return MailItem{}, ErrInvalidRequest
	}
	if c.cfg.MaxSlots > 0 && len(attachments) > c.cfg.MaxSlots {
		return MailItem{}, ErrInvalidRequest
	}
	if expireFrame <= c.frame {
		return MailItem{}, ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(attachments))
	slots := make([]AttachmentSlot, 0, len(attachments))
	for _, spec := range attachments {
		if spec.AttachmentID == "" || spec.Quantity <= 0 {
			return MailItem{}, ErrInvalidRequest
		}
		if _, dup := seen[spec.AttachmentID]; dup {
			return MailItem{}, ErrInvalidRequest
		}
		seen[spec.AttachmentID] = struct{}{}
		slots = append(slots, AttachmentSlot{
			AttachmentID: spec.AttachmentID,
			Total:        spec.Quantity,
			Remaining:    spec.Quantity,
		})
	}
	if _, exists := c.mails[mailID]; exists {
		return MailItem{}, ErrMailExists
	}
	item := MailItem{
		MailID:      mailID,
		SenderID:    senderID,
		RecipientID: recipientID,
		State:       MailUnread,
		ExpireFrame: expireFrame,
		Attachments: slots,
	}
	c.mails[mailID] = &mailRecord{item: item}
	return cloneMailItem(item), nil
}

// MarkRead moves an unread mail to the read state.
func (c *MailClaimCoordinator) MarkRead(mailID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if mailID == "" {
		return ErrInvalidRequest
	}
	rec, ok := c.mails[mailID]
	if !ok {
		return ErrMailNotFound
	}
	if rec.item.State == MailReturned {
		return ErrMailReturned
	}
	if rec.item.State == MailUnread {
		rec.item.State = MailRead
	}
	return nil
}

// Claim deducts one attachment quantity or replays a settled request.
func (c *MailClaimCoordinator) Claim(requestID, mailID, attachmentID string, quantity int) (ClaimResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if requestID == "" || mailID == "" || attachmentID == "" || quantity <= 0 {
		return ClaimResult{}, ErrInvalidRequest
	}
	if settled, ok := c.claims[requestID]; ok {
		settled.Replay = true
		return settled, nil
	}
	rec, ok := c.mails[mailID]
	if !ok {
		return ClaimResult{}, ErrMailNotFound
	}
	if rec.item.State == MailReturned {
		return ClaimResult{}, ErrMailReturned
	}
	slot := -1
	for i := range rec.item.Attachments {
		if rec.item.Attachments[i].AttachmentID == attachmentID {
			slot = i
			break
		}
	}
	if slot < 0 {
		return ClaimResult{}, ErrAttachmentNotFound
	}
	if c.cfg.MaxClaimsPerFrame > 0 && c.frameClaims >= c.cfg.MaxClaimsPerFrame {
		return ClaimResult{}, ErrFrameBudget
	}
	target := &rec.item.Attachments[slot]
	if quantity > target.Remaining {
		return ClaimResult{}, ErrInsufficientQuantity
	}
	target.Claimed += quantity
	target.Remaining -= quantity

	allEmpty := true
	for i := range rec.item.Attachments {
		if rec.item.Attachments[i].Remaining > 0 {
			allEmpty = false
			break
		}
	}
	if allEmpty {
		rec.item.State = MailClaimed
	} else {
		rec.item.State = MailPartial
	}
	c.frameClaims++

	result := ClaimResult{
		RequestID:    requestID,
		MailID:       mailID,
		AttachmentID: attachmentID,
		Quantity:     quantity,
		State:        rec.item.State,
		Remaining:    target.Remaining,
	}
	c.claims[requestID] = result
	return result, nil
}

// Inspect returns the current state of one mail.
func (c *MailClaimCoordinator) Inspect(mailID string) (MailItem, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	rec, ok := c.mails[mailID]
	if !ok {
		return MailItem{}, false
	}
	return cloneMailItem(rec.item), true
}

// ReturnExpired returns the unclaimed attachments of expired mails and
// reports how many mails were returned.
func (c *MailClaimCoordinator) ReturnExpired() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	processed := 0
	for _, rec := range c.mails {
		if rec.item.State == MailReturned || c.frame <= rec.item.ExpireFrame {
			continue
		}
		remaining := 0
		for i := range rec.item.Attachments {
			remaining += rec.item.Attachments[i].Remaining
		}
		if remaining == 0 {
			continue
		}
		rec.item.State = MailReturned
		processed++
	}
	return processed
}

// Stats reports mail states and claimed or returned quantities.
func (c *MailClaimCoordinator) Stats() MailStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	stats := MailStats{Frame: c.frame, Mails: len(c.mails)}
	for _, rec := range c.mails {
		switch rec.item.State {
		case MailUnread:
			stats.Unread++
		case MailRead:
			stats.Read++
		case MailPartial:
			stats.Partial++
		case MailClaimed:
			stats.Claimed++
		case MailReturned:
			stats.Returned++
		}
		for i := range rec.item.Attachments {
			stats.ClaimedQuantity += rec.item.Attachments[i].Claimed
			if rec.item.State == MailReturned {
				stats.ReturnedQuantity += rec.item.Attachments[i].Remaining
			}
		}
	}
	return stats
}

const snapshotVersion = 1

type snapshotPayload struct {
	Version     int                    `json:"version"`
	Config      MailConfig             `json:"config"`
	Frame       uint64                 `json:"frame"`
	FrameClaims int                    `json:"frame_claims"`
	Mails       []MailItem             `json:"mails"`
	Claims      map[string]ClaimResult `json:"claims"`
}

// Snapshot exports mails, attachment slots, claim records and the frame.
func (c *MailClaimCoordinator) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	payload := snapshotPayload{
		Version:     snapshotVersion,
		Config:      c.cfg,
		Frame:       c.frame,
		FrameClaims: c.frameClaims,
		Mails:       make([]MailItem, 0, len(c.mails)),
		Claims:      make(map[string]ClaimResult, len(c.claims)),
	}
	for _, rec := range c.mails {
		payload.Mails = append(payload.Mails, cloneMailItem(rec.item))
	}
	for id, result := range c.claims {
		payload.Claims[id] = result
	}
	return json.Marshal(payload)
}

// Restore replaces the whole coordinator state from a snapshot.
func (c *MailClaimCoordinator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	mails := make(map[string]*mailRecord, len(payload.Mails))
	for _, item := range payload.Mails {
		if item.MailID == "" {
			return ErrBadSnapshot
		}
		if _, dup := mails[item.MailID]; dup {
			return ErrBadSnapshot
		}
		slots := make([]AttachmentSlot, len(item.Attachments))
		copy(slots, item.Attachments)
		item.Attachments = slots
		mails[item.MailID] = &mailRecord{item: item}
	}
	claims := make(map[string]ClaimResult, len(payload.Claims))
	for id, result := range payload.Claims {
		if id == "" {
			return ErrBadSnapshot
		}
		result.Replay = false
		claims[id] = result
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Config
	c.frame = payload.Frame
	c.frameClaims = payload.FrameClaims
	c.mails = mails
	c.claims = claims
	return nil
}

func cloneMailItem(item MailItem) MailItem {
	slots := make([]AttachmentSlot, len(item.Attachments))
	copy(slots, item.Attachments)
	item.Attachments = slots
	return item
}
