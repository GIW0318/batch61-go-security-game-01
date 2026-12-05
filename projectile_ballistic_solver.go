package task

import (
	"encoding/json"
	"errors"
	"math"
	"sort"
	"sync"
)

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

type projectileState struct {
	projectile Projectile
	hitTargets map[string]struct{}
}

// ProjectileBallisticSolver owns targets, projectiles and hit records.
type ProjectileBallisticSolver struct {
	cfg         BallisticConfig
	frame       uint64
	targets     map[string]Target
	projectiles map[string]*projectileState
	mu          sync.Mutex
}

// NewProjectileBallisticSolver builds an empty solver with the given bounds.
func NewProjectileBallisticSolver(cfg BallisticConfig) *ProjectileBallisticSolver {
	return &ProjectileBallisticSolver{
		cfg:         cfg,
		targets:     make(map[string]Target),
		projectiles: make(map[string]*projectileState),
	}
}

// Config returns the bounds the solver was built with.
func (s *ProjectileBallisticSolver) Config() BallisticConfig {
	return s.cfg
}

// SetFrame moves the logical frame used for advancement and expiry.
func (s *ProjectileBallisticSolver) SetFrame(frame uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frame = frame
}

// Frame returns the current logical frame.
func (s *ProjectileBallisticSolver) Frame() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frame
}

func finiteVec(v Vec2) bool {
	return !math.IsNaN(v.X) && !math.IsNaN(v.Y) && !math.IsInf(v.X, 0) && !math.IsInf(v.Y, 0)
}

// RegisterTarget adds one circular target.
func (s *ProjectileBallisticSolver) RegisterTarget(targetID string, center Vec2, radius float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if targetID == "" || radius <= 0 || math.IsNaN(radius) || math.IsInf(radius, 0) || !finiteVec(center) {
		return ErrInvalidRequest
	}
	if _, ok := s.targets[targetID]; ok {
		return ErrTargetExists
	}
	if s.cfg.MaxTargets > 0 && len(s.targets) >= s.cfg.MaxTargets {
		return ErrTargetBudget
	}
	s.targets[targetID] = Target{TargetID: targetID, Center: center, Radius: radius}
	return nil
}

// RemoveTarget removes one target.
func (s *ProjectileBallisticSolver) RemoveTarget(targetID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.targets[targetID]; !ok {
		return ErrTargetNotFound
	}
	delete(s.targets, targetID)
	return nil
}

// Launch starts one projectile from the given origin and velocity.
func (s *ProjectileBallisticSolver) Launch(projectileID string, origin, velocity Vec2, penetrations int, ttlFrames int) (Projectile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	speed := math.Hypot(velocity.X, velocity.Y)
	if projectileID == "" || speed == 0 || math.IsNaN(speed) || math.IsInf(speed, 0) ||
		!finiteVec(origin) || penetrations <= 0 || ttlFrames <= 0 {
		return Projectile{}, ErrInvalidRequest
	}
	if s.cfg.MaxPenetrations > 0 && penetrations > s.cfg.MaxPenetrations {
		return Projectile{}, ErrInvalidRequest
	}
	if _, ok := s.projectiles[projectileID]; ok {
		return Projectile{}, ErrProjectileExists
	}
	if s.cfg.MaxProjectiles > 0 && len(s.projectiles) >= s.cfg.MaxProjectiles {
		return Projectile{}, ErrProjectileBudget
	}
	p := Projectile{
		ProjectileID:     projectileID,
		Position:         origin,
		Velocity:         velocity,
		PenetrationsLeft: penetrations,
		State:            ProjectileFlying,
		LaunchedFrame:    s.frame,
		ExpireFrame:      s.frame + uint64(ttlFrames),
	}
	s.projectiles[projectileID] = &projectileState{
		projectile: p,
		hitTargets: make(map[string]struct{}),
	}
	return p, nil
}

// segmentEntry returns the distance along the segment from a to b at which it
// first enters the circle, and whether it enters at all.
func segmentEntry(a, b Vec2, center Vec2, radius float64) (float64, bool) {
	dx := b.X - a.X
	dy := b.Y - a.Y
	fx := a.X - center.X
	fy := a.Y - center.Y
	c := fx*fx + fy*fy - radius*radius
	if c <= 0 {
		return 0, true
	}
	qa := dx*dx + dy*dy
	if qa == 0 {
		return 0, false
	}
	qb := 2 * (fx*dx + fy*dy)
	disc := qb*qb - 4*qa*c
	if disc < 0 {
		return 0, false
	}
	t := (-qb - math.Sqrt(disc)) / (2 * qa)
	if t < 0 || t > 1 {
		return 0, false
	}
	return t * math.Sqrt(qa), true
}

type pendingHit struct {
	targetID string
	entry    float64
}

// AdvanceFrame advances every flying projectile by one logical frame.
func (s *ProjectileBallisticSolver) AdvanceFrame() ([]HitRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frame++

	ids := make([]string, 0, len(s.projectiles))
	for id := range s.projectiles {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	targetIDs := make([]string, 0, len(s.targets))
	for id := range s.targets {
		targetIDs = append(targetIDs, id)
	}
	sort.Strings(targetIDs)

	var frameHits []HitRecord
	for _, id := range ids {
		st := s.projectiles[id]
		p := &st.projectile
		if p.State != ProjectileFlying {
			continue
		}
		if s.frame > p.ExpireFrame {
			p.State = ProjectileExpired
			continue
		}

		speed := math.Hypot(p.Velocity.X, p.Velocity.Y)
		if speed == 0 {
			continue
		}
		dir := Vec2{X: p.Velocity.X / speed, Y: p.Velocity.Y / speed}

		frameDist := speed
		if s.cfg.StepLength > 0 && s.cfg.MaxStepsPerFrame > 0 {
			if budget := s.cfg.StepLength * float64(s.cfg.MaxStepsPerFrame); frameDist > budget {
				frameDist = budget
			}
		}
		landing := false
		if s.cfg.MaxRange > 0 && p.Traveled+frameDist >= s.cfg.MaxRange {
			frameDist = s.cfg.MaxRange - p.Traveled
			landing = true
		}
		if frameDist < 0 {
			frameDist = 0
		}

		steps := 1
		if s.cfg.StepLength > 0 && frameDist > 0 {
			steps = int(math.Ceil(frameDist / s.cfg.StepLength))
			if s.cfg.MaxStepsPerFrame > 0 && steps > s.cfg.MaxStepsPerFrame {
				steps = s.cfg.MaxStepsPerFrame
			}
		}
		stepLen := frameDist / float64(steps)

		var hits []pendingHit
		spent := false
		base := 0.0
		for i := 0; i < steps; i++ {
			from := p.Position
			to := Vec2{X: from.X + dir.X*stepLen, Y: from.Y + dir.Y*stepLen}
			var segHits []pendingHit
			for _, tid := range targetIDs {
				if _, done := st.hitTargets[tid]; done {
					continue
				}
				tgt := s.targets[tid]
				if entry, ok := segmentEntry(from, to, tgt.Center, tgt.Radius); ok {
					segHits = append(segHits, pendingHit{targetID: tid, entry: base + entry})
				}
			}
			sort.SliceStable(segHits, func(i, j int) bool {
				if segHits[i].entry != segHits[j].entry {
					return segHits[i].entry < segHits[j].entry
				}
				return segHits[i].targetID < segHits[j].targetID
			})
			p.Position = to
			p.Traveled += stepLen
			base += stepLen
			for _, h := range segHits {
				if p.PenetrationsLeft <= 0 {
					spent = true
					break
				}
				p.PenetrationsLeft--
				st.hitTargets[h.targetID] = struct{}{}
				rec := HitRecord{
					ProjectileID:  p.ProjectileID,
					TargetID:      h.targetID,
					Frame:         s.frame,
					EntryDistance: h.entry,
				}
				p.Hits = append(p.Hits, rec)
				hits = append(hits, h)
				if p.PenetrationsLeft == 0 {
					spent = true
					break
				}
			}
			if spent {
				break
			}
		}

		for _, h := range hits {
			frameHits = append(frameHits, HitRecord{
				ProjectileID:  p.ProjectileID,
				TargetID:      h.targetID,
				Frame:         s.frame,
				EntryDistance: h.entry,
			})
		}

		switch {
		case spent:
			p.State = ProjectileSpent
		case landing && p.Traveled >= s.cfg.MaxRange:
			p.State = ProjectileLanded
		}
	}
	return frameHits, nil
}

// Inspect returns the current state of one projectile.
func (s *ProjectileBallisticSolver) Inspect(projectileID string) (Projectile, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.projectiles[projectileID]
	if !ok {
		return Projectile{}, false
	}
	p := st.projectile
	if p.Hits != nil {
		p.Hits = append([]HitRecord(nil), p.Hits...)
	}
	return p, true
}

// Stats reports targets, projectiles and hit counts.
func (s *ProjectileBallisticSolver) Stats() BallisticStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	stats := BallisticStats{Targets: len(s.targets), Frames: s.frame}
	for _, st := range s.projectiles {
		switch st.projectile.State {
		case ProjectileFlying:
			stats.Active++
		case ProjectileLanded:
			stats.Landed++
		case ProjectileExpired:
			stats.Expired++
		case ProjectileSpent:
			stats.Spent++
		}
		stats.Hits += len(st.projectile.Hits)
	}
	return stats
}

const snapshotKind = "projectile-ballistic-solver"

type snapshotPayload struct {
	Kind        string          `json:"kind"`
	Config      BallisticConfig `json:"config"`
	Frame       uint64          `json:"frame"`
	Targets     []Target        `json:"targets"`
	Projectiles []Projectile    `json:"projectiles"`
}

// Snapshot exports targets, projectiles, hit records and the frame.
func (s *ProjectileBallisticSolver) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	payload := snapshotPayload{
		Kind:   snapshotKind,
		Config: s.cfg,
		Frame:  s.frame,
	}
	targetIDs := make([]string, 0, len(s.targets))
	for id := range s.targets {
		targetIDs = append(targetIDs, id)
	}
	sort.Strings(targetIDs)
	for _, id := range targetIDs {
		payload.Targets = append(payload.Targets, s.targets[id])
	}
	projectileIDs := make([]string, 0, len(s.projectiles))
	for id := range s.projectiles {
		projectileIDs = append(projectileIDs, id)
	}
	sort.Strings(projectileIDs)
	for _, id := range projectileIDs {
		p := s.projectiles[id].projectile
		if p.Hits != nil {
			p.Hits = append([]HitRecord(nil), p.Hits...)
		}
		payload.Projectiles = append(payload.Projectiles, p)
	}
	return json.Marshal(payload)
}

// Restore replaces the whole solver state from a snapshot.
func (s *ProjectileBallisticSolver) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Kind != snapshotKind {
		return ErrBadSnapshot
	}
	targets := make(map[string]Target, len(payload.Targets))
	for _, t := range payload.Targets {
		targets[t.TargetID] = t
	}
	projectiles := make(map[string]*projectileState, len(payload.Projectiles))
	for _, p := range payload.Projectiles {
		st := &projectileState{
			projectile: p,
			hitTargets: make(map[string]struct{}, len(p.Hits)),
		}
		for _, h := range p.Hits {
			st.hitTargets[h.TargetID] = struct{}{}
		}
		projectiles[p.ProjectileID] = st
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = payload.Config
	s.frame = payload.Frame
	s.targets = targets
	s.projectiles = projectiles
	return nil
}
