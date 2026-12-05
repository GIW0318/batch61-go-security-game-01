package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring phases, settling damage and advancing the
// boss timeline.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrNotStarted     = errors.New("boss fight not started")
	ErrAlreadyStarted = errors.New("boss fight already started")
	ErrBossDefeated   = errors.New("boss already defeated")
	ErrFrameOrder     = errors.New("frame moved backwards")
	ErrBadSnapshot    = errors.New("malformed boss snapshot")
)

// BossConfig bounds the transition lock, skill rotation and enrage timing.
type BossConfig struct {
	EnrageFrame           int64
	LockFrames            int64
	MaxSkillEntries       int
	MaxMigrationsPerFrame int
}

// BossPhase is one health band with its own skill rotation.
type BossPhase struct {
	Index     int
	Threshold int
	Skills    []string
}

// BossState is the observable boss timeline at one logical frame.
type BossState struct {
	Frame       int64
	Phase       int
	HP          int
	MaxHP       int
	Locked      bool
	LockEnd     int64
	Defeated    bool
	Enraged     bool
	Skill       string
	SkillCursor int
}

// BossStats reports settled and discarded damage plus migration counters.
type BossStats struct {
	DamageSettled   int
	DamageDiscarded int
	Migrations      int
	LockFrames      int64
	OverflowDamage  int
	Defeated        bool
}

// BossPhaseSupervisor owns the phase table, health, transition lock, skill
// rotation and enrage timeline.
type BossPhaseSupervisor struct {
	cfg BossConfig
}

// NewBossPhaseSupervisor builds an empty supervisor with the given limits.
func NewBossPhaseSupervisor(cfg BossConfig) *BossPhaseSupervisor {
	return &BossPhaseSupervisor{cfg: cfg}
}

// Config returns the limits the supervisor was built with.
func (b *BossPhaseSupervisor) Config() BossConfig {
	return b.cfg
}

// SetPhases replaces the ordered phase table.
func (b *BossPhaseSupervisor) SetPhases(phases []BossPhase) error {
	return errNotImplemented
}

// Start begins one boss fight with the given maximum health.
func (b *BossPhaseSupervisor) Start(maxHP int) error {
	return errNotImplemented
}

// ApplyDamage settles one damage instance reported at one logical frame.
func (b *BossPhaseSupervisor) ApplyDamage(amount int, frame int64) (BossState, error) {
	return BossState{}, errNotImplemented
}

// Advance moves the logical frame and settles the transition lock and skill
// rotation.
func (b *BossPhaseSupervisor) Advance(frame int64) (BossState, error) {
	return BossState{}, errNotImplemented
}

// Current returns the boss state without advancing time.
func (b *BossPhaseSupervisor) Current() BossState {
	return BossState{}
}

// PhaseSkills returns a copy of the skill rotation of one phase.
func (b *BossPhaseSupervisor) PhaseSkills(phase int) ([]string, error) {
	return nil, errNotImplemented
}

// Stats reports damage, migration and lock counters.
func (b *BossPhaseSupervisor) Stats() BossStats {
	return BossStats{}
}

// Snapshot exports the phase table, boss state, pending overflow and stats.
func (b *BossPhaseSupervisor) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole supervisor state from a snapshot.
func (b *BossPhaseSupervisor) Restore(data []byte) error {
	return errNotImplemented
}
