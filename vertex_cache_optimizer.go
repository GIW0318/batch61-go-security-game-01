package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while loading triangles, advancing the optimizer and
// restoring snapshots.
var (
	ErrInvalidConfig   = errors.New("invalid vertex cache config")
	ErrEmptyInput      = errors.New("empty triangle input")
	ErrInvalidTriangle = errors.New("invalid triangle")
	ErrAlreadyLoaded   = errors.New("triangles already loaded")
	ErrNotLoaded       = errors.New("triangles not loaded")
	ErrInvalidAdvance  = errors.New("invalid advance amount")
	ErrComplete        = errors.New("optimization complete")
	ErrBadSnapshot     = errors.New("malformed vertex cache snapshot")
)

// VertexCacheConfig carries the fixed depth of the post-transform vertex
// cache used while reordering triangles.
type VertexCacheConfig struct {
	CacheSize int
}

// Triangle is one indexed triangle in input order.
type Triangle struct {
	A int
	B int
	C int
}

// VertexCacheStats reports the progress of one optimizer.
type VertexCacheStats struct {
	Loaded    int
	Processed int
	Remaining int
	Hits      int
	Misses    int
	CacheSize int
	Complete  bool
}

// VertexCacheOptimizer owns the loaded triangle sequence, the fixed-depth
// vertex cache, the emitted output prefix and the accumulated hit counts.
type VertexCacheOptimizer struct {
	cfg       VertexCacheConfig
	loaded    bool
	triangles []Triangle
	pending   []Triangle
	output    []Triangle
	cache     []int // least to most recently used
	hits      int
	misses    int
	mu        sync.Mutex
}

// NewVertexCacheOptimizer builds an optimizer with the given cache depth.
func NewVertexCacheOptimizer(cfg VertexCacheConfig) *VertexCacheOptimizer {
	return &VertexCacheOptimizer{cfg: cfg}
}

// Config returns the cache depth the optimizer was built with.
func (o *VertexCacheOptimizer) Config() VertexCacheConfig {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.cfg
}

// LoadTriangles replaces the input with one read-only triangle sequence.
func (o *VertexCacheOptimizer) LoadTriangles(triangles []Triangle) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.cfg.CacheSize <= 0 {
		return ErrInvalidConfig
	}
	if o.loaded {
		return ErrAlreadyLoaded
	}
	if len(triangles) == 0 {
		return ErrEmptyInput
	}
	deduped := make([]Triangle, 0, len(triangles))
	seen := make(map[Triangle]struct{}, len(triangles))
	for _, tri := range triangles {
		if tri.A < 0 || tri.B < 0 || tri.C < 0 ||
			tri.A == tri.B || tri.B == tri.C || tri.A == tri.C {
			return ErrInvalidTriangle
		}
		if _, ok := seen[tri]; ok {
			continue
		}
		seen[tri] = struct{}{}
		deduped = append(deduped, tri)
	}
	o.triangles = deduped
	o.pending = append([]Triangle(nil), deduped...)
	o.output = nil
	o.cache = nil
	o.hits = 0
	o.misses = 0
	o.loaded = true
	return nil
}

// Advance selects up to limit triangles by cache hits and appends them to the
// output. Ties are broken by input order.
func (o *VertexCacheOptimizer) Advance(limit int) ([]Triangle, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.loaded {
		return nil, ErrNotLoaded
	}
	if limit <= 0 {
		return nil, ErrInvalidAdvance
	}
	if len(o.pending) == 0 {
		return nil, ErrComplete
	}
	if limit > len(o.pending) {
		limit = len(o.pending)
	}
	batch := make([]Triangle, 0, limit)
	for i := 0; i < limit; i++ {
		tri := o.pickNext()
		o.assemble(tri)
		o.output = append(o.output, tri)
		batch = append(batch, tri)
	}
	return batch, nil
}

// pickNext returns the pending triangle with the most cache hits, breaking
// ties by input order, and removes it from the pending set.
func (o *VertexCacheOptimizer) pickNext() Triangle {
	inCache := make(map[int]struct{}, len(o.cache))
	for _, v := range o.cache {
		inCache[v] = struct{}{}
	}
	best := -1
	bestHits := -1
	for i, tri := range o.pending {
		hits := 0
		for _, v := range [3]int{tri.A, tri.B, tri.C} {
			if _, ok := inCache[v]; ok {
				hits++
			}
		}
		if hits > bestHits {
			bestHits = hits
			best = i
		}
	}
	tri := o.pending[best]
	o.pending = append(o.pending[:best], o.pending[best+1:]...)
	return tri
}

// assemble visits the triangle vertices in order, moving hits to the most
// recently used slot and inserting misses, evicting the least recently used
// vertex when the cache exceeds its fixed depth.
func (o *VertexCacheOptimizer) assemble(tri Triangle) {
	for _, v := range [3]int{tri.A, tri.B, tri.C} {
		idx := -1
		for i, cv := range o.cache {
			if cv == v {
				idx = i
				break
			}
		}
		if idx >= 0 {
			o.hits++
			o.cache = append(o.cache[:idx], o.cache[idx+1:]...)
			o.cache = append(o.cache, v)
			continue
		}
		o.misses++
		o.cache = append(o.cache, v)
		if len(o.cache) > o.cfg.CacheSize {
			o.cache = o.cache[1:]
		}
	}
}

// Remaining reports how many input triangles are still unprocessed.
func (o *VertexCacheOptimizer) Remaining() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.pending)
}

// CacheContents returns the current cache from least to most recently used.
func (o *VertexCacheOptimizer) CacheContents() []int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]int(nil), o.cache...)
}

// Output returns the emitted triangle prefix.
func (o *VertexCacheOptimizer) Output() []Triangle {
	o.mu.Lock()
	defer o.mu.Unlock()
	return append([]Triangle(nil), o.output...)
}

// TotalHits reports the accumulated vertex hits over all processed triangles.
func (o *VertexCacheOptimizer) TotalHits() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.hits
}

// IsComplete reports whether every input triangle has been emitted.
func (o *VertexCacheOptimizer) IsComplete() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.loaded && len(o.pending) == 0
}

// Stats reports loaded, processed and remaining counts plus hit and miss
// totals.
func (o *VertexCacheOptimizer) Stats() VertexCacheStats {
	o.mu.Lock()
	defer o.mu.Unlock()
	processed := len(o.output)
	return VertexCacheStats{
		Loaded:    len(o.triangles),
		Processed: processed,
		Remaining: len(o.pending),
		Hits:      o.hits,
		Misses:    o.misses,
		CacheSize: o.cfg.CacheSize,
		Complete:  o.loaded && len(o.pending) == 0,
	}
}

// Reset clears loaded triangles, progress, output and cache contents.
func (o *VertexCacheOptimizer) Reset() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.loaded = false
	o.triangles = nil
	o.pending = nil
	o.output = nil
	o.cache = nil
	o.hits = 0
	o.misses = 0
	return nil
}

const snapshotMagic = "vertex-cache-optimizer/v1"

type snapshotData struct {
	Magic     string            `json:"magic"`
	Config    VertexCacheConfig `json:"config"`
	Triangles []Triangle        `json:"triangles"`
	Pending   []Triangle        `json:"pending"`
	Output    []Triangle        `json:"output"`
	Cache     []int             `json:"cache"`
	Hits      int               `json:"hits"`
	Misses    int               `json:"misses"`
}

// Snapshot exports loaded triangles, progress, output, cache order and hits.
func (o *VertexCacheOptimizer) Snapshot() ([]byte, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.loaded {
		return nil, ErrNotLoaded
	}
	data := snapshotData{
		Magic:     snapshotMagic,
		Config:    o.cfg,
		Triangles: append([]Triangle(nil), o.triangles...),
		Pending:   append([]Triangle(nil), o.pending...),
		Output:    append([]Triangle(nil), o.output...),
		Cache:     append([]int(nil), o.cache...),
		Hits:      o.hits,
		Misses:    o.misses,
	}
	return json.Marshal(data)
}

// Restore replaces the whole optimizer state from a snapshot.
func (o *VertexCacheOptimizer) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshotData
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic ||
		snap.Config.CacheSize <= 0 ||
		len(snap.Triangles) == 0 ||
		len(snap.Pending)+len(snap.Output) != len(snap.Triangles) ||
		len(snap.Cache) > snap.Config.CacheSize ||
		snap.Hits < 0 || snap.Misses < 0 {
		return ErrBadSnapshot
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	o.cfg = snap.Config
	o.loaded = true
	o.triangles = append([]Triangle(nil), snap.Triangles...)
	o.pending = append([]Triangle(nil), snap.Pending...)
	o.output = append([]Triangle(nil), snap.Output...)
	o.cache = append([]int(nil), snap.Cache...)
	o.hits = snap.Hits
	o.misses = snap.Misses
	return nil
}
