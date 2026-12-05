package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-02"
)

var wardenNow = time.Date(2026, 11, 8, 9, 15, 0, 0, time.UTC)

func newWardenTest(maxHandles int) *impl.ImmutableFlagWarden {
	w := impl.NewImmutableFlagWarden(impl.WardenConfig{
		MaxHandlesPerNode: maxHandles,
		SetLevel:          1,
		ClearLevel:        2,
	})
	w.SetNow(wardenNow)
	return w
}

func operator() impl.Actor {
	return impl.Actor{ID: "operator", Level: 1}
}

func administrator() impl.Actor {
	return impl.Actor{ID: "administrator", Level: 2}
}

func mustNode(t *testing.T, w *impl.ImmutableFlagWarden, path string, kind impl.NodeKind) {
	t.Helper()
	if err := w.CreateNode(path, kind); err != nil {
		t.Fatalf("CreateNode(%q, %v) failed: %v", path, kind, err)
	}
}

func mustWrite(t *testing.T, w *impl.ImmutableFlagWarden, path string, offset int64, data string) {
	t.Helper()
	if err := w.Write(path, offset, []byte(data)); err != nil {
		t.Fatalf("Write(%q, %d, %q) failed: %v", path, offset, data, err)
	}
}

func TestCreateNodeValidationAndDuplicates(t *testing.T) {
	w := newWardenTest(4)
	if err := w.CreateNode("", impl.RegularFile); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if err := w.CreateNode("a/b", impl.RegularFile); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("missing parent error = %v, want ErrInvalidRequest", err)
	}
	if err := w.CreateNode("broken", impl.NodeKind(9)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid kind error = %v, want ErrInvalidRequest", err)
	}
	mustNode(t, w, "dir", impl.Directory)
	if err := w.CreateNode("dir", impl.Directory); !errors.Is(err, impl.ErrExists) {
		t.Fatalf("duplicate node error = %v, want ErrExists", err)
	}
	if _, ok := w.Flags("ghost"); ok {
		t.Fatal("Flags reported an unknown node")
	}
	if stats := w.Stats(); stats.Nodes != 1 || stats.OpenHandles != 0 || stats.AuditRecords != 0 {
		t.Fatalf("stats = %+v, want one node and nothing else", stats)
	}
}

func TestSetAndClearFlagAuthorization(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	low := impl.Actor{ID: "low", Level: 0}
	if err := w.SetFlag("file", impl.FlagAppendOnly, low); !errors.Is(err, impl.ErrNeedPrivilege) {
		t.Fatalf("low level set error = %v, want ErrNeedPrivilege", err)
	}
	if err := w.SetFlag("file", impl.FlagAppendOnly, operator()); err != nil {
		t.Fatalf("operator set failed: %v", err)
	}
	state, ok := w.Flags("file")
	if !ok || !state.AppendOnly || state.Immutable {
		t.Fatalf("flags after set = %+v/%v, want append-only only", state, ok)
	}
	if err := w.ClearFlag("file", impl.FlagAppendOnly, operator()); !errors.Is(err, impl.ErrNeedPrivilege) {
		t.Fatalf("operator clear error = %v, want ErrNeedPrivilege", err)
	}
	if err := w.ClearFlag("file", impl.FlagAppendOnly, administrator()); err != nil {
		t.Fatalf("administrator clear failed: %v", err)
	}
	if state, _ := w.Flags("file"); state.AppendOnly {
		t.Fatalf("append-only flag survived clearance: %+v", state)
	}
	if records := w.AuditLog(); len(records) != 2 {
		t.Fatalf("audit records = %d, want 2", len(records))
	}
}

func TestImmutableBlocksMutations(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "config", impl.RegularFile)
	mustWrite(t, w, "config", 0, "abcd")
	writeHandle, err := w.OpenHandle("config", impl.HandleWrite)
	if err != nil {
		t.Fatalf("OpenHandle(write) failed: %v", err)
	}
	readHandle, err := w.OpenHandle("config", impl.HandleRead)
	if err != nil {
		t.Fatalf("OpenHandle(read) failed: %v", err)
	}
	if err := w.SetFlag("config", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("SetFlag(immutable) failed: %v", err)
	}
	if err := w.Write("config", 0, []byte("x")); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("write error = %v, want ErrImmutable", err)
	}
	if err := w.WriteHandle(writeHandle, 0, []byte("x")); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("handle write error = %v, want ErrImmutable", err)
	}
	if _, err := w.OpenHandle("config", impl.HandleAppend); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("open append error = %v, want ErrImmutable", err)
	}
	if err := w.Truncate("config", 2); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("truncate error = %v, want ErrImmutable", err)
	}
	if err := w.Rename("config", "config2"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("rename error = %v, want ErrImmutable", err)
	}
	if err := w.Remove("config"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("remove error = %v, want ErrImmutable", err)
	}
	read, err := w.Read("config", 0, 8)
	if err != nil || string(read) != "abcd" {
		t.Fatalf("read while immutable = %q/%v, want abcd", read, err)
	}
	if err := w.CloseHandle(writeHandle); err != nil {
		t.Fatalf("CloseHandle(write) failed: %v", err)
	}
	if err := w.CloseHandle(readHandle); err != nil {
		t.Fatalf("CloseHandle(read) failed: %v", err)
	}
	if err := w.ClearFlag("config", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("ClearFlag(immutable) failed: %v", err)
	}
	mustWrite(t, w, "config", 4, "e")
	if state, _ := w.Flags("config"); state.Size != 5 {
		t.Fatalf("size after clearance = %d, want 5", state.Size)
	}
}

func TestAppendOnlyAllowsTailAppend(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "log", impl.RegularFile)
	mustWrite(t, w, "log", 0, "abc")
	if err := w.SetFlag("log", impl.FlagAppendOnly, operator()); err != nil {
		t.Fatalf("SetFlag(append-only) failed: %v", err)
	}
	mustWrite(t, w, "log", 3, "de")
	if err := w.Write("log", 2, []byte("x")); !errors.Is(err, impl.ErrAppendOnly) {
		t.Fatalf("non-tail write error = %v, want ErrAppendOnly", err)
	}
	if state, _ := w.Flags("log"); state.Size != 5 {
		t.Fatalf("size after rejected write = %d, want 5", state.Size)
	}
	appendHandle, err := w.OpenHandle("log", impl.HandleAppend)
	if err != nil {
		t.Fatalf("OpenHandle(append) failed: %v", err)
	}
	if err := w.WriteHandle(appendHandle, 5, []byte("f")); err != nil {
		t.Fatalf("append handle write failed: %v", err)
	}
	if err := w.WriteHandle(appendHandle, 4, []byte("z")); !errors.Is(err, impl.ErrAppendOnly) {
		t.Fatalf("append handle non-tail error = %v, want ErrAppendOnly", err)
	}
	readHandle, err := w.OpenHandle("log", impl.HandleRead)
	if err != nil {
		t.Fatalf("OpenHandle(read) failed: %v", err)
	}
	if err := w.WriteHandle(readHandle, 6, []byte("g")); !errors.Is(err, impl.ErrHandleMode) {
		t.Fatalf("read handle write error = %v, want ErrHandleMode", err)
	}
	if err := w.Truncate("log", 3); !errors.Is(err, impl.ErrAppendOnly) {
		t.Fatalf("truncate error = %v, want ErrAppendOnly", err)
	}
	if err := w.Rename("log", "log2"); !errors.Is(err, impl.ErrAppendOnly) {
		t.Fatalf("rename error = %v, want ErrAppendOnly", err)
	}
	if err := w.Remove("log"); !errors.Is(err, impl.ErrAppendOnly) {
		t.Fatalf("remove error = %v, want ErrAppendOnly", err)
	}
	if err := w.CloseHandle(appendHandle); err != nil {
		t.Fatalf("close append handle failed: %v", err)
	}
	if err := w.CloseHandle(readHandle); err != nil {
		t.Fatalf("close read handle failed: %v", err)
	}
	if err := w.ClearFlag("log", impl.FlagAppendOnly, administrator()); err != nil {
		t.Fatalf("ClearFlag(append-only) failed: %v", err)
	}
	mustWrite(t, w, "log", 0, "Z")
	data, err := w.Read("log", 0, 16)
	if err != nil || string(data) != "Zbcdef" {
		t.Fatalf("content after clearance = %q/%v, want Zbcdef", data, err)
	}
}

func TestOpenHandlesBlockFlagClear(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "secret", impl.RegularFile)
	writeHandle, err := w.OpenHandle("secret", impl.HandleWrite)
	if err != nil {
		t.Fatalf("OpenHandle(write) failed: %v", err)
	}
	readHandle, err := w.OpenHandle("secret", impl.HandleRead)
	if err != nil {
		t.Fatalf("OpenHandle(read) failed: %v", err)
	}
	if err := w.SetFlag("secret", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("SetFlag(immutable) failed: %v", err)
	}
	if err := w.ClearFlag("secret", impl.FlagImmutable, administrator()); !errors.Is(err, impl.ErrHandleOpen) {
		t.Fatalf("clear with write handle error = %v, want ErrHandleOpen", err)
	}
	if state, _ := w.Flags("secret"); !state.Immutable {
		t.Fatal("immutable flag disappeared after rejected clearance")
	}
	if err := w.CloseHandle(writeHandle); err != nil {
		t.Fatalf("CloseHandle(write) failed: %v", err)
	}
	if err := w.ClearFlag("secret", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("clear after closing write handle failed: %v", err)
	}
	if state, _ := w.Flags("secret"); state.Immutable {
		t.Fatal("immutable flag survived a successful clearance")
	}
	if err := w.CloseHandle(readHandle); err != nil {
		t.Fatalf("CloseHandle(read) failed: %v", err)
	}
}

func TestHandleLimitPerNode(t *testing.T) {
	w := newWardenTest(2)
	mustNode(t, w, "file", impl.RegularFile)
	first, err := w.OpenHandle("file", impl.HandleRead)
	if err != nil {
		t.Fatalf("first open failed: %v", err)
	}
	second, err := w.OpenHandle("file", impl.HandleRead)
	if err != nil {
		t.Fatalf("second open failed: %v", err)
	}
	if _, err := w.OpenHandle("file", impl.HandleAppend); !errors.Is(err, impl.ErrHandleLimit) {
		t.Fatalf("third open error = %v, want ErrHandleLimit", err)
	}
	if stats := w.Stats(); stats.OpenHandles != 2 {
		t.Fatalf("open handles = %d, want 2", stats.OpenHandles)
	}
	if err := w.CloseHandle(first); err != nil {
		t.Fatalf("close first failed: %v", err)
	}
	third, err := w.OpenHandle("file", impl.HandleAppend)
	if err != nil {
		t.Fatalf("open after close failed: %v", err)
	}
	if err := w.CloseHandle(second); err != nil {
		t.Fatalf("close second failed: %v", err)
	}
	if err := w.CloseHandle(first); !errors.Is(err, impl.ErrBadHandle) {
		t.Fatalf("double close error = %v, want ErrBadHandle", err)
	}
	if err := w.CloseHandle(third); err != nil {
		t.Fatalf("close third failed: %v", err)
	}
	if err := w.CloseHandle(9999); !errors.Is(err, impl.ErrBadHandle) {
		t.Fatalf("unknown close error = %v, want ErrBadHandle", err)
	}
}

func TestWriteReadBoundsAndTruncate(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	if err := w.Write("file", 1, []byte("ab")); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("gap write error = %v, want ErrInvalidRequest", err)
	}
	mustWrite(t, w, "file", 0, "abcd")
	data, err := w.Read("file", 1, 2)
	if err != nil || string(data) != "bc" {
		t.Fatalf("read = %q/%v, want bc", data, err)
	}
	if _, err := w.Read("file", 5, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("read past end error = %v, want ErrInvalidRequest", err)
	}
	if data, err := w.Read("file", 4, 3); err != nil || len(data) != 0 {
		t.Fatalf("read at end = %q/%v, want empty", data, err)
	}
	mustWrite(t, w, "file", 2, "XY")
	if data, _ := w.Read("file", 0, 4); string(data) != "abXY" {
		t.Fatalf("content = %q, want abXY", data)
	}
	if err := w.Truncate("file", 6); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("grow truncate error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Truncate("file", -1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative truncate error = %v, want ErrInvalidRequest", err)
	}
	if err := w.Truncate("file", 2); err != nil {
		t.Fatalf("shrink truncate failed: %v", err)
	}
	if state, _ := w.Flags("file"); state.Size != 2 {
		t.Fatalf("size = %d, want 2", state.Size)
	}
	if err := w.Truncate("file", 2); err != nil {
		t.Fatalf("same-size truncate failed: %v", err)
	}
	mustNode(t, w, "dir", impl.Directory)
	if _, err := w.Read("dir", 0, 1); !errors.Is(err, impl.ErrNotRegular) {
		t.Fatalf("directory read error = %v, want ErrNotRegular", err)
	}
	if err := w.Write("dir", 0, nil); !errors.Is(err, impl.ErrNotRegular) {
		t.Fatalf("directory write error = %v, want ErrNotRegular", err)
	}
	if err := w.Truncate("dir", 0); !errors.Is(err, impl.ErrNotRegular) {
		t.Fatalf("directory truncate error = %v, want ErrNotRegular", err)
	}
}

func TestDirectoryRulesAndImmutableParent(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "d", impl.Directory)
	mustNode(t, w, "d/f", impl.RegularFile)
	mustNode(t, w, "d/g", impl.RegularFile)
	if err := w.SetFlag("d", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("SetFlag on directory failed: %v", err)
	}
	if err := w.CreateNode("d/h", impl.RegularFile); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("create under immutable directory error = %v, want ErrImmutable", err)
	}
	if err := w.Remove("d/f"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("remove under immutable directory error = %v, want ErrImmutable", err)
	}
	if err := w.Rename("d/f", "d/x"); !errors.Is(err, impl.ErrImmutable) {
		t.Fatalf("rename under immutable directory error = %v, want ErrImmutable", err)
	}
	if stats := w.Stats(); stats.Nodes != 3 {
		t.Fatalf("nodes after rejected mutations = %d, want 3", stats.Nodes)
	}
	if err := w.ClearFlag("d", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("ClearFlag on directory failed: %v", err)
	}
	if err := w.Remove("d/f"); err != nil {
		t.Fatalf("remove after clearance failed: %v", err)
	}
	if err := w.CreateNode("d/h", impl.RegularFile); err != nil {
		t.Fatalf("create after clearance failed: %v", err)
	}
	if err := w.Remove("d"); !errors.Is(err, impl.ErrNotEmpty) {
		t.Fatalf("remove non-empty directory error = %v, want ErrNotEmpty", err)
	}
	if err := w.Remove("d/g"); err != nil {
		t.Fatalf("remove child failed: %v", err)
	}
	if err := w.Remove("d/h"); err != nil {
		t.Fatalf("remove second child failed: %v", err)
	}
	if err := w.Remove("d"); err != nil {
		t.Fatalf("remove empty directory failed: %v", err)
	}
}

func TestRenamePreservesHandles(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "a", impl.RegularFile)
	mustWrite(t, w, "a", 0, "hi")
	handle, err := w.OpenHandle("a", impl.HandleAppend)
	if err != nil {
		t.Fatalf("OpenHandle failed: %v", err)
	}
	if err := w.Rename("a", "b"); err != nil {
		t.Fatalf("rename a to b failed: %v", err)
	}
	if _, ok := w.Flags("a"); ok {
		t.Fatal("old path still resolves after rename")
	}
	state, ok := w.Flags("b")
	if !ok || state.Size != 2 || state.Handles != 1 {
		t.Fatalf("flags at new path = %+v/%v, want size 2 and one handle", state, ok)
	}
	if err := w.WriteHandle(handle, 2, []byte("!")); err != nil {
		t.Fatalf("handle write after rename failed: %v", err)
	}
	if err := w.Write("a", 0, []byte("x")); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("write to old path error = %v, want ErrNotExists", err)
	}
	if err := w.CloseHandle(handle); err != nil {
		t.Fatalf("close handle failed: %v", err)
	}
	mustNode(t, w, "d", impl.Directory)
	if err := w.Rename("b", "d/c"); err != nil {
		t.Fatalf("rename into directory failed: %v", err)
	}
	if err := w.Rename("d/c", "d"); !errors.Is(err, impl.ErrExists) {
		t.Fatalf("rename onto existing directory error = %v, want ErrExists", err)
	}
	if err := w.Rename("d/c", "d/c"); err != nil {
		t.Fatalf("same-path rename failed: %v", err)
	}
	if err := w.Rename("ghost", "x"); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("rename unknown error = %v, want ErrNotExists", err)
	}
	if err := w.Rename("d/c", ""); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("rename to blank error = %v, want ErrInvalidRequest", err)
	}
	mustNode(t, w, "e", impl.Directory)
	mustNode(t, w, "e/f", impl.RegularFile)
	if err := w.Rename("e", "g"); !errors.Is(err, impl.ErrNotEmpty) {
		t.Fatalf("rename non-empty directory error = %v, want ErrNotEmpty", err)
	}
}

func TestConcurrentSetFlagIsIdempotent(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	const workers = 32
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- w.SetFlag("file", impl.FlagImmutable, administrator())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SetFlag error = %v, want nil", err)
		}
	}
	if state, _ := w.Flags("file"); !state.Immutable {
		t.Fatal("flag not set after concurrent SetFlag")
	}
	if records := w.AuditLog(); len(records) != 1 {
		t.Fatalf("audit records = %d, want exactly 1", len(records))
	}
	if stats := w.Stats(); stats.ImmutableNodes != 1 {
		t.Fatalf("immutable nodes = %d, want 1", stats.ImmutableNodes)
	}
}

func TestConcurrentOpenHandlesRespectLimit(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	const workers = 32
	var wg sync.WaitGroup
	ids := make(chan impl.HandleID, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := w.OpenHandle("file", impl.HandleRead)
			if err != nil {
				errs <- err
				return
			}
			ids <- id
		}()
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if !errors.Is(err, impl.ErrHandleLimit) {
			t.Fatalf("open failure = %v, want ErrHandleLimit", err)
		}
	}
	var opened []impl.HandleID
	for id := range ids {
		opened = append(opened, id)
	}
	if len(opened) != 4 {
		t.Fatalf("successful opens = %d, want 4", len(opened))
	}
	if stats := w.Stats(); stats.OpenHandles != 4 {
		t.Fatalf("open handles = %d, want 4", stats.OpenHandles)
	}
	for _, id := range opened {
		if err := w.CloseHandle(id); err != nil {
			t.Fatalf("CloseHandle(%d) failed: %v", id, err)
		}
	}
	if stats := w.Stats(); stats.OpenHandles != 0 {
		t.Fatalf("open handles after close = %d, want 0", stats.OpenHandles)
	}
}

func TestSnapshotRestoreFlagsHandlesAndAudit(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	mustWrite(t, w, "file", 0, "abcd")
	if err := w.SetFlag("file", impl.FlagAppendOnly, operator()); err != nil {
		t.Fatalf("SetFlag failed: %v", err)
	}
	handle, err := w.OpenHandle("file", impl.HandleAppend)
	if err != nil {
		t.Fatalf("OpenHandle failed: %v", err)
	}
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newWardenTest(4)
	restored.SetNow(wardenNow.Add(2 * time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("config = %+v, want %+v", restored.Config(), w.Config())
	}
	state, ok := restored.Flags("file")
	if !ok || !state.AppendOnly || state.Size != 4 || state.Handles != 1 {
		t.Fatalf("restored flags = %+v/%v, want append-only size 4 one handle", state, ok)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
	if err := restored.ClearFlag("file", impl.FlagAppendOnly, administrator()); !errors.Is(err, impl.ErrHandleOpen) {
		t.Fatalf("clear after restore error = %v, want ErrHandleOpen", err)
	}
	if err := restored.CloseHandle(handle); err != nil {
		t.Fatalf("CloseHandle after restore failed: %v", err)
	}
	if err := restored.ClearFlag("file", impl.FlagAppendOnly, administrator()); err != nil {
		t.Fatalf("clear after closing restored handle failed: %v", err)
	}
	mustWrite(t, restored, "file", 4, "ef")
	if state, _ := restored.Flags("file"); state.Size != 6 {
		t.Fatalf("size after restore write = %d, want 6", state.Size)
	}
	if len(restored.AuditLog()) != 2 {
		t.Fatalf("audit records after restore change = %d, want 2", len(restored.AuditLog()))
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	mustWrite(t, w, "file", 0, "data")
	if err := w.SetFlag("file", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("SetFlag failed: %v", err)
	}
	before := w.Stats()
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	if state, _ := w.Flags("file"); !state.Immutable || state.Size != 4 {
		t.Fatalf("state after failed restore = %+v, want immutable size 4", state)
	}
	if after := w.Stats(); after != before {
		t.Fatalf("stats after failed restore = %+v, want %+v", after, before)
	}
}

func TestAuditLogRecordsFlagChanges(t *testing.T) {
	w := newWardenTest(4)
	mustNode(t, w, "file", impl.RegularFile)
	later := wardenNow.Add(45 * time.Minute)
	if err := w.SetFlag("file", impl.FlagImmutable, operator()); err != nil {
		t.Fatalf("SetFlag failed: %v", err)
	}
	w.SetNow(later)
	if err := w.ClearFlag("file", impl.FlagImmutable, administrator()); err != nil {
		t.Fatalf("ClearFlag failed: %v", err)
	}
	records := w.AuditLog()
	if len(records) != 2 {
		t.Fatalf("audit records = %d, want 2", len(records))
	}
	if records[0].Seq != 1 || records[1].Seq != 2 {
		t.Fatalf("audit sequence = %d/%d, want 1/2", records[0].Seq, records[1].Seq)
	}
	if !records[0].Set || records[1].Set {
		t.Fatalf("audit set markers = %v/%v, want true/false", records[0].Set, records[1].Set)
	}
	if records[0].Path != "file" || records[0].Flag != impl.FlagImmutable {
		t.Fatalf("first audit record = %+v, want file immutable", records[0])
	}
	if records[0].Actor != "operator" || records[1].Actor != "administrator" {
		t.Fatalf("audit actors = %q/%q", records[0].Actor, records[1].Actor)
	}
	if !records[0].At.Equal(wardenNow) || !records[1].At.Equal(later) {
		t.Fatalf("audit timestamps = %v/%v, want %v/%v", records[0].At, records[1].At, wardenNow, later)
	}
	records[0].Path = "mutated"
	if again := w.AuditLog(); again[0].Path != "file" {
		t.Fatalf("audit log was mutated through its copy: %+v", again[0])
	}
}

func TestFlagsLookupAndUnknownTargets(t *testing.T) {
	w := newWardenTest(4)
	if _, ok := w.Flags("ghost"); ok {
		t.Fatal("Flags reported an unknown node")
	}
	if err := w.SetFlag("ghost", impl.FlagImmutable, administrator()); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("set unknown error = %v, want ErrNotExists", err)
	}
	if err := w.ClearFlag("ghost", impl.FlagImmutable, administrator()); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("clear unknown error = %v, want ErrNotExists", err)
	}
	if _, err := w.OpenHandle("ghost", impl.HandleRead); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("open unknown error = %v, want ErrNotExists", err)
	}
	if err := w.CloseHandle(1); !errors.Is(err, impl.ErrBadHandle) {
		t.Fatalf("close unknown handle error = %v, want ErrBadHandle", err)
	}
	if err := w.Write("ghost", 0, []byte("x")); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("write unknown error = %v, want ErrNotExists", err)
	}
	if err := w.WriteHandle(1, 0, []byte("x")); !errors.Is(err, impl.ErrBadHandle) {
		t.Fatalf("handle write unknown error = %v, want ErrBadHandle", err)
	}
	if _, err := w.Read("ghost", 0, 1); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("read unknown error = %v, want ErrNotExists", err)
	}
	if err := w.Truncate("ghost", 0); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("truncate unknown error = %v, want ErrNotExists", err)
	}
	if err := w.Rename("ghost", "x"); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("rename unknown error = %v, want ErrNotExists", err)
	}
	if err := w.Remove("ghost"); !errors.Is(err, impl.ErrNotExists) {
		t.Fatalf("remove unknown error = %v, want ErrNotExists", err)
	}
	mustNode(t, w, "file", impl.RegularFile)
	state, ok := w.Flags("file")
	if !ok || state.Kind != impl.RegularFile || state.Immutable || state.AppendOnly || state.Size != 0 || state.Handles != 0 {
		t.Fatalf("fresh node state = %+v/%v", state, ok)
	}
	if stats := w.Stats(); stats.Nodes != 1 {
		t.Fatalf("nodes = %d, want 1", stats.Nodes)
	}
}
