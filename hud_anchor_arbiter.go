package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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

const (
	foldReasonLayerBudget = "layer budget exceeded"
	foldReasonNoRoom      = "no room inside safe area"
	foldReasonUnresolved  = "overlap unresolved within avoid rounds"
)

// HudAnchorArbiter owns the safe area, the HUD element set and the current
// layout revision.
type HudAnchorArbiter struct {
	cfg         HudConfig
	mu          sync.Mutex
	safeArea    Rect
	safeAreaSet bool
	elements    map[string]HudElement
	layout      HudLayout
	revision    int
}

// NewHudAnchorArbiter builds an empty arbiter with the given budgets.
func NewHudAnchorArbiter(cfg HudConfig) *HudAnchorArbiter {
	return &HudAnchorArbiter{
		cfg:      cfg,
		elements: make(map[string]HudElement),
	}
}

// Config returns the budgets the arbiter was built with.
func (a *HudAnchorArbiter) Config() HudConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func validRect(r Rect) bool {
	return r.W > 0 && r.H > 0 && r.X >= 0 && r.Y >= 0
}

func validAnchor(anchor AnchorKind) bool {
	switch anchor {
	case AnchorTopLeft, AnchorTopCenter, AnchorTopRight,
		AnchorBottomLeft, AnchorBottomCenter, AnchorBottomRight,
		AnchorCenter:
		return true
	}
	return false
}

func validElement(e HudElement) bool {
	return e.ID != "" && e.Width > 0 && e.Height > 0 &&
		e.Layer >= 0 && e.Priority >= 0 && validAnchor(e.Anchor)
}

// SetSafeArea replaces the safe area and relayouts every element.
func (a *HudAnchorArbiter) SetSafeArea(rect Rect) error {
	if !validRect(rect) {
		return ErrInvalidRect
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.safeArea = rect
	a.safeAreaSet = true
	a.relayoutLocked()
	return nil
}

// AddElement registers one HUD element and relayouts the set.
func (a *HudAnchorArbiter) AddElement(elem HudElement) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.safeAreaSet {
		return ErrSafeAreaMissing
	}
	if !validElement(elem) {
		return ErrInvalidElement
	}
	if _, ok := a.elements[elem.ID]; ok {
		return ErrElementExists
	}
	a.elements[elem.ID] = elem
	a.relayoutLocked()
	return nil
}

// RemoveElement removes one HUD element and relayouts the set.
func (a *HudAnchorArbiter) RemoveElement(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.elements[id]; !ok {
		return ErrElementNotFound
	}
	delete(a.elements, id)
	a.relayoutLocked()
	return nil
}

// ApplyBatch replaces the whole HUD element set in one atomic step.
func (a *HudAnchorArbiter) ApplyBatch(elems []HudElement) error {
	seen := make(map[string]bool, len(elems))
	for _, e := range elems {
		if !validElement(e) {
			return ErrInvalidElement
		}
		if seen[e.ID] {
			return ErrInvalidElement
		}
		seen[e.ID] = true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.safeAreaSet && len(elems) > 0 {
		return ErrSafeAreaMissing
	}
	next := make(map[string]HudElement, len(elems))
	for _, e := range elems {
		next[e.ID] = e
	}
	a.elements = next
	a.relayoutLocked()
	return nil
}

// Layout returns the current layout revision.
func (a *HudAnchorArbiter) Layout() HudLayout {
	a.mu.Lock()
	defer a.mu.Unlock()
	return cloneLayout(a.layout)
}

// Placement returns the placement of one element.
func (a *HudAnchorArbiter) Placement(id string) (Placement, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, p := range a.layout.Placements {
		if p.ElementID == id {
			return p, true
		}
	}
	return Placement{}, false
}

// Elements returns the registered elements in stable placement order.
func (a *HudAnchorArbiter) Elements() []HudElement {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sortedElementsLocked()
}

// Stats reports element and layout occupancy.
func (a *HudAnchorArbiter) Stats() HudStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	layers := make(map[int]bool, len(a.elements))
	for _, e := range a.elements {
		layers[e.Layer] = true
	}
	return HudStats{
		Elements: len(a.elements),
		Visible:  a.layout.Visible,
		Folded:   a.layout.Folded,
		Layers:   len(layers),
		Revision: a.revision,
	}
}

type snapshotPayload struct {
	Kind        string       `json:"kind"`
	Config      HudConfig    `json:"config"`
	SafeArea    Rect         `json:"safe_area"`
	SafeAreaSet bool         `json:"safe_area_set"`
	Elements    []HudElement `json:"elements"`
	Revision    int          `json:"revision"`
}

const snapshotKind = "hud-anchor-arbiter/v1"

// Snapshot exports the configuration, safe area, elements and layout revision.
func (a *HudAnchorArbiter) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	payload := snapshotPayload{
		Kind:        snapshotKind,
		Config:      a.cfg,
		SafeArea:    a.safeArea,
		SafeAreaSet: a.safeAreaSet,
		Elements:    a.sortedElementsLocked(),
		Revision:    a.revision,
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the arbiter state from a snapshot.
func (a *HudAnchorArbiter) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Kind != snapshotKind {
		return ErrBadSnapshot
	}
	if payload.SafeAreaSet && !validRect(payload.SafeArea) {
		return ErrBadSnapshot
	}
	elements := make(map[string]HudElement, len(payload.Elements))
	for _, e := range payload.Elements {
		if !validElement(e) {
			return ErrBadSnapshot
		}
		if _, ok := elements[e.ID]; ok {
			return ErrBadSnapshot
		}
		elements[e.ID] = e
	}
	if payload.Revision < 0 {
		return ErrBadSnapshot
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.cfg = payload.Config
	a.safeArea = payload.SafeArea
	a.safeAreaSet = payload.SafeAreaSet
	a.elements = elements
	a.revision = payload.Revision
	a.recomputeLayoutLocked()
	return nil
}

// relayoutLocked bumps the revision and recomputes the layout.
func (a *HudAnchorArbiter) relayoutLocked() {
	a.revision++
	a.recomputeLayoutLocked()
}

// sortedElementsLocked returns elements ordered by layer asc, priority desc,
// id asc. The order is fully deterministic and independent of registration
// order.
func (a *HudAnchorArbiter) sortedElementsLocked() []HudElement {
	elems := make([]HudElement, 0, len(a.elements))
	for _, e := range a.elements {
		elems = append(elems, e)
	}
	sort.Slice(elems, func(i, j int) bool {
		if elems[i].Layer != elems[j].Layer {
			return elems[i].Layer < elems[j].Layer
		}
		if elems[i].Priority != elems[j].Priority {
			return elems[i].Priority > elems[j].Priority
		}
		return elems[i].ID < elems[j].ID
	})
	return elems
}

func cloneLayout(l HudLayout) HudLayout {
	out := l
	if l.Placements != nil {
		out.Placements = make([]Placement, len(l.Placements))
		copy(out.Placements, l.Placements)
	}
	return out
}

func anchorPosition(safe Rect, e HudElement) (int, int) {
	var x, y int
	switch e.Anchor {
	case AnchorTopLeft:
		x = safe.X + e.OffsetX
		y = safe.Y + e.OffsetY
	case AnchorTopCenter:
		x = safe.X + (safe.W-e.Width)/2 + e.OffsetX
		y = safe.Y + e.OffsetY
	case AnchorTopRight:
		x = safe.X + safe.W - e.Width - e.OffsetX
		y = safe.Y + e.OffsetY
	case AnchorBottomLeft:
		x = safe.X + e.OffsetX
		y = safe.Y + safe.H - e.Height - e.OffsetY
	case AnchorBottomCenter:
		x = safe.X + (safe.W-e.Width)/2 + e.OffsetX
		y = safe.Y + safe.H - e.Height - e.OffsetY
	case AnchorBottomRight:
		x = safe.X + safe.W - e.Width - e.OffsetX
		y = safe.Y + safe.H - e.Height - e.OffsetY
	case AnchorCenter:
		x = safe.X + (safe.W-e.Width)/2 + e.OffsetX
		y = safe.Y + (safe.H-e.Height)/2 + e.OffsetY
	}
	return x, y
}

func contained(safe Rect, x, y, w, h int) bool {
	return x >= safe.X && y >= safe.Y &&
		x+w <= safe.X+safe.W && y+h <= safe.Y+safe.H
}

type placedRect struct {
	id       string
	x, y, w, h int
}

func intersects(a placedRect, x, y, w, h int) bool {
	return x < a.x+a.w && a.x < x+w && y < a.y+a.h && a.y < y+h
}

// recomputeLayoutLocked rebuilds the layout from scratch. Folded state is
// re-derived on every pass, so elements return to the visible set as soon as
// space and budgets allow.
func (a *HudAnchorArbiter) recomputeLayoutLocked() {
	layout := HudLayout{SafeArea: a.safeArea, Revision: a.revision}
	if !a.safeAreaSet {
		a.layout = layout
		return
	}
	elems := a.sortedElementsLocked()

	budgetFolded := make(map[string]bool)
	if a.cfg.MaxPerLayer > 0 {
		byLayer := make(map[int][]HudElement)
		for _, e := range elems {
			byLayer[e.Layer] = append(byLayer[e.Layer], e)
		}
		for _, group := range byLayer {
			if len(group) <= a.cfg.MaxPerLayer {
				continue
			}
			// Keep the highest priorities; fold the rest, lowest priority
			// first, ties broken by id descending.
			victims := make([]HudElement, len(group))
			copy(victims, group)
			sort.Slice(victims, func(i, j int) bool {
				if victims[i].Priority != victims[j].Priority {
					return victims[i].Priority < victims[j].Priority
				}
				return victims[i].ID > victims[j].ID
			})
			for _, e := range victims[:len(victims)-a.cfg.MaxPerLayer] {
				budgetFolded[e.ID] = true
			}
		}
	}

	placedByLayer := make(map[int][]placedRect)
	layout.Placements = make([]Placement, 0, len(elems))
	for _, e := range elems {
		p := Placement{ElementID: e.ID}
		if budgetFolded[e.ID] {
			p.Folded = true
			p.FoldReason = foldReasonLayerBudget
			layout.Placements = append(layout.Placements, p)
			layout.Folded++
			continue
		}
		x, y := anchorPosition(a.safeArea, e)
		if !contained(a.safeArea, x, y, e.Width, e.Height) {
			p.Folded = true
			p.FoldReason = foldReasonNoRoom
			layout.Placements = append(layout.Placements, p)
			layout.Folded++
			continue
		}
		placed := placedByLayer[e.Layer]
		shifted := 0
		foldReason := ""
		rounds := a.cfg.MaxAvoidRounds
		if rounds < 0 {
			rounds = 0
		}
		for {
			hit := -1
			for i, r := range placed {
				if intersects(r, x, y, e.Width, e.Height) {
					hit = i
					break
				}
			}
			if hit < 0 {
				break
			}
			if rounds <= 0 {
				foldReason = foldReasonUnresolved
				break
			}
			rounds--
			other := placed[hit]
			newY := other.y + other.h
			shifted += newY - y
			y = newY
			if !contained(a.safeArea, x, y, e.Width, e.Height) {
				foldReason = foldReasonNoRoom
				break
			}
		}
		if foldReason != "" {
			p.Folded = true
			p.FoldReason = foldReason
			layout.Placements = append(layout.Placements, p)
			layout.Folded++
			continue
		}
		p.X = x
		p.Y = y
		p.Shifted = shifted
		placedByLayer[e.Layer] = append(placed, placedRect{id: e.ID, x: x, y: y, w: e.Width, h: e.Height})
		layout.Placements = append(layout.Placements, p)
		layout.Visible++
	}
	a.layout = layout
}
