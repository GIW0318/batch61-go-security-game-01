package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while writing, replacing and removing extended attributes.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrExists           = errors.New("node already exists")
	ErrNotExists        = errors.New("node not found")
	ErrBadNamespace     = errors.New("attribute namespace not supported")
	ErrPermissionDenied = errors.New("attribute write denied")
	ErrNodeKindDenied   = errors.New("attribute not allowed on node kind")
	ErrValueTooLarge    = errors.New("attribute value too large")
	ErrBudgetExceeded   = errors.New("user attribute budget exceeded")
	ErrAttrNotFound     = errors.New("attribute not found")
	ErrBadSnapshot      = errors.New("malformed snapshot")
)

// NodeKind distinguishes regular files, directories and symbolic links.
type NodeKind int

// Supported index node kinds.
const (
	RegularFile NodeKind = iota
	Directory
	Symlink
)

// Actor identifies the caller and whether it carries elevated privilege.
type Actor struct {
	ID         string
	Privileged bool
}

// XattrUpdate is one set or remove operation inside a group replacement.
type XattrUpdate struct {
	Name   string
	Value  []byte
	Remove bool
}

// XattrEntry is one stored name and value pair.
type XattrEntry struct {
	Name  string
	Value []byte
}

// XattrConfig carries the single value bound and the per-node user namespace
// byte budget. A non-positive bound means unlimited.
type XattrConfig struct {
	MaxValueSize int
	MaxUserBytes int
}

// XattrEvent is one accepted attribute write or removal.
type XattrEvent struct {
	Seq    int
	Path   string
	Name   string
	Action string
	At     time.Time
}

// XattrStats reports nodes, attributes and user namespace bytes.
type XattrStats struct {
	Nodes       int
	Attrs       int
	UserBytes   int
	AuditEvents int
}

const (
	namespaceUser     = "user"
	namespaceTrusted  = "trusted"
	namespaceSecurity = "security"

	actionSet    = "set"
	actionRemove = "remove"

	snapshotMagic   = "gsb/batch61-go-safety-sys-05/xattr-namespace-warden"
	snapshotVersion = 1
)

// nodeState is the mutable attribute set of one registered index node.
type nodeState struct {
	path  string
	kind  NodeKind
	attrs map[string][]byte
}

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Magic   string         `json:"magic"`
	Version int            `json:"version"`
	Nodes   []snapshotNode `json:"nodes"`
	Audit   []XattrEvent   `json:"audit"`
}

type snapshotNode struct {
	Path  string       `json:"path"`
	Kind  NodeKind     `json:"kind"`
	Attrs []XattrEntry `json:"attrs"`
}

// XattrNamespaceWarden owns index nodes, their extended attribute sets and
// the namespace admission policy.
type XattrNamespaceWarden struct {
	cfg      XattrConfig
	now      time.Time
	mu       sync.Mutex
	nodes    map[string]*nodeState
	audit    []XattrEvent
	auditSeq int
}

// NewXattrNamespaceWarden builds an empty warden with the given bounds.
func NewXattrNamespaceWarden(cfg XattrConfig) *XattrNamespaceWarden {
	return &XattrNamespaceWarden{
		cfg:   cfg,
		now:   time.Now(),
		nodes: make(map[string]*nodeState),
	}
}

// Config returns the value and budget bounds.
func (w *XattrNamespaceWarden) Config() XattrConfig {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cfg
}

// SetNow moves the module clock used for audit records.
func (w *XattrNamespaceWarden) SetNow(now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = now
}

// CreateNode registers one index node.
func (w *XattrNamespaceWarden) CreateNode(path string, kind NodeKind) error {
	if path == "" || !validNodeKind(kind) {
		return ErrInvalidRequest
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if _, exists := w.nodes[path]; exists {
		return ErrExists
	}
	w.nodes[path] = &nodeState{
		path:  path,
		kind:  kind,
		attrs: make(map[string][]byte),
	}
	return nil
}

func validNodeKind(kind NodeKind) bool {
	return kind == RegularFile || kind == Directory || kind == Symlink
}

// namespaceOf returns the namespace implied by a fully qualified attribute
// name and reports whether the suffix after the namespace prefix is non-empty.
func namespaceOf(name string) (string, bool) {
	for _, namespace := range []string{namespaceUser, namespaceTrusted, namespaceSecurity} {
		prefix := namespace + "."
		if strings.HasPrefix(name, prefix) && len(name) > len(prefix) {
			return namespace, true
		}
	}
	return "", false
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	cloned := make([]byte, len(value))
	copy(cloned, value)
	return cloned
}

// userBytesOf sums the stored value lengths in the user namespace.
func userBytesOf(node *nodeState) int {
	total := 0
	for name, value := range node.attrs {
		if namespace, ok := namespaceOf(name); ok && namespace == namespaceUser {
			total += len(value)
		}
	}
	return total
}

// SetXattr stores one attribute value after namespace and budget checks.
func (w *XattrNamespaceWarden) SetXattr(path, name string, value []byte, actor Actor) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.commitUpdates(path, []XattrUpdate{{Name: name, Value: value}}, actor)
}

// SetXattrs applies a group of set and remove operations atomically.
func (w *XattrNamespaceWarden) SetXattrs(path string, updates []XattrUpdate, actor Actor) error {
	if len(updates) == 0 {
		return ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(updates))
	for _, update := range updates {
		if _, duplicated := seen[update.Name]; duplicated {
			return ErrInvalidRequest
		}
		seen[update.Name] = struct{}{}
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	return w.commitUpdates(path, updates, actor)
}

// commitUpdates validates the complete group against the committed state and
// applies it only after every update passes. The caller must hold w.mu, which
// makes the validate-then-commit sequence atomic against concurrent calls.
func (w *XattrNamespaceWarden) commitUpdates(path string, updates []XattrUpdate, actor Actor) error {
	node, ok := w.nodes[path]
	if !ok {
		return ErrNotExists
	}

	finalUserBytes := userBytesOf(node)
	plans := make([]XattrUpdate, 0, len(updates))

	for _, update := range updates {
		namespace, admitted := namespaceOf(update.Name)
		if !admitted {
			return ErrBadNamespace
		}
		if (namespace == namespaceTrusted || namespace == namespaceSecurity) && !actor.Privileged {
			return ErrPermissionDenied
		}
		if (namespace == namespaceUser || namespace == namespaceTrusted) && node.kind == Symlink {
			return ErrNodeKindDenied
		}

		if update.Remove {
			oldValue, exists := node.attrs[update.Name]
			if !exists {
				return ErrAttrNotFound
			}
			if namespace == namespaceUser {
				finalUserBytes -= len(oldValue)
			}
		} else {
			if w.cfg.MaxValueSize > 0 && len(update.Value) > w.cfg.MaxValueSize {
				return ErrValueTooLarge
			}
			oldValue, exists := node.attrs[update.Name]
			if namespace == namespaceUser {
				finalUserBytes += len(update.Value)
				if exists {
					finalUserBytes -= len(oldValue)
				}
			}
		}

		plans = append(plans, update)
	}

	if w.cfg.MaxUserBytes > 0 && finalUserBytes > w.cfg.MaxUserBytes {
		return ErrBudgetExceeded
	}

	for _, update := range plans {
		if update.Remove {
			delete(node.attrs, update.Name)
			w.recordEventLocked(path, update.Name, actionRemove)
			continue
		}
		node.attrs[update.Name] = cloneBytes(update.Value)
		w.recordEventLocked(path, update.Name, actionSet)
	}
	return nil
}

func (w *XattrNamespaceWarden) recordEventLocked(path, name, action string) {
	w.auditSeq++
	w.audit = append(w.audit, XattrEvent{
		Seq:    w.auditSeq,
		Path:   path,
		Name:   name,
		Action: action,
		At:     w.now,
	})
}

// GetXattr returns one attribute value.
func (w *XattrNamespaceWarden) GetXattr(path, name string) ([]byte, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	node, ok := w.nodes[path]
	if !ok {
		return nil, false
	}
	value, ok := node.attrs[name]
	if !ok {
		return nil, false
	}
	return cloneBytes(value), true
}

// ListXattrs returns all attributes of a node sorted by name.
func (w *XattrNamespaceWarden) ListXattrs(path string) []XattrEntry {
	w.mu.Lock()
	defer w.mu.Unlock()
	node, ok := w.nodes[path]
	if !ok {
		return nil
	}
	names := make([]string, 0, len(node.attrs))
	for name := range node.attrs {
		names = append(names, name)
	}
	sort.Strings(names)
	entries := make([]XattrEntry, 0, len(names))
	for _, name := range names {
		entries = append(entries, XattrEntry{Name: name, Value: cloneBytes(node.attrs[name])})
	}
	return entries
}

// RemoveXattr deletes one attribute after namespace and node kind checks.
func (w *XattrNamespaceWarden) RemoveXattr(path, name string, actor Actor) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.commitUpdates(path, []XattrUpdate{{Name: name, Remove: true}}, actor)
}

// UserBytes reports the user namespace bytes held by one node.
func (w *XattrNamespaceWarden) UserBytes(path string) (int, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	node, ok := w.nodes[path]
	if !ok {
		return 0, false
	}
	return userBytesOf(node), true
}

// Stats reports nodes, attributes and user namespace bytes.
func (w *XattrNamespaceWarden) Stats() XattrStats {
	w.mu.Lock()
	defer w.mu.Unlock()
	stats := XattrStats{Nodes: len(w.nodes), AuditEvents: len(w.audit)}
	for _, node := range w.nodes {
		stats.Attrs += len(node.attrs)
		stats.UserBytes += userBytesOf(node)
	}
	return stats
}

// AuditLog returns accepted attribute changes in sequence order.
func (w *XattrNamespaceWarden) AuditLog() []XattrEvent {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]XattrEvent(nil), w.audit...)
}

// Snapshot exports nodes, node kinds, attribute values and the audit trail.
func (w *XattrNamespaceWarden) Snapshot() ([]byte, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	snap := snapshotEnvelope{
		Magic:   snapshotMagic,
		Version: snapshotVersion,
		Audit:   append([]XattrEvent(nil), w.audit...),
		Nodes:   make([]snapshotNode, 0, len(w.nodes)),
	}

	paths := make([]string, 0, len(w.nodes))
	for path := range w.nodes {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	for _, path := range paths {
		node := w.nodes[path]
		names := make([]string, 0, len(node.attrs))
		for name := range node.attrs {
			names = append(names, name)
		}
		sort.Strings(names)

		entries := make([]XattrEntry, 0, len(names))
		for _, name := range names {
			entries = append(entries, XattrEntry{Name: name, Value: cloneBytes(node.attrs[name])})
		}
		snap.Nodes = append(snap.Nodes, snapshotNode{Path: path, Kind: node.kind, Attrs: entries})
	}

	return json.Marshal(snap)
}

// Restore replaces the whole node, attribute and audit state from a snapshot.
// Any unrecognized or invalid payload leaves the current state untouched.
func (w *XattrNamespaceWarden) Restore(data []byte) error {
	snap, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	nodes := make(map[string]*nodeState, len(snap.Nodes))
	for _, recorded := range snap.Nodes {
		attrs := make(map[string][]byte, len(recorded.Attrs))
		for _, entry := range recorded.Attrs {
			attrs[entry.Name] = cloneBytes(entry.Value)
		}
		nodes[recorded.Path] = &nodeState{
			path:  recorded.Path,
			kind:  recorded.Kind,
			attrs: attrs,
		}
	}

	w.nodes = nodes
	w.audit = append([]XattrEvent(nil), snap.Audit...)
	w.auditSeq = 0
	if len(snap.Audit) > 0 {
		w.auditSeq = snap.Audit[len(snap.Audit)-1].Seq
	}
	return nil
}

// decodeSnapshot parses and fully validates a snapshot without touching the
// live warden state.
func decodeSnapshot(data []byte) (*snapshotEnvelope, error) {
	if len(data) == 0 {
		return nil, ErrBadSnapshot
	}

	var snap snapshotEnvelope
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, ErrBadSnapshot
	}
	if snap.Magic != snapshotMagic || snap.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}

	paths := make(map[string]struct{}, len(snap.Nodes))
	for _, node := range snap.Nodes {
		if node.Path == "" || !validNodeKind(node.Kind) {
			return nil, ErrBadSnapshot
		}
		if _, exists := paths[node.Path]; exists {
			return nil, ErrBadSnapshot
		}
		paths[node.Path] = struct{}{}

		names := make(map[string]struct{}, len(node.Attrs))
		for _, entry := range node.Attrs {
			if _, ok := namespaceOf(entry.Name); !ok {
				return nil, ErrBadSnapshot
			}
			if _, duplicated := names[entry.Name]; duplicated {
				return nil, ErrBadSnapshot
			}
			names[entry.Name] = struct{}{}
		}
	}

	lastSeq := 0
	for _, event := range snap.Audit {
		if event.Seq <= lastSeq {
			return nil, ErrBadSnapshot
		}
		lastSeq = event.Seq
	}

	return &snap, nil
}
