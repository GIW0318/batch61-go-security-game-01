package task

import (
	"errors"
	"sync"
	"testing"
	"time"

	impl "gsb/batch61-go-safety-sys-09"
)

var binfmtNow = time.Date(2026, 11, 3, 11, 20, 0, 0, time.UTC)

func newBinfmtGuard(maxRegistrations int) *impl.BinfmtRegistrationGuard {
	g := impl.NewBinfmtRegistrationGuard(impl.BinfmtConfig{
		MaxRegistrations: maxRegistrations,
		MaxPathLength:    64,
		MaxSymlinkDepth:  4,
	})
	g.SetNow(binfmtNow)
	return g
}

func mustBinfmtFact(t *testing.T, g *impl.BinfmtRegistrationGuard, path string) {
	t.Helper()
	if err := g.SetPathFact(impl.PathFact{Path: path}); err != nil {
		t.Fatalf("SetPathFact(%q) failed: %v", path, err)
	}
}

func mustBinfmtRegister(t *testing.T, g *impl.BinfmtRegistrationGuard, name string, magic, mask []byte, interpreter string) impl.RegistrationInfo {
	t.Helper()
	info, err := g.Register(impl.FormatRegistration{
		Name:        name,
		Magic:       magic,
		Mask:        mask,
		Interpreter: interpreter,
	})
	if err != nil {
		t.Fatalf("Register(%q, %q) failed: %v", name, interpreter, err)
	}
	return info
}

func TestSetPathFactValidatesCanonicalPath(t *testing.T) {
	g := newBinfmtGuard(8)
	if err := g.SetPathFact(impl.PathFact{Path: "usr/bin/tool"}); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("relative path fact error = %v, want ErrInvalidPath", err)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/usr//bin/tool"}); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("unclean path fact error = %v, want ErrInvalidPath", err)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/usr/bin/../bin/tool"}); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("dotdot path fact error = %v, want ErrInvalidPath", err)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/usr/bin/tool", SymlinkTarget: "relative/target"}); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("relative symlink target error = %v, want ErrInvalidPath", err)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/usr/bin/tool"}); err != nil {
		t.Fatalf("valid path fact failed: %v", err)
	}
}

func TestRegisterValidatesBinaryFields(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/tool")
	cases := []impl.FormatRegistration{
		{Name: " ", Magic: []byte{1}, Mask: []byte{0xff}, Interpreter: "/opt/tool"},
		{Name: "fmt", Magic: nil, Mask: []byte{0xff}, Interpreter: "/opt/tool"},
		{Name: "fmt", Magic: []byte{1, 2}, Mask: []byte{0xff}, Interpreter: "/opt/tool"},
		{Name: "fmt", Magic: []byte{1}, Mask: []byte{0x00}, Interpreter: "/opt/tool"},
	}
	for i, reg := range cases {
		if _, err := g.Register(reg); !errors.Is(err, impl.ErrInvalidRequest) {
			t.Fatalf("case %d error = %v, want ErrInvalidRequest", i, err)
		}
	}
}

func TestRegisterValidatesInterpreterPath(t *testing.T) {
	g := newBinfmtGuard(8)
	g = impl.NewBinfmtRegistrationGuard(impl.BinfmtConfig{MaxRegistrations: 8, MaxPathLength: 20, MaxSymlinkDepth: 4})
	g.SetNow(binfmtNow)
	if _, err := g.Register(impl.FormatRegistration{Name: "rel", Magic: []byte{1}, Mask: []byte{0xff}, Interpreter: "usr/bin/tool"}); !errors.Is(err, impl.ErrInvalidPath) {
		t.Fatalf("relative interpreter error = %v, want ErrInvalidPath", err)
	}
	if _, err := g.Register(impl.FormatRegistration{Name: "long", Magic: []byte{1}, Mask: []byte{0xff}, Interpreter: "/usr/bin/very-long-tool"}); !errors.Is(err, impl.ErrPathTooLong) {
		t.Fatalf("long interpreter error = %v, want ErrPathTooLong", err)
	}
	if _, err := g.Register(impl.FormatRegistration{Name: "unknown", Magic: []byte{1}, Mask: []byte{0xff}, Interpreter: "/opt/tool"}); !errors.Is(err, impl.ErrInterpreterUnverified) {
		t.Fatalf("unverified interpreter error = %v, want ErrInterpreterUnverified", err)
	}
}

func TestRegisterRejectsWritableInterpreter(t *testing.T) {
	g := newBinfmtGuard(8)
	if err := g.SetPathFact(impl.PathFact{Path: "/opt/tool", Writable: true}); err != nil {
		t.Fatalf("SetPathFact failed: %v", err)
	}
	reg := impl.FormatRegistration{Name: "elf", Magic: []byte{0x7f, 'E'}, Mask: []byte{0xff, 0xff}, Interpreter: "/opt/tool"}
	if _, err := g.Register(reg); !errors.Is(err, impl.ErrInterpreterWritable) {
		t.Fatalf("writable interpreter error = %v, want ErrInterpreterWritable", err)
	}
	if stats := g.Stats(); stats.Registrations != 0 {
		t.Fatalf("registrations after rejection = %d, want 0", stats.Registrations)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/opt/tool"}); err != nil {
		t.Fatalf("SetPathFact overwrite failed: %v", err)
	}
	mustBinfmtRegister(t, g, "elf", []byte{0x7f, 'E'}, []byte{0xff, 0xff}, "/opt/tool")
}

func TestRegisterAssignsOrderAndInspects(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/alpha")
	mustBinfmtFact(t, g, "/opt/beta")
	first := mustBinfmtRegister(t, g, "alpha", []byte{1, 2}, []byte{0xff, 0xff}, "/opt/alpha")
	second := mustBinfmtRegister(t, g, "beta", []byte{3, 4}, []byte{0xff, 0xff}, "/opt/beta")
	if first.Order != 1 || first.Generation != 1 || !first.Active || first.Resolved != "/opt/alpha" {
		t.Fatalf("first registration = %+v, want order 1 generation 1 active", first)
	}
	if second.Order != 2 || !second.Active {
		t.Fatalf("second registration = %+v, want order 2 active", second)
	}
	info, ok := g.Inspect("alpha")
	if !ok || info.Interpreter != "/opt/alpha" || info.Order != 1 || !info.Active {
		t.Fatalf("Inspect = %+v/%v, want alpha at order 1", info, ok)
	}
	if _, ok := g.Inspect("ghost"); ok {
		t.Fatal("Inspect found an unknown registration")
	}
	list := g.List()
	if len(list) != 2 || list[0].Name != "alpha" || list[1].Name != "beta" {
		t.Fatalf("List = %+v, want alpha then beta", list)
	}
	stats := g.Stats()
	if stats.Registrations != 2 || stats.Active != 2 || stats.Disabled != 0 {
		t.Fatalf("stats = %+v, want two active registrations", stats)
	}
}

func TestRegisterRejectsDuplicateAndBudget(t *testing.T) {
	g := newBinfmtGuard(1)
	mustBinfmtFact(t, g, "/opt/tool")
	mustBinfmtRegister(t, g, "alpha", []byte{1}, []byte{0xff}, "/opt/tool")
	if _, err := g.Register(impl.FormatRegistration{Name: "alpha", Magic: []byte{2}, Mask: []byte{0xff}, Interpreter: "/opt/tool"}); !errors.Is(err, impl.ErrNameExists) {
		t.Fatalf("duplicate name error = %v, want ErrNameExists", err)
	}
	if _, err := g.Register(impl.FormatRegistration{Name: "beta", Magic: []byte{2}, Mask: []byte{0xff}, Interpreter: "/opt/tool"}); !errors.Is(err, impl.ErrRegistrationBudget) {
		t.Fatalf("budget error = %v, want ErrRegistrationBudget", err)
	}
	if stats := g.Stats(); stats.Registrations != 1 {
		t.Fatalf("registrations = %d, want 1", stats.Registrations)
	}
}

func TestDisableAndEnableControlMatching(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/tool")
	mustBinfmtRegister(t, g, "alpha", []byte{'A', 'B'}, []byte{0xff, 0xff}, "/opt/tool")
	if _, ok := g.Match([]byte("AB")); !ok {
		t.Fatal("active registration did not match")
	}
	if err := g.Disable("alpha"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	info, ok := g.Inspect("alpha")
	if !ok || info.Active {
		t.Fatalf("disabled registration = %+v/%v, want inactive", info, ok)
	}
	if _, ok := g.Match([]byte("AB")); ok {
		t.Fatal("disabled registration still matched")
	}
	if err := g.Disable("alpha"); err != nil {
		t.Fatalf("idempotent Disable failed: %v", err)
	}
	if err := g.Enable("alpha"); err != nil {
		t.Fatalf("Enable failed: %v", err)
	}
	if _, ok := g.Match([]byte("AB")); !ok {
		t.Fatal("enabled registration did not match")
	}
	if err := g.Disable("ghost"); !errors.Is(err, impl.ErrNameUnknown) {
		t.Fatalf("unknown disable error = %v, want ErrNameUnknown", err)
	}
	if err := g.Enable("ghost"); !errors.Is(err, impl.ErrNameUnknown) {
		t.Fatalf("unknown enable error = %v, want ErrNameUnknown", err)
	}
}

func TestRemoveFreesNameAndSlot(t *testing.T) {
	g := newBinfmtGuard(1)
	mustBinfmtFact(t, g, "/opt/tool")
	mustBinfmtRegister(t, g, "alpha", []byte{1}, []byte{0xff}, "/opt/tool")
	if err := g.Remove("alpha"); err != nil {
		t.Fatalf("Remove failed: %v", err)
	}
	if _, ok := g.Inspect("alpha"); ok {
		t.Fatal("removed registration is still inspectable")
	}
	if stats := g.Stats(); stats.Registrations != 0 {
		t.Fatalf("registrations after remove = %d, want 0", stats.Registrations)
	}
	info := mustBinfmtRegister(t, g, "beta", []byte{2}, []byte{0xff}, "/opt/tool")
	if info.Order != 2 {
		t.Fatalf("order after remove = %d, want 2", info.Order)
	}
	if err := g.Remove("ghost"); !errors.Is(err, impl.ErrNameUnknown) {
		t.Fatalf("unknown remove error = %v, want ErrNameUnknown", err)
	}
}

func TestMatchUsesRegistrationOrder(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/first")
	mustBinfmtFact(t, g, "/opt/second")
	mustBinfmtRegister(t, g, "first", []byte("AB"), []byte{0xff, 0xff}, "/opt/first")
	mustBinfmtRegister(t, g, "second", []byte("ABC"), []byte{0xff, 0xff, 0xff}, "/opt/second")
	result, ok := g.Match([]byte("ABC"))
	if !ok || result.Name != "first" || result.Interpreter != "/opt/first" {
		t.Fatalf("first match = %+v/%v, want the earlier registration", result, ok)
	}
	if err := g.Disable("first"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	result, ok = g.Match([]byte("ABC"))
	if !ok || result.Name != "second" || result.Order != 2 {
		t.Fatalf("second match = %+v/%v, want the later registration", result, ok)
	}
}

func TestMatchRequiresMaskedBytesAndFullLength(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/tool")
	mustBinfmtRegister(t, g, "two-byte", []byte{0x10, 0x20}, []byte{0xff, 0xff}, "/opt/tool")
	if _, ok := g.Match([]byte{0x10}); ok {
		t.Fatal("short magic matched a longer mask")
	}
	if _, ok := g.Match([]byte{0x10, 0x21}); ok {
		t.Fatal("mismatching masked byte still matched")
	}
	if _, ok := g.Match([]byte{0x10, 0x20}); !ok {
		t.Fatal("exact magic did not match")
	}
}

func TestReplaceKeepsOrderAndBumpsGeneration(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/a")
	mustBinfmtFact(t, g, "/opt/b")
	mustBinfmtFact(t, g, "/opt/c")
	mustBinfmtFact(t, g, "/opt/new")
	mustBinfmtRegister(t, g, "alpha", []byte{'A'}, []byte{0xff}, "/opt/a")
	mustBinfmtRegister(t, g, "beta", []byte{'B'}, []byte{0xff}, "/opt/b")
	mustBinfmtRegister(t, g, "gamma", []byte{'C'}, []byte{0xff}, "/opt/c")
	info, err := g.Replace("beta", impl.FormatRegistration{
		Name:        "beta",
		Magic:       []byte{'B'},
		Mask:        []byte{0xff},
		Interpreter: "/opt/new",
	})
	if err != nil {
		t.Fatalf("Replace failed: %v", err)
	}
	if info.Order != 2 || info.Generation != 2 || !info.Active || info.Interpreter != "/opt/new" || info.Resolved != "/opt/new" {
		t.Fatalf("replacement = %+v, want order 2 generation 2 interpreter /opt/new", info)
	}
	list := g.List()
	if len(list) != 3 || list[0].Order != 1 || list[1].Order != 2 || list[2].Order != 3 {
		t.Fatalf("list after replace = %+v, want three registrations in order", list)
	}
	result, ok := g.Match([]byte{'B'})
	if !ok || result.Interpreter != "/opt/new" || result.Generation != 2 {
		t.Fatalf("match after replace = %+v/%v, want the new interpreter", result, ok)
	}
	if stats := g.Stats(); stats.Registrations != 3 || stats.Active != 3 {
		t.Fatalf("stats after replace = %+v, want three active registrations", stats)
	}
}

func TestReplaceRejectsUnknownAndInvalid(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/a")
	mustBinfmtRegister(t, g, "alpha", []byte{'A'}, []byte{0xff}, "/opt/a")
	if _, err := g.Replace("ghost", impl.FormatRegistration{Name: "ghost", Magic: []byte{'G'}, Mask: []byte{0xff}, Interpreter: "/opt/a"}); !errors.Is(err, impl.ErrNameUnknown) {
		t.Fatalf("unknown replace error = %v, want ErrNameUnknown", err)
	}
	if err := g.SetPathFact(impl.PathFact{Path: "/opt/writable", Writable: true}); err != nil {
		t.Fatalf("SetPathFact failed: %v", err)
	}
	if _, err := g.Replace("alpha", impl.FormatRegistration{Name: "alpha", Magic: []byte{'A'}, Mask: []byte{0xff}, Interpreter: "/opt/writable"}); !errors.Is(err, impl.ErrInterpreterWritable) {
		t.Fatalf("writable replace error = %v, want ErrInterpreterWritable", err)
	}
	info, ok := g.Inspect("alpha")
	if !ok || !info.Active || info.Interpreter != "/opt/a" || info.Generation != 1 {
		t.Fatalf("registration after failed replace = %+v/%v, want the original active entry", info, ok)
	}
}

func TestSnapshotRestorePreservesRegistrations(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/alpha")
	mustBinfmtFact(t, g, "/opt/beta")
	mustBinfmtRegister(t, g, "alpha", []byte{1}, []byte{0xff}, "/opt/alpha")
	mustBinfmtRegister(t, g, "beta", []byte{2}, []byte{0xff}, "/opt/beta")
	if err := g.Disable("beta"); err != nil {
		t.Fatalf("Disable failed: %v", err)
	}
	data, err := g.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newBinfmtGuard(8)
	restored.SetNow(binfmtNow.Add(time.Hour))
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	alpha, ok := restored.Inspect("alpha")
	if !ok || !alpha.Active || alpha.Order != 1 || alpha.Generation != 1 {
		t.Fatalf("restored alpha = %+v/%v, want active order 1", alpha, ok)
	}
	beta, ok := restored.Inspect("beta")
	if !ok || beta.Active {
		t.Fatalf("restored beta = %+v/%v, want disabled", beta, ok)
	}
	if _, ok := restored.Match([]byte{1}); !ok {
		t.Fatal("restored alpha did not match")
	}
	mustBinfmtRegister(t, restored, "gamma", []byte{3}, []byte{0xff}, "/opt/alpha")
	if stats := restored.Stats(); stats.Registrations != 3 {
		t.Fatalf("restored registrations = %d, want 3", stats.Registrations)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	g := newBinfmtGuard(8)
	mustBinfmtFact(t, g, "/opt/tool")
	mustBinfmtRegister(t, g, "alpha", []byte{1}, []byte{0xff}, "/opt/tool")
	if err := g.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := g.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	info, ok := g.Inspect("alpha")
	if !ok || !info.Active || info.Order != 1 {
		t.Fatalf("registration after bad restore = %+v/%v, want the original entry", info, ok)
	}
	if _, ok := g.Match([]byte{1}); !ok {
		t.Fatal("registration after bad restore did not match")
	}
}

func TestConcurrentRegisterAssignsUniqueOrder(t *testing.T) {
	g := newBinfmtGuard(64)
	mustBinfmtFact(t, g, "/opt/tool")
	const workers = 32
	var wg sync.WaitGroup
	orders := make(chan int, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			info, err := g.Register(impl.FormatRegistration{
				Name:        "fmt-" + string(rune('a'+i%26)) + string(rune('a'+i/26)),
				Magic:       []byte{0x7f, byte(i)},
				Mask:        []byte{0xff, 0xff},
				Interpreter: "/opt/tool",
			})
			if err != nil {
				errs <- err
				return
			}
			orders <- info.Order
		}(i)
	}
	wg.Wait()
	close(errs)
	close(orders)
	for err := range errs {
		t.Fatalf("concurrent register error = %v, want nil", err)
	}
	seen := make(map[int]bool, workers)
	for order := range orders {
		seen[order] = true
	}
	if len(seen) != workers {
		t.Fatalf("unique orders = %d, want %d", len(seen), workers)
	}
	for i := 1; i <= workers; i++ {
		if !seen[i] {
			t.Fatalf("missing order %d", i)
		}
	}
	if stats := g.Stats(); stats.Registrations != workers {
		t.Fatalf("registrations = %d, want %d", stats.Registrations, workers)
	}
}
