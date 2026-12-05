package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering items, binding them and moving them
// through offers and mail attachments.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrItemExists      = errors.New("item already registered")
	ErrItemUnknown     = errors.New("item unknown")
	ErrUnbindForbidden = errors.New("unbind forbidden")
	ErrOfferExists     = errors.New("trade offer already exists")
	ErrOfferUnknown    = errors.New("trade offer unknown")
	ErrOfferClosed     = errors.New("trade offer closed")
	ErrOfferLimit      = errors.New("trade offer item limit reached")
	ErrItemBound       = errors.New("item is bound")
	ErrOwnerMismatch   = errors.New("item owner mismatch")
	ErrMailLimit       = errors.New("mail attachment limit reached")
	ErrBadSnapshot     = errors.New("malformed binding snapshot")
)

// Binding source values recorded when an item becomes bound.
const (
	BindPickup = "pickup"
	BindEquip  = "equip"
	BindTrade  = "trade"
)

// BindingConfig bounds the items carried by one offer and one mail.
type BindingConfig struct {
	MaxOfferItems int
	MaxMailItems  int
}

// BindingRecord is the first binding applied to an item.
type BindingRecord struct {
	ItemID    string
	Source    string
	RequestID string
	Frame     int64
}

// TradeOffer is one transfer proposal over a set of items.
type TradeOffer struct {
	OfferID   string
	FromOwner string
	ToOwner   string
	Items     []string
	State     string
}

// BindingStats reports item, offer and mail attachment counters.
type BindingStats struct {
	Items           int
	BoundItems      int
	Offers          int
	OpenOffers      int
	CommittedOffers int
	Mails           int
	MailItems       int
}

// ItemBindingGuard owns items, their first binding source, trade offers and
// mail attachments.
type ItemBindingGuard struct {
	cfg BindingConfig
}

// NewItemBindingGuard builds an empty guard with the given limits.
func NewItemBindingGuard(cfg BindingConfig) *ItemBindingGuard {
	return &ItemBindingGuard{cfg: cfg}
}

// Config returns the limits the guard was built with.
func (g *ItemBindingGuard) Config() BindingConfig {
	return g.cfg
}

// RegisterItem registers one item with its current owner.
func (g *ItemBindingGuard) RegisterItem(itemID, ownerID string) error {
	return errNotImplemented
}

// Bind applies one binding trigger requested through one request identifier.
func (g *ItemBindingGuard) Bind(itemID, source, requestID string) (BindingRecord, error) {
	return BindingRecord{}, errNotImplemented
}

// BindFrame applies several binding triggers reported for the same frame.
func (g *ItemBindingGuard) BindFrame(itemID string, sources []string, frame int64, requestID string) (BindingRecord, error) {
	return BindingRecord{}, errNotImplemented
}

// Binding returns the binding record of an item.
func (g *ItemBindingGuard) Binding(itemID string) (BindingRecord, bool) {
	return BindingRecord{}, false
}

// TradeEligible reports whether an item may enter a trade offer.
func (g *ItemBindingGuard) TradeEligible(itemID string) bool {
	return false
}

// Unbind reports that binding cannot be reverted.
func (g *ItemBindingGuard) Unbind(itemID string) error {
	return errNotImplemented
}

// Owner returns the current owner of one item.
func (g *ItemBindingGuard) Owner(itemID string) (string, error) {
	return "", errNotImplemented
}

// CreateOffer opens one trade offer over the given items.
func (g *ItemBindingGuard) CreateOffer(offerID, fromOwner, toOwner string, itemIDs []string) (TradeOffer, error) {
	return TradeOffer{}, errNotImplemented
}

// CommitOffer settles one open trade offer atomically.
func (g *ItemBindingGuard) CommitOffer(offerID string) (TradeOffer, error) {
	return TradeOffer{}, errNotImplemented
}

// CancelOffer closes one open trade offer without moving items.
func (g *ItemBindingGuard) CancelOffer(offerID string) error {
	return errNotImplemented
}

// AttachToMail attaches one item to a mail attachment list.
func (g *ItemBindingGuard) AttachToMail(mailID, itemID string) error {
	return errNotImplemented
}

// Stats reports item, offer and mail attachment counters.
func (g *ItemBindingGuard) Stats() BindingStats {
	return BindingStats{}
}

// Snapshot exports items, bindings, offers and mail attachments.
func (g *ItemBindingGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole guard state from a snapshot.
func (g *ItemBindingGuard) Restore(data []byte) error {
	return errNotImplemented
}
