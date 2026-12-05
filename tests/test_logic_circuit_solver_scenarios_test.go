package task

import (
	"reflect"
	"testing"

	impl "gsb/batch61-go-game-dev-11"
)

func TestOscillatorKeepsPreFrameOutputOnOddRoundLimit(t *testing.T) {
	s := newCircuit(64, 3)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateNOT, Layer: 0, Inputs: []int{1}})

	before, ok := s.Output(1)
	if !ok || before {
		t.Fatalf("initial output = %v/%v, want a present false gate", before, ok)
	}
	report := mustStep(t, s)
	after, ok := s.Output(1)
	if !ok || after != before {
		t.Fatalf("output across isolation = %v/%v, want the pre-frame %v", after, ok, before)
	}
	if report.Evaluated != 3 || report.Rounds != 3 {
		t.Fatalf("oscillating frame = %+v, want 3 evaluations over 3 rounds", report)
	}
	if !reflect.DeepEqual(report.Oscillating, []int{1}) || !reflect.DeepEqual(s.Oscillating(), []int{1}) {
		t.Fatalf("oscillating gates = %v/%v, want [1]", report.Oscillating, s.Oscillating())
	}
	if next := mustStep(t, s); next.Evaluated != 0 {
		t.Fatalf("isolated frame = %+v, want no evaluations", next)
	}
	afterNext, ok := s.Output(1)
	if !ok || afterNext != before {
		t.Fatalf("isolated output = %v/%v, want %v", afterNext, ok, before)
	}
}

func TestEvaluationBudgetStopsWithoutTouchingRemainingOutputs(t *testing.T) {
	s := newCircuit(2, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateNOT, Layer: 1, Inputs: []int{1}})
	mustGate(t, s, impl.GateSpec{ID: 3, Kind: impl.GateNOT, Layer: 2, Inputs: []int{2}})
	mustGate(t, s, impl.GateSpec{ID: 4, Kind: impl.GateNOT, Layer: 3, Inputs: []int{3}})
	mustGate(t, s, impl.GateSpec{ID: 5, Kind: impl.GateNOT, Layer: 4, Inputs: []int{4}})
	mustGate(t, s, impl.GateSpec{ID: 6, Kind: impl.GateNOT, Layer: 5, Inputs: []int{5}})
	mustInput(t, s, 1, true)

	report := mustStep(t, s)
	if report.Evaluated != 2 || !report.Truncated {
		t.Fatalf("truncated frame = %+v, want exactly 2 evaluations and Truncated", report)
	}
	if len(report.Oscillating) != 0 {
		t.Fatalf("truncated frame oscillating = %v, want none", report.Oscillating)
	}
	mustOutput(t, s, 2, false)
	mustOutput(t, s, 3, true)
	mustOutput(t, s, 4, false)
	mustOutput(t, s, 5, false)
	mustOutput(t, s, 6, false)
}

func TestSnapshotRestoreContinuesAtTheNextFrame(t *testing.T) {
	s := newCircuit(64, 8)
	mustGate(t, s, impl.GateSpec{ID: 1, Kind: impl.GateInput})
	mustGate(t, s, impl.GateSpec{ID: 2, Kind: impl.GateOR, Layer: 1, Inputs: []int{1, 2}})
	mustInput(t, s, 1, true)
	first := mustStep(t, s)

	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newCircuit(64, 8)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Stats().Frame != first.Frame {
		t.Fatalf("restored frame = %d, want %d", restored.Stats().Frame, first.Frame)
	}

	for i := 0; i < 2; i++ {
		originalReport := mustStep(t, s)
		restoredReport := mustStep(t, restored)
		if !reflect.DeepEqual(originalReport, restoredReport) {
			t.Fatalf("frame %d report differs: original=%+v restored=%+v", i+2, originalReport, restoredReport)
		}
	}
	if !restored.Stable() || !s.Stable() {
		t.Fatal("circuit did not reach the same stable state after restore")
	}
	for id := 1; id <= 2; id++ {
		original, originalOK := s.Output(id)
		restoredOutput, restoredOK := restored.Output(id)
		if originalOK != restoredOK || original != restoredOutput {
			t.Fatalf("restored output %d = %v/%v, want %v/%v", id, restoredOutput, restoredOK, original, originalOK)
		}
	}
}
