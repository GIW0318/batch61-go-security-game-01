package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering roots and links and while mounting and
// unmounting filesystem trees.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrRootExists       = errors.New("allowed root already exists")
	ErrRootUnknown      = errors.New("allowed root not found")
	ErrMountDenied      = errors.New("mount point outside allowed roots")
	ErrAllowOtherDenied = errors.New("allow_other not permitted")
	ErrMountExists      = errors.New("mount point already mounted")
	ErrMountNotFound    = errors.New("mount not found")
	ErrGenerationStale  = errors.New("descriptor generation stale")
	ErrMountLimit       = errors.New("mount limit reached")
	ErrDepthLimit       = errors.New("mount point depth limit reached")
	ErrLinkExists       = errors.New("link already registered")
	ErrBadSnapshot      = errors.New("malformed mount snapshot")
)

// FuseConfig carries the per-caller mount bound, the path depth bound and the
// dedicated directory under which allow_other mounts are permitted.
type FuseConfig struct {
	MaxMountsPerCaller int
	MaxPathDepth       int
	AllowOtherRoot     string
}

// MountRequest is one request to mount a filesystem tree at MountPoint on
// behalf of Caller.
type MountRequest struct {
	Caller     string
	MountPoint string
	AllowOther bool
	Options    []string
}

// MountRecord is the state kept for one accepted mount.
type MountRecord struct {
	ID         string
	Caller     string
	MountPoint string
	RealPath   string
	AllowOther bool
	Generation int
	MountedAt  time.Time
	Active     bool
}

// MountStats reports the occupancy of the gate.
type MountStats struct {
	Mounts          int
	ActiveMounts    int
	AllowOther      int
	Roots           int
	Links           int
	Denied          int
	GenerationMoves int
}

// FuseMountGate owns the allowed mount roots, the symbolic link map and the
// mount records together with their per-path generations.
type FuseMountGate struct {
	cfg FuseConfig
	now time.Time
	mu  sync.Mutex
}

// NewFuseMountGate builds an empty gate with the given limits.
func NewFuseMountGate(cfg FuseConfig) *FuseMountGate {
	return &FuseMountGate{cfg: cfg}
}

// Config returns the limits the gate was built with.
func (g *FuseMountGate) Config() FuseConfig {
	return g.cfg
}

// SetNow moves the module clock used for mount records.
func (g *FuseMountGate) SetNow(now time.Time) {
	g.now = now
}

// SetAllowOther flips the global allow_other switch used by later mounts.
func (g *FuseMountGate) SetAllowOther(enabled bool) error {
	return errNotImplemented
}

// AllowOther reports the global allow_other switch.
func (g *FuseMountGate) AllowOther() bool {
	return false
}

// AddAllowedRoot registers one directory root whose subtree may be mounted.
func (g *FuseMountGate) AddAllowedRoot(root string) error {
	return errNotImplemented
}

// RemoveAllowedRoot unregisters one allowed root. Existing mounts stay.
func (g *FuseMountGate) RemoveAllowedRoot(root string) error {
	return errNotImplemented
}

// RegisterLink records one symbolic link to be resolved while checking mount
// points.
func (g *FuseMountGate) RegisterLink(link, target string) error {
	return errNotImplemented
}

// Mount validates one mount request and records the accepted mount.
func (g *FuseMountGate) Mount(req MountRequest) (MountRecord, error) {
	return MountRecord{}, errNotImplemented
}

// Unmount retires one active mount and advances its path generation.
func (g *FuseMountGate) Unmount(mountID string) error {
	return errNotImplemented
}

// Lookup returns the record of one mount, active or retired.
func (g *FuseMountGate) Lookup(mountID string) (MountRecord, bool) {
	return MountRecord{}, false
}

// DeviceRequest checks that a device descriptor still matches the active
// generation of its mount point.
func (g *FuseMountGate) DeviceRequest(mountPoint string, generation int) error {
	return errNotImplemented
}

// Generation reports the current generation of a mount point.
func (g *FuseMountGate) Generation(mountPoint string) (int, bool) {
	return 0, false
}

// Stats reports mounts, roots, links and rejection counters.
func (g *FuseMountGate) Stats() MountStats {
	return MountStats{}
}

// Snapshot exports roots, links, the allow_other switch, mounts and path
// generations.
func (g *FuseMountGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *FuseMountGate) Restore(data []byte) error {
	return errNotImplemented
}
