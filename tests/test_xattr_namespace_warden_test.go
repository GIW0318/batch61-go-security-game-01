package task

import (
	"errors"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-05"
)

var xattrNow = time.Date(2026, 11, 22, 16, 25, 0, 0, time.UTC)

func newXattrTest(maxValue, maxUser int) *impl.XattrNamespaceWarden {
	w := impl.NewXattrNamespaceWarden(impl.XattrConfig{MaxValueSize: maxValue, MaxUserBytes: maxUser})
	w.SetNow(xattrNow)
	return w
}

func plainActor() impl.Actor {
	return impl.Actor{ID: "plain"}
}

func privilegedActor() impl.Actor {
	return impl.Actor{ID: "privileged", Privileged: true}
}

func mustXattrNode(t *testing.T, w *impl.XattrNamespaceWarden, path string, kind impl.NodeKind) {
	t.Helper()
	if err := w.CreateNode(path, kind); err != nil {
		t.Fatalf("CreateNode(%q, %v) failed: %v", path, kind, err)
	}
}

func mustSetXattr(t *testing.T, w *impl.XattrNamespaceWarden, path, name, value string, actor impl.Actor) {
	t.Helper()
	if err := w.SetXattr(path, name, []byte(value), actor); err != nil {
		t.Fatalf("SetXattr(%q, %q) failed: %v", path, name, err)
	}
}

func attrNames(entries []impl.XattrEntry) []string {
	names := make([]string, len(entries))
	for i, entry := range entries {
		names[i] = entry.Name
	}
	return names
}

func TestCreateNodeValidationAndLookup(t *testing.T) {
	w := newXattrTest(16, 32)
	if err := w.CreateNode("", impl.RegularFile); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank path error = %v, want ErrInvalidRequest", err)
	}
	if err := w.CreateNode("bad", impl.NodeKind(9)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid kind error = %v, want ErrInvalidRequest", err)
	}
	mustXattrNode(t, w, "file", impl.RegularFile)
	if err := w.CreateNode("file", impl.RegularFile); !errors.Is(err, impl.ErrExists) {
		t.Fatalf("duplicate node error = %v, want ErrExists", err)
	}
	if _, ok := w.GetXattr("ghost", "user.a"); ok {
		t.Fatal("GetXattr reported a value for an unknown node")
	}
	if _, ok := w.GetXattr("file", "user.missing"); ok {
		t.Fatal("GetXattr reported a missing attribute")
	}
	if entries := w.ListXattrs("file"); len(entries) != 0 {
		t.Fatalf("ListXattrs = %+v, want empty", entries)
	}
	if used, ok := w.UserBytes("file"); !ok || used != 0 {
		t.Fatalf("UserBytes(file) = %d/%v, want 0/true", used, ok)
	}
	if _, ok := w.UserBytes("ghost"); ok {
		t.Fatal("UserBytes reported an unknown node")
	}
	if stats := w.Stats(); stats.Nodes != 1 || stats.Attrs != 0 || stats.UserBytes != 0 {
		t.Fatalf("stats = %+v, want one empty node", stats)
	}
}

func TestSetGetUserXattr(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.color", "blue", plainActor())
	value, ok := w.GetXattr("file", "user.color")
	if !ok || string(value) != "blue" {
		t.Fatalf("GetXattr = %q/%v, want blue", value, ok)
	}
	if stats := w.Stats(); stats.Attrs != 1 || stats.UserBytes != 4 {
		t.Fatalf("stats = %+v, want one attribute with four bytes", stats)
	}
	mustSetXattr(t, w, "file", "user.color", "red", plainActor())
	value, _ = w.GetXattr("file", "user.color")
	if string(value) != "red" {
		t.Fatalf("replaced value = %q, want red", value)
	}
	if used, _ := w.UserBytes("file"); used != 3 {
		t.Fatalf("user bytes after replace = %d, want 3", used)
	}
	if records := w.AuditLog(); len(records) != 2 {
		t.Fatalf("audit records = %d, want 2", len(records))
	}
}

func TestListXattrsSorted(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.b", "2", plainActor())
	mustSetXattr(t, w, "file", "user.a", "1", plainActor())
	mustSetXattr(t, w, "file", "user.c", "3", plainActor())
	entries := w.ListXattrs("file")
	if names := attrNames(entries); !reflect.DeepEqual(names, []string{"user.a", "user.b", "user.c"}) {
		t.Fatalf("names = %v, want sorted order", names)
	}
	if string(entries[0].Value) != "1" || string(entries[1].Value) != "2" || string(entries[2].Value) != "3" {
		t.Fatalf("values = %q/%q/%q", entries[0].Value, entries[1].Value, entries[2].Value)
	}
	entries[0].Value[0] = '9'
	value, _ := w.GetXattr("file", "user.a")
	if string(value) != "1" {
		t.Fatalf("value changed through the listing copy: %q", value)
	}
	if entries := w.ListXattrs("ghost"); entries != nil {
		t.Fatalf("ListXattrs on unknown node = %+v, want nil", entries)
	}
}

func TestBadNamespaceRejected(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	for _, name := range []string{"foo.bar", "user", "user.", ".x"} {
		if err := w.SetXattr("file", name, []byte("v"), plainActor()); !errors.Is(err, impl.ErrBadNamespace) {
			t.Fatalf("SetXattr(%q) error = %v, want ErrBadNamespace", name, err)
		}
	}
	if stats := w.Stats(); stats.Attrs != 0 || stats.AuditEvents != 0 {
		t.Fatalf("stats = %+v, want no attributes", stats)
	}
}

func TestUserNamespaceRejectsSymlink(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "link", impl.Symlink)
	if err := w.SetXattr("link", "user.flag", []byte("v"), plainActor()); !errors.Is(err, impl.ErrNodeKindDenied) {
		t.Fatalf("user namespace on symlink error = %v, want ErrNodeKindDenied", err)
	}
	if _, ok := w.GetXattr("link", "user.flag"); ok {
		t.Fatal("rejected symlink attribute was stored")
	}
}

func TestTrustedRequiresPrivilege(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	if err := w.SetXattr("file", "trusted.label", []byte("v"), plainActor()); !errors.Is(err, impl.ErrPermissionDenied) {
		t.Fatalf("unprivileged trusted write error = %v, want ErrPermissionDenied", err)
	}
	mustSetXattr(t, w, "file", "trusted.label", "v", privilegedActor())
	value, ok := w.GetXattr("file", "trusted.label")
	if !ok || string(value) != "v" {
		t.Fatalf("trusted value = %q/%v, want v", value, ok)
	}
	if records := w.AuditLog(); len(records) != 1 {
		t.Fatalf("audit records = %d, want 1", len(records))
	}
}

func TestSecurityNamespaceOnFile(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	if err := w.SetXattr("file", "security.mark", []byte("v"), plainActor()); !errors.Is(err, impl.ErrPermissionDenied) {
		t.Fatalf("unprivileged security write error = %v, want ErrPermissionDenied", err)
	}
	mustSetXattr(t, w, "file", "security.mark", "v", privilegedActor())
	value, ok := w.GetXattr("file", "security.mark")
	if !ok || string(value) != "v" {
		t.Fatalf("security value = %q/%v, want v", value, ok)
	}
	if stats := w.Stats(); stats.Attrs != 1 || stats.UserBytes != 0 {
		t.Fatalf("stats = %+v, want one non-user attribute", stats)
	}
}

func TestValueSizeLimit(t *testing.T) {
	w := newXattrTest(4, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	if err := w.SetXattr("file", "user.a", []byte("12345"), plainActor()); !errors.Is(err, impl.ErrValueTooLarge) {
		t.Fatalf("oversized user value error = %v, want ErrValueTooLarge", err)
	}
	mustSetXattr(t, w, "file", "user.a", "1234", plainActor())
	if err := w.SetXattr("file", "trusted.t", []byte("12345"), privilegedActor()); !errors.Is(err, impl.ErrValueTooLarge) {
		t.Fatalf("oversized trusted value error = %v, want ErrValueTooLarge", err)
	}
	if _, ok := w.GetXattr("file", "trusted.t"); ok {
		t.Fatal("oversized trusted value was stored")
	}
	if stats := w.Stats(); stats.Attrs != 1 {
		t.Fatalf("attributes = %d, want 1", stats.Attrs)
	}
}

func TestUserBudgetRejectsWithoutChanging(t *testing.T) {
	w := newXattrTest(16, 10)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.a", "123456", plainActor())
	if err := w.SetXattr("file", "user.b", []byte("123456"), plainActor()); !errors.Is(err, impl.ErrBudgetExceeded) {
		t.Fatalf("over budget error = %v, want ErrBudgetExceeded", err)
	}
	if _, ok := w.GetXattr("file", "user.b"); ok {
		t.Fatal("over-budget attribute was stored")
	}
	value, ok := w.GetXattr("file", "user.a")
	if !ok || string(value) != "123456" {
		t.Fatalf("first attribute after rejection = %q/%v", value, ok)
	}
	if used, _ := w.UserBytes("file"); used != 6 {
		t.Fatalf("user bytes = %d, want 6", used)
	}
	if stats := w.Stats(); stats.Attrs != 1 {
		t.Fatalf("attributes = %d, want 1", stats.Attrs)
	}
}

func TestRemoveXattrPermissionsAndMissing(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.a", "1", plainActor())
	mustSetXattr(t, w, "file", "trusted.t", "2", privilegedActor())
	if err := w.RemoveXattr("file", "user.a", plainActor()); err != nil {
		t.Fatalf("remove user attribute failed: %v", err)
	}
	if _, ok := w.GetXattr("file", "user.a"); ok {
		t.Fatal("removed attribute is still readable")
	}
	if err := w.RemoveXattr("file", "user.a", plainActor()); !errors.Is(err, impl.ErrAttrNotFound) {
		t.Fatalf("second remove error = %v, want ErrAttrNotFound", err)
	}
	if err := w.RemoveXattr("file", "trusted.t", plainActor()); !errors.Is(err, impl.ErrPermissionDenied) {
		t.Fatalf("unprivileged trusted remove error = %v, want ErrPermissionDenied", err)
	}
	value, ok := w.GetXattr("file", "trusted.t")
	if !ok || string(value) != "2" {
		t.Fatalf("trusted attribute after rejected remove = %q/%v", value, ok)
	}
	if err := w.RemoveXattr("file", "trusted.t", privilegedActor()); err != nil {
		t.Fatalf("privileged trusted remove failed: %v", err)
	}
	if _, ok := w.GetXattr("file", "trusted.t"); ok {
		t.Fatal("trusted attribute survived removal")
	}
}

func TestSetXattrsAtomicValidation(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.a", "one", plainActor())
	before := len(w.AuditLog())
	updates := []impl.XattrUpdate{
		{Name: "user.b", Value: []byte("two")},
		{Name: "foo.bad", Value: []byte("x")},
	}
	if err := w.SetXattrs("file", updates, plainActor()); !errors.Is(err, impl.ErrBadNamespace) {
		t.Fatalf("bad namespace group error = %v, want ErrBadNamespace", err)
	}
	if _, ok := w.GetXattr("file", "user.b"); ok {
		t.Fatal("partially applied group stored user.b")
	}
	if value, _ := w.GetXattr("file", "user.a"); string(value) != "one" {
		t.Fatalf("original value changed: %q", value)
	}
	if len(w.AuditLog()) != before {
		t.Fatalf("audit grew from %d to %d on rejected group", before, len(w.AuditLog()))
	}
	if err := w.SetXattrs("file", []impl.XattrUpdate{{Name: "user.b", Value: []byte("1")}, {Name: "user.b", Value: []byte("2")}}, plainActor()); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate update error = %v, want ErrInvalidRequest", err)
	}
	if err := w.SetXattrs("file", []impl.XattrUpdate{{Name: "user.b", Remove: true}}, plainActor()); !errors.Is(err, impl.ErrAttrNotFound) {
		t.Fatalf("remove missing error = %v, want ErrAttrNotFound", err)
	}
	if stats := w.Stats(); stats.Attrs != 1 {
		t.Fatalf("attributes after failed groups = %d, want 1", stats.Attrs)
	}
}

func TestSetXattrsAppliesSetsAndRemoves(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.a", "one", plainActor())
	mustSetXattr(t, w, "file", "user.b", "two", plainActor())
	updates := []impl.XattrUpdate{
		{Name: "user.a", Value: []byte("ONE")},
		{Name: "user.c", Value: []byte("three")},
		{Name: "user.b", Remove: true},
	}
	if err := w.SetXattrs("file", updates, plainActor()); err != nil {
		t.Fatalf("SetXattrs failed: %v", err)
	}
	if value, _ := w.GetXattr("file", "user.a"); string(value) != "ONE" {
		t.Fatalf("user.a = %q, want ONE", value)
	}
	if _, ok := w.GetXattr("file", "user.b"); ok {
		t.Fatal("user.b survived removal")
	}
	if value, _ := w.GetXattr("file", "user.c"); string(value) != "three" {
		t.Fatalf("user.c = %q, want three", value)
	}
	if names := attrNames(w.ListXattrs("file")); !reflect.DeepEqual(names, []string{"user.a", "user.c"}) {
		t.Fatalf("names = %v, want user.a and user.c", names)
	}
	if used, _ := w.UserBytes("file"); used != 8 {
		t.Fatalf("user bytes = %d, want 8", used)
	}
	if records := w.AuditLog(); len(records) != 5 {
		t.Fatalf("audit records = %d, want 5", len(records))
	}
}

func TestConcurrentSetSameKeyIsAtomic(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	const workers = 32
	values := make([]string, workers)
	for i := range values {
		values[i] = fmt.Sprintf("v%03d", i)
	}
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(value string) {
			defer wg.Done()
			errs <- w.SetXattr("file", "user.key", []byte(value), plainActor())
		}(values[i])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent SetXattr error = %v, want nil", err)
		}
	}
	value, ok := w.GetXattr("file", "user.key")
	if !ok || len(value) != 4 {
		t.Fatalf("final value = %q/%v, want a four byte value", value, ok)
	}
	matched := false
	for _, candidate := range values {
		if string(value) == candidate {
			matched = true
			break
		}
	}
	if !matched {
		t.Fatalf("final value %q is not one complete written value", value)
	}
	if used, _ := w.UserBytes("file"); used != 4 {
		t.Fatalf("user bytes = %d, want 4", used)
	}
	if stats := w.Stats(); stats.Attrs != 1 || stats.AuditEvents != workers {
		t.Fatalf("stats = %+v, want one attribute and %d audit records", stats, workers)
	}
}

func TestSnapshotRestoreXattrs(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustXattrNode(t, w, "dir", impl.Directory)
	mustXattrNode(t, w, "link", impl.Symlink)
	mustSetXattr(t, w, "file", "user.a", "alpha", plainActor())
	mustSetXattr(t, w, "file", "trusted.t", "trust", privilegedActor())
	mustSetXattr(t, w, "link", "security.s", "sec", privilegedActor())
	data, err := w.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newXattrTest(16, 32)
	restored.SetNow(xattrNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != w.Config() {
		t.Fatalf("config = %+v, want %+v", restored.Config(), w.Config())
	}
	value, ok := restored.GetXattr("file", "user.a")
	if !ok || string(value) != "alpha" {
		t.Fatalf("restored user value = %q/%v", value, ok)
	}
	value, ok = restored.GetXattr("file", "trusted.t")
	if !ok || string(value) != "trust" {
		t.Fatalf("restored trusted value = %q/%v", value, ok)
	}
	value, ok = restored.GetXattr("link", "security.s")
	if !ok || string(value) != "sec" {
		t.Fatalf("restored security value = %q/%v", value, ok)
	}
	if !reflect.DeepEqual(restored.ListXattrs("file"), w.ListXattrs("file")) {
		t.Fatalf("restored list = %+v, want %+v", restored.ListXattrs("file"), w.ListXattrs("file"))
	}
	if used, _ := restored.UserBytes("file"); used != 5 {
		t.Fatalf("restored user bytes = %d, want 5", used)
	}
	if restored.Stats() != w.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), w.Stats())
	}
}

func TestRestoreMalformedAndAuditStats(t *testing.T) {
	w := newXattrTest(16, 32)
	mustXattrNode(t, w, "file", impl.RegularFile)
	mustSetXattr(t, w, "file", "user.a", "abc", plainActor())
	if err := w.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if err := w.Restore([]byte("junk")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("garbage restore error = %v, want ErrBadSnapshot", err)
	}
	value, ok := w.GetXattr("file", "user.a")
	if !ok || string(value) != "abc" {
		t.Fatalf("value after failed restore = %q/%v", value, ok)
	}
	records := w.AuditLog()
	if len(records) != 1 || records[0].Seq != 1 || records[0].Path != "file" || records[0].Name != "user.a" || records[0].Action != "set" {
		t.Fatalf("audit records = %+v, want one set record", records)
	}
	if !records[0].At.Equal(xattrNow) {
		t.Fatalf("audit timestamp = %v, want %v", records[0].At, xattrNow)
	}
	stats := w.Stats()
	if stats.Nodes != 1 || stats.Attrs != 1 || stats.UserBytes != 3 || stats.AuditEvents != 1 {
		t.Fatalf("stats = %+v, want one node one attribute", stats)
	}
}
