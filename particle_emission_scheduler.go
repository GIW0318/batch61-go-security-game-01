package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while configuring emitters, scheduling bursts, advancing
// frames and restoring snapshots.
var (
	ErrInvalidConfig   = errors.New("invalid emission config")
	ErrInvalidRequest  = errors.New("invalid emitter request")
	ErrInvalidRate     = errors.New("invalid emission rate")
	ErrEmitterExists   = errors.New("emitter already registered")
	ErrEmitterUnknown  = errors.New("emitter unknown")
	ErrInvalidBurst    = errors.New("invalid burst request")
	ErrParticleUnknown = errors.New("particle unknown")
	ErrBadSnapshot     = errors.New("malformed emission snapshot")
)

// EmissionRate is the integer per-frame emission rate of one emitter.
type EmissionRate struct {
	Numerator   int
	Denominator int
}

// EmitterSpec describes one registered emitter.
type EmitterSpec struct {
	ID   string
	Rate EmissionRate
}

// Particle is one generated particle in generation order.
type Particle struct {
	ID      uint64
	Emitter string
	Frame   uint64
}

// EmissionConfig carries the hard bound on live particles.
type EmissionConfig struct {
	MaxLive int
}

// EmissionStats reports frame, emitter and live counts plus cumulative totals.
type EmissionStats struct {
	Frame    uint64
	Emitters int
	Live     int
	Emitted  int
	Dropped  int
	Paused   int
}

// ParticleEmissionScheduler owns emitters, per-frame rate remainders, paused
// flags, pending bursts, live particles and cumulative generation counters.
type ParticleEmissionScheduler struct {
	cfg EmissionConfig
	mu  sync.Mutex
}

// NewParticleEmissionScheduler builds a scheduler with the given live bound.
func NewParticleEmissionScheduler(cfg EmissionConfig) *ParticleEmissionScheduler {
	return &ParticleEmissionScheduler{cfg: cfg}
}

// Config returns the live bound the scheduler was built with.
func (s *ParticleEmissionScheduler) Config() EmissionConfig {
	return s.cfg
}

// AddEmitter registers one emitter with its integer per-frame rate.
func (s *ParticleEmissionScheduler) AddEmitter(spec EmitterSpec) error {
	return errNotImplemented
}

// RemoveEmitter retires one emitter and clears its live particles.
func (s *ParticleEmissionScheduler) RemoveEmitter(id string) error {
	return errNotImplemented
}

// Pause stops one emitter from generating while keeping its rate remainder.
func (s *ParticleEmissionScheduler) Pause(id string) error {
	return errNotImplemented
}

// Resume lets one emitter generate again from its kept remainder.
func (s *ParticleEmissionScheduler) Resume(id string) error {
	return errNotImplemented
}

// ScheduleBurst plans one burst of count particles for a future frame.
func (s *ParticleEmissionScheduler) ScheduleBurst(id string, frame uint64, count int) error {
	return errNotImplemented
}

// AdvanceFrame moves to the next frame and returns the particles generated in
// that frame.
func (s *ParticleEmissionScheduler) AdvanceFrame() ([]Particle, error) {
	return nil, errNotImplemented
}

// LiveParticles returns the currently live particles ordered by ID.
func (s *ParticleEmissionScheduler) LiveParticles() []Particle {
	return nil
}

// Release drops one live particle and frees its share of the live bound.
func (s *ParticleEmissionScheduler) Release(particleID uint64) error {
	return errNotImplemented
}

// PendingNumerator returns the rate remainder kept for one emitter.
func (s *ParticleEmissionScheduler) PendingNumerator(id string) (int, error) {
	return 0, errNotImplemented
}

// Stats reports frame, emitter, live and cumulative generation counts.
func (s *ParticleEmissionScheduler) Stats() EmissionStats {
	return EmissionStats{}
}

// Snapshot exports frame, live particles, remainders, paused flags and
// pending bursts.
func (s *ParticleEmissionScheduler) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole scheduler state from a snapshot.
func (s *ParticleEmissionScheduler) Restore(data []byte) error {
	return errNotImplemented
}
