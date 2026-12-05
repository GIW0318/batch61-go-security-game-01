package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-15"
)

func newAssembler(perScroll, maxAttempts int) *impl.TreasureMapAssembler {
	return impl.NewTreasureMapAssembler(impl.TreasureConfig{
		FragmentsPerScroll: perScroll,
		MaxSolveAttempts:   maxAttempts,
	})
}

func mustScroll(t *testing.T, a *impl.TreasureMapAssembler, scrollID string, required int) {
	t.Helper()
	if err := a.AddScroll(scrollID, required); err != nil {
		t.Fatalf("AddScroll(%q, %d) failed: %v", scrollID, required, err)
	}
}

func fragmentFor(scrollID string, number int, runeValue string) impl.Fragment {
	return impl.Fragment{
		ScrollID: scrollID,
		Number:   number,
		SourceID: "source-a",
		Rune:     runeValue,
	}
}

func mustSubmit(t *testing.T, a *impl.TreasureMapAssembler, fragment impl.Fragment) impl.ScrollInfo {
	t.Helper()
	info, err := a.Submit(fragment)
	if err != nil {
		t.Fatalf("Submit(%+v) failed: %v", fragment, err)
	}
	return info
}

func TestAddScrollValidates(t *testing.T) {
	a := newAssembler(4, 3)
	if cfg := a.Config(); cfg.FragmentsPerScroll != 4 || cfg.MaxSolveAttempts != 3 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
	if err := a.AddScroll("", 2); !errors.Is(err, impl.ErrInvalidScroll) {
		t.Fatalf("empty scroll error = %v, want ErrInvalidScroll", err)
	}
	if err := a.AddScroll("s1", 0); !errors.Is(err, impl.ErrInvalidScroll) {
		t.Fatalf("zero required error = %v, want ErrInvalidScroll", err)
	}
	if err := a.AddScroll("s1", 5); !errors.Is(err, impl.ErrInvalidScroll) {
		t.Fatalf("over-limit required error = %v, want ErrInvalidScroll", err)
	}
	mustScroll(t, a, "s1", 3)
	if err := a.AddScroll("s1", 3); !errors.Is(err, impl.ErrScrollExists) {
		t.Fatalf("duplicate scroll error = %v, want ErrScrollExists", err)
	}
	info, ok := a.Scroll("s1")
	if !ok || info.ScrollID != "s1" || info.Required != 3 || info.Collected != 0 || info.State != impl.ScrollIncomplete {
		t.Fatalf("new scroll = %+v/%v, want an empty incomplete scroll", info, ok)
	}
}

func TestSubmitValidatesFragment(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 3)
	if _, err := a.Submit(fragmentFor("ghost", 1, "A")); !errors.Is(err, impl.ErrScrollNotFound) {
		t.Fatalf("unknown scroll error = %v, want ErrScrollNotFound", err)
	}
	if _, err := a.Submit(fragmentFor("s1", 0, "A")); !errors.Is(err, impl.ErrFragmentOutOfRange) {
		t.Fatalf("zero number error = %v, want ErrFragmentOutOfRange", err)
	}
	if _, err := a.Submit(fragmentFor("s1", 4, "A")); !errors.Is(err, impl.ErrFragmentOutOfRange) {
		t.Fatalf("over-range number error = %v, want ErrFragmentOutOfRange", err)
	}
	noSource := fragmentFor("s1", 1, "A")
	noSource.SourceID = ""
	if _, err := a.Submit(noSource); !errors.Is(err, impl.ErrInvalidFragment) {
		t.Fatalf("empty source error = %v, want ErrInvalidFragment", err)
	}
	noRune := fragmentFor("s1", 1, "")
	if _, err := a.Submit(noRune); !errors.Is(err, impl.ErrInvalidFragment) {
		t.Fatalf("empty rune error = %v, want ErrInvalidFragment", err)
	}
	if stats := a.Stats(); stats.Fragments != 0 || stats.Scrolls != 1 {
		t.Fatalf("stats after rejected fragments = %+v, want one empty scroll", stats)
	}
}

func TestSubmitCollectsUntilComplete(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 3)
	info := mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	if info.Collected != 1 || info.State != impl.ScrollIncomplete {
		t.Fatalf("first fragment = %+v, want one collected and incomplete", info)
	}
	info = mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if info.Collected != 2 || info.State != impl.ScrollIncomplete {
		t.Fatalf("second fragment = %+v, want two collected and incomplete", info)
	}
	info = mustSubmit(t, a, fragmentFor("s1", 3, "C"))
	if info.Collected != 3 || info.State != impl.ScrollComplete {
		t.Fatalf("third fragment = %+v, want three collected and complete", info)
	}
	stats := a.Stats()
	if stats.Complete != 1 || stats.Incomplete != 0 || stats.Fragments != 3 {
		t.Fatalf("stats after completion = %+v, want one complete scroll with three fragments", stats)
	}
}

func TestDuplicateFragmentIsIdempotent(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	info := mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if info.Collected != 1 || info.State != impl.ScrollIncomplete {
		t.Fatalf("duplicate submission = %+v, want one collected fragment", info)
	}
	if stats := a.Stats(); stats.Fragments != 1 || stats.Duplicates != 1 {
		t.Fatalf("stats after duplicate = %+v, want one fragment and one duplicate", stats)
	}
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	info = mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	if info.State != impl.ScrollComplete || info.Collected != 2 {
		t.Fatalf("duplicate on complete scroll = %+v, want two collected and complete", info)
	}
	if stats := a.Stats(); stats.Fragments != 2 || stats.Duplicates != 2 {
		t.Fatalf("stats after second duplicate = %+v, want two fragments and two duplicates", stats)
	}
}

func TestFragmentsAreSortedAndScoped(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 3)
	mustSubmit(t, a, fragmentFor("s1", 3, "C"))
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	fragments := a.Fragments("s1")
	if len(fragments) != 2 || fragments[0].Number != 1 || fragments[1].Number != 3 {
		t.Fatalf("fragments = %+v, want numbers 1 then 3", fragments)
	}
	if fragments[0].Rune != "A" || fragments[1].Rune != "C" {
		t.Fatalf("fragment runes = %+v, want A then C", fragments)
	}
	if got := a.Fragments("ghost"); len(got) != 0 {
		t.Fatalf("unknown scroll fragments = %+v, want none", got)
	}
	if _, ok := a.Scroll("ghost"); ok {
		t.Fatal("Scroll reported an unknown scroll")
	}
}

func TestSolveRequiresCompleteScroll(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if _, err := a.Solve("s1", "A"); !errors.Is(err, impl.ErrNotComplete) {
		t.Fatalf("incomplete solve error = %v, want ErrNotComplete", err)
	}
	info, _ := a.Scroll("s1")
	if info.Attempts != 0 {
		t.Fatalf("attempts after incomplete solve = %d, want 0", info.Attempts)
	}
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	if _, err := a.Solve("s1", "AB"); err != nil {
		t.Fatalf("complete solve failed: %v", err)
	}
}

func TestSolveRejectsWrongCode(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	if _, err := a.Solve("s1", "AX"); !errors.Is(err, impl.ErrSolveMismatch) {
		t.Fatalf("wrong code error = %v, want ErrSolveMismatch", err)
	}
	info, ok := a.Scroll("s1")
	if !ok || info.State != impl.ScrollComplete || info.Attempts != 1 {
		t.Fatalf("scroll after wrong code = %+v/%v, want complete with one attempt", info, ok)
	}
	if stats := a.Stats(); stats.SolveAttempts != 1 || stats.Complete != 1 {
		t.Fatalf("stats after wrong code = %+v, want one attempt and one complete scroll", stats)
	}
}

func TestSolveSuccessSetsCoordinates(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	result, err := a.Solve("s1", "AB")
	if err != nil {
		t.Fatalf("Solve failed: %v", err)
	}
	if result.ScrollID != "s1" || result.Checksum != "AB" || result.Attempts != 1 {
		t.Fatalf("solve result = %+v, want scroll s1 with checksum AB", result)
	}
	if result.X < 0 || result.X > 999 || result.Y < 0 || result.Y > 999 {
		t.Fatalf("coordinates = %d,%d, want both in 0..999", result.X, result.Y)
	}
	info, ok := a.Scroll("s1")
	if !ok || info.State != impl.ScrollSolved || info.X != result.X || info.Y != result.Y {
		t.Fatalf("scroll after solve = %+v/%v, want solved coordinates %d,%d", info, ok, result.X, result.Y)
	}
}

func TestSolveBudgetExhausts(t *testing.T) {
	a := newAssembler(4, 2)
	mustScroll(t, a, "s1", 1)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if _, err := a.Solve("s1", "X"); !errors.Is(err, impl.ErrSolveMismatch) {
		t.Fatalf("first wrong code error = %v, want ErrSolveMismatch", err)
	}
	if _, err := a.Solve("s1", "Y"); !errors.Is(err, impl.ErrSolveMismatch) {
		t.Fatalf("second wrong code error = %v, want ErrSolveMismatch", err)
	}
	if _, err := a.Solve("s1", "A"); !errors.Is(err, impl.ErrSolveBudget) {
		t.Fatalf("exhausted solve error = %v, want ErrSolveBudget", err)
	}
	info, _ := a.Scroll("s1")
	if info.Attempts != 2 || info.State != impl.ScrollComplete {
		t.Fatalf("scroll after budget = %+v, want complete with two attempts", info)
	}
}

func TestSolveAfterSolvedRejects(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 1)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if _, err := a.Solve("s1", "A"); err != nil {
		t.Fatalf("first solve failed: %v", err)
	}
	if _, err := a.Solve("s1", "A"); !errors.Is(err, impl.ErrAlreadySolved) {
		t.Fatalf("second solve error = %v, want ErrAlreadySolved", err)
	}
}

func TestClaimRequiresSolvedScroll(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 1)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	if _, err := a.Claim("s1"); !errors.Is(err, impl.ErrNotSolved) {
		t.Fatalf("claim before solve error = %v, want ErrNotSolved", err)
	}
	if _, err := a.Solve("s1", "A"); err != nil {
		t.Fatalf("Solve failed: %v", err)
	}
	info, err := a.Claim("s1")
	if err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	if info.State != impl.ScrollClaimed {
		t.Fatalf("claimed scroll = %+v, want ScrollClaimed", info)
	}
	if _, err := a.Claim("s1"); !errors.Is(err, impl.ErrAlreadyClaimed) {
		t.Fatalf("second claim error = %v, want ErrAlreadyClaimed", err)
	}
}

func TestStatsTracksScrollStates(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 1)
	mustScroll(t, a, "s2", 1)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	mustSubmit(t, a, fragmentFor("s2", 1, "B"))
	if _, err := a.Solve("s2", "B"); err != nil {
		t.Fatalf("Solve failed: %v", err)
	}
	if _, err := a.Claim("s2"); err != nil {
		t.Fatalf("Claim failed: %v", err)
	}
	stats := a.Stats()
	if stats.Scrolls != 2 || stats.Fragments != 2 || stats.Incomplete != 0 || stats.Complete != 1 || stats.Solved != 0 || stats.Claimed != 1 {
		t.Fatalf("stats = %+v, want one complete and one claimed scroll", stats)
	}
	if stats.Duplicates != 0 || stats.SolveAttempts != 1 {
		t.Fatalf("stats counters = %+v, want zero duplicates and one solve attempt", stats)
	}
	if err := a.Reset(); err != nil {
		t.Fatalf("Reset failed: %v", err)
	}
	stats = a.Stats()
	if stats != (impl.TreasureStats{}) {
		t.Fatalf("stats after reset = %+v, want an empty assembler", stats)
	}
	if _, ok := a.Scroll("s1"); ok {
		t.Fatal("reset assembler still reports the old scroll")
	}
}

func TestConcurrentDuplicateSubmitCountsOnce(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := a.Submit(fragmentFor("s1", 1, "A")); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent submit error = %v, want nil", err)
	}
	info, ok := a.Scroll("s1")
	if !ok || info.Collected != 1 {
		t.Fatalf("scroll after concurrent duplicates = %+v/%v, want one collected fragment", info, ok)
	}
	stats := a.Stats()
	if stats.Fragments != 1 || stats.Duplicates != workers-1 {
		t.Fatalf("stats after concurrent duplicates = %+v, want one fragment and %d duplicates", stats, workers-1)
	}
}

func TestSnapshotRestorePreservesScroll(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	result, err := a.Solve("s1", "AB")
	if err != nil {
		t.Fatalf("Solve failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newAssembler(4, 3)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	info, ok := restored.Scroll("s1")
	if !ok || info.State != impl.ScrollSolved || info.X != result.X || info.Y != result.Y || info.Attempts != 1 {
		t.Fatalf("restored scroll = %+v/%v, want solved coordinates %d,%d", info, ok, result.X, result.Y)
	}
	if fragments := restored.Fragments("s1"); len(fragments) != 2 {
		t.Fatalf("restored fragments = %+v, want two", fragments)
	}
	claimed, err := restored.Claim("s1")
	if err != nil || claimed.State != impl.ScrollClaimed {
		t.Fatalf("claim after restore = %+v/%v, want ScrollClaimed", claimed, err)
	}
	if original, _ := a.Scroll("s1"); original.State != impl.ScrollSolved {
		t.Fatalf("original scroll state = %v, want ScrollSolved", original.State)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	a := newAssembler(4, 3)
	mustScroll(t, a, "s1", 2)
	mustSubmit(t, a, fragmentFor("s1", 1, "A"))
	mustSubmit(t, a, fragmentFor("s1", 2, "B"))
	if _, err := a.Solve("s1", "AB"); err != nil {
		t.Fatalf("Solve failed: %v", err)
	}
	before := a.Stats()
	if err := a.Restore([]byte("not-a-treasure")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := a.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if a.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", a.Stats(), before)
	}
	info, ok := a.Scroll("s1")
	if !ok || info.State != impl.ScrollSolved {
		t.Fatalf("scroll after bad restore = %+v/%v, want ScrollSolved", info, ok)
	}
}
