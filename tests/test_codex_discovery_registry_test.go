package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-other-02"
)

func newCodex(maxSources, maxPerFrame int) *impl.CodexDiscoveryRegistry {
	return impl.NewCodexDiscoveryRegistry(impl.CodexConfig{
		MaxSourcesPerEntry:       maxSources,
		MaxRegistrationsPerFrame: maxPerFrame,
	})
}

func mustEntry(t *testing.T, r *impl.CodexDiscoveryRegistry, entryID, region string) {
	t.Helper()
	if err := r.RegisterEntry(entryID, region); err != nil {
		t.Fatalf("RegisterEntry(%q, %q) failed: %v", entryID, region, err)
	}
}

func mustDiscover(t *testing.T, r *impl.CodexDiscoveryRegistry, entryID, sourceID string) {
	t.Helper()
	if err := r.Discover(entryID, sourceID); err != nil {
		t.Fatalf("Discover(%q, %q) failed: %v", entryID, sourceID, err)
	}
}

func mustConfirm(t *testing.T, r *impl.CodexDiscoveryRegistry, entryID string) {
	t.Helper()
	if err := r.Confirm(entryID); err != nil {
		t.Fatalf("Confirm(%q) failed: %v", entryID, err)
	}
}

func TestSetFrameMonotonic(t *testing.T) {
	r := newCodex(4, 4)
	if err := r.SetFrame(3); err != nil {
		t.Fatalf("SetFrame(3) failed: %v", err)
	}
	if got := r.Frame(); got != 3 {
		t.Fatalf("frame = %d, want 3", got)
	}
	if err := r.SetFrame(2); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if err := r.SetFrame(3); err != nil {
		t.Fatalf("same frame failed: %v", err)
	}
}

func TestRegisterEntryValidatesAndStartsAtRevisionOne(t *testing.T) {
	r := newCodex(4, 4)
	if err := r.RegisterEntry("", "region-a"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank entry error = %v, want ErrInvalidRequest", err)
	}
	if err := r.RegisterEntry("entry-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank region error = %v, want ErrInvalidRequest", err)
	}
	mustEntry(t, r, "entry-1", "region-a")
	if err := r.RegisterEntry("entry-1", "region-a"); !errors.Is(err, impl.ErrEntryExists) {
		t.Fatalf("duplicate entry error = %v, want ErrEntryExists", err)
	}
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.Revision != 1 || info.ConfirmedRevision != 0 || info.Sources != 0 {
		t.Fatalf("entry = %+v/%v, want revision 1 without sources", info, ok)
	}
	if info.State != impl.StateUndiscovered {
		t.Fatalf("entry state = %q, want undiscovered", info.State)
	}
}

func TestDiscoverValidatesEntryAndSource(t *testing.T) {
	r := newCodex(4, 4)
	if err := r.Discover("entry-ghost", "source-1"); !errors.Is(err, impl.ErrEntryNotFound) {
		t.Fatalf("unknown entry error = %v, want ErrEntryNotFound", err)
	}
	mustEntry(t, r, "entry-1", "region-a")
	if err := r.Discover("entry-1", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank source error = %v, want ErrInvalidRequest", err)
	}
	mustDiscover(t, r, "entry-1", "source-1")
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.State != impl.StateDiscovered || info.Sources != 1 {
		t.Fatalf("entry = %+v/%v, want discovered with one source", info, ok)
	}
}

func TestDiscoverIsIdempotentPerSource(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustDiscover(t, r, "entry-1", "source-1")
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.Sources != 1 || info.State != impl.StateDiscovered {
		t.Fatalf("entry = %+v/%v, want one source and discovered state", info, ok)
	}
	stats := r.Stats()
	if stats.Entries != 1 || stats.Discovered != 1 {
		t.Fatalf("stats = %+v, want one discovered entry", stats)
	}
}

func TestSourceBudgetCapsSourcesPerEntry(t *testing.T) {
	r := newCodex(2, 0)
	mustEntry(t, r, "entry-1", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustDiscover(t, r, "entry-1", "source-2")
	if err := r.Discover("entry-1", "source-3"); !errors.Is(err, impl.ErrSourceBudget) {
		t.Fatalf("over-budget source error = %v, want ErrSourceBudget", err)
	}
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.Sources != 2 {
		t.Fatalf("entry = %+v/%v, want two sources", info, ok)
	}
}

func TestFrameBudgetCapsRegistrationsPerFrame(t *testing.T) {
	r := newCodex(0, 2)
	mustEntry(t, r, "entry-1", "region-a")
	mustEntry(t, r, "entry-2", "region-a")
	mustEntry(t, r, "entry-3", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustDiscover(t, r, "entry-2", "source-2")
	if err := r.Discover("entry-3", "source-3"); !errors.Is(err, impl.ErrFrameBudget) {
		t.Fatalf("over-budget frame error = %v, want ErrFrameBudget", err)
	}
	info, ok := r.EntryStatus("entry-3")
	if !ok || info.State != impl.StateUndiscovered || info.Sources != 0 {
		t.Fatalf("entry = %+v/%v, want an untouched entry", info, ok)
	}
	if err := r.SetFrame(1); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	mustDiscover(t, r, "entry-3", "source-3")
}

func TestConfirmRequiresDiscovery(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	if err := r.Confirm("entry-1"); !errors.Is(err, impl.ErrNotDiscovered) {
		t.Fatalf("confirm before discovery error = %v, want ErrNotDiscovered", err)
	}
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.State != impl.StateConfirmed || info.ConfirmedRevision != 1 {
		t.Fatalf("entry = %+v/%v, want confirmed revision 1", info, ok)
	}
	if err := r.Confirm("entry-1"); err != nil {
		t.Fatalf("second confirm failed: %v", err)
	}
}

func TestReviseTurnsConfirmedEntryPending(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	revision, err := r.ReviseEntry("entry-1")
	if err != nil {
		t.Fatalf("ReviseEntry failed: %v", err)
	}
	if revision != 2 {
		t.Fatalf("revision = %d, want 2", revision)
	}
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.Revision != 2 || info.State != impl.StatePending || info.ConfirmedRevision != 1 {
		t.Fatalf("entry = %+v/%v, want pending at revision 2", info, ok)
	}
	stats := r.Stats()
	if stats.Pending != 1 || stats.Confirmed != 0 {
		t.Fatalf("stats = %+v, want one pending entry", stats)
	}
}

func TestReviseUndiscoveredEntryKeepsState(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	revision, err := r.ReviseEntry("entry-1")
	if err != nil || revision != 2 {
		t.Fatalf("ReviseEntry = %d/%v, want revision 2", revision, err)
	}
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.State != impl.StateUndiscovered || info.Revision != 2 {
		t.Fatalf("entry = %+v/%v, want undiscovered at revision 2", info, ok)
	}
	if err := r.Confirm("entry-1"); !errors.Is(err, impl.ErrNotDiscovered) {
		t.Fatalf("confirm error = %v, want ErrNotDiscovered", err)
	}
}

func TestConfirmAfterRevision(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	if _, err := r.ReviseEntry("entry-1"); err != nil {
		t.Fatalf("ReviseEntry failed: %v", err)
	}
	mustConfirm(t, r, "entry-1")
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.State != impl.StateConfirmed || info.ConfirmedRevision != 2 {
		t.Fatalf("entry = %+v/%v, want confirmed revision 2", info, ok)
	}
}

func TestRegionCompleteWhenAllEntriesConfirmed(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustEntry(t, r, "entry-2", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustDiscover(t, r, "entry-2", "source-2")
	mustConfirm(t, r, "entry-1")
	mustConfirm(t, r, "entry-2")
	status := r.RegionStatus("region-a")
	if !status.Complete || status.Entries != 2 || status.Confirmed != 2 {
		t.Fatalf("region = %+v, want a complete region with two entries", status)
	}
	if status.Pending != 0 || status.Undiscovered != 0 {
		t.Fatalf("region = %+v, want no pending or undiscovered entry", status)
	}
	stats := r.Stats()
	if stats.Regions != 1 || stats.CompleteRegions != 1 {
		t.Fatalf("stats = %+v, want one complete region", stats)
	}
}

func TestRegionIncompleteWithUndiscoveredEntry(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustEntry(t, r, "entry-2", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	status := r.RegionStatus("region-a")
	if status.Complete {
		t.Fatalf("region = %+v, want it incomplete", status)
	}
	if status.Entries != 2 || status.Confirmed != 1 || status.Undiscovered != 1 {
		t.Fatalf("region = %+v, want one confirmed and one undiscovered entry", status)
	}
}

func TestRegionsAreSortedAndUnknownRegionIsEmpty(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-2", "region-b")
	mustEntry(t, r, "entry-1", "region-a")
	regions := r.Regions()
	if len(regions) != 2 || regions[0] != "region-a" || regions[1] != "region-b" {
		t.Fatalf("regions = %v, want region-a then region-b", regions)
	}
	empty := r.RegionStatus("region-missing")
	if empty.Entries != 0 || empty.Complete {
		t.Fatalf("empty region = %+v, want zero entries and incomplete", empty)
	}
}

func TestSnapshotRestorePreservesDiscoveries(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustEntry(t, r, "entry-2", "region-b")
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	mustDiscover(t, r, "entry-2", "source-2")
	if _, err := r.ReviseEntry("entry-2"); err != nil {
		t.Fatalf("ReviseEntry failed: %v", err)
	}
	if err := r.SetFrame(3); err != nil {
		t.Fatalf("SetFrame failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCodex(4, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != r.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), r.Config())
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	if got := restored.Frame(); got != 3 {
		t.Fatalf("restored frame = %d, want 3", got)
	}
	first, ok := restored.EntryStatus("entry-1")
	if !ok || first.State != impl.StateConfirmed || first.ConfirmedRevision != 1 {
		t.Fatalf("restored entry-1 = %+v/%v, want confirmed revision 1", first, ok)
	}
	second, ok := restored.EntryStatus("entry-2")
	if !ok || second.State != impl.StatePending || second.Revision != 2 {
		t.Fatalf("restored entry-2 = %+v/%v, want pending at revision 2", second, ok)
	}
	if err := restored.SetFrame(4); err != nil {
		t.Fatalf("SetFrame after restore failed: %v", err)
	}
	mustConfirm(t, restored, "entry-2")
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newCodex(4, 4)
	mustEntry(t, r, "entry-1", "region-a")
	mustDiscover(t, r, "entry-1", "source-1")
	mustConfirm(t, r, "entry-1")
	before := r.Stats()
	if err := r.Restore([]byte("not-a-discovery-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := r.EntryStatus("entry-1")
	if !ok || info.State != impl.StateConfirmed {
		t.Fatalf("entry after bad restore = %+v/%v, want confirmed", info, ok)
	}
	if r.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", r.Stats(), before)
	}
}
