package task

import (
	"errors"
	"testing"

	impl "gsb/batch61-go-game-render-03"
)

func newScheduler(maxLive int) *impl.ParticleEmissionScheduler {
	return impl.NewParticleEmissionScheduler(impl.EmissionConfig{MaxLive: maxLive})
}

func mustAddEmitter(t *testing.T, s *impl.ParticleEmissionScheduler, id string, numerator, denominator int) {
	t.Helper()
	spec := impl.EmitterSpec{ID: id, Rate: impl.EmissionRate{Numerator: numerator, Denominator: denominator}}
	if err := s.AddEmitter(spec); err != nil {
		t.Fatalf("AddEmitter(%q, %d/%d) failed: %v", id, numerator, denominator, err)
	}
}

func mustAdvanceParticles(t *testing.T, s *impl.ParticleEmissionScheduler) []impl.Particle {
	t.Helper()
	particles, err := s.AdvanceFrame()
	if err != nil {
		t.Fatalf("AdvanceFrame failed: %v", err)
	}
	return particles
}

func TestAddEmitterValidatesSpec(t *testing.T) {
	badConfig := newScheduler(0)
	if err := badConfig.AddEmitter(impl.EmitterSpec{ID: "e1", Rate: impl.EmissionRate{Numerator: 1, Denominator: 1}}); !errors.Is(err, impl.ErrInvalidConfig) {
		t.Fatalf("non-positive live bound error = %v, want ErrInvalidConfig", err)
	}
	s := newScheduler(4)
	if err := s.AddEmitter(impl.EmitterSpec{}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank emitter error = %v, want ErrInvalidRequest", err)
	}
	if err := s.AddEmitter(impl.EmitterSpec{ID: "e1", Rate: impl.EmissionRate{Numerator: 1, Denominator: 0}}); !errors.Is(err, impl.ErrInvalidRate) {
		t.Fatalf("zero denominator error = %v, want ErrInvalidRate", err)
	}
	if err := s.AddEmitter(impl.EmitterSpec{ID: "e1", Rate: impl.EmissionRate{Numerator: -1, Denominator: 1}}); !errors.Is(err, impl.ErrInvalidRate) {
		t.Fatalf("negative numerator error = %v, want ErrInvalidRate", err)
	}
	if err := s.AddEmitter(impl.EmitterSpec{ID: "e1", Rate: impl.EmissionRate{Numerator: 1, Denominator: 2}}); err != nil {
		t.Fatalf("valid emitter failed: %v", err)
	}
}

func TestAddEmitterRejectsDuplicate(t *testing.T) {
	s := newScheduler(4)
	mustAddEmitter(t, s, "e1", 1, 1)
	if err := s.AddEmitter(impl.EmitterSpec{ID: "e1", Rate: impl.EmissionRate{Numerator: 2, Denominator: 1}}); !errors.Is(err, impl.ErrEmitterExists) {
		t.Fatalf("duplicate emitter error = %v, want ErrEmitterExists", err)
	}
}

func TestScheduleBurstValidates(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 2)
	if err := s.ScheduleBurst("ghost", 1, 2); !errors.Is(err, impl.ErrEmitterUnknown) {
		t.Fatalf("unknown emitter burst error = %v, want ErrEmitterUnknown", err)
	}
	if err := s.ScheduleBurst("e1", 0, 2); !errors.Is(err, impl.ErrInvalidBurst) {
		t.Fatalf("current frame burst error = %v, want ErrInvalidBurst", err)
	}
	if err := s.ScheduleBurst("e1", 1, 0); !errors.Is(err, impl.ErrInvalidBurst) {
		t.Fatalf("zero count burst error = %v, want ErrInvalidBurst", err)
	}
	if err := s.ScheduleBurst("e1", 1, -2); !errors.Is(err, impl.ErrInvalidBurst) {
		t.Fatalf("negative count burst error = %v, want ErrInvalidBurst", err)
	}
	if err := s.ScheduleBurst("e1", 1, 2); err != nil {
		t.Fatalf("valid burst failed: %v", err)
	}
}

func TestFractionalRateCarriesAcrossFrames(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 2)
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 1 particles = %d, want 0 from a 1/2 rate", len(got))
	}
	if pending, err := s.PendingNumerator("e1"); err != nil || pending != 1 {
		t.Fatalf("pending numerator = %d/%v, want 1/0", pending, err)
	}
	got := mustAdvanceParticles(t, s)
	if len(got) != 1 {
		t.Fatalf("frame 2 particles = %d, want 1", len(got))
	}
	if got[0].ID != 1 || got[0].Emitter != "e1" || got[0].Frame != 2 {
		t.Fatalf("frame 2 particle = %+v, want ID 1 from e1 in frame 2", got[0])
	}
	if pending, err := s.PendingNumerator("e1"); err != nil || pending != 0 {
		t.Fatalf("pending numerator after settle = %d/%v, want 0/0", pending, err)
	}
	if stats := s.Stats(); stats.Emitted != 1 {
		t.Fatalf("emitted = %d, want 1", stats.Emitted)
	}
}

func TestRateSettlesToWholeParticles(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 3, 2)
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 1 particles = %d, want 1", len(got))
	}
	if pending, _ := s.PendingNumerator("e1"); pending != 1 {
		t.Fatalf("pending after frame 1 = %d, want 1", pending)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 2 {
		t.Fatalf("frame 2 particles = %d, want 2", len(got))
	}
	if pending, _ := s.PendingNumerator("e1"); pending != 0 {
		t.Fatalf("pending after frame 2 = %d, want 0", pending)
	}
}

func TestAdvanceWithoutEmitters(t *testing.T) {
	s := newScheduler(4)
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("particles without emitters = %d, want 0", len(got))
	}
	stats := s.Stats()
	if stats.Frame != 1 || stats.Emitters != 0 {
		t.Fatalf("stats = %+v, want frame 1 without emitters", stats)
	}
}

func TestPausePreservesCarryAndResumeContinues(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 2)
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 1 particles = %d, want 0", len(got))
	}
	if err := s.Pause("e1"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("paused frame particles = %d, want 0", len(got))
	}
	if pending, _ := s.PendingNumerator("e1"); pending != 1 {
		t.Fatalf("pending while paused = %d, want 1", pending)
	}
	if err := s.Resume("e1"); err != nil {
		t.Fatalf("Resume failed: %v", err)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("resumed frame particles = %d, want 1", len(got))
	}
}

func TestBurstEmitsOnScheduledFrame(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 1)
	if err := s.ScheduleBurst("e1", 2, 2); err != nil {
		t.Fatalf("ScheduleBurst failed: %v", err)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 1 particles = %d, want 1", len(got))
	}
	got := mustAdvanceParticles(t, s)
	if len(got) != 3 {
		t.Fatalf("frame 2 particles = %d, want 3 including the burst", len(got))
	}
	for i, want := range []uint64{2, 3, 4} {
		if got[i].ID != want {
			t.Fatalf("frame 2 particle IDs = %+v, want sequential IDs 2,3,4", got)
		}
	}
}

func TestBurstWaitsForScheduledFrame(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 3)
	if err := s.ScheduleBurst("e1", 3, 2); err != nil {
		t.Fatalf("ScheduleBurst failed: %v", err)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 1 particles = %d, want 0", len(got))
	}
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 2 particles = %d, want 0", len(got))
	}
	if got := mustAdvanceParticles(t, s); len(got) != 3 {
		t.Fatalf("frame 3 particles = %d, want 1 rate particle plus 2 burst particles", len(got))
	}
}

func TestLiveBudgetStopsAndReleaseFrees(t *testing.T) {
	s := newScheduler(2)
	mustAddEmitter(t, s, "e1", 1, 1)
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 1 particles = %d, want 1", len(got))
	}
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 2 particles = %d, want 1", len(got))
	}
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 3 particles = %d, want 0 at the live bound", len(got))
	}
	stats := s.Stats()
	if stats.Live != 2 || stats.Emitted != 2 || stats.Dropped != 1 {
		t.Fatalf("stats at live bound = %+v, want live 2, emitted 2 and dropped 1", stats)
	}
	if err := s.Release(1); err != nil {
		t.Fatalf("Release(1) failed: %v", err)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 4 particles = %d, want 1 after releasing a slot", len(got))
	}
	if stats := s.Stats(); stats.Live != 2 || stats.Emitted != 3 {
		t.Fatalf("stats after release = %+v, want live 2 and emitted 3", stats)
	}
	if err := s.Release(9999); !errors.Is(err, impl.ErrParticleUnknown) {
		t.Fatalf("unknown release error = %v, want ErrParticleUnknown", err)
	}
}

func TestRemoveEmitterClearsLiveParticles(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 1)
	if got := mustAdvanceParticles(t, s); len(got) != 1 {
		t.Fatalf("frame 1 particles = %d, want 1", len(got))
	}
	if err := s.RemoveEmitter("e1"); err != nil {
		t.Fatalf("RemoveEmitter failed: %v", err)
	}
	if live := s.LiveParticles(); len(live) != 0 {
		t.Fatalf("live particles after removal = %v, want none", live)
	}
	if stats := s.Stats(); stats.Emitters != 0 || stats.Live != 0 {
		t.Fatalf("stats after removal = %+v, want no emitters and no live particles", stats)
	}
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("particles after removal = %d, want 0", len(got))
	}
}

func TestSnapshotRestorePreservesScheduler(t *testing.T) {
	s := newScheduler(4)
	mustAddEmitter(t, s, "e1", 1, 2)
	if got := mustAdvanceParticles(t, s); len(got) != 0 {
		t.Fatalf("frame 1 particles = %d, want 0", len(got))
	}
	if err := s.Pause("e1"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	data, err := s.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := newScheduler(9)
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config().MaxLive != 4 {
		t.Fatalf("restored live bound = %d, want 4", restored.Config().MaxLive)
	}
	stats := restored.Stats()
	if stats.Frame != 1 || stats.Paused != 1 {
		t.Fatalf("restored stats = %+v, want frame 1 with one paused emitter", stats)
	}
	if pending, err := restored.PendingNumerator("e1"); err != nil || pending != 1 {
		t.Fatalf("restored pending = %d/%v, want 1/0", pending, err)
	}
	if err := restored.Resume("e1"); err != nil {
		t.Fatalf("Resume after restore failed: %v", err)
	}
	if got := mustAdvanceParticles(t, restored); len(got) != 1 {
		t.Fatalf("resumed frame after restore = %d particles, want 1", len(got))
	}
	if stats := restored.Stats(); stats.Frame != 2 {
		t.Fatalf("frame after restore = %d, want 2", stats.Frame)
	}
}

func TestRestoreRejectsMalformedPayload(t *testing.T) {
	s := newScheduler(4)
	mustAddEmitter(t, s, "e1", 1, 1)
	mustAdvanceParticles(t, s)
	if err := s.Restore([]byte("not-an-emission-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if stats := s.Stats(); stats.Frame != 1 || stats.Live != 1 {
		t.Fatalf("stats after malformed restore = %+v, want frame 1 with one live particle", stats)
	}
}

func TestParticleIDsAreSequentialAndUnique(t *testing.T) {
	s := newScheduler(16)
	mustAddEmitter(t, s, "e1", 2, 1)
	seen := make(map[uint64]bool)
	next := uint64(1)
	for frame := uint64(1); frame <= 3; frame++ {
		for _, particle := range mustAdvanceParticles(t, s) {
			if particle.ID != next {
				t.Fatalf("particle ID = %d, want %d", particle.ID, next)
			}
			if seen[particle.ID] {
				t.Fatalf("particle ID %d was generated twice", particle.ID)
			}
			seen[particle.ID] = true
			next++
		}
	}
	if len(seen) != 6 {
		t.Fatalf("generated particles = %d, want 6", len(seen))
	}
}

func TestStatsReportGenerationCounts(t *testing.T) {
	s := newScheduler(8)
	mustAddEmitter(t, s, "e1", 1, 1)
	mustAdvanceParticles(t, s)
	mustAdvanceParticles(t, s)
	want := impl.EmissionStats{Frame: 2, Emitters: 1, Live: 2, Emitted: 2, Dropped: 0, Paused: 0}
	if got := s.Stats(); got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}
	if err := s.Pause("e1"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	if got := s.Stats(); got.Paused != 1 {
		t.Fatalf("paused count = %d, want 1", got.Paused)
	}
}
