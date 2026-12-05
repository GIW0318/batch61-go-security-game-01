package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-20"
)

func bossPhases() []impl.BossPhase {
	return []impl.BossPhase{
		{Index: 1, Threshold: 100, Skills: []string{"slash", "slam", "sweep"}},
		{Index: 2, Threshold: 60, Skills: []string{"cleave", "rend"}},
		{Index: 3, Threshold: 30, Skills: []string{"nova"}},
	}
}

func newBoss(t *testing.T) *impl.BossPhaseSupervisor {
	t.Helper()
	b := impl.NewBossPhaseSupervisor(impl.BossConfig{
		EnrageFrame:           50,
		LockFrames:            3,
		MaxSkillEntries:       3,
		MaxMigrationsPerFrame: 1,
	})
	if err := b.SetPhases(bossPhases()); err != nil {
		t.Fatalf("SetPhases failed: %v", err)
	}
	return b
}

func mustStart(t *testing.T, b *impl.BossPhaseSupervisor, maxHP int) {
	t.Helper()
	if err := b.Start(maxHP); err != nil {
		t.Fatalf("Start(%d) failed: %v", maxHP, err)
	}
}

func mustDamage(t *testing.T, b *impl.BossPhaseSupervisor, amount int, frame int64) impl.BossState {
	t.Helper()
	state, err := b.ApplyDamage(amount, frame)
	if err != nil {
		t.Fatalf("ApplyDamage(%d, %d) failed: %v", amount, frame, err)
	}
	return state
}

func mustAdvanceBoss(t *testing.T, b *impl.BossPhaseSupervisor, frame int64) impl.BossState {
	t.Helper()
	state, err := b.Advance(frame)
	if err != nil {
		t.Fatalf("Advance(%d) failed: %v", frame, err)
	}
	return state
}

func TestConfigAndPhasesValidation(t *testing.T) {
	b := impl.NewBossPhaseSupervisor(impl.BossConfig{EnrageFrame: 50, LockFrames: 3, MaxSkillEntries: 3, MaxMigrationsPerFrame: 1})
	cfg := b.Config()
	if cfg.EnrageFrame != 50 || cfg.LockFrames != 3 || cfg.MaxSkillEntries != 3 || cfg.MaxMigrationsPerFrame != 1 {
		t.Fatalf("Config = %+v, want the constructed limits", cfg)
	}
	if err := b.SetPhases(nil); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty phases error = %v, want ErrInvalidRequest", err)
	}
	if err := b.SetPhases([]impl.BossPhase{{Index: 1, Threshold: 90, Skills: []string{"slash"}}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("bad first threshold error = %v, want ErrInvalidRequest", err)
	}
	if err := b.SetPhases([]impl.BossPhase{
		{Index: 1, Threshold: 100, Skills: []string{"slash"}},
		{Index: 2, Threshold: 70, Skills: []string{"cleave"}},
		{Index: 3, Threshold: 80, Skills: []string{"nova"}},
	}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("increasing threshold error = %v, want ErrInvalidRequest", err)
	}
	if err := b.SetPhases([]impl.BossPhase{{Index: 1, Threshold: 100, Skills: nil}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("empty skills error = %v, want ErrInvalidRequest", err)
	}
	if err := b.SetPhases([]impl.BossPhase{{Index: 1, Threshold: 100, Skills: []string{"a", "b", "c", "d"}}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("too many skills error = %v, want ErrInvalidRequest", err)
	}
	if err := b.SetPhases(bossPhases()); err != nil {
		t.Fatalf("valid phases failed: %v", err)
	}
}

func TestStartValidation(t *testing.T) {
	b := newBoss(t)
	if _, err := b.ApplyDamage(10, 1); !errors.Is(err, impl.ErrNotStarted) {
		t.Fatalf("damage before start error = %v, want ErrNotStarted", err)
	}
	if _, err := b.Advance(1); !errors.Is(err, impl.ErrNotStarted) {
		t.Fatalf("advance before start error = %v, want ErrNotStarted", err)
	}
	if err := b.Start(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero health start error = %v, want ErrInvalidRequest", err)
	}
	mustStart(t, b, 1000)
	state := b.Current()
	if state.HP != 1000 || state.MaxHP != 1000 || state.Phase != 1 || state.Skill != "slash" || state.SkillCursor != 0 {
		t.Fatalf("state after start = %+v, want 1000 health at phase 1 with slash", state)
	}
	if err := b.Start(1000); !errors.Is(err, impl.ErrAlreadyStarted) {
		t.Fatalf("second start error = %v, want ErrAlreadyStarted", err)
	}
}

func TestApplyDamageValidation(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	if _, err := b.ApplyDamage(0, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero damage error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.ApplyDamage(-5, 1); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("negative damage error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.ApplyDamage(10, -1); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward frame error = %v, want ErrFrameOrder", err)
	}
	if state := b.Current(); state.HP != 1000 {
		t.Fatalf("health after rejected damage = %d, want 1000", state.HP)
	}
}

func TestApplyDamageReducesHealth(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	state := mustDamage(t, b, 100, 1)
	if state.HP != 900 || state.Frame != 1 || state.Locked || state.Phase != 1 {
		t.Fatalf("state = %+v, want 900 health at phase 1 frame 1", state)
	}
	if stats := b.Stats(); stats.DamageSettled != 100 || stats.Migrations != 0 {
		t.Fatalf("stats = %+v, want 100 settled and no migration", stats)
	}
}

func TestDamageDiscardedDuringLock(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	mustDamage(t, b, 400, 1)
	state := mustDamage(t, b, 50, 2)
	if !state.Locked || state.HP != 600 || state.Phase != 2 {
		t.Fatalf("state = %+v, want a locked phase 2 boss at 600 health", state)
	}
	stats := b.Stats()
	if stats.DamageSettled != 400 || stats.DamageDiscarded != 50 {
		t.Fatalf("stats = %+v, want 400 settled and 50 discarded", stats)
	}
}

func TestThresholdTriggersLockAndReset(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	state := mustDamage(t, b, 400, 1)
	if state.Phase != 2 || state.HP != 600 {
		t.Fatalf("state = %+v, want phase 2 at 600 health", state)
	}
	if !state.Locked || state.LockEnd != 4 {
		t.Fatalf("lock = %+v, want locked until frame 4", state)
	}
	if state.Skill != "cleave" || state.SkillCursor != 0 {
		t.Fatalf("skill = %q/%d, want cleave at cursor 0", state.Skill, state.SkillCursor)
	}
	stats := b.Stats()
	if stats.Migrations != 1 || stats.LockFrames != 3 {
		t.Fatalf("stats = %+v, want one migration and three lock frames", stats)
	}
}

func TestAdvanceEndsLockAndRotatesSkills(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	mustDamage(t, b, 400, 1)
	state := mustAdvanceBoss(t, b, 3)
	if !state.Locked || state.Skill != "cleave" {
		t.Fatalf("state before lock end = %+v, want locked with cleave", state)
	}
	state = mustAdvanceBoss(t, b, 4)
	if state.Locked || state.Phase != 2 || state.Skill != "cleave" || state.SkillCursor != 0 {
		t.Fatalf("state at lock end = %+v, want unlocked phase 2 with cleave", state)
	}
	state = mustAdvanceBoss(t, b, 5)
	if state.Skill != "rend" || state.SkillCursor != 1 {
		t.Fatalf("skill at frame 5 = %q/%d, want rend at cursor 1", state.Skill, state.SkillCursor)
	}
	state = mustAdvanceBoss(t, b, 6)
	if state.Skill != "cleave" || state.SkillCursor != 0 {
		t.Fatalf("skill at frame 6 = %q/%d, want cleave at cursor 0", state.Skill, state.SkillCursor)
	}
}

func TestEnrageAtFrame(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	state := mustAdvanceBoss(t, b, 9)
	if state.Enraged {
		t.Fatalf("state at frame 9 = %+v, want not enraged", state)
	}
	state = mustAdvanceBoss(t, b, 10)
	if !state.Enraged {
		t.Fatalf("state at enrage frame = %+v, want enraged", state)
	}
	state = mustAdvanceBoss(t, b, 11)
	if !state.Enraged {
		t.Fatalf("state after enrage frame = %+v, want enraged to stick", state)
	}
}

func TestDefeatWithoutNextPhase(t *testing.T) {
	b := impl.NewBossPhaseSupervisor(impl.BossConfig{LockFrames: 3, MaxSkillEntries: 2, MaxMigrationsPerFrame: 1})
	if err := b.SetPhases([]impl.BossPhase{{Index: 1, Threshold: 100, Skills: []string{"slash"}}}); err != nil {
		t.Fatalf("SetPhases failed: %v", err)
	}
	mustStart(t, b, 100)
	state := mustDamage(t, b, 100, 1)
	if !state.Defeated || state.HP != 0 {
		t.Fatalf("state = %+v, want a defeated boss at zero health", state)
	}
	if stats := b.Stats(); !stats.Defeated {
		t.Fatalf("stats = %+v, want defeated", stats)
	}
}

func TestApplyDamageAfterDefeat(t *testing.T) {
	b := impl.NewBossPhaseSupervisor(impl.BossConfig{LockFrames: 3, MaxSkillEntries: 2, MaxMigrationsPerFrame: 1})
	if err := b.SetPhases([]impl.BossPhase{{Index: 1, Threshold: 100, Skills: []string{"slash"}}}); err != nil {
		t.Fatalf("SetPhases failed: %v", err)
	}
	mustStart(t, b, 100)
	mustDamage(t, b, 100, 1)
	if _, err := b.ApplyDamage(10, 2); !errors.Is(err, impl.ErrBossDefeated) {
		t.Fatalf("damage after defeat error = %v, want ErrBossDefeated", err)
	}
	if stats := b.Stats(); stats.DamageSettled != 100 {
		t.Fatalf("settled damage after rejected hit = %d, want 100", stats.DamageSettled)
	}
}

func TestStats(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	mustDamage(t, b, 400, 1)
	mustDamage(t, b, 50, 2)
	stats := b.Stats()
	if stats.DamageSettled != 400 || stats.DamageDiscarded != 50 || stats.Migrations != 1 || stats.LockFrames != 3 {
		t.Fatalf("stats = %+v, want 400 settled, 50 discarded, one migration and three lock frames", stats)
	}
	if stats.OverflowDamage != 0 {
		t.Fatalf("overflow damage = %d, want 0", stats.OverflowDamage)
	}
}

func TestSnapshotRestoreRoundTrip(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	mustDamage(t, b, 400, 1)
	data, err := b.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewBossPhaseSupervisor(impl.BossConfig{})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != b.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), b.Config())
	}
	if restored.Current() != b.Current() {
		t.Fatalf("restored state = %+v, want %+v", restored.Current(), b.Current())
	}
	if restored.Stats() != b.Stats() {
		t.Fatalf("restored stats = %+v, want %+v", restored.Stats(), b.Stats())
	}
	state := mustAdvanceBoss(t, restored, 4)
	if state.Locked || state.Phase != 2 || state.HP != 600 || state.Skill != "cleave" {
		t.Fatalf("restored lock end state = %+v, want unlocked phase 2 at 600 health", state)
	}
}

func TestPhaseSkillsValidation(t *testing.T) {
	b := newBoss(t)
	if _, err := b.PhaseSkills(0); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("zero phase skills error = %v, want ErrInvalidRequest", err)
	}
	if _, err := b.PhaseSkills(4); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("unknown phase skills error = %v, want ErrInvalidRequest", err)
	}
	skills, err := b.PhaseSkills(1)
	if err != nil {
		t.Fatalf("PhaseSkills(1) failed: %v", err)
	}
	if len(skills) != 3 || skills[0] != "slash" || skills[2] != "sweep" {
		t.Fatalf("phase 1 skills = %v, want slash, slam, sweep", skills)
	}
	skills[0] = "tampered"
	again, err := b.PhaseSkills(1)
	if err != nil {
		t.Fatalf("second PhaseSkills(1) failed: %v", err)
	}
	if again[0] != "slash" {
		t.Fatalf("phase 1 skills after caller mutation = %v, want slash", again)
	}
}

func TestConcurrentDamageSettlesOnce(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.ApplyDamage(10, 1)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent damage error = %v, want nil", err)
		}
	}
	state := b.Current()
	if state.HP != 920 || state.Phase != 1 || state.Locked {
		t.Fatalf("state after concurrent damage = %+v, want 920 health at phase 1", state)
	}
	if stats := b.Stats(); stats.DamageSettled != 80 || stats.Migrations != 0 {
		t.Fatalf("stats = %+v, want 80 settled and no migration", stats)
	}
}

func TestAdvanceRequiresForwardFrame(t *testing.T) {
	b := newBoss(t)
	mustStart(t, b, 1000)
	if _, err := b.Advance(0); err != nil {
		t.Fatalf("same-frame advance failed: %v", err)
	}
	if _, err := b.Advance(5); err != nil {
		t.Fatalf("Advance(5) failed: %v", err)
	}
	if _, err := b.Advance(4); !errors.Is(err, impl.ErrFrameOrder) {
		t.Fatalf("backward advance error = %v, want ErrFrameOrder", err)
	}
	if state := b.Current(); state.Frame != 5 {
		t.Fatalf("frame after rejected advance = %d, want 5", state.Frame)
	}
}
