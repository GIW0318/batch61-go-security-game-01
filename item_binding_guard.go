package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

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

const (
	offerStateOpen      = "open"
	offerStateCommitted = "committed"
	offerStateCancelled = "cancelled"

	snapshotVersion = 1
)

var sourcePriority = map[string]int{
	BindPickup: 0,
	BindEquip:  1,
	BindTrade:  2,
}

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

type itemState struct {
	Owner string
}

type snapshotData struct {
	Version         int                      `json:"version"`
	Config          BindingConfig            `json:"config"`
	Items           map[string]string        `json:"items"`
	Bindings        map[string]BindingRecord `json:"bindings"`
	Offers          map[string]TradeOffer    `json:"offers"`
	MailAttachments map[string][]string      `json:"mail_attachments"`
}

// ItemBindingGuard owns items, their first binding source, trade offers and
// mail attachments.
type ItemBindingGuard struct {
	mu sync.RWMutex

	cfg             BindingConfig
	items           map[string]itemState
	bindings        map[string]BindingRecord
	requestRecords  map[string]BindingRecord
	offers          map[string]TradeOffer
	mailAttachments map[string][]string
}

// NewItemBindingGuard builds an empty guard with the given limits.
func NewItemBindingGuard(cfg BindingConfig) *ItemBindingGuard {
	return &ItemBindingGuard{
		cfg:             cfg,
		items:           make(map[string]itemState),
		bindings:        make(map[string]BindingRecord),
		requestRecords:  make(map[string]BindingRecord),
		offers:          make(map[string]TradeOffer),
		mailAttachments: make(map[string][]string),
	}
}

// Config returns the limits the guard was built with.
func (g *ItemBindingGuard) Config() BindingConfig {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.cfg
}

// RegisterItem registers one item with its current owner.
func (g *ItemBindingGuard) RegisterItem(itemID, ownerID string) error {
	if !hasText(itemID) || !hasText(ownerID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, exists := g.items[itemID]; exists {
		return ErrItemExists
	}
	g.items[itemID] = itemState{Owner: ownerID}
	return nil
}

// Bind applies one binding trigger requested through one request identifier.
func (g *ItemBindingGuard) Bind(itemID, source, requestID string) (BindingRecord, error) {
	if !hasText(itemID) || !hasText(requestID) || !validSource(source) {
		return BindingRecord{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, exists := g.items[itemID]; !exists {
		return BindingRecord{}, ErrItemUnknown
	}

	return g.resolveBindingLocked(itemID, source, requestID, 0)
}

// BindFrame applies several binding triggers reported for the same frame.
func (g *ItemBindingGuard) BindFrame(itemID string, sources []string, frame int64, requestID string) (BindingRecord, error) {
	if !hasText(itemID) || !hasText(requestID) {
		return BindingRecord{}, ErrInvalidRequest
	}

	source, err := selectFrameSource(sources)
	if err != nil {
		return BindingRecord{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, exists := g.items[itemID]; !exists {
		return BindingRecord{}, ErrItemUnknown
	}

	return g.resolveBindingLocked(itemID, source, requestID, frame)
}

// Binding returns the binding record of an item.
func (g *ItemBindingGuard) Binding(itemID string) (BindingRecord, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	record, ok := g.bindings[itemID]
	return record, ok
}

// TradeEligible reports whether an item may enter a trade offer.
func (g *ItemBindingGuard) TradeEligible(itemID string) bool {
	g.mu.RLock()
	defer g.mu.RUnlock()

	_, itemExists := g.items[itemID]
	_, isBound := g.bindings[itemID]
	return itemExists && !isBound
}

// Unbind reports that binding cannot be reverted.
func (g *ItemBindingGuard) Unbind(itemID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return ErrUnbindForbidden
}

// Owner returns the current owner of one item.
func (g *ItemBindingGuard) Owner(itemID string) (string, error) {
	if !hasText(itemID) {
		return "", ErrInvalidRequest
	}

	g.mu.RLock()
	defer g.mu.RUnlock()

	item, exists := g.items[itemID]
	if !exists {
		return "", ErrItemUnknown
	}
	return item.Owner, nil
}

// CreateOffer opens one trade offer over the given items.
func (g *ItemBindingGuard) CreateOffer(offerID, fromOwner, toOwner string, itemIDs []string) (TradeOffer, error) {
	if !hasText(offerID) || !hasText(fromOwner) || !hasText(toOwner) {
		return TradeOffer{}, ErrInvalidRequest
	}
	if len(itemIDs) == 0 {
		return TradeOffer{}, ErrInvalidRequest
	}
	if len(itemIDs) > g.Config().MaxOfferItems {
		return TradeOffer{}, ErrOfferLimit
	}

	seenItems := make(map[string]struct{}, len(itemIDs))
	for _, itemID := range itemIDs {
		if !hasText(itemID) {
			return TradeOffer{}, ErrInvalidRequest
		}
		if _, duplicated := seenItems[itemID]; duplicated {
			return TradeOffer{}, ErrInvalidRequest
		}
		seenItems[itemID] = struct{}{}
	}

	items := cloneStrings(itemIDs)

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, exists := g.offers[offerID]; exists {
		return TradeOffer{}, ErrOfferExists
	}

	for _, itemID := range items {
		item, exists := g.items[itemID]
		if !exists {
			return TradeOffer{}, ErrItemUnknown
		}
		if item.Owner != fromOwner {
			return TradeOffer{}, ErrOwnerMismatch
		}
		if _, bound := g.bindings[itemID]; bound {
			return TradeOffer{}, ErrItemBound
		}
	}

	offer := TradeOffer{
		OfferID:   offerID,
		FromOwner: fromOwner,
		ToOwner:   toOwner,
		Items:     items,
		State:     offerStateOpen,
	}
	g.offers[offerID] = offer
	return cloneOffer(offer), nil
}

// CommitOffer settles one open trade offer atomically.
func (g *ItemBindingGuard) CommitOffer(offerID string) (TradeOffer, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	offer, exists := g.offers[offerID]
	if !exists {
		return TradeOffer{}, ErrOfferUnknown
	}
	if offer.State != offerStateOpen {
		return TradeOffer{}, ErrOfferClosed
	}

	for _, itemID := range offer.Items {
		item, exists := g.items[itemID]
		if !exists {
			return TradeOffer{}, ErrItemUnknown
		}
		if item.Owner != offer.FromOwner {
			return TradeOffer{}, ErrOwnerMismatch
		}
		if _, bound := g.bindings[itemID]; bound {
			return TradeOffer{}, ErrItemBound
		}
	}

	offer.State = offerStateCommitted
	g.offers[offerID] = offer

	for _, itemID := range offer.Items {
		g.items[itemID] = itemState{Owner: offer.ToOwner}
		record := BindingRecord{
			ItemID:    itemID,
			Source:    BindTrade,
			RequestID: offerID,
			Frame:     0,
		}
		g.bindings[itemID] = record
		g.requestRecords[bindingRequestKey(itemID, offerID)] = record
	}

	return cloneOffer(offer), nil
}

// CancelOffer closes one open trade offer without moving items.
func (g *ItemBindingGuard) CancelOffer(offerID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	offer, exists := g.offers[offerID]
	if !exists {
		return ErrOfferUnknown
	}
	if offer.State != offerStateOpen {
		return ErrOfferClosed
	}

	offer.State = offerStateCancelled
	g.offers[offerID] = offer
	return nil
}

// AttachToMail attaches one item to a mail attachment list.
func (g *ItemBindingGuard) AttachToMail(mailID, itemID string) error {
	if !hasText(mailID) || !hasText(itemID) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	if _, exists := g.items[itemID]; !exists {
		return ErrItemUnknown
	}
	if _, bound := g.bindings[itemID]; bound {
		return ErrItemBound
	}

	attachments := g.mailAttachments[mailID]
	for _, attachedItemID := range attachments {
		if attachedItemID == itemID {
			return ErrInvalidRequest
		}
	}
	if len(attachments) >= g.cfg.MaxMailItems {
		return ErrMailLimit
	}

	g.mailAttachments[mailID] = append(attachments, itemID)
	return nil
}

// Stats reports item, offer and mail attachment counters.
func (g *ItemBindingGuard) Stats() BindingStats {
	g.mu.RLock()
	defer g.mu.RUnlock()

	stats := BindingStats{
		Items:           len(g.items),
		BoundItems:      len(g.bindings),
		Offers:          len(g.offers),
		OpenOffers:      0,
		CommittedOffers: 0,
		Mails:           len(g.mailAttachments),
		MailItems:       countMailAttachments(g.mailAttachments),
	}

	for _, offer := range g.offers {
		switch offer.State {
		case offerStateOpen:
			stats.OpenOffers++
		case offerStateCommitted:
			stats.CommittedOffers++
		}
	}
	return stats
}

// Snapshot exports items, bindings, offers and mail attachments.
func (g *ItemBindingGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.initLocked()

	snapshot := snapshotData{
		Version:         snapshotVersion,
		Config:          g.cfg,
		Items:           make(map[string]string, len(g.items)),
		Bindings:        make(map[string]BindingRecord, len(g.bindings)),
		Offers:          make(map[string]TradeOffer, len(g.offers)),
		MailAttachments: make(map[string][]string, len(g.mailAttachments)),
	}

	for itemID, item := range g.items {
		snapshot.Items[itemID] = item.Owner
	}
	for itemID, record := range g.bindings {
		snapshot.Bindings[itemID] = record
	}
	for offerID, offer := range g.offers {
		offer.Items = cloneStrings(offer.Items)
		snapshot.Offers[offerID] = offer
	}
	for mailID, itemIDs := range g.mailAttachments {
		snapshot.MailAttachments[mailID] = cloneStrings(itemIDs)
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode binding snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *ItemBindingGuard) Restore(data []byte) error {
	var snapshot snapshotData
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version %d", ErrBadSnapshot, snapshot.Version)
	}

	restored := NewItemBindingGuard(snapshot.Config)
	for itemID, ownerID := range snapshot.Items {
		if !hasText(itemID) || !hasText(ownerID) {
			return badSnapshot("item identifier and owner must be non-empty")
		}
		restored.items[itemID] = itemState{Owner: ownerID}
	}

	for itemID, record := range snapshot.Bindings {
		if record.ItemID != itemID || !hasText(record.RequestID) || !validSource(record.Source) {
			return badSnapshot("invalid binding record")
		}
		if _, exists := restored.items[itemID]; !exists {
			return badSnapshot("binding references unknown item")
		}
		restored.bindings[itemID] = record
		restored.requestRecords[bindingRequestKey(itemID, record.RequestID)] = record
	}

	for offerID, offer := range snapshot.Offers {
		if offer.OfferID != offerID || !hasText(offer.FromOwner) || !hasText(offer.ToOwner) {
			return badSnapshot("invalid offer")
		}
		if offer.State != offerStateOpen && offer.State != offerStateCommitted && offer.State != offerStateCancelled {
			return badSnapshot("invalid offer state")
		}
		if len(offer.Items) == 0 {
			return badSnapshot("offer has no items")
		}
		if _, exists := restored.offers[offerID]; exists {
			return badSnapshot("duplicate offer")
		}

		seen := make(map[string]struct{}, len(offer.Items))
		for _, itemID := range offer.Items {
			if !hasText(itemID) {
				return badSnapshot("offer contains empty item")
			}
			if _, duplicated := seen[itemID]; duplicated {
				return badSnapshot("offer contains duplicate item")
			}
			seen[itemID] = struct{}{}
			if _, exists := restored.items[itemID]; !exists {
				return badSnapshot("offer references unknown item")
			}
		}
		restored.offers[offerID] = cloneOffer(offer)
	}

	for mailID, itemIDs := range snapshot.MailAttachments {
		if !hasText(mailID) {
			return badSnapshot("mail identifier must be non-empty")
		}
		attachments := make([]string, 0, len(itemIDs))
		seen := make(map[string]struct{}, len(itemIDs))
		for _, itemID := range itemIDs {
			if !hasText(itemID) {
				return badSnapshot("mail contains empty item")
			}
			if _, duplicated := seen[itemID]; duplicated {
				return badSnapshot("mail contains duplicate item")
			}
			seen[itemID] = struct{}{}
			if _, exists := restored.items[itemID]; !exists {
				return badSnapshot("mail references unknown item")
			}
			attachments = append(attachments, itemID)
		}
		restored.mailAttachments[mailID] = attachments
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = restored.cfg
	g.items = restored.items
	g.bindings = restored.bindings
	g.requestRecords = restored.requestRecords
	g.offers = restored.offers
	g.mailAttachments = restored.mailAttachments
	return nil
}

func (g *ItemBindingGuard) initLocked() {
	if g.items == nil {
		g.items = make(map[string]itemState)
	}
	if g.bindings == nil {
		g.bindings = make(map[string]BindingRecord)
	}
	if g.requestRecords == nil {
		g.requestRecords = make(map[string]BindingRecord)
	}
	if g.offers == nil {
		g.offers = make(map[string]TradeOffer)
	}
	if g.mailAttachments == nil {
		g.mailAttachments = make(map[string][]string)
	}
}

func (g *ItemBindingGuard) resolveBindingLocked(itemID, source, requestID string, frame int64) (BindingRecord, error) {
	requestKey := bindingRequestKey(itemID, requestID)
	if record, exists := g.requestRecords[requestKey]; exists {
		return record, nil
	}
	if record, exists := g.bindings[itemID]; exists {
		g.requestRecords[requestKey] = record
		return record, nil
	}

	record := BindingRecord{
		ItemID:    itemID,
		Source:    source,
		RequestID: requestID,
		Frame:     frame,
	}
	g.bindings[itemID] = record
	g.requestRecords[requestKey] = record
	return record, nil
}

func hasText(value string) bool {
	return strings.TrimSpace(value) != ""
}

func validSource(source string) bool {
	_, exists := sourcePriority[source]
	return exists
}

func selectFrameSource(sources []string) (string, error) {
	if len(sources) == 0 {
		return "", ErrInvalidRequest
	}

	selected := ""
	selectedPriority := 0
	seen := make(map[string]struct{}, len(sources))
	for _, source := range sources {
		priority, valid := sourcePriority[source]
		if !valid {
			return "", ErrInvalidRequest
		}
		if _, duplicated := seen[source]; duplicated {
			continue
		}
		seen[source] = struct{}{}
		if selected == "" || priority < selectedPriority {
			selected = source
			selectedPriority = priority
		}
	}
	return selected, nil
}

func bindingRequestKey(itemID, requestID string) string {
	return itemID + "\x00" + requestID
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	return append(make([]string, 0, len(values)), values...)
}

func cloneOffer(offer TradeOffer) TradeOffer {
	offer.Items = cloneStrings(offer.Items)
	return offer
}

func countMailAttachments(mails map[string][]string) int {
	total := 0
	for _, items := range mails {
		total += len(items)
	}
	return total
}

func badSnapshot(reason string) error {
	return fmt.Errorf("%w: %s", ErrBadSnapshot, reason)
}
