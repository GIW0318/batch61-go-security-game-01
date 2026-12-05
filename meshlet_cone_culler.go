package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering meshlets, setting the camera, advancing
// frames, evaluating and restoring snapshots.
var (
	ErrInvalidMeshlet = errors.New("invalid meshlet")
	ErrMeshletExists  = errors.New("meshlet already registered")
	ErrMeshletUnknown = errors.New("meshlet unknown")
	ErrFrameOrder     = errors.New("frame order violated")
	ErrInvalidCamera  = errors.New("invalid camera")
	ErrCameraMissing  = errors.New("camera missing")
	ErrFrameSealed    = errors.New("frame already evaluated")
	ErrBadSnapshot    = errors.New("malformed culler snapshot")
)

// Vec3i is one integer 3D vector.
type Vec3i struct {
	X int64
	Y int64
	Z int64
}

// Plane is one frustum plane: inside when dot(Normal, point)+Offset >= 0.
type Plane struct {
	Normal Vec3i
	Offset int64
}

// Sphere is one meshlet bounding sphere with an integer radius.
type Sphere struct {
	Center Vec3i
	Radius int64
}

// NormalCone is one meshlet normal cone. CosPermille is the cosine of the half
// angle scaled by 1000.
type NormalCone struct {
	Axis        Vec3i
	CosPermille int64
}

// MeshletSpec describes one render meshlet.
type MeshletSpec struct {
	ID       string
	Priority int
	Sphere   Sphere
	Cone     NormalCone
}

// CullConfig carries the number of meshlets that may be visible in one frame.
// A non-positive value means no limit.
type CullConfig struct {
	VisibleQuota int
}

// CullStatus is the per-frame status of one meshlet.
type CullStatus string

const (
	CullUndetermined CullStatus = "undetermined"
	CullVisible      CullStatus = "visible"
	CullHidden       CullStatus = "hidden"
	CullOverQuota    CullStatus = "overquota"
)

// CullResult is the committed result of one frame.
type CullResult struct {
	Frame     uint64
	Visible   []string
	Hidden    []string
	OverQuota []string
}

// CullerStats reports meshlet counts and the last evaluated frame.
type CullerStats struct {
	Meshlets  int
	Visible   int
	Hidden    int
	OverQuota int
	Frame     uint64
}

// MeshletConeCuller owns meshlet definitions, the camera, the current frame
// and the last evaluated visibility result.
type MeshletConeCuller struct {
	cfg CullConfig
	mu  sync.Mutex
}

// NewMeshletConeCuller builds an empty culler with the given visible quota.
func NewMeshletConeCuller(cfg CullConfig) *MeshletConeCuller {
	return &MeshletConeCuller{cfg: cfg}
}

// Config returns the visible quota the culler was built with.
func (c *MeshletConeCuller) Config() CullConfig {
	return c.cfg
}

// AddMeshlet registers one meshlet definition.
func (c *MeshletConeCuller) AddMeshlet(spec MeshletSpec) error {
	return errNotImplemented
}

// RemoveMeshlet removes one meshlet definition.
func (c *MeshletConeCuller) RemoveMeshlet(id string) error {
	return errNotImplemented
}

// SetCamera installs the eye position and the frustum planes used by the next
// evaluation.
func (c *MeshletConeCuller) SetCamera(eye Vec3i, planes []Plane) error {
	return errNotImplemented
}

// SetFrame advances the frame number. Frames must strictly increase.
func (c *MeshletConeCuller) SetFrame(frame uint64) error {
	return errNotImplemented
}

// Evaluate runs the cone and frustum tests once for the current frame and
// commits the visible quota result.
func (c *MeshletConeCuller) Evaluate() (CullResult, error) {
	return CullResult{}, errNotImplemented
}

// Result returns the last committed result.
func (c *MeshletConeCuller) Result() (CullResult, bool) {
	return CullResult{}, false
}

// StatusOf returns the current status of one meshlet.
func (c *MeshletConeCuller) StatusOf(id string) (CullStatus, bool) {
	return CullUndetermined, false
}

// VisibleIDs returns the visible meshlet identifiers of the last result.
func (c *MeshletConeCuller) VisibleIDs() []string {
	return nil
}

// Stats reports registered, visible, hidden and over-quota counts.
func (c *MeshletConeCuller) Stats() CullerStats {
	return CullerStats{}
}

// Snapshot exports meshlets, camera, frame and the last evaluated result.
func (c *MeshletConeCuller) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole culler state from a snapshot.
func (c *MeshletConeCuller) Restore(data []byte) error {
	return errNotImplemented
}
