package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while setting the safe area, registering HUD elements and
// applying layout batches.
var (
	ErrInvalidRequest  = errors.New("invalid request")
	ErrInvalidConfig   = errors.New("invalid hud config")
	ErrInvalidRect     = errors.New("invalid safe area")
	ErrInvalidElement  = errors.New("invalid hud element")
	ErrSafeAreaMissing = errors.New("safe area not set")
	ErrElementExists   = errors.New("hud element already exists")
	ErrElementNotFound = errors.New("hud element not found")
	ErrBadSnapshot     = errors.New("malformed hud snapshot")
)

// AnchorKind names one anchor position of a HUD element.
type AnchorKind string

const (
	// AnchorTopLeft anchors to the top-left corner.
	AnchorTopLeft AnchorKind = "top-left"
	// AnchorTopCenter anchors to the top edge center.
	AnchorTopCenter AnchorKind = "top-center"
	// AnchorTopRight anchors to the top-right corner.
	AnchorTopRight AnchorKind = "top-right"
	// AnchorBottomLeft anchors to the bottom-left corner.
	AnchorBottomLeft AnchorKind = "bottom-left"
	// AnchorBottomCenter anchors to the bottom edge center.
	AnchorBottomCenter AnchorKind = "bottom-center"
	// AnchorBottomRight anchors to the bottom-right corner.
	AnchorBottomRight AnchorKind = "bottom-right"
	// AnchorCenter anchors to the center of the safe area.
	AnchorCenter AnchorKind = "center"
)

// Rect is an axis-aligned rectangle in layout units.
type Rect struct {
	X int
	Y int
	W int
	H int
}

// HudElement describes one HUD element to place.
type HudElement struct {
	ID       string
	Layer    int
	Priority int
	Anchor   AnchorKind
	Width    int
	Height   int
	OffsetX  int
	OffsetY  int
}

// Placement is the layout outcome of one HUD element.
type Placement struct {
	ElementID  string
	X          int
	Y          int
	Folded     bool
	FoldReason string
	Shifted    int
}

// HudLayout is one complete layout revision.
type HudLayout struct {
	SafeArea   Rect
	Placements []Placement
	Visible    int
	Folded     int
	Revision   int
}

// HudConfig carries the per-layer element budget and the avoidance round
// budget. A non-positive MaxPerLayer means no layer budget.
type HudConfig struct {
	MaxPerLayer    int
	MaxAvoidRounds int
}

// HudStats reports HUD element and layout occupancy.
type HudStats struct {
	Elements int
	Visible  int
	Folded   int
	Layers   int
	Revision int
}

// HudAnchorArbiter owns the safe area, the HUD element set and the current
// layout revision.
type HudAnchorArbiter struct {
	cfg HudConfig
	mu  sync.Mutex
}

// NewHudAnchorArbiter builds an empty arbiter with the given budgets.
func NewHudAnchorArbiter(cfg HudConfig) *HudAnchorArbiter {
	return &HudAnchorArbiter{cfg: cfg}
}

// Config returns the budgets the arbiter was built with.
func (a *HudAnchorArbiter) Config() HudConfig {
	return a.cfg
}

// SetSafeArea replaces the safe area and relayouts every element.
func (a *HudAnchorArbiter) SetSafeArea(rect Rect) error {
	return errNotImplemented
}

// AddElement registers one HUD element and relayouts the set.
func (a *HudAnchorArbiter) AddElement(elem HudElement) error {
	return errNotImplemented
}

// RemoveElement removes one HUD element and relayouts the set.
func (a *HudAnchorArbiter) RemoveElement(id string) error {
	return errNotImplemented
}

// ApplyBatch replaces the whole HUD element set in one atomic step.
func (a *HudAnchorArbiter) ApplyBatch(elems []HudElement) error {
	return errNotImplemented
}

// Layout returns the current layout revision.
func (a *HudAnchorArbiter) Layout() HudLayout {
	return HudLayout{}
}

// Placement returns the placement of one element.
func (a *HudAnchorArbiter) Placement(id string) (Placement, bool) {
	return Placement{}, false
}

// Elements returns the registered elements in stable placement order.
func (a *HudAnchorArbiter) Elements() []HudElement {
	return nil
}

// Stats reports element and layout occupancy.
func (a *HudAnchorArbiter) Stats() HudStats {
	return HudStats{}
}

// Snapshot exports the configuration, safe area, elements and layout revision.
func (a *HudAnchorArbiter) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the arbiter state from a snapshot.
func (a *HudAnchorArbiter) Restore(data []byte) error {
	return errNotImplemented
}
