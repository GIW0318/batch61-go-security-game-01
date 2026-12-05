package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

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

type inode struct {
	path  string
	kind  NodeKind
	data  []byte
	flags Flag
}

type openHandle struct {
	id   HandleID
	path string
	mode HandleMode
}

type snapshotEnvelope struct {
	Format       string           `json:"format"`
	Version      int              `json:"version"`
	Nodes        []snapshotNode   `json:"nodes"`
	Handles      []snapshotHandle `json:"handles"`
	Audit        []AuditRecord    `json:"audit"`
	NextHandleID uint64           `json:"next_handle_id"`
	NextAuditSeq int              `json:"next_audit_seq"`
}

type snapshotNode struct {
	Path  string   `json:"path"`
	Kind  NodeKind `json:"kind"`
	Data  []byte   `json:"data"`
	Flags Flag     `json:"flags"`
}

type snapshotHandle struct {
	ID   HandleID   `json:"id"`
	Path string     `json:"path"`
	Mode HandleMode `json:"mode"`
}

const snapshotFormat = "gsb/batch61-go-safety-sys-02/immutable-flag-warden"
const snapshotVersion = 1

// ImmutableFlagWarden owns index nodes, their two independent attribute
// flags, the open handle set and the flag change audit trail.
type ImmutableFlagWarden struct {
	cfg          WardenConfig
	now          time.Time
	mu           sync.Mutex
	nodes        map[string]*inode
	handles      map[HandleID]*openHandle
	audit        []AuditRecord
	nextHandleID HandleID
	nextAuditSeq int
}

// NewImmutableFlagWarden builds an empty warden with the given bounds.
func NewImmutableFlagWarden(cfg WardenConfig) *ImmutableFlagWarden {
	return &ImmutableFlagWarden{
		cfg:          cfg,
		now:          time.Now(),
		nodes:        make(map[string]*inode),
		handles:      make(map[HandleID]*openHandle),
		nextHandleID: 1,
		nextAuditSeq: 1,
	}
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
	w.mu.Lock()
	defer w.mu.Unlock()

	parent, valid := parsePath(path)
	if !valid || (kind != RegularFile && kind != Directory) {
		return ErrInvalidRequest
	}
	if _, exists := w.nodes[path]; exists {
		return ErrExists
	}
	if parent != "" {
		parentNode, ok := w.nodes[parent]
		if !ok || parentNode.kind != Directory {
			return ErrInvalidRequest
		}
		if parentNode.flags&FlagImmutable != 0 {
			return ErrImmutable
		}
	}

	w.nodes[path] = &inode{
		path: path,
		kind: kind,
		data: make([]byte, 0),
	}
	return nil
}

// SetFlag turns on one attribute flag. Setting an already set flag is a
// successful no-op and does not add an audit record.
func (w *ImmutableFlagWarden) SetFlag(path string, flag Flag, actor Actor) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !validFlag(flag) {
		return ErrInvalidRequest
	}
	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}
	if actor.Level < w.cfg.SetLevel {
		return ErrNeedPrivilege
	}
	if flag == FlagAppendOnly && node.kind != RegularFile {
		return ErrInvalidRequest
	}
	if node.flags&flag != 0 {
		return nil
	}

	node.flags |= flag
	w.appendAudit(path, flag, true, actor.ID)
	return nil
}

// ClearFlag turns off one attribute flag. Clearing an already clear flag is a
// successful no-op. A clearance with any open write or append handle fails.
func (w *ImmutableFlagWarden) ClearFlag(path string, flag Flag, actor Actor) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if !validFlag(flag) {
		return ErrInvalidRequest
	}
	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}
	if actor.Level < w.cfg.ClearLevel {
		return ErrNeedPrivilege
	}
	if node.flags&flag == 0 {
		return nil
	}
	if w.hasWriteOrAppendHandle(path) {
		return ErrHandleOpen
	}

	node.flags &^= flag
	w.appendAudit(path, flag, false, actor.ID)
	return nil
}

// OpenHandle opens one handle on a node.
func (w *ImmutableFlagWarden) OpenHandle(path string, mode HandleMode) (HandleID, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if mode != HandleRead && mode != HandleWrite && mode != HandleAppend {
		return 0, ErrInvalidRequest
	}
	node, ok := w.nodes[path]
	if !ok {
		return 0, ErrNotExists
	}
	if node.flags&FlagImmutable != 0 && mode != HandleRead {
		return 0, ErrImmutable
	}
	if w.cfg.MaxHandlesPerNode > 0 && w.nodeHandleCount(path) >= w.cfg.MaxHandlesPerNode {
		return 0, ErrHandleLimit
	}

	id := w.nextHandleID
	w.nextHandleID++
	w.handles[id] = &openHandle{id: id, path: path, mode: mode}
	return id, nil
}

// CloseHandle closes one previously opened handle.
func (w *ImmutableFlagWarden) CloseHandle(id HandleID) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if _, ok := w.handles[id]; !ok {
		return ErrBadHandle
	}
	delete(w.handles, id)
	return nil
}

// Write writes data at offset through the path entry point.
func (w *ImmutableFlagWarden) Write(path string, offset int64, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}
	return w.writeNode(node, offset, data, nil)
}

// WriteHandle writes data at offset through an open handle.
func (w *ImmutableFlagWarden) WriteHandle(id HandleID, offset int64, data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	handle, ok := w.handles[id]
	if !ok {
		return ErrBadHandle
	}
	node, ok := w.nodes[handle.path]
	if !ok {
		return ErrBadHandle
	}
	return w.writeNode(node, offset, data, handle)
}

// Read returns up to n bytes starting at offset. An offset at EOF is valid
// and returns an empty slice; an offset beyond EOF is rejected.
func (w *ImmutableFlagWarden) Read(path string, offset int64, n int) ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[path]
	if !ok {
		return nil, ErrNotExists
	}
	if node.kind != RegularFile {
		return nil, ErrNotRegular
	}
	if offset < 0 || offset > int64(len(node.data)) || n < 0 {
		return nil, ErrInvalidRequest
	}

	end := offset + int64(n)
	if end < offset || end > int64(len(node.data)) {
		end = int64(len(node.data))
	}
	result := make([]byte, end-offset)
	copy(result, node.data[offset:end])
	return result, nil
}

// Truncate shrinks a regular file. Growing or negative sizes are rejected.
func (w *ImmutableFlagWarden) Truncate(path string, size int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}
	if node.kind != RegularFile {
		return ErrNotRegular
	}
	if node.flags&FlagImmutable != 0 {
		return ErrImmutable
	}
	if node.flags&FlagAppendOnly != 0 {
		return ErrAppendOnly
	}
	if size < 0 || size > int64(len(node.data)) {
		return ErrInvalidRequest
	}

	node.data = node.data[:size]
	return nil
}

// Rename moves a node to a new path. Open handles follow the node.
func (w *ImmutableFlagWarden) Rename(oldPath, newPath string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	oldParent, oldValid := parsePath(oldPath)
	newParent, newValid := parsePath(newPath)
	if !oldValid || !newValid {
		return ErrInvalidRequest
	}
	if oldPath == newPath {
		if _, ok := w.nodes[oldPath]; !ok {
			return ErrNotExists
		}
		return nil
	}

	source, ok := w.nodes[oldPath]
	if !ok {
		return ErrNotExists
	}
	if source.flags&FlagImmutable != 0 {
		return ErrImmutable
	}
	if source.flags&FlagAppendOnly != 0 {
		return ErrAppendOnly
	}
	if oldParent != "" {
		parent, ok := w.nodes[oldParent]
		if !ok || parent.kind != Directory {
			return ErrInvalidRequest
		}
		if parent.flags&FlagImmutable != 0 {
			return ErrImmutable
		}
	}
	if newParent != "" {
		parent, ok := w.nodes[newParent]
		if !ok || parent.kind != Directory {
			return ErrInvalidRequest
		}
		if parent.flags&FlagImmutable != 0 {
			return ErrImmutable
		}
	}
	if _, exists := w.nodes[newPath]; exists {
		return ErrExists
	}
	if source.kind == Directory && w.directoryHasChildren(oldPath) {
		return ErrNotEmpty
	}

	w.renameNode(oldPath, newPath)
	return nil
}

// Remove deletes one node. It requires no open handles and an empty directory.
func (w *ImmutableFlagWarden) Remove(path string) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}
	if node.flags&FlagImmutable != 0 {
		return ErrImmutable
	}
	if node.flags&FlagAppendOnly != 0 {
		return ErrAppendOnly
	}
	parent, valid := parsePath(path)
	if !valid {
		return ErrInvalidRequest
	}
	if parent != "" {
		parentNode, ok := w.nodes[parent]
		if !ok || parentNode.kind != Directory {
			return ErrInvalidRequest
		}
		if parentNode.flags&FlagImmutable != 0 {
			return ErrImmutable
		}
	}
	if w.nodeHandleCount(path) > 0 {
		return ErrHandleOpen
	}
	if node.kind == Directory && w.directoryHasChildren(path) {
		return ErrNotEmpty
	}

	delete(w.nodes, path)
	return nil
}

// Flags returns the current flag state of one node.
func (w *ImmutableFlagWarden) Flags(path string) (FlagState, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()

	node, ok := w.nodes[path]
	if !ok {
		return FlagState{}, false
	}
	return FlagState{
		Kind:       node.kind,
		Immutable:  node.flags&FlagImmutable != 0,
		AppendOnly: node.flags&FlagAppendOnly != 0,
		Size:       int64(len(node.data)),
		Handles:    w.nodeHandleCount(path),
	}, true
}

// AuditLog returns the flag change records in sequence order.
func (w *ImmutableFlagWarden) AuditLog() []AuditRecord {
	w.mu.Lock()
	defer w.mu.Unlock()

	records := make([]AuditRecord, len(w.audit))
	copy(records, w.audit)
	return records
}

// Stats reports nodes, flags, handles and audit records.
func (w *ImmutableFlagWarden) Stats() WardenStats {
	w.mu.Lock()
	defer w.mu.Unlock()

	stats := WardenStats{
		Nodes:        len(w.nodes),
		OpenHandles:  len(w.handles),
		AuditRecords: len(w.audit),
	}
	for _, node := range w.nodes {
		if node.flags&FlagImmutable != 0 {
			stats.ImmutableNodes++
		}
		if node.flags&FlagAppendOnly != 0 {
			stats.AppendOnlyNodes++
		}
	}
	return stats
}

// Snapshot exports nodes, flags, open handles and the audit trail.
func (w *ImmutableFlagWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	snapshot := snapshotEnvelope{
		Format:       snapshotFormat,
		Version:      snapshotVersion,
		Nodes:        make([]snapshotNode, 0, len(w.nodes)),
		Handles:      make([]snapshotHandle, 0, len(w.handles)),
		Audit:        make([]AuditRecord, len(w.audit)),
		NextHandleID: uint64(w.nextHandleID),
		NextAuditSeq: w.nextAuditSeq,
	}
	for _, node := range w.nodes {
		data := make([]byte, len(node.data))
		copy(data, node.data)
		snapshot.Nodes = append(snapshot.Nodes, snapshotNode{
			Path:  node.path,
			Kind:  node.kind,
			Data:  data,
			Flags: node.flags,
		})
	}
	for _, handle := range w.handles {
		snapshot.Handles = append(snapshot.Handles, snapshotHandle{
			ID:   handle.id,
			Path: handle.path,
			Mode: handle.mode,
		})
	}
	copy(snapshot.Audit, w.audit)

	sort.Slice(snapshot.Nodes, func(i, j int) bool {
		return snapshot.Nodes[i].Path < snapshot.Nodes[j].Path
	})
	sort.Slice(snapshot.Handles, func(i, j int) bool {
		return snapshot.Handles[i].ID < snapshot.Handles[j].ID
	})
	return json.Marshal(snapshot)
}

// Restore replaces the whole node, handle and audit state from a snapshot.
// The destination warden's configured limits and clock remain unchanged.
func (w *ImmutableFlagWarden) Restore(data []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion ||
		snapshot.Nodes == nil || snapshot.Handles == nil || snapshot.Audit == nil {
		return ErrBadSnapshot
	}

	nodes := make(map[string]*inode, len(snapshot.Nodes))
	for _, item := range snapshot.Nodes {
		if _, valid := parsePath(item.Path); !valid ||
			(item.Kind != RegularFile && item.Kind != Directory) || !validFlags(item.Flags) {
			return ErrBadSnapshot
		}
		if _, duplicate := nodes[item.Path]; duplicate {
			return ErrBadSnapshot
		}
		nodes[item.Path] = &inode{
			path:  item.Path,
			kind:  item.Kind,
			data:  append([]byte(nil), item.Data...),
			flags: item.Flags,
		}
	}
	for path, node := range nodes {
		parent, valid := parsePath(path)
		if !valid {
			return ErrBadSnapshot
		}
		if parent != "" {
			parentNode, ok := nodes[parent]
			if !ok || parentNode.kind != Directory {
				return ErrBadSnapshot
			}
		}
		if node.kind != RegularFile && node.flags&FlagAppendOnly != 0 {
			return ErrBadSnapshot
		}
	}

	handles := make(map[HandleID]*openHandle, len(snapshot.Handles))
	var maxHandleID HandleID
	for _, item := range snapshot.Handles {
		if item.ID == 0 || (item.Mode != HandleRead && item.Mode != HandleWrite && item.Mode != HandleAppend) {
			return ErrBadSnapshot
		}
		if _, ok := nodes[item.Path]; !ok {
			return ErrBadSnapshot
		}
		if _, duplicate := handles[item.ID]; duplicate {
			return ErrBadSnapshot
		}
		handles[item.ID] = &openHandle{id: item.ID, path: item.Path, mode: item.Mode}
		if item.ID > maxHandleID {
			maxHandleID = item.ID
		}
	}

	audit := make([]AuditRecord, len(snapshot.Audit))
	maxAuditSeq := 0
	for index, record := range snapshot.Audit {
		if record.Seq != index+1 || !validFlag(record.Flag) {
			return ErrBadSnapshot
		}
		audit[index] = record
		if record.Seq > maxAuditSeq {
			maxAuditSeq = record.Seq
		}
	}

	nextHandleID := HandleID(snapshot.NextHandleID)
	if nextHandleID <= maxHandleID {
		nextHandleID = maxHandleID + 1
	}
	if nextHandleID == 0 {
		nextHandleID = maxHandleID + 1
	}
	nextAuditSeq := snapshot.NextAuditSeq
	if nextAuditSeq <= maxAuditSeq {
		nextAuditSeq = maxAuditSeq + 1
	}
	if nextAuditSeq <= 0 {
		nextAuditSeq = maxAuditSeq + 1
	}

	w.nodes = nodes
	w.handles = handles
	w.audit = audit
	w.nextHandleID = nextHandleID
	w.nextAuditSeq = nextAuditSeq
	return nil
}

func (w *ImmutableFlagWarden) appendAudit(path string, flag Flag, set bool, actor string) {
	w.audit = append(w.audit, AuditRecord{
		Seq:   w.nextAuditSeq,
		Path:  path,
		Flag:  flag,
		Set:   set,
		Actor: actor,
		At:    w.now,
	})
	w.nextAuditSeq++
}

func (w *ImmutableFlagWarden) nodeHandleCount(path string) int {
	count := 0
	for _, handle := range w.handles {
		if handle.path == path {
			count++
		}
	}
	return count
}

func (w *ImmutableFlagWarden) hasWriteOrAppendHandle(path string) bool {
	for _, handle := range w.handles {
		if handle.path == path && handle.mode != HandleRead {
			return true
		}
	}
	return false
}

func (w *ImmutableFlagWarden) writeNode(node *inode, offset int64, data []byte, handle *openHandle) error {
	if node.kind != RegularFile {
		return ErrNotRegular
	}
	if handle != nil && handle.mode == HandleRead {
		return ErrHandleMode
	}
	if node.flags&FlagImmutable != 0 {
		return ErrImmutable
	}

	currentLength := int64(len(node.data))
	if node.flags&FlagAppendOnly != 0 {
		if offset != currentLength {
			return ErrAppendOnly
		}
		if len(data) == 0 {
			return nil
		}
		node.data = append(node.data, data...)
		return nil
	}

	if offset < 0 || offset > currentLength {
		return ErrInvalidRequest
	}
	if len(data) == 0 {
		return nil
	}

	end := offset + int64(len(data))
	if end < offset {
		return ErrInvalidRequest
	}
	if end > currentLength {
		node.data = append(node.data, make([]byte, end-currentLength)...)
	}
	copy(node.data[offset:end], data)
	return nil
}

func (w *ImmutableFlagWarden) directoryHasChildren(path string) bool {
	prefix := path + "/"
	for nodePath := range w.nodes {
		if strings.HasPrefix(nodePath, prefix) {
			return true
		}
	}
	return false
}

func (w *ImmutableFlagWarden) renameNode(oldPath, newPath string) {
	for _, node := range w.nodes {
		if node.path == oldPath {
			node.path = newPath
			w.nodes[newPath] = node
			delete(w.nodes, oldPath)
			break
		}
	}
	for _, handle := range w.handles {
		if handle.path == oldPath {
			handle.path = newPath
		}
	}
}

func parsePath(path string) (string, bool) {
	if path == "" {
		return "", false
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	if len(parts) == 1 {
		return "", true
	}
	return strings.Join(parts[:len(parts)-1], "/"), true
}

func validFlag(flag Flag) bool {
	return flag == FlagImmutable || flag == FlagAppendOnly
}

func validFlags(flags Flag) bool {
	return flags&^(FlagImmutable|FlagAppendOnly) == 0
}
