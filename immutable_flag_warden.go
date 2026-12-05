package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while creating index nodes, changing attribute flags,
// opening handles and enforcing flag combinations.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrExists         = errors.New("node already exists")
	ErrNotExists      = errors.New("node not found")
	ErrImmutable      = errors.New("node is immutable")
	ErrAppendOnly     = errors.New("node is append only")
	ErrNeedPrivilege  = errors.New("insufficient authorization")
	ErrHandleOpen     = errors.New("open write handle present")
	ErrHandleLimit    = errors.New("handle limit reached")
	ErrBadHandle      = errors.New("unknown handle")
	ErrHandleMode     = errors.New("handle mode does not allow writes")
	ErrNotEmpty       = errors.New("directory not empty")
	ErrNotRegular     = errors.New("not a regular file")
	ErrBadSnapshot    = errors.New("malformed snapshot")
)

// NodeKind distinguishes regular files from directories.
type NodeKind int

// Supported index node kinds.
const (
	RegularFile NodeKind = iota
	Directory
)

// Flag is one independently settable inode attribute flag.
type Flag int

// Attribute flags. Immutable blocks every mutation; append-only still permits
// tail appends.
const (
	FlagImmutable Flag = 1 << iota
	FlagAppendOnly
)

// HandleMode records how an open handle may write.
type HandleMode int

// Handle modes. Read handles never write.
const (
	HandleRead HandleMode = iota
	HandleWrite
	HandleAppend
)

// Actor identifies the caller and its authorization level.
type Actor struct {
	ID    string
	Level int
}

// WardenConfig carries per-node handle bounds and the authorization levels
// required to set and clear flags.
type WardenConfig struct {
	MaxHandlesPerNode int
	SetLevel          int
	ClearLevel        int
}

// HandleID is the identifier of one open handle.
type HandleID uint64

// AuditRecord is one accepted attribute flag change.
type AuditRecord struct {
	Seq   int
	Path  string
	Flag  Flag
	Set   bool
	Actor string
	At    time.Time
}

// FlagState is the externally visible state of one index node.
type FlagState struct {
	Kind       NodeKind
	Immutable  bool
	AppendOnly bool
	Size       int64
	Handles    int
}

// WardenStats reports the current occupancy of the warden.
type WardenStats struct {
	Nodes           int
	ImmutableNodes  int
	AppendOnlyNodes int
	OpenHandles     int
	AuditRecords    int
}

// ImmutableFlagWarden owns index nodes, their two independent attribute
// flags, the open handle set and the flag change audit trail.
type ImmutableFlagWarden struct {
	cfg WardenConfig
	now time.Time
	mu  sync.Mutex
}

// NewImmutableFlagWarden builds an empty warden with the given bounds.
func NewImmutableFlagWarden(cfg WardenConfig) *ImmutableFlagWarden {
	return &ImmutableFlagWarden{cfg: cfg}
}

// Config returns the limits the warden was built with.
func (w *ImmutableFlagWarden) Config() WardenConfig {
	return w.cfg
}

// SetNow moves the module clock used for audit records.
func (w *ImmutableFlagWarden) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

// CreateNode registers one regular file or directory at path.
func (w *ImmutableFlagWarden) CreateNode(path string, kind NodeKind) error {
	return errNotImplemented
}

// SetFlag turns on one attribute flag. Setting an already set flag is a
// successful no-op and does not add an audit record.
func (w *ImmutableFlagWarden) SetFlag(path string, flag Flag, actor Actor) error {
	return errNotImplemented
}

// ClearFlag turns off one attribute flag. Clearing an already clear flag is a
// successful no-op. A clearance with any open write or append handle fails.
func (w *ImmutableFlagWarden) ClearFlag(path string, flag Flag, actor Actor) error {
	return errNotImplemented
}

// OpenHandle opens one handle on a node.
func (w *ImmutableFlagWarden) OpenHandle(path string, mode HandleMode) (HandleID, error) {
	return 0, errNotImplemented
}

// CloseHandle closes one previously opened handle.
func (w *ImmutableFlagWarden) CloseHandle(id HandleID) error {
	return errNotImplemented
}

// Write writes data at offset through the path entry point.
func (w *ImmutableFlagWarden) Write(path string, offset int64, data []byte) error {
	return errNotImplemented
}

// WriteHandle writes data at offset through an open handle.
func (w *ImmutableFlagWarden) WriteHandle(id HandleID, offset int64, data []byte) error {
	return errNotImplemented
}

// Read returns up to n bytes starting at offset.
func (w *ImmutableFlagWarden) Read(path string, offset int64, n int) ([]byte, error) {
	return nil, errNotImplemented
}

// Truncate shrinks a regular file. Growing or negative sizes are rejected.
func (w *ImmutableFlagWarden) Truncate(path string, size int64) error {
	return errNotImplemented
}

// Rename moves a node to a new path. Open handles follow the node.
func (w *ImmutableFlagWarden) Rename(oldPath, newPath string) error {
	return errNotImplemented
}

// Remove deletes one node. It requires no open handles and an empty directory.
func (w *ImmutableFlagWarden) Remove(path string) error {
	return errNotImplemented
}

// Flags returns the current flag state of one node.
func (w *ImmutableFlagWarden) Flags(path string) (FlagState, bool) {
	return FlagState{}, false
}

// AuditLog returns the flag change records in sequence order.
func (w *ImmutableFlagWarden) AuditLog() []AuditRecord {
	return nil
}

// Stats reports nodes, flags, handles and audit records.
func (w *ImmutableFlagWarden) Stats() WardenStats {
	return WardenStats{}
}

// Snapshot exports nodes, flags, open handles and the audit trail.
func (w *ImmutableFlagWarden) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole node, handle and audit state from a snapshot.
func (w *ImmutableFlagWarden) Restore(data []byte) error {
	return errNotImplemented
}
