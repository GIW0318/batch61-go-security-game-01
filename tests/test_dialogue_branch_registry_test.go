package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-01"
)

func newDialogueRegistry(entries, summaries int) *impl.DialogueBranchRegistry {
	return impl.NewDialogueBranchRegistry(impl.DialogueConfig{
		MaxEntriesPerSegment:   entries,
		MaxSummariesPerSegment: summaries,
	})
}

func mustDialogueSegment(t *testing.T, r *impl.DialogueBranchRegistry, segmentID string) {
	t.Helper()
	if err := r.CreateSegment(segmentID); err != nil {
		t.Fatalf("CreateSegment(%q) failed: %v", segmentID, err)
	}
}

func mustDialogueNode(t *testing.T, r *impl.DialogueBranchRegistry, segmentID, nodeID, groupID string, oneShot bool) {
	t.Helper()
	if err := r.AddNode(segmentID, nodeID, groupID, oneShot); err != nil {
		t.Fatalf("AddNode(%q, %q) failed: %v", segmentID, nodeID, err)
	}
}

func TestCreateSegmentValidatesAndRejectsDuplicates(t *testing.T) {
	r := newDialogueRegistry(4, 4)
	if err := r.CreateSegment(""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank segment error = %v, want ErrInvalidRequest", err)
	}
	mustDialogueSegment(t, r, "seg-a")
	if err := r.CreateSegment("seg-a"); !errors.Is(err, impl.ErrSegmentExists) {
		t.Fatalf("duplicate segment error = %v, want ErrSegmentExists", err)
	}
	if err := r.AddNode("seg-missing", "node-1", "", true); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("add to unknown segment error = %v, want ErrSegmentNotFound", err)
	}
}

func TestAddNodeValidatesIdentifiers(t *testing.T) {
	r := newDialogueRegistry(4, 4)
	mustDialogueSegment(t, r, "seg-a")
	if err := r.AddNode("seg-a", "", "", true); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank node error = %v, want ErrInvalidRequest", err)
	}
	mustDialogueNode(t, r, "seg-a", "node-1", "group-a", true)
	if err := r.AddNode("seg-a", "node-1", "group-a", true); !errors.Is(err, impl.ErrNodeExists) {
		t.Fatalf("duplicate node error = %v, want ErrNodeExists", err)
	}
}

func TestEnterConsumesNodeAndRecordsEntry(t *testing.T) {
	r := newDialogueRegistry(4, 4)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	r.SetFrame(4)
	result, err := r.Enter("req-1", "seg-a", "node-1")
	if err != nil {
		t.Fatalf("Enter failed: %v", err)
	}
	if !result.Applied || result.Revisit || result.Replay {
		t.Fatalf("first entry = %+v, want a fresh application", result)
	}
	if result.State != impl.NodeConsumed || result.Entries != 1 {
		t.Fatalf("first entry state = %+v, want consumed with one entry", result)
	}
	node, ok := r.InspectNode("seg-a", "node-1")
	if !ok || node.State != impl.NodeConsumed || node.Entries != 1 {
		t.Fatalf("inspected node = %+v/%v, want consumed once", node, ok)
	}
}

func TestEnterRejectsBlankAndUnknownTargets(t *testing.T) {
	r := newDialogueRegistry(4, 4)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	if _, err := r.Enter("", "seg-a", "node-1"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := r.Enter("req-1", "seg-missing", "node-1"); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("unknown segment error = %v, want ErrSegmentNotFound", err)
	}
	if _, err := r.Enter("req-1", "seg-a", "node-missing"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown node error = %v, want ErrNodeNotFound", err)
	}
	if stats := r.Stats(); stats.Entries != 0 || stats.Consumed != 0 {
		t.Fatalf("stats after rejected entries = %+v, want no entries", stats)
	}
}

func TestDuplicateRequestReplaysFirstResult(t *testing.T) {
	r := newDialogueRegistry(4, 4)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	first, err := r.Enter("req-1", "seg-a", "node-1")
	if err != nil {
		t.Fatalf("first Enter failed: %v", err)
	}
	second, err := r.Enter("req-1", "seg-a", "node-1")
	if err != nil {
		t.Fatalf("replayed Enter failed: %v", err)
	}
	if second.Applied || !second.Replay {
		t.Fatalf("replayed entry = %+v, want replay without application", second)
	}
	if second.State != first.State || second.Entries != first.Entries || second.SummaryCount != 0 {
		t.Fatalf("replayed entry = %+v, want first result %+v", second, first)
	}
	if stats := r.Stats(); stats.Entries != 1 || stats.Summaries != 0 {
		t.Fatalf("stats after replay = %+v, want one entry and no summary", stats)
	}
}

func TestExclusiveGroupLocksOtherNodes(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-3", "group-b", true)
	r.SetFrame(1)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("first group entry failed: %v", err)
	}
	r.SetFrame(2)
	if _, err := r.Enter("req-2", "seg-a", "node-2"); !errors.Is(err, impl.ErrNodeLocked) {
		t.Fatalf("second group entry error = %v, want ErrNodeLocked", err)
	}
	r.SetFrame(3)
	if _, err := r.Enter("req-3", "seg-a", "node-3"); err != nil {
		t.Fatalf("entry from another group failed: %v", err)
	}
	locked, ok := r.InspectNode("seg-a", "node-2")
	if !ok || locked.State != impl.NodeLocked || locked.Entries != 0 {
		t.Fatalf("locked node = %+v/%v, want locked without entries", locked, ok)
	}
	if stats := r.Stats(); stats.Consumed != 2 || stats.Locked != 1 || stats.Entries != 2 {
		t.Fatalf("stats = %+v, want two consumed and one locked", stats)
	}
}

func TestEntryBudgetCapsConsumption(t *testing.T) {
	r := newDialogueRegistry(1, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "group-b", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("first entry failed: %v", err)
	}
	if _, err := r.Enter("req-2", "seg-a", "node-2"); !errors.Is(err, impl.ErrEntryBudget) {
		t.Fatalf("entry over budget error = %v, want ErrEntryBudget", err)
	}
	node, ok := r.InspectNode("seg-a", "node-2")
	if !ok || node.State != impl.NodePending {
		t.Fatalf("node over budget = %+v/%v, want still pending", node, ok)
	}
}

func TestSummaryBudgetCapsRevisits(t *testing.T) {
	r := newDialogueRegistry(10, 1)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("first entry failed: %v", err)
	}
	revisit, err := r.Enter("req-2", "seg-a", "node-1")
	if err != nil {
		t.Fatalf("first revisit failed: %v", err)
	}
	if !revisit.Revisit || revisit.Applied || revisit.SummaryCount != 1 {
		t.Fatalf("first revisit = %+v, want read-only summary count 1", revisit)
	}
	if _, err := r.Enter("req-3", "seg-a", "node-1"); !errors.Is(err, impl.ErrSummaryBudget) {
		t.Fatalf("revisit over budget error = %v, want ErrSummaryBudget", err)
	}
}

func TestSealSegmentBlocksPendingEntries(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueSegment(t, r, "seg-b")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("entry before sealing failed: %v", err)
	}
	if err := r.SealSegment("seg-a"); err != nil {
		t.Fatalf("SealSegment failed: %v", err)
	}
	if err := r.SealSegment("seg-a"); err != nil {
		t.Fatalf("second SealSegment failed: %v", err)
	}
	if _, err := r.Enter("req-2", "seg-a", "node-2"); !errors.Is(err, impl.ErrSegmentSealed) {
		t.Fatalf("entry after sealing error = %v, want ErrSegmentSealed", err)
	}
	if _, err := r.Revisit("seg-a", "node-1"); err != nil {
		t.Fatalf("revisit of consumed node after sealing failed: %v", err)
	}
	if err := r.SealSegment("seg-missing"); !errors.Is(err, impl.ErrSegmentNotFound) {
		t.Fatalf("seal unknown segment error = %v, want ErrSegmentNotFound", err)
	}
	if _, err := r.Enter("req-3", "seg-b", "node-missing"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("entry in open segment error = %v, want ErrNodeNotFound", err)
	}
}

func TestStatsReportNodeStates(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-3", "group-b", true)
	mustDialogueSegment(t, r, "seg-b")
	mustDialogueNode(t, r, "seg-b", "node-4", "", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("entry failed: %v", err)
	}
	stats := r.Stats()
	if stats.Segments != 2 || stats.Nodes != 4 {
		t.Fatalf("stats = %+v, want two segments and four nodes", stats)
	}
	if stats.Pending != 3 || stats.Consumed != 1 || stats.Locked != 1 || stats.Entries != 1 {
		t.Fatalf("stats = %+v, want three pending, one consumed and one locked", stats)
	}
	if stats.Summaries != 0 {
		t.Fatalf("summaries = %d, want 0", stats.Summaries)
	}
}

func TestSnapshotRestorePreservesConsumedNodes(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("first entry failed: %v", err)
	}
	if _, err := r.Enter("req-2", "seg-a", "node-2"); err != nil {
		t.Fatalf("second entry failed: %v", err)
	}
	data, err := r.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newDialogueRegistry(10, 10)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != r.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), r.Stats())
	}
	for _, nodeID := range []string{"node-1", "node-2"} {
		node, ok := restored.InspectNode("seg-a", nodeID)
		if !ok || node.State != impl.NodeConsumed || node.Entries != 1 {
			t.Fatalf("restored node %q = %+v/%v, want consumed once", nodeID, node, ok)
		}
	}
	replay, err := restored.Enter("req-1", "seg-a", "node-1")
	if err != nil {
		t.Fatalf("replay after restore failed: %v", err)
	}
	if !replay.Replay || replay.Applied || replay.Entries != 1 {
		t.Fatalf("replay after restore = %+v, want one replayed entry", replay)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)
	if _, err := r.Enter("req-1", "seg-a", "node-1"); err != nil {
		t.Fatalf("entry failed: %v", err)
	}
	if err := r.Restore([]byte("not-a-dialogue-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := r.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	node, ok := r.InspectNode("seg-a", "node-1")
	if !ok || node.State != impl.NodeConsumed || node.Entries != 1 {
		t.Fatalf("node after bad restore = %+v/%v, want consumed once", node, ok)
	}
	if stats := r.Stats(); stats.Entries != 1 {
		t.Fatalf("stats after bad restore = %+v, want one entry", stats)
	}
}

func TestConfigAndFrameAreDeterministic(t *testing.T) {
	r := newDialogueRegistry(3, 2)
	cfg := r.Config()
	if cfg.MaxEntriesPerSegment != 3 || cfg.MaxSummariesPerSegment != 2 {
		t.Fatalf("Config = %+v, want entries 3 and summaries 2", cfg)
	}
	r.SetFrame(7)
	if got := r.Frame(); got != 7 {
		t.Fatalf("Frame = %d, want 7", got)
	}
	r.SetFrame(11)
	if got := r.Frame(); got != 11 {
		t.Fatalf("Frame after second set = %d, want 11", got)
	}
}

func TestConcurrentSameRequestSettlesOnce(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "", true)

	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.EntryResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := r.Enter("req-shared", "seg-a", "node-1")
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent entry error = %v, want nil", err)
		}
	}
	applied := 0
	replayed := 0
	for result := range results {
		if result.Applied {
			applied++
		}
		if result.Replay {
			replayed++
		}
		if result.State != impl.NodeConsumed || result.Entries != 1 {
			t.Fatalf("concurrent result = %+v, want one consumed entry", result)
		}
	}
	if applied != 1 || replayed != workers-1 {
		t.Fatalf("applied/replayed = %d/%d, want 1/%d", applied, replayed, workers-1)
	}
	if stats := r.Stats(); stats.Entries != 1 || stats.Consumed != 1 {
		t.Fatalf("stats after concurrent entries = %+v, want one entry", stats)
	}
}

func TestConcurrentGroupEntriesConsumeOneNode(t *testing.T) {
	r := newDialogueRegistry(10, 10)
	mustDialogueSegment(t, r, "seg-a")
	mustDialogueNode(t, r, "seg-a", "node-1", "group-a", true)
	mustDialogueNode(t, r, "seg-a", "node-2", "group-a", true)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, nodeID := range []string{"node-1", "node-2"} {
		nodeID := nodeID
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.Enter("req-"+nodeID, "seg-a", nodeID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	succeeded := 0
	locked := 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, impl.ErrNodeLocked):
			locked++
		default:
			t.Fatalf("concurrent group entry error = %v, want nil or ErrNodeLocked", err)
		}
	}
	if succeeded != 1 || locked != 1 {
		t.Fatalf("succeeded/locked = %d/%d, want 1/1", succeeded, locked)
	}
	if stats := r.Stats(); stats.Consumed != 1 || stats.Locked != 1 || stats.Entries != 1 {
		t.Fatalf("stats after concurrent group entries = %+v, want one consumed and one locked", stats)
	}
}
