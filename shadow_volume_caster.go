package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while extracting silhouette edges and extruding volumes.
var (
	ErrInvalidRequest     = errors.New("invalid shadow request")
	ErrInvalidMesh        = errors.New("invalid shadow mesh")
	ErrInvalidTriangle    = errors.New("triangle index out of range")
	ErrDegenerateTriangle = errors.New("degenerate triangle")
	ErrInvalidDirection   = errors.New("invalid light direction")
	ErrLightExists        = errors.New("light already exists")
	ErrLightNotFound      = errors.New("light not found")
	ErrNoMesh             = errors.New("shadow mesh not set")
	ErrNotPrepared        = errors.New("silhouette not prepared")
	ErrFrameOutOfOrder    = errors.New("shadow frame id out of order")
	ErrBadSnapshot        = errors.New("malformed shadow snapshot")
)

// ShadowConfig carries the per-light vertex budget and the extrusion distance.
type ShadowConfig struct {
	MaxVerticesPerLight int
	ShadowDistance      float64
	Epsilon             float64
}

// Vec3 is one position in the caster workspace.
type Vec3 struct {
	X float64
	Y float64
	Z float64
}

// ShadowEdge is one silhouette edge with its endpoints ordered ascending.
type ShadowEdge struct {
	A int
	B int
}

// ShadowSilhouette is the extracted edge set of one light.
type ShadowSilhouette struct {
	LightID         string
	Edges           []ShadowEdge
	DegenerateEdges int
	MeshVersion     int
}

// ShadowVolumeState marks whether a built volume covers every silhouette edge.
type ShadowVolumeState string

const (
	VolumeBuilt      ShadowVolumeState = "built"
	VolumeIncomplete ShadowVolumeState = "incomplete"
)

// ShadowVolume is the extruded vertex buffer of one light.
type ShadowVolume struct {
	LightID          string
	Vertices         []Vec3
	Quads            int
	SilhouetteEdges  int
	TruncatedEdges   int
	DegenerateEdges  int
	Incomplete       bool
	Status           ShadowVolumeState
	Frame            uint64
	MeshVersion      int
	DirectionVersion uint64
}

// ShadowStats reports mesh, light and volume counters.
type ShadowStats struct {
	Lights            int
	Vertices          int
	Triangles         int
	SilhouetteEdges   int
	DegenerateEdges   int
	IncompleteVolumes int
	VolumeBuilds      int
}

// ShadowVolumeCaster owns the mesh, the light table, the silhouette sets and
// the extruded shadow volumes.
type ShadowVolumeCaster struct {
	cfg ShadowConfig
	mu  sync.Mutex
}

// NewShadowVolumeCaster builds a caster with the supplied budget.
func NewShadowVolumeCaster(cfg ShadowConfig) *ShadowVolumeCaster {
	return &ShadowVolumeCaster{cfg: cfg}
}

// Config returns the budget and distance the caster was built with.
func (c *ShadowVolumeCaster) Config() ShadowConfig {
	return c.cfg
}

// BeginFrame opens one logical frame; frame identifiers must increase.
func (c *ShadowVolumeCaster) BeginFrame(frameID uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}

// SetMesh replaces the indexed triangle mesh.
func (c *ShadowVolumeCaster) SetMesh(vertices []Vec3, triangles [][3]int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}

// AddLight registers one directional light.
func (c *ShadowVolumeCaster) AddLight(lightID string, dir Vec3) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}

// SetLightDirection rotates one light and invalidates its built volume.
func (c *ShadowVolumeCaster) SetLightDirection(lightID string, dir Vec3) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}

// RemoveLight unregisters one light and discards its silhouette and volume.
func (c *ShadowVolumeCaster) RemoveLight(lightID string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}

// Prepare extracts the silhouette edges of one light.
func (c *ShadowVolumeCaster) Prepare(lightID string) (ShadowSilhouette, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ShadowSilhouette{}, errNotImplemented
}

// Extrude builds the shadow volume from the prepared silhouette edges.
func (c *ShadowVolumeCaster) Extrude(lightID string) (ShadowVolume, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ShadowVolume{}, errNotImplemented
}

// BuildVolume prepares and extrudes in one call, reusing a complete volume when
// the mesh and light direction are unchanged.
func (c *ShadowVolumeCaster) BuildVolume(lightID string) (ShadowVolume, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ShadowVolume{}, errNotImplemented
}

// Volume returns the last built volume of one light.
func (c *ShadowVolumeCaster) Volume(lightID string) (ShadowVolume, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ShadowVolume{}, false
}

// InvalidateVolumes drops every silhouette set and built volume.
func (c *ShadowVolumeCaster) InvalidateVolumes() {
	c.mu.Lock()
	defer c.mu.Unlock()
}

// Stats reports mesh, light and volume counters.
func (c *ShadowVolumeCaster) Stats() ShadowStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return ShadowStats{}
}

// Snapshot exports mesh, lights, frame cursor, silhouettes and volumes.
func (c *ShadowVolumeCaster) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return nil, errNotImplemented
}

// Restore replaces mesh, lights, frame cursor, silhouettes and volumes.
func (c *ShadowVolumeCaster) Restore(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return errNotImplemented
}
