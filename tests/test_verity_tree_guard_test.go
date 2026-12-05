package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-10"
)

var verityNow = time.Date(2026, 11, 3, 13, 5, 0, 0, time.UTC)

func newVerityGuard(maxNodes int) *impl.VerityTreeGuard {
	g := impl.NewVerityTreeGuard(impl.VerityConfig{
		MaxBlocks:       64,
		MaxBlockSize:    16,
		MaxTreeDepth:    8,
		MaxNodesPerRead: maxNodes,
	})
	g.SetNow(verityNow)
	return g
}

func verityBlock(index int) []byte {
	value := byte('a' + index)
	return []byte{value, value, value, value}
}

func mustVerityVolume(t *testing.T, g *impl.VerityTreeGuard, volumeID string, blockCount, blockSize int) {
	t.Helper()
	if err := g.CreateVolume(volumeID, blockCount, blockSize); err != nil {
		t.Fatalf("CreateVolume(%q, %d, %d) failed: %v", volumeID, blockCount, blockSize, err)
	}
	for i := 0; i < blockCount; i++ {
		data := make([]byte, blockSize)
		for j := range data {
			data[j] = byte('a' + i)
		}
		if err := g.WriteBlock(volumeID, i, data); err != nil {
			t.Fatalf("WriteBlock(%q, %d) failed: %v", volumeID, i, err)
		}
	}
}

func mustSealVolume(t *testing.T, g *impl.VerityTreeGuard, volumeID string) impl.RootInfo {
	t.Helper()
	info, err := g.SealVolume(volumeID)
	if err != nil {
		t.Fatalf("SealVolume(%q) failed: %v", volumeID, err)
	}
	return info
}

func mustReadBlock(t *testing.T, g *impl.VerityTreeGuard, volumeID string, index int) impl.ReadResult {
	t.Helper()
	result, err := g.ReadBlock(volumeID, index)
	if err != nil {
		t.Fatalf("ReadBlock(%q, %d) failed: %v", volumeID, index, err)
	}
	return result
}

func TestCreateVolumeValidatesShape(t *testing.T) {
	g := newVerityGuard(0)
	if err := g.CreateVolume(" ", 4, 4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank volume error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateVolume("vol", 3, 4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("non power of two error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateVolume("vol", 0, 4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero blocks error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateVolume("vol", 4, 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero block size error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CreateVolume("vol", 4, 4); err != nil {
		t.Fatalf("CreateVolume failed: %v", err)
	}
	if err := g.CreateVolume("vol", 4, 4); !errors.Is(err, impl.ErrVolumeExists) {
		t.Fatalf("duplicate volume error = %v, want ErrVolumeExists", err)
	}
	small := impl.NewVerityTreeGuard(impl.VerityConfig{MaxBlocks: 2, MaxBlockSize: 16, MaxTreeDepth: 8})
	if err := small.CreateVolume("big", 4, 4); !errors.Is(err, impl.ErrVolumeBudget) {
		t.Fatalf("volume budget error = %v, want ErrVolumeBudget", err)
	}
}

func TestWriteBlockRequiresRangeAndSize(t *testing.T) {
	g := newVerityGuard(0)
	if err := g.CreateVolume("vol", 4, 4); err != nil {
		t.Fatalf("CreateVolume failed: %v", err)
	}
	if err := g.WriteBlock("vol", -1, []byte("aaaa")); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("negative index error = %v, want ErrBlockNotFound", err)
	}
	if err := g.WriteBlock("vol", 4, []byte("aaaa")); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("out of range index error = %v, want ErrBlockNotFound", err)
	}
	if err := g.WriteBlock("vol", 0, []byte("aaa")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("short block error = %v, want ErrInvalidRequest", err)
	}
	if err := g.WriteBlock("vol", 0, []byte("aaaa")); err != nil {
		t.Fatalf("first write failed: %v", err)
	}
	if err := g.WriteBlock("vol", 0, []byte("bbbb")); err != nil {
		t.Fatalf("overwrite before seal failed: %v", err)
	}
}

func TestSealRequiresAllBlocksAndIsOneShot(t *testing.T) {
	g := newVerityGuard(0)
	if err := g.CreateVolume("vol", 4, 4); err != nil {
		t.Fatalf("CreateVolume failed: %v", err)
	}
	if err := g.WriteBlock("vol", 0, []byte("aaaa")); err != nil {
		t.Fatalf("WriteBlock failed: %v", err)
	}
	if _, err := g.SealVolume("vol"); !errors.Is(err, impl.ErrIncompleteVolume) {
		t.Fatalf("incomplete seal error = %v, want ErrIncompleteVolume", err)
	}
	for i := 1; i < 4; i++ {
		if err := g.WriteBlock("vol", i, []byte("aaaa")); err != nil {
			t.Fatalf("WriteBlock(%d) failed: %v", i, err)
		}
	}
	info := mustSealVolume(t, g, "vol")
	if info.Generation != 1 || info.Blocks != 4 || info.RootHash == "" {
		t.Fatalf("seal info = %+v, want generation 1 with four blocks and a root hash", info)
	}
	if _, err := g.SealVolume("vol"); !errors.Is(err, impl.ErrVolumeSealed) {
		t.Fatalf("second seal error = %v, want ErrVolumeSealed", err)
	}
	if err := g.WriteBlock("vol", 0, []byte("cccc")); !errors.Is(err, impl.ErrVolumeSealed) {
		t.Fatalf("write after seal error = %v, want ErrVolumeSealed", err)
	}
}

func TestReadBlockRequiresSealedVolume(t *testing.T) {
	g := newVerityGuard(0)
	if err := g.CreateVolume("vol", 4, 4); err != nil {
		t.Fatalf("CreateVolume failed: %v", err)
	}
	for i := 0; i < 4; i++ {
		if err := g.WriteBlock("vol", i, []byte("aaaa")); err != nil {
			t.Fatalf("WriteBlock(%d) failed: %v", i, err)
		}
	}
	if _, err := g.ReadBlock("vol", 0); !errors.Is(err, impl.ErrVolumeNotSealed) {
		t.Fatalf("read before seal error = %v, want ErrVolumeNotSealed", err)
	}
	mustSealVolume(t, g, "vol")
	if _, err := g.ReadBlock("vol", 4); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("out of range read error = %v, want ErrBlockNotFound", err)
	}
	if _, err := g.ReadBlock("ghost", 0); !errors.Is(err, impl.ErrVolumeNotFound) {
		t.Fatalf("unknown volume read error = %v, want ErrVolumeNotFound", err)
	}
}

func TestReadBlockReturnsVerifiedData(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	root := mustSealVolume(t, g, "vol")
	result := mustReadBlock(t, g, "vol", 1)
	if string(result.Data) != string(verityBlock(1)) || !result.Verified || result.CacheHit {
		t.Fatalf("read result = %+v, want verified data bbbb without a cache hit", result)
	}
	if result.Nodes <= 0 {
		t.Fatalf("verified nodes = %d, want a positive count", result.Nodes)
	}
	info, ok := g.Root("vol")
	if !ok || info.RootHash != root.RootHash || info.Generation != 1 {
		t.Fatalf("Root = %+v/%v, want the sealed root", info, ok)
	}
}

func TestReadBlockCachesVerifiedVerdict(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	first := mustReadBlock(t, g, "vol", 0)
	second := mustReadBlock(t, g, "vol", 0)
	if first.CacheHit || !second.CacheHit {
		t.Fatalf("cache hits = %v/%v, want the second read to hit the cache", first.CacheHit, second.CacheHit)
	}
	if second.Nodes != 0 {
		t.Fatalf("cached read nodes = %d, want 0", second.Nodes)
	}
	stats := g.Stats()
	if stats.CacheHits != 1 || stats.Verifications != 1 {
		t.Fatalf("stats = %+v, want one cache hit and one verification", stats)
	}
}

func TestLeafCorruptionIsQuarantined(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	if err := g.CorruptBlock("vol", 0, []byte("zzzz")); err != nil {
		t.Fatalf("CorruptBlock failed: %v", err)
	}
	if _, err := g.ReadBlock("vol", 0); !errors.Is(err, impl.ErrBlockDamaged) {
		t.Fatalf("corrupted block read error = %v, want ErrBlockDamaged", err)
	}
	report := g.DamageReport("vol")
	if len(report) != 1 || report[0].BlockIndex != 0 {
		t.Fatalf("damage report = %+v, want block 0", report)
	}
	if _, err := g.ReadBlock("vol", 0); !errors.Is(err, impl.ErrBlockDamaged) {
		t.Fatalf("second corrupted read error = %v, want ErrBlockDamaged", err)
	}
	mustReadBlock(t, g, "vol", 2)
	stats := g.Stats()
	if stats.Damaged != 1 {
		t.Fatalf("damaged blocks = %d, want 1", stats.Damaged)
	}
}

func TestCorruptBlockValidatesInput(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	if err := g.CorruptBlock("vol", 9, []byte("aaaa")); !errors.Is(err, impl.ErrBlockNotFound) {
		t.Fatalf("out of range corruption error = %v, want ErrBlockNotFound", err)
	}
	if err := g.CorruptBlock("vol", 0, []byte("aa")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("short corruption error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CorruptBlock("ghost", 0, []byte("aaaa")); !errors.Is(err, impl.ErrVolumeNotFound) {
		t.Fatalf("unknown volume corruption error = %v, want ErrVolumeNotFound", err)
	}
}

func TestCorruptNodeValidatesInput(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	if err := g.CorruptNode("vol", 999, "00"); !errors.Is(err, impl.ErrNodeNotFound) {
		t.Fatalf("unknown node error = %v, want ErrNodeNotFound", err)
	}
	if err := g.CorruptNode("vol", 0, ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank node hash error = %v, want ErrInvalidRequest", err)
	}
	if err := g.CorruptNode("ghost", 0, "00"); !errors.Is(err, impl.ErrVolumeNotFound) {
		t.Fatalf("unknown volume node error = %v, want ErrVolumeNotFound", err)
	}
}

func TestVerificationBudgetDeniesRead(t *testing.T) {
	g := newVerityGuard(2)
	mustVerityVolume(t, g, "vol", 8, 2)
	mustSealVolume(t, g, "vol")
	if _, err := g.ReadBlock("vol", 0); !errors.Is(err, impl.ErrVerificationBudget) {
		t.Fatalf("budgeted read error = %v, want ErrVerificationBudget", err)
	}
	if report := g.DamageReport("vol"); len(report) != 0 {
		t.Fatalf("damage after budget denial = %+v, want none", report)
	}
	if stats := g.Stats(); stats.Verifications != 0 {
		t.Fatalf("verifications = %d, want 0", stats.Verifications)
	}
}

func TestRootReportsAnchoredGeneration(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	sealed := mustSealVolume(t, g, "vol")
	info, ok := g.Root("vol")
	if !ok || info.VolumeID != "vol" || info.Generation != 1 || info.Blocks != 4 || info.RootHash != sealed.RootHash {
		t.Fatalf("Root = %+v/%v, want generation 1 with four blocks", info, ok)
	}
	if _, ok := g.Root("ghost"); ok {
		t.Fatal("Root found an unknown volume")
	}
}

func TestReplaceRootValidatesAndAdvancesGeneration(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	sealed := mustSealVolume(t, g, "vol")
	if err := g.ReplaceRoot("vol", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank root error = %v, want ErrInvalidRequest", err)
	}
	if err := g.ReplaceRoot("vol", "xyz"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad root format error = %v, want ErrInvalidRequest", err)
	}
	if err := g.ReplaceRoot("vol", sealed.RootHash); err != nil {
		t.Fatalf("same root replacement failed: %v", err)
	}
	if info, _ := g.Root("vol"); info.Generation != 1 {
		t.Fatalf("generation after same root = %d, want 1", info.Generation)
	}
	newRoot := "0000000000000000000000000000000000000000000000000000000000000000"
	if err := g.ReplaceRoot("vol", newRoot); err != nil {
		t.Fatalf("root replacement failed: %v", err)
	}
	info, ok := g.Root("vol")
	if !ok || info.Generation != 2 || info.RootHash != newRoot {
		t.Fatalf("Root after replacement = %+v/%v, want generation 2", info, ok)
	}
	if report := g.DamageReport("vol"); len(report) != 0 {
		t.Fatalf("damage after root replacement = %+v, want none", report)
	}
}

func TestSnapshotRestorePreservesDamage(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	if err := g.CorruptBlock("vol", 1, []byte("zzzz")); err != nil {
		t.Fatalf("CorruptBlock failed: %v", err)
	}
	if _, err := g.ReadBlock("vol", 1); !errors.Is(err, impl.ErrBlockDamaged) {
		t.Fatalf("corrupted read error = %v, want ErrBlockDamaged", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newVerityGuard(0)
	restored.SetNow(verityNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if info, ok := restored.Root("vol"); !ok || info.Generation != 1 {
		t.Fatalf("restored root = %+v/%v, want generation 1", info, ok)
	}
	if _, err := restored.ReadBlock("vol", 1); !errors.Is(err, impl.ErrBlockDamaged) {
		t.Fatalf("restored damaged read error = %v, want ErrBlockDamaged", err)
	}
	mustReadBlock(t, restored, "vol", 3)
	report := restored.DamageReport("vol")
	if len(report) != 1 || report[0].BlockIndex != 1 {
		t.Fatalf("restored damage report = %+v, want block 1", report)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if info, ok := g.Root("vol"); !ok || info.Generation != 1 {
		t.Fatalf("root after bad restore = %+v/%v, want generation 1", info, ok)
	}
	mustReadBlock(t, g, "vol", 2)
}

func TestConcurrentReadsReturnVerifiedData(t *testing.T) {
	g := newVerityGuard(0)
	mustVerityVolume(t, g, "vol", 4, 4)
	mustSealVolume(t, g, "vol")
	const workers = 32
	var wg sync.WaitGroup
	results := make(chan impl.ReadResult, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := g.ReadBlock("vol", 2)
			if err != nil {
				errs <- err
				return
			}
			results <- result
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent read error = %v, want nil", err)
	}
	count := 0
	for result := range results {
		count++
		if !result.Verified || string(result.Data) != string(verityBlock(2)) {
			t.Fatalf("concurrent read = %+v, want verified cccc", result)
		}
	}
	if count != workers {
		t.Fatalf("results = %d, want %d", count, workers)
	}
}
