package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// MailClaimCoordinator owns mails, their attachment slots and the claim
// request records.
type MailClaimCoordinator struct {
	cfg   MailConfig
	frame uint64
	mu    sync.Mutex
}

// NewMailClaimCoordinator builds an empty coordinator with the given bounds.
func NewMailClaimCoordinator(cfg MailConfig) *MailClaimCoordinator {
	return &MailClaimCoordinator{cfg: cfg}
}

// Config returns the bounds the coordinator was built with.
func (c *MailClaimCoordinator) Config() MailConfig {
	return c.cfg
}

// SetFrame moves the logical frame used for expiry and the claim budget.
func (c *MailClaimCoordinator) SetFrame(frame uint64) {}

// Frame returns the current logical frame.
func (c *MailClaimCoordinator) Frame() uint64 {
	return 0
}

// Deliver registers one mail with its attachments.
func (c *MailClaimCoordinator) Deliver(mailID, senderID, recipientID string, expireFrame uint64, attachments []AttachmentSpec) (MailItem, error) {
	return MailItem{}, errNotImplemented
}

// MarkRead moves an unread mail to the read state.
func (c *MailClaimCoordinator) MarkRead(mailID string) error {
	return errNotImplemented
}

// Claim deducts one attachment quantity or replays a settled request.
func (c *MailClaimCoordinator) Claim(requestID, mailID, attachmentID string, quantity int) (ClaimResult, error) {
	return ClaimResult{}, errNotImplemented
}

// Inspect returns the current state of one mail.
func (c *MailClaimCoordinator) Inspect(mailID string) (MailItem, bool) {
	return MailItem{}, false
}

// ReturnExpired returns the unclaimed attachments of expired mails and
// reports how many mails were returned.
func (c *MailClaimCoordinator) ReturnExpired() int {
	return 0
}

// Stats reports mail states and claimed or returned quantities.
func (c *MailClaimCoordinator) Stats() MailStats {
	return MailStats{}
}

// Snapshot exports mails, attachment slots, claim records and the frame.
func (c *MailClaimCoordinator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole coordinator state from a snapshot.
func (c *MailClaimCoordinator) Restore(data []byte) error {
	return errNotImplemented
}
