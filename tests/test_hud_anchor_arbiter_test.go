package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-other-03"
)

func newHud(maxPerLayer, maxAvoidRounds int) *impl.HudAnchorArbiter {
	return impl.NewHudAnchorArbiter(impl.HudConfig{
		MaxPerLayer:    maxPerLayer,
		MaxAvoidRounds: maxAvoidRounds,
	})
}

func hudElement(id string, layer, priority int, anchor impl.AnchorKind, width, height, offsetX, offsetY int) impl.HudElement {
	return impl.HudElement{
		ID:       id,
		Layer:    layer,
		Priority: priority,
		Anchor:   anchor,
		Width:    width,
		Height:   height,
		OffsetX:  offsetX,
		OffsetY:  offsetY,
	}
}

func mustSafeArea(t *testing.T, a *impl.HudAnchorArbiter, rect impl.Rect) {
	t.Helper()
	if err := a.SetSafeArea(rect); err != nil {
		t.Fatalf("SetSafeArea(%+v) failed: %v", rect, err)
	}
}

func mustHudElement(t *testing.T, a *impl.HudAnchorArbiter, elem impl.HudElement) {
	t.Helper()
	if err := a.AddElement(elem); err != nil {
		t.Fatalf("AddElement(%q) failed: %v", elem.ID, err)
	}
}

func sameLayout(a, b impl.HudLayout) bool {
	if a.SafeArea != b.SafeArea || a.Visible != b.Visible || a.Folded != b.Folded || a.Revision != b.Revision {
		return false
	}
	if len(a.Placements) != len(b.Placements) {
		return false
	}
	for i := range a.Placements {
		if a.Placements[i] != b.Placements[i] {
			return false
		}
	}
	return true
}

func TestSetSafeAreaValidatesRect(t *testing.T) {
	a := newHud(4, 4)
	if err := a.SetSafeArea(impl.Rect{W: 0, H: 600}); !errors.Is(err, impl.ErrInvalidRect) {
		t.Fatalf("zero width error = %v, want ErrInvalidRect", err)
	}
	if err := a.SetSafeArea(impl.Rect{W: 800, H: -1}); !errors.Is(err, impl.ErrInvalidRect) {
		t.Fatalf("negative height error = %v, want ErrInvalidRect", err)
	}
	rect := impl.Rect{X: 10, Y: 20, W: 800, H: 600}
	mustSafeArea(t, a, rect)
	layout := a.Layout()
	if layout.SafeArea != rect || layout.Revision != 1 || layout.Visible != 0 {
		t.Fatalf("layout = %+v, want the first revision of the new safe area", layout)
	}
}

func TestAddElementRequiresSafeArea(t *testing.T) {
	a := newHud(4, 4)
	elem := hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0)
	if err := a.AddElement(elem); !errors.Is(err, impl.ErrSafeAreaMissing) {
		t.Fatalf("element before safe area error = %v, want ErrSafeAreaMissing", err)
	}
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, elem)
	if elements := a.Elements(); len(elements) != 1 || elements[0].ID != "hud-1" {
		t.Fatalf("elements = %+v, want hud-1", elements)
	}
}

func TestAddElementValidatesElement(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	if err := a.AddElement(hudElement("", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0)); !errors.Is(err, impl.ErrInvalidElement) {
		t.Fatalf("blank id error = %v, want ErrInvalidElement", err)
	}
	if err := a.AddElement(hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 0, 30, 0, 0)); !errors.Is(err, impl.ErrInvalidElement) {
		t.Fatalf("zero width error = %v, want ErrInvalidElement", err)
	}
	if err := a.AddElement(hudElement("hud-1", 0, 10, impl.AnchorKind("middle"), 100, 30, 0, 0)); !errors.Is(err, impl.ErrInvalidElement) {
		t.Fatalf("unknown anchor error = %v, want ErrInvalidElement", err)
	}
	if err := a.AddElement(hudElement("hud-1", 0, -1, impl.AnchorTopLeft, 100, 30, 0, 0)); !errors.Is(err, impl.ErrInvalidElement) {
		t.Fatalf("negative priority error = %v, want ErrInvalidElement", err)
	}
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	if err := a.AddElement(hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0)); !errors.Is(err, impl.ErrElementExists) {
		t.Fatalf("duplicate element error = %v, want ErrElementExists", err)
	}
}

func TestPlacementTopLeft(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{X: 10, Y: 20, W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 5, 6))
	placement, ok := a.Placement("hud-1")
	if !ok || placement.Folded || placement.X != 15 || placement.Y != 26 {
		t.Fatalf("placement = %+v/%v, want (15,26)", placement, ok)
	}
}

func TestPlacementBottomRight(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{X: 10, Y: 20, W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorBottomRight, 100, 30, 5, 6))
	placement, ok := a.Placement("hud-1")
	if !ok || placement.Folded || placement.X != 705 || placement.Y != 584 {
		t.Fatalf("placement = %+v/%v, want (705,584)", placement, ok)
	}
}

func TestPlacementCenter(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{X: 10, Y: 20, W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorCenter, 100, 30, 0, 0))
	placement, ok := a.Placement("hud-1")
	if !ok || placement.X != 360 || placement.Y != 305 {
		t.Fatalf("placement = %+v/%v, want (360,305)", placement, ok)
	}
}

func TestRemoveElementReleasesLayout(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	before := a.Layout()
	if err := a.RemoveElement("hud-1"); err != nil {
		t.Fatalf("RemoveElement failed: %v", err)
	}
	if _, ok := a.Placement("hud-1"); ok {
		t.Fatal("removed element still has a placement")
	}
	if elements := a.Elements(); len(elements) != 0 {
		t.Fatalf("elements = %+v, want none", elements)
	}
	after := a.Layout()
	if after.Revision != before.Revision+1 || after.Visible != 0 {
		t.Fatalf("layout after removal = %+v, want one more revision and no visible element", after)
	}
	if err := a.RemoveElement("hud-1"); !errors.Is(err, impl.ErrElementNotFound) {
		t.Fatalf("second removal error = %v, want ErrElementNotFound", err)
	}
}

func TestApplyBatchIsAtomic(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	before := a.Layout()
	bad := []impl.HudElement{
		hudElement("hud-2", 0, 20, impl.AnchorTopLeft, 100, 30, 40, 0),
		hudElement("", 0, 30, impl.AnchorTopLeft, 100, 30, 80, 0),
	}
	if err := a.ApplyBatch(bad); !errors.Is(err, impl.ErrInvalidElement) {
		t.Fatalf("invalid batch error = %v, want ErrInvalidElement", err)
	}
	if elements := a.Elements(); len(elements) != 1 || elements[0].ID != "hud-1" {
		t.Fatalf("elements after rejected batch = %+v, want hud-1", elements)
	}
	if after := a.Layout(); !sameLayout(after, before) {
		t.Fatalf("layout after rejected batch = %+v, want %+v", after, before)
	}
	good := []impl.HudElement{
		hudElement("hud-2", 0, 20, impl.AnchorTopLeft, 100, 30, 40, 0),
		hudElement("hud-3", 0, 30, impl.AnchorTopLeft, 100, 30, 80, 0),
	}
	if err := a.ApplyBatch(good); err != nil {
		t.Fatalf("valid batch failed: %v", err)
	}
	if _, ok := a.Placement("hud-1"); ok {
		t.Fatal("replaced element hud-1 still has a placement")
	}
	if stats := a.Stats(); stats.Elements != 2 || stats.Visible != 2 {
		t.Fatalf("stats = %+v, want two visible elements", stats)
	}
}

func TestLayerBudgetFoldsLowestPriority(t *testing.T) {
	a := newHud(2, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 30, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-2", 0, 20, impl.AnchorTopLeft, 100, 30, 0, 40))
	mustHudElement(t, a, hudElement("hud-3", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 80))
	layout := a.Layout()
	if layout.Visible != 2 || layout.Folded != 1 {
		t.Fatalf("layout = %+v, want two visible and one folded", layout)
	}
	placement, ok := a.Placement("hud-3")
	if !ok || !placement.Folded || placement.FoldReason == "" {
		t.Fatalf("placement = %+v/%v, want a folded hud-3 with a reason", placement, ok)
	}
	stats := a.Stats()
	if stats.Elements != 3 || stats.Visible != 2 || stats.Folded != 1 || stats.Layers != 1 {
		t.Fatalf("stats = %+v, want three elements in one layer", stats)
	}
}

func TestOverlapLowerPriorityYields(t *testing.T) {
	a := newHud(0, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-high", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-low", 0, 5, impl.AnchorTopLeft, 100, 30, 0, 0))
	high, ok := a.Placement("hud-high")
	if !ok || high.Folded || high.X != 0 || high.Y != 0 || high.Shifted != 0 {
		t.Fatalf("high placement = %+v/%v, want the untouched anchor position", high, ok)
	}
	low, ok := a.Placement("hud-low")
	if !ok || low.Folded || low.X != 0 || low.Y != 30 || low.Shifted != 30 {
		t.Fatalf("low placement = %+v/%v, want it shifted down by 30", low, ok)
	}
}

func TestAvoidanceFoldsWhenNoRoom(t *testing.T) {
	a := newHud(0, 2)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 30})
	mustHudElement(t, a, hudElement("hud-high", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-low", 0, 5, impl.AnchorTopLeft, 100, 30, 0, 0))
	if high, ok := a.Placement("hud-high"); !ok || high.Folded {
		t.Fatalf("high placement = %+v/%v, want it visible", high, ok)
	}
	low, ok := a.Placement("hud-low")
	if !ok || !low.Folded {
		t.Fatalf("low placement = %+v/%v, want it folded", low, ok)
	}
	if stats := a.Stats(); stats.Visible != 1 || stats.Folded != 1 {
		t.Fatalf("stats = %+v, want one visible and one folded", stats)
	}
}

func TestResizeRelayoutsEveryElement(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorBottomRight, 100, 30, 5, 6))
	before, ok := a.Placement("hud-1")
	if !ok || before.X != 695 || before.Y != 564 {
		t.Fatalf("initial placement = %+v/%v, want (695,564)", before, ok)
	}
	mustSafeArea(t, a, impl.Rect{W: 900, H: 700})
	after, ok := a.Placement("hud-1")
	if !ok || after.X != 795 || after.Y != 664 {
		t.Fatalf("resized placement = %+v/%v, want (795,664)", after, ok)
	}
	if layout := a.Layout(); layout.Revision != 3 {
		t.Fatalf("revision = %d, want 3", layout.Revision)
	}
}

func TestElementsUseStableOrder(t *testing.T) {
	a := newHud(0, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-b", 0, 1, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-a", 1, 5, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-c", 0, 2, impl.AnchorTopLeft, 100, 30, 0, 40))
	elements := a.Elements()
	if len(elements) != 3 || elements[0].ID != "hud-c" || elements[1].ID != "hud-b" || elements[2].ID != "hud-a" {
		t.Fatalf("elements = %+v, want hud-c, hud-b, hud-a", elements)
	}
	placements := a.Layout().Placements
	if len(placements) != 3 {
		t.Fatalf("placements = %+v, want three", placements)
	}
	for i, id := range []string{"hud-c", "hud-b", "hud-a"} {
		if placements[i].ElementID != id {
			t.Fatalf("placement %d = %q, want %q", i, placements[i].ElementID, id)
		}
	}
}

func TestSnapshotRestorePreservesLayout(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	mustHudElement(t, a, hudElement("hud-2", 0, 5, impl.AnchorTopLeft, 100, 30, 0, 40))
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newHud(4, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if !sameLayout(restored.Layout(), a.Layout()) {
		t.Fatalf("restored layout = %+v, want %+v", restored.Layout(), a.Layout())
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	mustHudElement(t, restored, hudElement("hud-3", 1, 7, impl.AnchorTopLeft, 100, 30, 0, 0))
	if stats := restored.Stats(); stats.Elements != 3 {
		t.Fatalf("stats after restore and add = %+v, want three elements", stats)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newHud(4, 4)
	mustSafeArea(t, a, impl.Rect{W: 800, H: 600})
	mustHudElement(t, a, hudElement("hud-1", 0, 10, impl.AnchorTopLeft, 100, 30, 0, 0))
	before := a.Stats()
	if err := a.Restore([]byte("not-a-hud-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if placement, ok := a.Placement("hud-1"); !ok || placement.Folded {
		t.Fatalf("placement after bad restore = %+v/%v, want hud-1 visible", placement, ok)
	}
	if a.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", a.Stats(), before)
	}
}
