package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering targets and projectiles and while
// advancing frames.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrTargetExists     = errors.New("target already exists")
	ErrTargetNotFound   = errors.New("target not found")
	ErrTargetBudget     = errors.New("target budget exhausted")
	ErrProjectileExists = errors.New("projectile already exists")
	ErrProjectileBudget = errors.New("projectile budget exhausted")
	ErrBadSnapshot      = errors.New("malformed ballistic snapshot")
)

// BallisticConfig carries the per-frame step, penetration, projectile, target
// and range bounds.
type BallisticConfig struct {
	StepLength       float64
	MaxStepsPerFrame int
	MaxPenetrations  int
	MaxProjectiles   int
	MaxTargets       int
	MaxRange         float64
}

// Vec2 is a two-dimensional vector.
type Vec2 struct {
	X float64
	Y float64
}

// Target is one circular target.
type Target struct {
	TargetID string
	Center   Vec2
	Radius   float64
}

// ProjectileState is the lifecycle state of one projectile.
type ProjectileState int

const (
	ProjectileFlying ProjectileState = iota
	ProjectileLanded
	ProjectileExpired
	ProjectileSpent
)

// HitRecord is one target hit by one projectile.
type HitRecord struct {
	ProjectileID  string
	TargetID      string
	Frame         uint64
	EntryDistance float64
}

// Projectile describes one projectile and its hit records.
type Projectile struct {
	ProjectileID     string
	Position         Vec2
	Velocity         Vec2
	PenetrationsLeft int
	State            ProjectileState
	LaunchedFrame    uint64
	ExpireFrame      uint64
	Traveled         float64
	Hits             []HitRecord
}

// BallisticStats reports targets, projectiles and hit counts.
type BallisticStats struct {
	Targets int
	Active  int
	Landed  int
	Expired int
	Spent   int
	Hits    int
	Frames  uint64
}

// ProjectileBallisticSolver owns targets, projectiles and hit records.
type ProjectileBallisticSolver struct {
	cfg   BallisticConfig
	frame uint64
	mu    sync.Mutex
}

// NewProjectileBallisticSolver builds an empty solver with the given bounds.
func NewProjectileBallisticSolver(cfg BallisticConfig) *ProjectileBallisticSolver {
	return &ProjectileBallisticSolver{cfg: cfg}
}

// Config returns the bounds the solver was built with.
func (s *ProjectileBallisticSolver) Config() BallisticConfig {
	return s.cfg
}

// SetFrame moves the logical frame used for advancement and expiry.
func (s *ProjectileBallisticSolver) SetFrame(frame uint64) {}

// Frame returns the current logical frame.
func (s *ProjectileBallisticSolver) Frame() uint64 {
	return 0
}

// RegisterTarget adds one circular target.
func (s *ProjectileBallisticSolver) RegisterTarget(targetID string, center Vec2, radius float64) error {
	return errNotImplemented
}

// RemoveTarget removes one target.
func (s *ProjectileBallisticSolver) RemoveTarget(targetID string) error {
	return errNotImplemented
}

// Launch starts one projectile from the given origin and velocity.
func (s *ProjectileBallisticSolver) Launch(projectileID string, origin, velocity Vec2, penetrations int, ttlFrames int) (Projectile, error) {
	return Projectile{}, errNotImplemented
}

// AdvanceFrame advances every flying projectile by one logical frame.
func (s *ProjectileBallisticSolver) AdvanceFrame() ([]HitRecord, error) {
	return nil, errNotImplemented
}

// Inspect returns the current state of one projectile.
func (s *ProjectileBallisticSolver) Inspect(projectileID string) (Projectile, bool) {
	return Projectile{}, false
}

// Stats reports targets, projectiles and hit counts.
func (s *ProjectileBallisticSolver) Stats() BallisticStats {
	return BallisticStats{}
}

// Snapshot exports targets, projectiles, hit records and the frame.
func (s *ProjectileBallisticSolver) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole solver state from a snapshot.
func (s *ProjectileBallisticSolver) Restore(data []byte) error {
	return errNotImplemented
}
