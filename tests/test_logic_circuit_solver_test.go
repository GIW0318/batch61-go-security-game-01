package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-dev-11"
)

func newCircuit(maxEval, maxRounds int) *impl.LogicCircuitSolver {
	return impl.NewLogicCircuitSolver(impl.CircuitConfig{
		MaxEvaluationsPerFrame: maxEval,
		MaxRoundsPerFrame:      maxRounds,
	})
}

func mustGate(t *testing.T, s *impl.LogicCircuitSolver, spec impl.GateSpec) {
	t.Helper()
	if err := s.AddGate(spec); err != nil {
		t.Fatalf("AddGate(%+v) failed: %v", spec, err)
	}
}

func mustInput(t *testing.T, s *impl.LogicCircuitSolver, id int, value bool) {
	t.Helper()
	if err := s.SetInput(id, value); err != nil {
		t.Fatalf("SetInput(%d, %v) failed: %v", id, value, err)
	}
}

func mustStep(t *testing.T, s *impl.LogicCircuitSolver) impl.FrameReport {
	t.Helper()
	report, err := s.Step()
	if err != nil {
		t.Fatalf("Step failed: %v", err)
	}
	return report
}

func mustOutput(t *testing.T, s *impl.LogicCircuitSolver, id int, want bool) {
	t.Helper()
	got, ok := s.Output(id)
	if !ok {
		t.Fatalf("Output(%d) reported a missing gate", id)
	}
	if got != want {
		t.Fatalf("Output(%d) = %v, want %v", id, got, want)
	}
}

func TestAddGateValidatesSpec(t *testing.T) {
	s := newCircuit(64, 8)
	if err := s.AddGate(impl.GateSpec{ID: 0, Kind: impl.GateAND, Layer: 1, Inputs: []int{1}}); !errors.Is(err, impl.ErrInvalidGateSpec) {
		t.Fatalf("zero identifier error = %v, want ErrInvalidGateSpec", err)
	}
	if err := s.AddGate(impl.GateSpec{ID: 1, Kind: impl.GateKind(99), Layer: 1, Inputs: []int{1}}); !errors.Is(err, impl.ErrInvalidGateSpec) {
		t.Fatalf("unknown kind error = %v, want ErrInvalidGateSpec", err)
	}
	if err := s.AddGate(impl.GateSpec{ID: 1, Kind: impl.GateInput, Layer: 1, Inputs: []int{2}}); !errors.Is(err, impl.ErrInvalidGateSpec) {
		t.Fatalf("input gate with a wire error = %v, want ErrInvalidGateSpec", err)
	}
	if err := s.AddGate(impl.GateSpec{ID: 1, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1, 1}}); !errors.Is(err, impl.ErrInvalidGateSpec) {
		t.Fatalf("NOT with two inputs error = %v, want ErrInvalidGateSpec", err)
	}
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	if err := s.AddGate(impl.GateSpec{ID: 1, Kind: impl.GateInput}); !errors.Is(err, impl.ErrGateExists) {
		t.Fatalf("duplicate gate error = %v, want ErrGateExists", err)
	}
	if err := s.AddGate(impl.GateSpec{ID: 3, Kind: impl.GateAND, Layer: 2, Inputs: []int{99}}); !errors.Is(err, impl.ErrGateNotFound) {
		t.Fatalf("dangling input error = %v, want ErrGateNotFound", err)
	}
}

func TestAddGateTracksGatesAndWires(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateAND, Layer: 2, Inputs: []int{2, 1}})
	stats := s.Stats()
	if stats.Gates != 3 || stats.Wires != 3 || stats.Frame != 0 {
		t.Fatalf("stats = %+v, want three gates, three wires and frame 0", stats)
	}
	if stats.OscillatingGates != 0 || stats.Stable {
		t.Fatalf("stats = %+v, want an unstarted non-oscillating circuit", stats)
	}
	if cfg := s.Config(); cfg.MaxEvaluationsPerFrame != 64 || cfg.MaxRoundsPerFrame != 8 {
		t.Fatalf("Config = %+v, want the constructor bounds", cfg)
	}
}

func TestSetInputRequiresExternalGate(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustInput(t, s, 1, true)
	mustOutput(t, s, 1, true)
	mustInput(t, s, 1, false)
	mustOutput(t, s, 1, false)
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	if err := s.SetInput(2, true); !errors.Is(err, impl.ErrNotInputGate) {
		t.Fatalf("logic gate input error = %v, want ErrNotInputGate", err)
	}
	if err := s.SetInput(99, true); !errors.Is(err, impl.ErrGateNotFound) {
		t.Fatalf("unknown gate input error = %v, want ErrGateNotFound", err)
	}
}

func TestCombinationalGatesEvaluate(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateAND, Layer: 1, Inputs: []int{1, 2}})
	mustGate(t, s, impl.GateSpec{ID: 4, Kind: impl.GateOR, Layer: 1, Inputs: []int{1, 2}})
	mustGate(t, s, impl.GateSpec{ID: 5, Kind: impl.GateXOR, Layer: 1, Inputs: []int{1, 2}})
	mustInput(t, s, 1, true)
	mustInput(t, s, 2, false)
	mustStep(t, s)
	mustOutput(t, s, 3, false)
	mustOutput(t, s, 4, true)
	mustOutput(t, s, 5, true)
	mustInput(t, s, 2, true)
	mustStep(t, s)
	mustOutput(t, s, 3, true)
	mustOutput(t, s, 4, true)
	mustOutput(t, s, 5, false)
}

func TestNotGateInvertsInput(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustInput(t, s, 1, true)
	mustStep(t, s)
	mustOutput(t, s, 2, false)
	mustInput(t, s, 1, false)
	mustStep(t, s)
	mustOutput(t, s, 2, true)
}

func TestMultiLayerChainEvaluates(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateAND, Layer: 1, Inputs: []int{1, 2}})
	mustGate(t, s, impl.GateSpec{ID: 4, Kind: impl.GateOR, Layer: 2, Inputs: []int{3}})
	mustGate(t, s, impl.GateSpec{ID: 5, Kind: impl.GateNOT, Layer: 3, Inputs: []int{4}})
	mustGate(t, s, impl.GateSpec{ID: 6, Kind: impl.GateXOR, Layer: 4, Inputs: []int{5, 2}})
	mustInput(t, s, 1, true)
	mustInput(t, s, 2, true)
	mustStep(t, s)
	mustOutput(t, s, 3, true)
	mustOutput(t, s, 4, true)
	mustOutput(t, s, 5, false)
	mustOutput(t, s, 6, true)
}

func TestFrameReportCountsEvaluations(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateAND, Layer: 2, Inputs: []int{2, 1}})
	mustInput(t, s, 1, true)
	report := mustStep(t, s)
	if report.Frame != 1 || report.Evaluated != 2 || report.Truncated {
		t.Fatalf("report = %+v, want frame 1 with two evaluated logic gates", report)
	}
	if len(report.Outputs) != 3 {
		t.Fatalf("report outputs = %v, want every gate", report.Outputs)
	}
	mustOutput(t, s, 2, false)
	mustOutput(t, s, 3, false)
}

func TestStableAfterTwoUnchangedFrames(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustInput(t, s, 1, false)
	if report := mustStep(t, s); report.Stable {
		t.Fatalf("first frame = %+v, want an unstable frame", report)
	}
	if report := mustStep(t, s); report.Stable {
		t.Fatalf("second frame = %+v, want one unchanged frame only", report)
	}
	if report := mustStep(t, s); !report.Stable || !s.Stable() {
		t.Fatalf("third frame = %+v, want the circuit to settle", report)
	}
	report := mustStep(t, s)
	if report.Evaluated != 0 || !report.Stable {
		t.Fatalf("settled frame = %+v, want no further evaluations", report)
	}
	mustOutput(t, s, 2, true)
}

func TestInputChangeReopensStableCircuit(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustInput(t, s, 1, false)
	mustStep(t, s)
	mustStep(t, s)
	mustStep(t, s)
	if !s.Stable() {
		t.Fatal("circuit did not settle before the input change")
	}
	mustInput(t, s, 1, true)
	report := mustStep(t, s)
	if report.Evaluated == 0 || report.Stable {
		t.Fatalf("report after input change = %+v, want fresh evaluations", report)
	}
	mustOutput(t, s, 2, false)
}

func TestFeedbackLoopReachesStable(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateOR, Layer: 1, Inputs: []int{1, 2}})
	mustInput(t, s, 1, true)
	mustStep(t, s)
	mustOutput(t, s, 2, true)
	mustStep(t, s)
	mustStep(t, s)
	if !s.Stable() {
		t.Fatal("self-feeding OR gate did not settle")
	}
	if len(s.Oscillating()) != 0 {
		t.Fatalf("oscillating gates = %v, want none", s.Oscillating())
	}
}

func TestOscillatingLoopIsIsolated(t *testing.T) {
	s := newCircuit(64, 4)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateNOT, Layer: 0, Inputs: []int{1}})
	report := mustStep(t, s)
	if len(report.Oscillating) != 1 || report.Oscillating[0] != 1 {
		t.Fatalf("report oscillating gates = %v, want [1]", report.Oscillating)
	}
	if len(s.Oscillating()) != 1 || s.Oscillating()[0] != 1 {
		t.Fatalf("Oscillating() = %v, want [1]", s.Oscillating())
	}
	if s.Stable() {
		t.Fatal("oscillating circuit reported itself as stable")
	}
	before, ok := s.Output(1)
	if !ok {
		t.Fatal("oscillating gate disappeared")
	}
	next := mustStep(t, s)
	after, ok := s.Output(1)
	if !ok || after != before {
		t.Fatalf("isolated gate output = %v/%v, want the preserved %v", after, ok, before)
	}
	if next.Evaluated != 0 {
		t.Fatalf("isolated frame = %+v, want no evaluations", next)
	}
}

func TestEvaluationBudgetTruncatesFrame(t *testing.T) {
	s := newCircuit(2, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateNOT, Layer: 2, Inputs: []int{2}})
	mustGate(t, s, impl.GateSpec{ID: 4, Kind: impl.GateNOT, Layer: 3, Inputs: []int{3}})
	mustGate(t, s, impl.GateSpec{ID: 5, Kind: impl.GateNOT, Layer: 4, Inputs: []int{4}})
	mustGate(t, s, impl.GateSpec{ID: 6, Kind: impl.GateNOT, Layer: 5, Inputs: []int{5}})
	mustInput(t, s, 1, true)
	report := mustStep(t, s)
	if !report.Truncated {
		t.Fatalf("report = %+v, want a truncated frame", report)
	}
	if report.Evaluated > 2 {
		t.Fatalf("evaluated gates = %d, want at most the budget of 2", report.Evaluated)
	}
	if len(report.Oscillating) != 0 {
		t.Fatalf("oscillating gates = %v, want none for a truncated combinational frame", report.Oscillating)
	}
}

func TestRemoveGateRejectsInUseAndRemovesLeaf(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	if err := s.RemoveGate(1); !errors.Is(err, impl.ErrGateInUse) {
		t.Fatalf("remove in-use gate error = %v, want ErrGateInUse", err)
	}
	if err := s.RemoveGate(2); err != nil {
		t.Fatalf("remove leaf gate failed: %v", err)
	}
	stats := s.Stats()
	if stats.Gates != 1 || stats.Wires != 0 {
		t.Fatalf("stats after leaf removal = %+v, want one gate and no wires", stats)
	}
	if err := s.RemoveGate(99); !errors.Is(err, impl.ErrGateNotFound) {
		t.Fatalf("remove unknown gate error = %v, want ErrGateNotFound", err)
	}
	if err := s.RemoveGate(1); err != nil {
		t.Fatalf("remove freed input failed: %v", err)
	}
}

func TestSnapshotRestorePreservesCircuit(t *testing.T) {
	s := newCircuit(64, 4)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateNOT, Layer: 0, Inputs: []int{1}})
	mustStep(t, s)
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCircuit(64, 4)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats() != s.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), s.Stats())
	}
	if len(restored.Oscillating()) != 1 || restored.Oscillating()[0] != 1 {
		t.Fatalf("restored oscillating gates = %v, want [1]", restored.Oscillating())
	}
	want, _ := s.Output(1)
	got, ok := restored.Output(1)
	if !ok || got != want {
		t.Fatalf("restored output = %v/%v, want %v", got, ok, want)
	}
	next := mustStep(t, restored)
	if next.Evaluated != 0 {
		t.Fatalf("restored isolated frame = %+v, want no evaluations", next)
	}
}

func TestRestoreRejectsMalformedAndKeepsState(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustInput(t, s, 1, true)
	mustStep(t, s)
	before := s.Stats()
	if err := s.Restore([]byte("not-a-circuit")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := s.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	if s.Stats() != before {
		t.Fatalf("stats after bad restore = %+v, want %+v", s.Stats(), before)
	}
	mustOutput(t, s, 2, false)
	s.Reset()
	reset := s.Stats()
	if reset.Frame != 0 || reset.Gates != 2 || reset.Wires != 1 || reset.Stable || reset.OscillatingGates != 0 {
		t.Fatalf("stats after reset = %+v, want frame 0 with the gate structure kept", reset)
	}
	mustOutput(t, s, 1, false)
	mustOutput(t, s, 2, false)
}
