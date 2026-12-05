package task

import (
	"errors"
	"reflect"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-04"
)

func newGemBinder(sockets, familyGems, backpackSlots, returnPercent int) *impl.SocketGemBinder {
	return impl.NewSocketGemBinder(impl.SocketConfig{
		MaxSockets:    sockets,
		MaxFamilyGems: familyGems,
		BackpackSlots: backpackSlots,
		ReturnPercent: returnPercent,
	})
}

func mustGem(t *testing.T, b *impl.SocketGemBinder, gemID, family string, quantity int) {
	t.Helper()
	if err := b.AddGem(gemID, family, quantity); err != nil {
		t.Fatalf("AddGem(%q, %q, %d) failed: %v", gemID, family, quantity, err)
	}
}

func mustEquipment(t *testing.T, b *impl.SocketGemBinder, equipmentID string, sockets int) {
	t.Helper()
	if err := b.RegisterEquipment(equipmentID, sockets); err != nil {
		t.Fatalf("RegisterEquipment(%q, %d) failed: %v", equipmentID, sockets, err)
	}
}

func backpackQuantity(b *impl.SocketGemBinder, gemID string) int {
	for _, stack := range b.Backpack() {
		if stack.GemID == gemID {
			return stack.Quantity
		}
	}
	return 0
}

func TestAddGemValidatesIdentifiersAndBounds(t *testing.T) {
	b := newGemBinder(4, 2, 2, 50)
	if err := b.AddGem("", "fire", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank gem error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AddGem("ruby", "", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank family error = %v, want ErrInvalidRequest", err)
	}
	if err := b.AddGem("ruby", "fire", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero quantity error = %v, want ErrInvalidRequest", err)
	}
	mustGem(t, b, "ruby", "fire", 2)
	mustGem(t, b, "ruby", "fire", 3)
	if got := backpackQuantity(b, "ruby"); got != 5 {
		t.Fatalf("ruby quantity = %d, want 5", got)
	}
	mustGem(t, b, "sapphire", "ice", 1)
	if err := b.AddGem("emerald", "wind", 1); !errors.Is(err, impl.ErrBackpackFull) {
		t.Fatalf("backpack overflow error = %v, want ErrBackpackFull", err)
	}
	if stacks := b.Backpack(); len(stacks) != 2 {
		t.Fatalf("backpack stacks = %+v, want two", stacks)
	}
}

func TestAddGemRejectsFamilyMismatch(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 1)
	if err := b.AddGem("ruby", "ice", 1); !errors.Is(err, impl.ErrGemFamilyMismatch) {
		t.Fatalf("family mismatch error = %v, want ErrGemFamilyMismatch", err)
	}
	stacks := b.Backpack()
	if len(stacks) != 1 || stacks[0].Family != "fire" || stacks[0].Quantity != 1 {
		t.Fatalf("backpack after mismatch = %+v, want one fire stack of one", stacks)
	}
}

func TestRegisterEquipmentValidatesTemplatesAndDuplicates(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	if err := b.RegisterEquipment("", 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank equipment error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterEquipment("equip-1", 0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero socket error = %v, want ErrInvalidRequest", err)
	}
	if err := b.RegisterEquipment("equip-1", 5); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("socket overflow error = %v, want ErrInvalidRequest", err)
	}
	mustEquipment(t, b, "equip-1", 2)
	if err := b.RegisterEquipment("equip-1", 2); !errors.Is(err, impl.ErrEquipmentExists) {
		t.Fatalf("duplicate equipment error = %v, want ErrEquipmentExists", err)
	}
	equipment, ok := b.Inspect("equip-1")
	if !ok || len(equipment.Sockets) != 2 {
		t.Fatalf("equipment = %+v/%v, want two sockets", equipment, ok)
	}
	for index, socket := range equipment.Sockets {
		if socket.Index != index || socket.Filled {
			t.Fatalf("socket %d = %+v, want empty", index, socket)
		}
	}
}

func TestBindInstallsGemAndDeductsBackpack(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustEquipment(t, b, "equip-1", 2)
	result, err := b.Bind("req-1", "equip-1", 0, 2, "ruby")
	if err != nil {
		t.Fatalf("Bind failed: %v", err)
	}
	if result.GemID != "ruby" || result.Family != "fire" || result.Quantity != 2 || result.SocketIndex != 0 || result.Replay {
		t.Fatalf("bind result = %+v, want two rubies in socket zero", result)
	}
	if got := backpackQuantity(b, "ruby"); got != 3 {
		t.Fatalf("ruby quantity = %d, want 3", got)
	}
	equipment, _ := b.Inspect("equip-1")
	if !equipment.Sockets[0].Filled || equipment.Sockets[0].GemID != "ruby" || equipment.Sockets[0].Quantity != 2 {
		t.Fatalf("socket zero = %+v, want two rubies", equipment.Sockets[0])
	}
	if equipment.Sockets[1].Filled {
		t.Fatalf("socket one = %+v, want empty", equipment.Sockets[1])
	}
}

func TestBindRejectsBadInput(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustEquipment(t, b, "equip-1", 2)
	if _, err := b.Bind("", "equip-1", 0, 1, "ruby"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank request error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Bind("req-1", "equip-missing", 0, 1, "ruby"); !errors.Is(err, impl.ErrEquipmentNotFound) {
		t.Fatalf("unknown equipment error = %v, want ErrEquipmentNotFound", err)
	}
	if _, err := b.Bind("req-1", "equip-1", -1, 1, "ruby"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative socket error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Bind("req-1", "equip-1", 2, 1, "ruby"); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("socket overflow error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.Bind("req-1", "equip-1", 0, 1, "gem-missing"); !errors.Is(err, impl.ErrGemNotFound) {
		t.Fatalf("unknown gem error = %v, want ErrGemNotFound", err)
	}
	if _, err := b.Bind("req-1", "equip-1", 0, 6, "ruby"); !errors.Is(err, impl.ErrInsufficientGems) {
		t.Fatalf("over quantity error = %v, want ErrInsufficientGems", err)
	}
	if got := backpackQuantity(b, "ruby"); got != 5 {
		t.Fatalf("ruby quantity after rejected binds = %d, want 5", got)
	}
	equipment, _ := b.Inspect("equip-1")
	if equipment.Sockets[0].Filled {
		t.Fatal("rejected bind still filled the socket")
	}
}

func TestBindRejectsOccupiedSocket(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustGem(t, b, "sapphire", "ice", 5)
	mustEquipment(t, b, "equip-1", 2)
	if _, err := b.Bind("req-1", "equip-1", 0, 1, "ruby"); err != nil {
		t.Fatalf("first bind failed: %v", err)
	}
	if _, err := b.Bind("req-2", "equip-1", 0, 1, "sapphire"); !errors.Is(err, impl.ErrSocketOccupied) {
		t.Fatalf("occupied socket error = %v, want ErrSocketOccupied", err)
	}
	if got := backpackQuantity(b, "sapphire"); got != 5 {
		t.Fatalf("sapphire quantity = %d, want 5", got)
	}
	equipment, _ := b.Inspect("equip-1")
	if equipment.Sockets[0].GemID != "ruby" {
		t.Fatalf("socket zero = %+v, want the original ruby", equipment.Sockets[0])
	}
}

func TestDuplicateBindRequestSettlesOnce(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustEquipment(t, b, "equip-1", 2)
	first, err := b.Bind("req-1", "equip-1", 0, 2, "ruby")
	if err != nil {
		t.Fatalf("first bind failed: %v", err)
	}
	replay, err := b.Bind("req-1", "equip-1", 0, 4, "ruby")
	if err != nil {
		t.Fatalf("replayed bind failed: %v", err)
	}
	if !replay.Replay || replay.Quantity != first.Quantity || replay.GemID != first.GemID {
		t.Fatalf("replayed bind = %+v, want first result %+v", replay, first)
	}
	if got := backpackQuantity(b, "ruby"); got != 3 {
		t.Fatalf("ruby quantity after replay = %d, want 3", got)
	}
	if stats := b.Stats(); stats.Binds != 1 {
		t.Fatalf("bind count = %d, want 1", stats.Binds)
	}
}

func TestReplaceSwapsGemAndReturnsOldStack(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 2)
	mustGem(t, b, "sapphire", "ice", 2)
	mustEquipment(t, b, "equip-1", 2)
	if _, err := b.Bind("req-1", "equip-1", 0, 2, "ruby"); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	result, err := b.Replace("req-2", "equip-1", 0, 1, "sapphire")
	if err != nil {
		t.Fatalf("Replace failed: %v", err)
	}
	if result.GemID != "sapphire" || result.Quantity != 1 || result.ReplacedGemID != "ruby" || result.Replay {
		t.Fatalf("replace result = %+v, want sapphire replacing ruby", result)
	}
	equipment, _ := b.Inspect("equip-1")
	if equipment.Sockets[0].GemID != "sapphire" || equipment.Sockets[0].Quantity != 1 {
		t.Fatalf("socket after replace = %+v, want one sapphire", equipment.Sockets[0])
	}
	if got := backpackQuantity(b, "sapphire"); got != 1 {
		t.Fatalf("sapphire quantity = %d, want 1", got)
	}
	if got := backpackQuantity(b, "ruby"); got != 1 {
		t.Fatalf("returned ruby quantity = %d, want 1", got)
	}
}

func TestReplaceRequiresFilledSocket(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 2)
	mustEquipment(t, b, "equip-1", 1)
	if _, err := b.Replace("req-1", "equip-1", 0, 1, "ruby"); !errors.Is(err, impl.ErrSocketEmpty) {
		t.Fatalf("replace empty socket error = %v, want ErrSocketEmpty", err)
	}
	if got := backpackQuantity(b, "ruby"); got != 2 {
		t.Fatalf("ruby quantity = %d, want 2", got)
	}
}

func TestRemoveEmptiesSocketAndReturnsGem(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 4)
	mustEquipment(t, b, "equip-1", 1)
	if _, err := b.Bind("req-1", "equip-1", 0, 4, "ruby"); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	result, err := b.Remove("req-2", "equip-1", 0)
	if err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if result.Returned != 2 || result.GemID != "ruby" || result.Replay {
		t.Fatalf("remove result = %+v, want two rubies returned", result)
	}
	equipment, _ := b.Inspect("equip-1")
	if equipment.Sockets[0].Filled {
		t.Fatalf("socket after remove = %+v, want empty", equipment.Sockets[0])
	}
	if got := backpackQuantity(b, "ruby"); got != 2 {
		t.Fatalf("ruby quantity = %d, want 2", got)
	}
	if _, err := b.Remove("req-3", "equip-1", 0); !errors.Is(err, impl.ErrSocketEmpty) {
		t.Fatalf("remove empty socket error = %v, want ErrSocketEmpty", err)
	}
}

func TestBackpackCapacityCountsDistinctGems(t *testing.T) {
	b := newGemBinder(4, 2, 1, 50)
	mustGem(t, b, "ruby", "fire", 1)
	if err := b.AddGem("sapphire", "ice", 1); !errors.Is(err, impl.ErrBackpackFull) {
		t.Fatalf("second stack error = %v, want ErrBackpackFull", err)
	}
	mustGem(t, b, "ruby", "fire", 1)
	if stacks := b.Backpack(); len(stacks) != 1 || stacks[0].Quantity != 2 {
		t.Fatalf("backpack = %+v, want one stack of two", stacks)
	}
}

func TestStatsReportSocketAndBackpackCounts(t *testing.T) {
	b := newGemBinder(4, 2, 4, 100)
	mustGem(t, b, "ruby", "fire", 5)
	mustGem(t, b, "sapphire", "ice", 2)
	mustEquipment(t, b, "equip-1", 2)
	if _, err := b.Bind("req-1", "equip-1", 0, 2, "ruby"); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	if _, err := b.Replace("req-2", "equip-1", 0, 1, "sapphire"); err != nil {
		t.Fatalf("replace failed: %v", err)
	}
	if _, err := b.Remove("req-3", "equip-1", 0); err != nil {
		t.Fatalf("remove failed: %v", err)
	}
	stats := b.Stats()
	if stats.Equipments != 1 || stats.Sockets != 2 || stats.Filled != 0 {
		t.Fatalf("stats = %+v, want one equipment with two empty sockets", stats)
	}
	if stats.BackpackStacks != 2 || stats.BackpackGems != 7 {
		t.Fatalf("stats = %+v, want two stacks with seven gems", stats)
	}
	if stats.Binds != 1 || stats.Replaces != 1 || stats.Removes != 1 {
		t.Fatalf("stats = %+v, want one bind, replace and remove", stats)
	}
}

func TestSnapshotRestorePreservesBackpackAndSockets(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustGem(t, b, "sapphire", "ice", 2)
	mustEquipment(t, b, "equip-1", 2)
	if _, err := b.Bind("req-1", "equip-1", 0, 2, "ruby"); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newGemBinder(4, 2, 4, 50)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	if !reflect.DeepEqual(restored.Backpack(), b.Backpack()) {
		t.Fatalf("restored backpack = %+v, want %+v", restored.Backpack(), b.Backpack())
	}
	original, _ := b.Inspect("equip-1")
	copied, ok := restored.Inspect("equip-1")
	if !ok || !reflect.DeepEqual(copied, original) {
		t.Fatalf("restored equipment = %+v/%v, want %+v", copied, ok, original)
	}
	replay, err := restored.Bind("req-1", "equip-1", 0, 3, "ruby")
	if err != nil {
		t.Fatalf("replayed bind after restore failed: %v", err)
	}
	if !replay.Replay || replay.Quantity != 2 {
		t.Fatalf("replayed bind after restore = %+v, want first settlement", replay)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	b := newGemBinder(4, 2, 4, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustEquipment(t, b, "equip-1", 1)
	if _, err := b.Bind("req-1", "equip-1", 0, 2, "ruby"); err != nil {
		t.Fatalf("bind failed: %v", err)
	}
	if err := b.Restore([]byte("not-a-gem-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := b.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := backpackQuantity(b, "ruby"); got != 3 {
		t.Fatalf("ruby quantity after bad restore = %d, want 3", got)
	}
	equipment, _ := b.Inspect("equip-1")
	if !equipment.Sockets[0].Filled || equipment.Sockets[0].Quantity != 2 {
		t.Fatalf("socket after bad restore = %+v, want two rubies", equipment.Sockets[0])
	}
}

func TestConcurrentBindsDoNotOversell(t *testing.T) {
	b := newGemBinder(10, 10, 5, 50)
	mustGem(t, b, "ruby", "fire", 5)
	mustEquipment(t, b, "equip-1", 10)

	const workers = 20
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			_, err := b.Bind("req-"+string(rune('a'+index)), "equip-1", index%10, 1, "ruby")
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	succeeded := 0
	rejected := 0
	for err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, impl.ErrInsufficientGems), errors.Is(err, impl.ErrSocketOccupied):
			rejected++
		default:
			t.Fatalf("concurrent bind error = %v, want nil, ErrInsufficientGems or ErrSocketOccupied", err)
		}
	}
	if succeeded != 5 || rejected != workers-5 {
		t.Fatalf("succeeded/rejected = %d/%d, want 5/%d", succeeded, rejected, workers-5)
	}
	if got := backpackQuantity(b, "ruby"); got != 0 {
		t.Fatalf("ruby quantity after concurrent binds = %d, want 0", got)
	}
	stats := b.Stats()
	if stats.Filled != 5 || stats.Binds != 5 {
		t.Fatalf("stats after concurrent binds = %+v, want five filled sockets", stats)
	}
}
