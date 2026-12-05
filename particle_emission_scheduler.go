package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
)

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

// burstRequest is one scheduled burst awaiting its target frame. The slice
// order per emitter is the application (arrival) order.
type burstRequest struct {
	frame uint64
	count int
}

// emitterState holds the mutable adjudication state of one emitter.
type emitterState struct {
	id         string
	rate       EmissionRate
	pendingNum int
	paused     bool
	bursts     []*burstRequest
}

const (
	snapshotMagic   = "gsb/batch61-go-game-render-03/particle-emission-scheduler"
	snapshotVersion = 1
)

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Magic    string        `json:"magic"`
	Version  int           `json:"version"`
	Frame    uint64        `json:"frame"`
	NextID   uint64        `json:"next_id"`
	MaxLive  int           `json:"max_live"`
	Emitted  int           `json:"emitted"`
	Dropped  int           `json:"dropped"`
	Emitters []emitterSnap `json:"emitters"`
	Live     []Particle    `json:"live"`
}

type emitterSnap struct {
	ID        string      `json:"id"`
	Numerator int         `json:"numerator"`
	Denom     int         `json:"denominator"`
	Pending   int         `json:"pending"`
	Paused    bool        `json:"paused"`
	Bursts    []burstSnap `json:"bursts"`
}

type burstSnap struct {
	Frame uint64 `json:"frame"`
	Count int    `json:"count"`
}

// ParticleEmissionScheduler owns emitters, per-frame rate remainders, paused
// flags, pending bursts, live particles and cumulative generation counters.
//
// Every public method serializes on mu. AdvanceFrame commits a whole frame
// (generation, drop accounting, carry, burst consumption and frame number)
// under that lock, so concurrent readers never observe a half frame.
type ParticleEmissionScheduler struct {
	cfg      EmissionConfig
	mu       sync.Mutex
	frame    uint64
	nextID   uint64
	emitters map[string]*emitterState
	live     map[uint64]Particle
	emitted  int
	dropped  int
}

// NewParticleEmissionScheduler builds a scheduler with the given live bound.
func NewParticleEmissionScheduler(cfg EmissionConfig) *ParticleEmissionScheduler {
	return &ParticleEmissionScheduler{
		cfg:      cfg,
		nextID:   1,
		emitters: make(map[string]*emitterState),
		live:     make(map[uint64]Particle),
	}
}

// Config returns the live bound the scheduler was built with.
func (s *ParticleEmissionScheduler) Config() EmissionConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// AddEmitter registers one emitter with its integer per-frame rate.
func (s *ParticleEmissionScheduler) AddEmitter(spec EmitterSpec) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if spec.ID == "" {
		return ErrInvalidRequest
	}
	if spec.Rate.Numerator < 0 || spec.Rate.Denominator <= 0 {
		return ErrInvalidRate
	}
	if s.cfg.MaxLive <= 0 {
		return ErrInvalidConfig
	}
	if _, exists := s.emitters[spec.ID]; exists {
		return ErrEmitterExists
	}
	s.emitters[spec.ID] = &emitterState{
		id:         spec.ID,
		rate:       spec.Rate,
		pendingNum: 0,
		bursts:     make([]*burstRequest, 0),
	}
	return nil
}

// RemoveEmitter retires one emitter and clears its live particles, freeing
// their share of the live bound.
func (s *ParticleEmissionScheduler) RemoveEmitter(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.emitters[id]; !ok {
		return ErrEmitterUnknown
	}
	for particleID, particle := range s.live {
		if particle.Emitter == id {
			delete(s.live, particleID)
		}
	}
	delete(s.emitters, id)
	return nil
}

// Pause stops one emitter from generating while keeping its rate remainder
// and its pending bursts. Repeated pauses are successful no-ops.
func (s *ParticleEmissionScheduler) Pause(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	emitter, ok := s.emitters[id]
	if !ok {
		return ErrEmitterUnknown
	}
	emitter.paused = true
	return nil
}

// Resume lets one emitter generate again from its kept remainder. Repeated
// resumes are successful no-ops.
func (s *ParticleEmissionScheduler) Resume(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	emitter, ok := s.emitters[id]
	if !ok {
		return ErrEmitterUnknown
	}
	emitter.paused = false
	return nil
}

// ScheduleBurst plans one burst of count particles for a future frame.
func (s *ParticleEmissionScheduler) ScheduleBurst(id string, frame uint64, count int) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	emitter, ok := s.emitters[id]
	if !ok {
		return ErrEmitterUnknown
	}
	if frame <= s.frame || count <= 0 {
		return ErrInvalidBurst
	}
	emitter.bursts = append(emitter.bursts, &burstRequest{frame: frame, count: count})
	return nil
}

// AdvanceFrame moves to the next frame and returns the particles generated in
// that frame. Emitters are processed by ascending ID; within an emitter the
// rate batch precedes due bursts and bursts follow arrival order.
func (s *ParticleEmissionScheduler) AdvanceFrame() ([]Particle, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.frame++
	frame := s.frame

	ids := make([]string, 0, len(s.emitters))
	for id := range s.emitters {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	generated := make([]Particle, 0)

	for _, id := range ids {
		emitter := s.emitters[id]

		if !emitter.paused {
			// Carry the fractional remainder: floor((carry + numerator) /
			// denominator) particles settle this frame; the modulo remainder
			// carries into the next frame.
			total := emitter.pendingNum + emitter.rate.Numerator
			want := total / emitter.rate.Denominator
			emitter.pendingNum = total % emitter.rate.Denominator
			s.adjudicateRequest(id, frame, want, &generated)
		}

		keptBursts := make([]*burstRequest, 0, len(emitter.bursts))
		for _, burst := range emitter.bursts {
			if burst.frame != frame {
				keptBursts = append(keptBursts, burst)
				continue
			}
			// A burst maturing while the emitter is paused is voided: it
			// does not emit and is never replayed after resume.
			if !emitter.paused {
				s.adjudicateRequest(id, frame, burst.count, &generated)
			}
		}
		emitter.bursts = keptBursts
	}

	return generated, nil
}

// adjudicateRequest grants up to want particles for one ordered request,
// enforcing the global hard live bound. Every granted particle receives the
// next sequential ID; the unfulfilled deficit is recorded as dropped and the
// particles already granted earlier in the frame are never rolled back.
func (s *ParticleEmissionScheduler) adjudicateRequest(emitterID string, frame uint64, want int, generated *[]Particle) {
	if want <= 0 {
		return
	}
	slots := s.cfg.MaxLive - len(s.live)
	take := want
	if take > slots {
		take = slots
	}
	if take < 0 {
		take = 0
	}

	for i := 0; i < take; i++ {
		particle := Particle{ID: s.nextID, Emitter: emitterID, Frame: frame}
		s.nextID++
		s.live[particle.ID] = particle
		*generated = append(*generated, particle)
		s.emitted++
	}
	if deficit := want - take; deficit > 0 {
		s.dropped += deficit
	}
}

// LiveParticles returns the currently live particles ordered by ID.
func (s *ParticleEmissionScheduler) LiveParticles() []Particle {
	s.mu.Lock()
	defer s.mu.Unlock()

	live := make([]Particle, 0, len(s.live))
	for _, particle := range s.live {
		live = append(live, particle)
	}
	sort.Slice(live, func(i, j int) bool { return live[i].ID < live[j].ID })
	return live
}

// Release drops one live particle and frees its share of the live bound.
func (s *ParticleEmissionScheduler) Release(particleID uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.live[particleID]; !ok {
		return ErrParticleUnknown
	}
	delete(s.live, particleID)
	return nil
}

// PendingNumerator returns the rate remainder kept for one emitter.
func (s *ParticleEmissionScheduler) PendingNumerator(id string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	emitter, ok := s.emitters[id]
	if !ok {
		return 0, ErrEmitterUnknown
	}
	return emitter.pendingNum, nil
}

// Stats reports frame, emitter, live and cumulative generation counts.
func (s *ParticleEmissionScheduler) Stats() EmissionStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	paused := 0
	for _, emitter := range s.emitters {
		if emitter.paused {
			paused++
		}
	}
	return EmissionStats{
		Frame:    s.frame,
		Emitters: len(s.emitters),
		Live:     len(s.live),
		Emitted:  s.emitted,
		Dropped:  s.dropped,
		Paused:   paused,
	}
}

// Snapshot exports frame, live particles, cumulative counters, remainders,
// paused flags and undelivered bursts as a versioned payload.
func (s *ParticleEmissionScheduler) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Frame:    s.frame,
		NextID:   s.nextID,
		MaxLive:  s.cfg.MaxLive,
		Emitted:  s.emitted,
		Dropped:  s.dropped,
		Emitters: make([]emitterSnap, 0, len(s.emitters)),
		Live:     make([]Particle, 0, len(s.live)),
	}

	ids := make([]string, 0, len(s.emitters))
	for id := range s.emitters {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		emitter := s.emitters[id]
		emitterSnap := emitterSnap{
			ID:        emitter.id,
			Numerator: emitter.rate.Numerator,
			Denom:     emitter.rate.Denominator,
			Pending:   emitter.pendingNum,
			Paused:    emitter.paused,
			Bursts:    make([]burstSnap, 0, len(emitter.bursts)),
		}
		for _, burst := range emitter.bursts {
			emitterSnap.Bursts = append(emitterSnap.Bursts, burstSnap{
				Frame: burst.frame,
				Count: burst.count,
			})
		}
		envelope.Emitters = append(envelope.Emitters, emitterSnap)
	}

	for _, particle := range s.live {
		envelope.Live = append(envelope.Live, particle)
	}
	sort.Slice(envelope.Live, func(i, j int) bool { return envelope.Live[i].ID < envelope.Live[j].ID })

	data, err := json.Marshal(envelope)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole scheduler state from a snapshot. Malformed or
// unrecognizable payloads return ErrBadSnapshot and leave the current state
// untouched.
func (s *ParticleEmissionScheduler) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	emitters := make(map[string]*emitterState, len(envelope.Emitters))
	for _, snapEmitter := range envelope.Emitters {
		if snapEmitter.ID == "" || snapEmitter.Numerator < 0 || snapEmitter.Denom <= 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := emitters[snapEmitter.ID]; duplicate {
			return ErrBadSnapshot
		}
		emitter := &emitterState{
			id:         snapEmitter.ID,
			rate:       EmissionRate{Numerator: snapEmitter.Numerator, Denominator: snapEmitter.Denom},
			pendingNum: snapEmitter.Pending,
			paused:     snapEmitter.Paused,
			bursts:     make([]*burstRequest, 0, len(snapEmitter.Bursts)),
		}
		for _, snapBurst := range snapEmitter.Bursts {
			emitter.bursts = append(emitter.bursts, &burstRequest{
				frame: snapBurst.Frame,
				count: snapBurst.Count,
			})
		}
		emitters[snapEmitter.ID] = emitter
	}

	live := make(map[uint64]Particle, len(envelope.Live))
	for _, particle := range envelope.Live {
		if _, duplicate := live[particle.ID]; duplicate {
			return ErrBadSnapshot
		}
		live[particle.ID] = particle
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = EmissionConfig{MaxLive: envelope.MaxLive}
	s.frame = envelope.Frame
	s.nextID = envelope.NextID
	s.emitters = emitters
	s.live = live
	s.emitted = envelope.Emitted
	s.dropped = envelope.Dropped
	return nil
}
