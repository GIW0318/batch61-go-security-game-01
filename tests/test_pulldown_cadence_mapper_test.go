package task

import (
	"errors"
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-av-04"
)

func cadenceConfig() impl.CadenceConfig {
	return impl.CadenceConfig{MaxSourcesPerSegment: 8, MaxSegments: 8}
}

func newCadenceMapper(cfg impl.CadenceConfig) *impl.PulldownCadenceMapper {
	return impl.NewPulldownCadenceMapper(cfg)
}

func cadenceSources(start, count int) []impl.SourceFrame {
	sources := make([]impl.SourceFrame, count)
	for i := 0; i < count; i++ {
		sources[i] = impl.SourceFrame{Index: start + i, Timecode: (start + i) * 100}
	}
	return sources
}

func beginCadenceSegment(t *testing.T, m *impl.PulldownCadenceMapper, id string, sources []impl.SourceFrame) {
	t.Helper()
	if err := m.BeginSegment(id, sources); err != nil {
		t.Fatalf("BeginSegment(%q) failed: %v", id, err)
	}
}

func planCadenceOutput(t *testing.T, m *impl.PulldownCadenceMapper, index int) impl.OutputPlan {
	t.Helper()
	plan, err := m.PlanOutput(index)
	if err != nil {
		t.Fatalf("PlanOutput(%d) failed: %v", index, err)
	}
	return plan
}

func TestConfigAndEmptyState(t *testing.T) {
	cfg := cadenceConfig()
	m := newCadenceMapper(cfg)
	if got := m.Config(); got != cfg {
		t.Fatalf("Config = %+v, want %+v", got, cfg)
	}
	if got := m.Phase(); got != 0 {
		t.Fatalf("Phase = %d, want 0", got)
	}
	if got := m.OutputCount(); got != 0 {
		t.Fatalf("OutputCount = %d, want 0", got)
	}
	if got := m.Stats(); got != (impl.CadenceStats{}) {
		t.Fatalf("Stats = %+v, want zero", got)
	}
	if _, ok := m.Reverse(0); ok {
		t.Fatal("Reverse reported an output before any planning")
	}
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	if got := m.Stats().Segments; got != 1 {
		t.Fatalf("Segments = %d, want 1", got)
	}
}

func TestBeginSegmentValidates(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	if err := m.BeginSegment("", cadenceSources(0, 1)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty id error = %v, want ErrInvalidRequest", err)
	}
	if err := m.BeginSegment("seg-a", nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty sources error = %v, want ErrInvalidRequest", err)
	}
	if err := m.BeginSegment("seg-a", cadenceSources(1, 1)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("source gap error = %v, want ErrInvalidRequest", err)
	}
	tight := cadenceConfig()
	tight.MaxSourcesPerSegment = 2
	if err := newCadenceMapper(tight).BeginSegment("seg-a", cadenceSources(0, 3)); !errors.Is(err, impl.ErrSourceBudget) {
		t.Fatalf("source budget error = %v, want ErrSourceBudget", err)
	}
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	if err := m.BeginSegment("seg-a", cadenceSources(4, 4)); !errors.Is(err, impl.ErrSegmentExists) {
		t.Fatalf("duplicate segment error = %v, want ErrSegmentExists", err)
	}
}

func TestBeginSegmentActiveRejected(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	if err := m.BeginSegment("seg-b", cadenceSources(4, 4)); !errors.Is(err, impl.ErrSegmentActive) {
		t.Fatalf("second active segment error = %v, want ErrSegmentActive", err)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	beginCadenceSegment(t, m, "seg-b", cadenceSources(4, 4))
	if got := m.Stats().Segments; got != 2 {
		t.Fatalf("Segments = %d, want 2", got)
	}
}

func TestPlanFirstCycle(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	sources := cadenceSources(0, 4)
	beginCadenceSegment(t, m, "seg-a", sources)
	wantSources := []int{0, 1, 1, 2, 3}
	wantTimecodes := []int{0, 100, 100, 200, 300}
	wantRepeats := []bool{false, false, true, false, false}
	for i := 0; i < 5; i++ {
		plan := planCadenceOutput(t, m, i)
		if plan.OutputIndex != i || plan.Position != i {
			t.Fatalf("plan %d = %+v, want output and position %d", i, plan, i)
		}
		if plan.SegmentID != "seg-a" {
			t.Fatalf("plan %d segment = %q, want seg-a", i, plan.SegmentID)
		}
		if plan.SourceIndex != wantSources[i] || plan.SourceTimecode != wantTimecodes[i] {
			t.Fatalf("plan %d source = %d/%d, want %d/%d", i, plan.SourceIndex, plan.SourceTimecode, wantSources[i], wantTimecodes[i])
		}
		if plan.Repeat != wantRepeats[i] {
			t.Fatalf("plan %d repeat = %v, want %v", i, plan.Repeat, wantRepeats[i])
		}
	}
	if got := m.Phase(); got != 0 {
		t.Fatalf("Phase after one cycle = %d, want 0", got)
	}
	stats := m.Stats()
	if stats.Segments != 1 || stats.Sources != 4 || stats.Outputs != 5 || stats.Repeats != 1 {
		t.Fatalf("Stats = %+v, want one segment, four sources, five outputs and one repeat", stats)
	}
}

func TestPlanOrderAndGap(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	if _, err := m.PlanOutput(0); !errors.Is(err, impl.ErrNoSegment) {
		t.Fatalf("plan without segment error = %v, want ErrNoSegment", err)
	}
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	if _, err := m.PlanOutput(2); !errors.Is(err, impl.ErrOutputGap) {
		t.Fatalf("gap error = %v, want ErrOutputGap", err)
	}
	if got := m.Phase(); got != 0 {
		t.Fatalf("Phase after gap = %d, want 0", got)
	}
	if got := m.OutputCount(); got != 0 {
		t.Fatalf("OutputCount after gap = %d, want 0", got)
	}
	planCadenceOutput(t, m, 0)
	if _, err := m.PlanOutput(2); !errors.Is(err, impl.ErrOutputGap) {
		t.Fatalf("second gap error = %v, want ErrOutputGap", err)
	}
	if got := m.OutputCount(); got != 1 {
		t.Fatalf("OutputCount after second gap = %d, want 1", got)
	}
	if got := m.Phase(); got != 1 {
		t.Fatalf("Phase after second gap = %d, want 1", got)
	}
}

func TestRepeatTimecode(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	sources := cadenceSources(0, 4)
	beginCadenceSegment(t, m, "seg-a", sources)
	first := planCadenceOutput(t, m, 0)
	second := planCadenceOutput(t, m, 1)
	repeat := planCadenceOutput(t, m, 2)
	if !repeat.Repeat {
		t.Fatalf("output 2 = %+v, want a repeat", repeat)
	}
	if repeat.Position != 2 {
		t.Fatalf("repeat position = %d, want 2", repeat.Position)
	}
	if repeat.SourceIndex != second.SourceIndex || repeat.SourceIndex != 1 {
		t.Fatalf("repeat source = %d, want %d", repeat.SourceIndex, second.SourceIndex)
	}
	if repeat.SourceTimecode != second.SourceTimecode || repeat.SourceTimecode != sources[1].Timecode {
		t.Fatalf("repeat timecode = %d, want %d unchanged", repeat.SourceTimecode, sources[1].Timecode)
	}
	if first.SourceIndex != 0 || second.SourceIndex != 1 {
		t.Fatalf("first two sources = %d/%d, want 0/1", first.SourceIndex, second.SourceIndex)
	}
}

func TestCadenceContinuesAcrossSegments(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	beginCadenceSegment(t, m, "seg-b", cadenceSources(4, 4))
	wantSources := []int{4, 5, 5, 6, 7}
	for i := 5; i < 10; i++ {
		plan := planCadenceOutput(t, m, i)
		if plan.SegmentID != "seg-b" || plan.SourceIndex != wantSources[i-5] {
			t.Fatalf("output %d = %+v, want segment seg-b source %d", i, plan, wantSources[i-5])
		}
		if plan.Position != i-5 {
			t.Fatalf("output %d position = %d, want %d", i, plan.Position, i-5)
		}
	}
	if got := m.Phase(); got != 0 {
		t.Fatalf("Phase after second cycle = %d, want 0", got)
	}
	stats := m.Stats()
	if stats.Segments != 2 || stats.Sources != 8 || stats.Outputs != 10 || stats.Repeats != 2 {
		t.Fatalf("Stats = %+v, want two segments and two repeats", stats)
	}
}

func TestEndSegmentSummary(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	summary, err := m.EndSegment()
	if err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	if summary.SegmentID != "seg-a" || summary.Sources != 4 || summary.Outputs != 5 {
		t.Fatalf("summary = %+v, want seg-a with four sources and five outputs", summary)
	}
	if summary.StartOutput != 0 || summary.EndOutput != 4 || summary.StartPhase != 0 || summary.EndPhase != 0 {
		t.Fatalf("summary boundaries = %+v, want outputs 0..4 and phases 0..0", summary)
	}
	if _, err := m.EndSegment(); !errors.Is(err, impl.ErrNoSegment) {
		t.Fatalf("second end error = %v, want ErrNoSegment", err)
	}
}

func TestSourceExhaustedAfterFullCycle(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.PlanOutput(5); !errors.Is(err, impl.ErrSourceExhausted) {
		t.Fatalf("exhausted source error = %v, want ErrSourceExhausted", err)
	}
	if got := m.OutputCount(); got != 5 {
		t.Fatalf("OutputCount = %d, want 5", got)
	}
	if got := m.Phase(); got != 0 {
		t.Fatalf("Phase after exhaustion = %d, want 0", got)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	beginCadenceSegment(t, m, "seg-b", cadenceSources(4, 4))
	plan := planCadenceOutput(t, m, 5)
	if plan.SourceIndex != 4 || plan.Repeat {
		t.Fatalf("resumed output = %+v, want new source 4", plan)
	}
}

func TestReverseLookup(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	plans := make([]impl.OutputPlan, 5)
	for i := 0; i < 5; i++ {
		plans[i] = planCadenceOutput(t, m, i)
	}
	for i := 0; i < 5; i++ {
		got, ok := m.Reverse(i)
		if !ok || !reflect.DeepEqual(got, plans[i]) {
			t.Fatalf("Reverse(%d) = %+v/%v, want %+v", i, got, ok, plans[i])
		}
	}
	if _, ok := m.Reverse(5); ok {
		t.Fatal("Reverse accepted an unplanned output")
	}
	if _, ok := m.Reverse(-1); ok {
		t.Fatal("Reverse accepted a negative output")
	}
	if _, ok := m.Reverse(99); ok {
		t.Fatal("Reverse accepted a far future output")
	}
}

func TestStatsAccumulate(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	beginCadenceSegment(t, m, "seg-b", cadenceSources(4, 4))
	for i := 5; i < 10; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	stats := m.Stats()
	if stats.Segments != 2 || stats.Sources != 8 || stats.Outputs != 10 || stats.Repeats != 2 {
		t.Fatalf("Stats = %+v, want two segments, eight sources, ten outputs and two repeats", stats)
	}
	if got := m.OutputCount(); got != 10 {
		t.Fatalf("OutputCount = %d, want 10", got)
	}
}

func TestSegmentSourceIndexValidation(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	if err := m.BeginSegment("seg-b", cadenceSources(5, 4)); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("skipped source error = %v, want ErrInvalidRequest", err)
	}
	beginCadenceSegment(t, m, "seg-b", cadenceSources(4, 4))
	if got := m.OutputCount(); got != 5 {
		t.Fatalf("OutputCount after rejected segment = %d, want 5", got)
	}
}

func TestSegmentBudget(t *testing.T) {
	cfg := cadenceConfig()
	cfg.MaxSegments = 1
	m := newCadenceMapper(cfg)
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 5; i++ {
		planCadenceOutput(t, m, i)
	}
	if _, err := m.EndSegment(); err != nil {
		t.Fatalf("EndSegment failed: %v", err)
	}
	if err := m.BeginSegment("seg-b", cadenceSources(4, 4)); !errors.Is(err, impl.ErrSegmentBudget) {
		t.Fatalf("segment budget error = %v, want ErrSegmentBudget", err)
	}
	if got := m.Stats().Segments; got != 1 {
		t.Fatalf("Segments = %d, want 1", got)
	}
}

func TestSnapshotRestorePreservesState(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	for i := 0; i < 2; i++ {
		planCadenceOutput(t, m, i)
	}
	data, err := m.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCadenceMapper(cadenceConfig())
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != m.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), m.Config())
	}
	if got := restored.Phase(); got != 2 {
		t.Fatalf("restored Phase = %d, want 2", got)
	}
	if got := restored.OutputCount(); got != 2 {
		t.Fatalf("restored OutputCount = %d, want 2", got)
	}
	if !reflect.DeepEqual(restored.Stats(), m.Stats()) {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), m.Stats())
	}
	for i := 0; i < 2; i++ {
		want, ok := m.Reverse(i)
		if !ok {
			t.Fatalf("source lost output %d", i)
		}
		got, ok := restored.Reverse(i)
		if !ok || got != want {
			t.Fatalf("restored output %d = %+v/%v, want %+v", i, got, ok, want)
		}
	}
	repeat := planCadenceOutput(t, restored, 2)
	if !repeat.Repeat || repeat.SourceIndex != 1 || repeat.SourceTimecode != 100 {
		t.Fatalf("output after restore = %+v, want the repeat of source 1", repeat)
	}
	summary, err := restored.EndSegment()
	if err != nil {
		t.Fatalf("EndSegment after restore failed: %v", err)
	}
	if summary.Outputs != 3 || summary.EndPhase != 3 {
		t.Fatalf("summary after restore = %+v, want three outputs ending at phase 3", summary)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	m := newCadenceMapper(cadenceConfig())
	beginCadenceSegment(t, m, "seg-a", cadenceSources(0, 4))
	planCadenceOutput(t, m, 0)
	if err := m.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := m.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if got := m.Phase(); got != 1 {
		t.Fatalf("Phase after bad restore = %d, want 1", got)
	}
	if got := m.OutputCount(); got != 1 {
		t.Fatalf("OutputCount after bad restore = %d, want 1", got)
	}
	summary, err := m.EndSegment()
	if err != nil {
		t.Fatalf("EndSegment after bad restore failed: %v", err)
	}
	if summary.Outputs != 1 || summary.Sources != 4 {
		t.Fatalf("summary after bad restore = %+v, want one output from four sources", summary)
	}
}
