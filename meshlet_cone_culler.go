package task

import (
	"encoding/json"
	"errors"
	"math/big"
	"sort"
	"sync"
)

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

const (
	snapshotFormat  = "gsb-meshlet-cone-culler"
	snapshotVersion = 1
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

type cameraState struct {
	eye    Vec3i
	planes []Plane
}

type cameraSnapshot struct {
	Eye    Vec3i   `json:"eye"`
	Planes []Plane `json:"planes"`
}

type cullerSnapshot struct {
	Format    string          `json:"format"`
	Version   int             `json:"version"`
	Config    CullConfig      `json:"config"`
	Meshlets  []MeshletSpec   `json:"meshlets"`
	Camera    *cameraSnapshot `json:"camera,omitempty"`
	Frame     uint64          `json:"frame"`
	Evaluated bool            `json:"evaluated"`
	HasResult bool            `json:"hasResult"`
	Result    CullResult      `json:"result"`
}

// MeshletConeCuller owns meshlet definitions, the camera, the current frame
// and the last evaluated visibility result.
type MeshletConeCuller struct {
	cfg       CullConfig
	mu        sync.RWMutex
	meshlets  map[string]MeshletSpec
	camera    *cameraState
	frame     uint64
	evaluated bool
	hasResult bool
	result    CullResult
	statuses  map[string]CullStatus
}

// NewMeshletConeCuller builds an empty culler with the given visible quota.
func NewMeshletConeCuller(cfg CullConfig) *MeshletConeCuller {
	return &MeshletConeCuller{
		cfg:      cfg,
		meshlets: make(map[string]MeshletSpec),
	}
}

// Config returns the visible quota the culler was built with.
func (c *MeshletConeCuller) Config() CullConfig {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// AddMeshlet registers one meshlet definition.
func (c *MeshletConeCuller) AddMeshlet(spec MeshletSpec) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.evaluated {
		return ErrFrameSealed
	}
	if err := validateMeshlet(spec); err != nil {
		return err
	}
	if c.meshlets == nil {
		c.meshlets = make(map[string]MeshletSpec)
	}
	if _, exists := c.meshlets[spec.ID]; exists {
		return ErrMeshletExists
	}
	c.meshlets[spec.ID] = spec
	return nil
}

// RemoveMeshlet removes one meshlet definition.
func (c *MeshletConeCuller) RemoveMeshlet(id string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.evaluated {
		return ErrFrameSealed
	}
	if _, exists := c.meshlets[id]; !exists {
		return ErrMeshletUnknown
	}
	delete(c.meshlets, id)
	return nil
}

// SetCamera installs the eye position and the frustum planes used by the next
// evaluation.
func (c *MeshletConeCuller) SetCamera(eye Vec3i, planes []Plane) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.evaluated {
		return ErrFrameSealed
	}
	if err := validateCamera(planes); err != nil {
		return err
	}
	c.camera = &cameraState{
		eye:    eye,
		planes: append([]Plane(nil), planes...),
	}
	return nil
}

// SetFrame advances the frame number. Frames must strictly increase.
func (c *MeshletConeCuller) SetFrame(frame uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if frame <= c.frame {
		return ErrFrameOrder
	}
	c.frame = frame
	c.evaluated = false
	c.statuses = nil
	return nil
}

// Evaluate runs the cone and frustum tests once for the current frame and
// commits the visible quota result.
func (c *MeshletConeCuller) Evaluate() (CullResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.camera == nil {
		return CullResult{}, ErrCameraMissing
	}
	if c.evaluated {
		return cloneResult(c.result), nil
	}

	passed := make([]MeshletSpec, 0, len(c.meshlets))
	hidden := make([]string, 0, len(c.meshlets))
	for _, spec := range c.meshlets {
		if !coneAllowsView(spec, c.camera.eye) {
			hidden = append(hidden, spec.ID)
			continue
		}
		if !sphereInsideFrustum(spec.Sphere, c.camera.planes) {
			hidden = append(hidden, spec.ID)
			continue
		}
		passed = append(passed, spec)
	}

	sort.Slice(passed, func(i, j int) bool {
		if passed[i].Priority != passed[j].Priority {
			return passed[i].Priority > passed[j].Priority
		}
		return passed[i].ID < passed[j].ID
	})
	sort.Strings(hidden)

	visibleCount := len(passed)
	if c.cfg.VisibleQuota > 0 && visibleCount > c.cfg.VisibleQuota {
		visibleCount = c.cfg.VisibleQuota
	}

	visible := make([]string, 0, visibleCount)
	overQuota := make([]string, 0, len(passed)-visibleCount)
	for i, spec := range passed {
		if i < visibleCount {
			visible = append(visible, spec.ID)
		} else {
			overQuota = append(overQuota, spec.ID)
		}
	}

	c.result = CullResult{
		Frame:     c.frame,
		Visible:   visible,
		Hidden:    hidden,
		OverQuota: overQuota,
	}
	c.statuses = make(map[string]CullStatus, len(c.meshlets))
	recordStatuses(c.statuses, c.result)
	c.evaluated = true
	c.hasResult = true
	return cloneResult(c.result), nil
}

// Result returns the last committed result.
func (c *MeshletConeCuller) Result() (CullResult, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasResult {
		return CullResult{}, false
	}
	return cloneResult(c.result), true
}

// StatusOf returns the current status of one meshlet.
func (c *MeshletConeCuller) StatusOf(id string) (CullStatus, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if _, exists := c.meshlets[id]; !exists {
		return CullUndetermined, false
	}
	if !c.evaluated {
		return CullUndetermined, true
	}
	status, ok := c.statuses[id]
	if !ok {
		return CullUndetermined, true
	}
	return status, true
}

// VisibleIDs returns the visible meshlet identifiers of the last result.
func (c *MeshletConeCuller) VisibleIDs() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.hasResult {
		return nil
	}
	return cloneStrings(c.result.Visible)
}

// Stats reports registered, visible, hidden and over-quota counts.
func (c *MeshletConeCuller) Stats() CullerStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	stats := CullerStats{
		Meshlets: len(c.meshlets),
		Frame:    c.frame,
	}
	if c.evaluated {
		stats.Visible = len(c.result.Visible)
		stats.Hidden = len(c.result.Hidden)
		stats.OverQuota = len(c.result.OverQuota)
	}
	return stats
}

// Snapshot exports meshlets, camera, frame and the last evaluated result.
func (c *MeshletConeCuller) Snapshot() ([]byte, error) {
	c.mu.RLock()
	defer c.mu.RUnlock()

	ids := make([]string, 0, len(c.meshlets))
	for id := range c.meshlets {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	snap := cullerSnapshot{
		Format:    snapshotFormat,
		Version:   snapshotVersion,
		Config:    c.cfg,
		Meshlets:  make([]MeshletSpec, 0, len(ids)),
		Frame:     c.frame,
		Evaluated: c.evaluated,
		HasResult: c.hasResult,
		Result:    cloneResult(c.result),
	}
	for _, id := range ids {
		snap.Meshlets = append(snap.Meshlets, c.meshlets[id])
	}
	if c.camera != nil {
		snap.Camera = &cameraSnapshot{
			Eye:    c.camera.eye,
			Planes: append([]Plane(nil), c.camera.planes...),
		}
	}
	return json.Marshal(snap)
}

// Restore replaces the whole culler state from a snapshot.
func (c *MeshletConeCuller) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snap cullerSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Format != snapshotFormat || snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	meshlets := make(map[string]MeshletSpec, len(snap.Meshlets))
	for _, spec := range snap.Meshlets {
		if err := validateMeshlet(spec); err != nil {
			return ErrBadSnapshot
		}
		if _, exists := meshlets[spec.ID]; exists {
			return ErrBadSnapshot
		}
		meshlets[spec.ID] = spec
	}

	var camera *cameraState
	if snap.Camera != nil {
		if err := validateCamera(snap.Camera.Planes); err != nil {
			return ErrBadSnapshot
		}
		camera = &cameraState{
			eye:    snap.Camera.Eye,
			planes: append([]Plane(nil), snap.Camera.Planes...),
		}
	}

	var statuses map[string]CullStatus
	if snap.Evaluated {
		if camera == nil || !snap.HasResult || snap.Result.Frame != snap.Frame {
			return ErrBadSnapshot
		}
		if err := validateCommittedResult(snap.Result, meshlets, snap.Config.VisibleQuota); err != nil {
			return ErrBadSnapshot
		}
		statuses = make(map[string]CullStatus, len(meshlets))
		recordStatuses(statuses, snap.Result)
	} else if snap.HasResult {
		if snap.Result.Frame >= snap.Frame {
			return ErrBadSnapshot
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = snap.Config
	c.meshlets = meshlets
	c.camera = camera
	c.frame = snap.Frame
	c.evaluated = snap.Evaluated
	c.hasResult = snap.HasResult
	c.result = cloneResult(snap.Result)
	c.statuses = statuses
	return nil
}

func validateMeshlet(spec MeshletSpec) error {
	if spec.ID == "" {
		return ErrInvalidMeshlet
	}
	if spec.Sphere.Radius < 0 {
		return ErrInvalidMeshlet
	}
	if vecIsZero(spec.Cone.Axis) {
		return ErrInvalidMeshlet
	}
	if spec.Cone.CosPermille < 0 || spec.Cone.CosPermille > 1000 {
		return ErrInvalidMeshlet
	}
	return nil
}

func validateCamera(planes []Plane) error {
	if len(planes) == 0 {
		return ErrInvalidCamera
	}
	for _, plane := range planes {
		if vecIsZero(plane.Normal) {
			return ErrInvalidCamera
		}
	}
	return nil
}

func validateCommittedResult(result CullResult, meshlets map[string]MeshletSpec, quota int) error {
	seen := make(map[string]struct{}, len(meshlets))
	for _, id := range result.Visible {
		if _, exists := meshlets[id]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := seen[id]; exists {
			return ErrBadSnapshot
		}
		seen[id] = struct{}{}
	}
	for _, id := range result.Hidden {
		if _, exists := meshlets[id]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := seen[id]; exists {
			return ErrBadSnapshot
		}
		seen[id] = struct{}{}
	}
	for _, id := range result.OverQuota {
		if _, exists := meshlets[id]; !exists {
			return ErrBadSnapshot
		}
		if _, exists := seen[id]; exists {
			return ErrBadSnapshot
		}
		seen[id] = struct{}{}
	}
	if len(seen) != len(meshlets) {
		return ErrBadSnapshot
	}

	if quota > 0 {
		if len(result.Visible) > quota {
			return ErrBadSnapshot
		}
		if len(result.OverQuota) > 0 && len(result.Visible) != quota {
			return ErrBadSnapshot
		}
	} else if len(result.OverQuota) > 0 {
		return ErrBadSnapshot
	}
	return nil
}

func recordStatuses(statuses map[string]CullStatus, result CullResult) {
	for _, id := range result.Visible {
		statuses[id] = CullVisible
	}
	for _, id := range result.Hidden {
		statuses[id] = CullHidden
	}
	for _, id := range result.OverQuota {
		statuses[id] = CullOverQuota
	}
}

func cloneResult(result CullResult) CullResult {
	return CullResult{
		Frame:     result.Frame,
		Visible:   cloneStrings(result.Visible),
		Hidden:    cloneStrings(result.Hidden),
		OverQuota: cloneStrings(result.OverQuota),
	}
}

func cloneStrings(values []string) []string {
	if values == nil {
		return nil
	}
	cloned := make([]string, len(values))
	copy(cloned, values)
	return cloned
}

func vecIsZero(v Vec3i) bool {
	return v.X == 0 && v.Y == 0 && v.Z == 0
}

func coneAllowsView(spec MeshletSpec, eye Vec3i) bool {
	vx := new(big.Int).Sub(big.NewInt(eye.X), big.NewInt(spec.Sphere.Center.X))
	vy := new(big.Int).Sub(big.NewInt(eye.Y), big.NewInt(spec.Sphere.Center.Y))
	vz := new(big.Int).Sub(big.NewInt(eye.Z), big.NewInt(spec.Sphere.Center.Z))
	if vx.Sign() == 0 && vy.Sign() == 0 && vz.Sign() == 0 {
		return false
	}

	ax := big.NewInt(spec.Cone.Axis.X)
	ay := big.NewInt(spec.Cone.Axis.Y)
	az := big.NewInt(spec.Cone.Axis.Z)

	dot := new(big.Int).Mul(vx, ax)
	dot.Add(dot, new(big.Int).Mul(vy, ay))
	dot.Add(dot, new(big.Int).Mul(vz, az))
	if dot.Sign() < 0 {
		return false
	}

	viewLengthSquared := new(big.Int).Mul(vx, vx)
	viewLengthSquared.Add(viewLengthSquared, new(big.Int).Mul(vy, vy))
	viewLengthSquared.Add(viewLengthSquared, new(big.Int).Mul(vz, vz))

	axisLengthSquared := new(big.Int).Mul(ax, ax)
	axisLengthSquared.Add(axisLengthSquared, new(big.Int).Mul(ay, ay))
	axisLengthSquared.Add(axisLengthSquared, new(big.Int).Mul(az, az))

	left := new(big.Int).Mul(dot, dot)
	left.Mul(left, big.NewInt(1000*1000))

	cosine := big.NewInt(spec.Cone.CosPermille)
	right := new(big.Int).Mul(cosine, cosine)
	right.Mul(right, viewLengthSquared)
	right.Mul(right, axisLengthSquared)
	return left.Cmp(right) >= 0
}

func sphereInsideFrustum(sphere Sphere, planes []Plane) bool {
	for _, plane := range planes {
		distance := new(big.Int).Mul(big.NewInt(plane.Normal.X), big.NewInt(sphere.Center.X))
		distance.Add(distance, new(big.Int).Mul(big.NewInt(plane.Normal.Y), big.NewInt(sphere.Center.Y)))
		distance.Add(distance, new(big.Int).Mul(big.NewInt(plane.Normal.Z), big.NewInt(sphere.Center.Z)))
		distance.Add(distance, big.NewInt(plane.Offset))
		distance.Add(distance, big.NewInt(sphere.Radius))
		if distance.Sign() < 0 {
			return false
		}
	}
	return true
}
