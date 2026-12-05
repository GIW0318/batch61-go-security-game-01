package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-16"
)

func newReforgeArbiter(t *testing.T, shards int) *impl.ReforgeAffixArbiter {
	t.Helper()
	a := impl.NewReforgeAffixArbiter(impl.ReforgeConfig{MaxLocks: 2, BaseCost: 10, CostPerLock: 5})
	if err := a.AddShards(shards); err != nil {
		t.Fatalf("AddShards(%d) failed: %v", shards, err)
	}
	return a
}

func reforgeSwordAffixes() []impl.Affix {
	return []impl.Affix{
		{ID: "affix-a", Tier: 1},
		{ID: "affix-b", Tier: 1},
		{ID: "affix-c", Tier: 1},
	}
}

func reforgePool() []impl.Affix {
	return []impl.Affix{
		{ID: "pool-1", Tier: 2},
		{ID: "pool-2", Tier: 2},
		{ID: "pool-3", Tier: 2},
		{ID: "pool-4", Tier: 2},
	}
}

func mustRegisterSword(t *testing.T, a *impl.ReforgeAffixArbiter) {
	t.Helper()
	if err := a.RegisterEquipment("sword-1", reforgeSwordAffixes()); err != nil {
		t.Fatalf("RegisterEquipment failed: %v", err)
	}
}

func mustSwordAffixes(t *testing.T, a *impl.ReforgeAffixArbiter) []impl.Affix {
	t.Helper()
	affixes, err := a.Affixes("sword-1")
	if err != nil {
		t.Fatalf("Affixes failed: %v", err)
	}
	return affixes
}

func affixesEqual(got, want []impl.Affix) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestConfigAndShards(t *testing.T) {
	a := impl.NewReforgeAffixArbiter(impl.ReforgeConfig{MaxLocks: 3, BaseCost: 12, CostPerLock: 4})
	cfg := a.Config()
	if cfg.MaxLocks != 3 || cfg.BaseCost != 12 || cfg.CostPerLock != 4 {
		t.Fatalf("Config = %+v, want MaxLocks 3, BaseCost 12, CostPerLock 4", cfg)
	}
	if err := a.AddShards(50); err != nil {
		t.Fatalf("AddShards(50) failed: %v", err)
	}
	if got := a.Shards(); got != 50 {
		t.Fatalf("Shards = %d, want 50", got)
	}
	if err := a.AddShards(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("AddShards(0) error = %v, want ErrInvalidRequest", err)
	}
	if err := a.AddShards(-5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("AddShards(-5) error = %v, want ErrInvalidRequest", err)
	}
	if got := a.Shards(); got != 50 {
		t.Fatalf("Shards after rejected credits = %d, want 50", got)
	}
}

func TestRegisterEquipmentValidation(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	if err := a.RegisterEquipment(" ", reforgeSwordAffixes()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank equipment error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterEquipment("sword-1", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty affix error = %v, want ErrInvalidRequest", err)
	}
	duplicated := []impl.Affix{{ID: "affix-a", Tier: 1}, {ID: "affix-a", Tier: 2}}
	if err := a.RegisterEquipment("sword-1", duplicated); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate affix error = %v, want ErrInvalidRequest", err)
	}
	if err := a.RegisterEquipment("sword-1", reforgeSwordAffixes()); err != nil {
		t.Fatalf("valid registration failed: %v", err)
	}
	if stats := a.Stats(); stats.Equipment != 1 {
		t.Fatalf("Equipment = %d, want 1", stats.Equipment)
	}
}

func TestRegisterEquipmentDuplicate(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.RegisterEquipment("sword-1", reforgeSwordAffixes()); !errors.Is(err, impl.ErrEquipmentExists) {
		t.Fatalf("duplicate equipment error = %v, want ErrEquipmentExists", err)
	}
	if stats := a.Stats(); stats.Equipment != 1 {
		t.Fatalf("Equipment after duplicate = %d, want 1", stats.Equipment)
	}
}

func TestAffixesCopyIsolated(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	first := mustSwordAffixes(t, a)
	first[0] = impl.Affix{ID: "tampered", Tier: 9}
	second := mustSwordAffixes(t, a)
	if second[0].ID != "affix-a" || second[1].ID != "affix-b" || second[2].ID != "affix-c" {
		t.Fatalf("Affixes after caller mutation = %+v, want the registered affixes", second)
	}
	if _, err := a.Affixes("sword-missing"); !errors.Is(err, impl.ErrEquipmentUnknown) {
		t.Fatalf("unknown equipment error = %v, want ErrEquipmentUnknown", err)
	}
}

func TestLockAffixValidation(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.LockAffix("sword-missing", 0); !errors.Is(err, impl.ErrEquipmentUnknown) {
		t.Fatalf("unknown equipment lock error = %v, want ErrEquipmentUnknown", err)
	}
	if err := a.LockAffix("sword-1", -1); !errors.Is(err, impl.ErrSlotOutOfRange) {
		t.Fatalf("negative slot error = %v, want ErrSlotOutOfRange", err)
	}
	if err := a.LockAffix("sword-1", 3); !errors.Is(err, impl.ErrSlotOutOfRange) {
		t.Fatalf("overflow slot error = %v, want ErrSlotOutOfRange", err)
	}
	if err := a.LockAffix("sword-1", 0); err != nil {
		t.Fatalf("first lock failed: %v", err)
	}
	if err := a.LockAffix("sword-1", 0); !errors.Is(err, impl.ErrSlotLocked) {
		t.Fatalf("duplicate lock error = %v, want ErrSlotLocked", err)
	}
	if got := a.Locks("sword-1"); got != 1 {
		t.Fatalf("Locks = %d, want 1", got)
	}
	if err := a.UnlockAffix("sword-1", 0); err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
	if err := a.UnlockAffix("sword-1", 0); !errors.Is(err, impl.ErrSlotUnlocked) {
		t.Fatalf("second unlock error = %v, want ErrSlotUnlocked", err)
	}
	if got := a.Locks("sword-1"); got != 0 {
		t.Fatalf("Locks after unlock = %d, want 0", got)
	}
}

func TestPreviewKeepsLockedAffixes(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	if err := a.LockAffix("sword-1", 1); err != nil {
		t.Fatalf("LockAffix failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	if preview.EquipmentID != "sword-1" || preview.Locks != 1 || preview.Version != 1 {
		t.Fatalf("preview = %+v, want sword-1 with one lock at version 1", preview)
	}
	if preview.Cost != 15 {
		t.Fatalf("preview cost = %d, want 15", preview.Cost)
	}
	if !affixesEqual(preview.Current, reforgeSwordAffixes()) {
		t.Fatalf("preview current = %+v, want the registered affixes", preview.Current)
	}
	want := []impl.Affix{{ID: "pool-1", Tier: 2}, {ID: "affix-b", Tier: 1}, {ID: "pool-2", Tier: 2}}
	if !affixesEqual(preview.Result, want) {
		t.Fatalf("preview result = %+v, want %+v", preview.Result, want)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, reforgeSwordAffixes()) {
		t.Fatalf("equipment changed before commit: %+v", got)
	}
}

func TestPreviewUsesPoolOrder(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	want := []impl.Affix{{ID: "pool-1", Tier: 2}, {ID: "pool-2", Tier: 2}, {ID: "pool-3", Tier: 2}}
	if !affixesEqual(preview.Result, want) {
		t.Fatalf("preview result = %+v, want the first three pool entries %+v", preview.Result, want)
	}
	if preview.Cost != 10 {
		t.Fatalf("unlocked preview cost = %d, want 10", preview.Cost)
	}
}

func TestPreviewInsufficientShards(t *testing.T) {
	a := impl.NewReforgeAffixArbiter(impl.ReforgeConfig{MaxLocks: 2, BaseCost: 10, CostPerLock: 5})
	if err := a.RegisterEquipment("sword-1", reforgeSwordAffixes()); err != nil {
		t.Fatalf("RegisterEquipment failed: %v", err)
	}
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	if _, err := a.PreviewReforge("sword-1"); !errors.Is(err, impl.ErrInsufficientShards) {
		t.Fatalf("preview without shards error = %v, want ErrInsufficientShards", err)
	}
	if stats := a.Stats(); stats.Previews != 0 {
		t.Fatalf("Previews = %d, want 0", stats.Previews)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, reforgeSwordAffixes()) {
		t.Fatalf("affixes after rejected preview = %+v", got)
	}
	if got := a.Shards(); got != 0 {
		t.Fatalf("Shards = %d, want 0", got)
	}
}

func TestPreviewUnknownEquipment(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	if _, err := a.PreviewReforge("sword-missing"); !errors.Is(err, impl.ErrEquipmentUnknown) {
		t.Fatalf("unknown equipment preview error = %v, want ErrEquipmentUnknown", err)
	}
	if got := a.Locks("sword-missing"); got != 0 {
		t.Fatalf("Locks on unknown equipment = %d, want 0", got)
	}
}

func TestCommitAppliesPreview(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	result, err := a.CommitPreview(preview.PreviewID)
	if err != nil {
		t.Fatalf("CommitPreview failed: %v", err)
	}
	if !result.Applied || result.Cost != 10 || result.Version != 2 {
		t.Fatalf("result = %+v, want applied cost 10 at version 2", result)
	}
	if !affixesEqual(result.Affixes, preview.Result) {
		t.Fatalf("result affixes = %+v, want %+v", result.Affixes, preview.Result)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, preview.Result) {
		t.Fatalf("equipment affixes = %+v, want %+v", got, preview.Result)
	}
	if got := a.Shards(); got != 90 {
		t.Fatalf("Shards = %d, want 90", got)
	}
	if version, err := a.Version("sword-1"); err != nil || version != 2 {
		t.Fatalf("Version = %d/%v, want 2", version, err)
	}
	stats := a.Stats()
	if stats.Previews != 1 || stats.Committed != 1 || stats.ShardsSpent != 10 {
		t.Fatalf("stats = %+v, want one preview, one commit and ten spent", stats)
	}
}

func TestCommitUnknownPreview(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if _, err := a.CommitPreview("preview-ghost"); !errors.Is(err, impl.ErrPreviewUnknown) {
		t.Fatalf("unknown preview commit error = %v, want ErrPreviewUnknown", err)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, reforgeSwordAffixes()) {
		t.Fatalf("affixes after unknown commit = %+v", got)
	}
	if got := a.Shards(); got != 100 {
		t.Fatalf("Shards after unknown commit = %d, want 100", got)
	}
}

func TestCommitIsIdempotent(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	first, err := a.CommitPreview(preview.PreviewID)
	if err != nil {
		t.Fatalf("first commit failed: %v", err)
	}
	second, err := a.CommitPreview(preview.PreviewID)
	if err != nil {
		t.Fatalf("second commit failed: %v", err)
	}
	if !second.Applied || !affixesEqual(second.Affixes, first.Affixes) {
		t.Fatalf("second result = %+v, want the first result %+v", second, first)
	}
	if got := a.Shards(); got != 90 {
		t.Fatalf("Shards after repeated commit = %d, want 90", got)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, first.Affixes) {
		t.Fatalf("affixes after repeated commit = %+v, want %+v", got, first.Affixes)
	}
	stats := a.Stats()
	if stats.Committed != 1 || stats.ShardsSpent != 10 {
		t.Fatalf("stats after repeated commit = %+v, want one commit and ten spent", stats)
	}
}

func TestDiscardPreview(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	if err := a.DiscardPreview(preview.PreviewID); err != nil {
		t.Fatalf("DiscardPreview failed: %v", err)
	}
	if _, err := a.CommitPreview(preview.PreviewID); !errors.Is(err, impl.ErrPreviewDiscarded) {
		t.Fatalf("commit after discard error = %v, want ErrPreviewDiscarded", err)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, reforgeSwordAffixes()) {
		t.Fatalf("affixes after discard = %+v", got)
	}
	if got := a.Shards(); got != 100 {
		t.Fatalf("Shards after discard = %d, want 100", got)
	}
	if err := a.DiscardPreview("preview-ghost"); !errors.Is(err, impl.ErrPreviewUnknown) {
		t.Fatalf("discard unknown error = %v, want ErrPreviewUnknown", err)
	}
	second, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("second preview failed: %v", err)
	}
	if _, err := a.CommitPreview(second.PreviewID); err != nil {
		t.Fatalf("second commit failed: %v", err)
	}
	if err := a.DiscardPreview(second.PreviewID); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("discard committed error = %v, want ErrInvalidRequest", err)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	if err := a.LockAffix("sword-1", 0); err != nil {
		t.Fatalf("LockAffix failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	data, err := a.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewReforgeAffixArbiter(impl.ReforgeConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != a.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), a.Config())
	}
	if restored.Shards() != a.Shards() {
		t.Fatalf("restored shards = %d, want %d", restored.Shards(), a.Shards())
	}
	if restored.Locks("sword-1") != 1 {
		t.Fatalf("restored locks = %d, want 1", restored.Locks("sword-1"))
	}
	if got := mustSwordAffixes(t, restored); !affixesEqual(got, reforgeSwordAffixes()) {
		t.Fatalf("restored affixes = %+v", got)
	}
	if restored.Stats() != a.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), a.Stats())
	}
	result, err := restored.CommitPreview(preview.PreviewID)
	if err != nil {
		t.Fatalf("commit on restored arbiter failed: %v", err)
	}
	if !result.Applied || !affixesEqual(result.Affixes, preview.Result) {
		t.Fatalf("restored commit result = %+v, want the pending preview", result)
	}
	if restored.Shards() != 85 {
		t.Fatalf("restored shards after commit = %d, want 85", restored.Shards())
	}
}

func TestConcurrentCommitAppliesOnce(t *testing.T) {
	a := newReforgeArbiter(t, 100)
	mustRegisterSword(t, a)
	if err := a.SetPool(reforgePool()); err != nil {
		t.Fatalf("SetPool failed: %v", err)
	}
	preview, err := a.PreviewReforge("sword-1")
	if err != nil {
		t.Fatalf("PreviewReforge failed: %v", err)
	}
	const workers = 16
	var wg sync.WaitGroup
	results := make(chan impl.ReforgeResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := a.CommitPreview(preview.PreviewID)
			results <- result
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent commit error = %v, want nil", err)
		}
	}
	count := 0
	for result := range results {
		count++
		if !result.Applied || !affixesEqual(result.Affixes, preview.Result) {
			t.Fatalf("concurrent result = %+v, want the preview result", result)
		}
	}
	if count != workers {
		t.Fatalf("commit results = %d, want %d", count, workers)
	}
	if got := a.Shards(); got != 90 {
		t.Fatalf("Shards after concurrent commits = %d, want 90", got)
	}
	stats := a.Stats()
	if stats.Committed != 1 || stats.ShardsSpent != 10 {
		t.Fatalf("stats after concurrent commits = %+v, want one commit and ten spent", stats)
	}
	if got := mustSwordAffixes(t, a); !affixesEqual(got, preview.Result) {
		t.Fatalf("affixes after concurrent commits = %+v, want %+v", got, preview.Result)
	}
}
