package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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
	cfg VertexCacheConfig
	mu  sync.Mutex
}

// NewVertexCacheOptimizer builds an optimizer with the given cache depth.
func NewVertexCacheOptimizer(cfg VertexCacheConfig) *VertexCacheOptimizer {
	return &VertexCacheOptimizer{cfg: cfg}
}

// Config returns the cache depth the optimizer was built with.
func (o *VertexCacheOptimizer) Config() VertexCacheConfig {
	return o.cfg
}

// LoadTriangles replaces the input with one read-only triangle sequence.
func (o *VertexCacheOptimizer) LoadTriangles(triangles []Triangle) error {
	return errNotImplemented
}

// Advance selects up to limit triangles by cache hits and appends them to the
// output. Ties are broken by input order.
func (o *VertexCacheOptimizer) Advance(limit int) ([]Triangle, error) {
	return nil, errNotImplemented
}

// Remaining reports how many input triangles are still unprocessed.
func (o *VertexCacheOptimizer) Remaining() int {
	return 0
}

// CacheContents returns the current cache from least to most recently used.
func (o *VertexCacheOptimizer) CacheContents() []int {
	return nil
}

// Output returns the emitted triangle prefix.
func (o *VertexCacheOptimizer) Output() []Triangle {
	return nil
}

// TotalHits reports the accumulated vertex hits over all processed triangles.
func (o *VertexCacheOptimizer) TotalHits() int {
	return 0
}

// IsComplete reports whether every input triangle has been emitted.
func (o *VertexCacheOptimizer) IsComplete() bool {
	return false
}

// Stats reports loaded, processed and remaining counts plus hit and miss
// totals.
func (o *VertexCacheOptimizer) Stats() VertexCacheStats {
	return VertexCacheStats{}
}

// Reset clears loaded triangles, progress, output and cache contents.
func (o *VertexCacheOptimizer) Reset() error {
	return errNotImplemented
}

// Snapshot exports loaded triangles, progress, output, cache order and hits.
func (o *VertexCacheOptimizer) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole optimizer state from a snapshot.
func (o *VertexCacheOptimizer) Restore(data []byte) error {
	return errNotImplemented
}
