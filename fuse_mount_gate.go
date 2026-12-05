package task

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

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

const (
	snapshotFormat  = "gsb/batch61-go-safety-sys-12/fuse-mount-gate"
	snapshotVersion = 1
	// maxResolveSteps bounds symlink-chain resolution so a registration cycle
	// cannot spin forever.
	maxResolveSteps = 64
)

// mountSnapshot is the versioned, self-contained wire form of the gate state.
type mountSnapshot struct {
	Format          string            `json:"format"`
	Version         int               `json:"version"`
	AllowOther      bool              `json:"allow_other"`
	Roots           []string          `json:"roots"`
	Links           map[string]string `json:"links"`
	Records         []MountRecord     `json:"records"`
	Generations     map[string]int    `json:"generations"`
	Denied          int               `json:"denied"`
	GenerationMoves int               `json:"generation_moves"`
}

// FuseMountGate owns the allowed mount roots, the symbolic link map and the
// mount records together with their per-path generations. All state is
// guarded by one mutex so that budget checks and record publication happen in
// a single atomic critical section.
type FuseMountGate struct {
	cfg FuseConfig
	now time.Time

	mu sync.Mutex

	allowOther   bool
	roots        map[string]struct{}
	links        map[string]string
	records      map[string]MountRecord
	activeByReal map[string]string
	generations  map[string]int
	denied       int
	genMoves     int
	idSeq        uint64
}

// NewFuseMountGate builds an empty gate with the given limits.
func NewFuseMountGate(cfg FuseConfig) *FuseMountGate {
	return &FuseMountGate{
		cfg:          cfg,
		roots:        make(map[string]struct{}),
		links:        make(map[string]string),
		records:      make(map[string]MountRecord),
		activeByReal: make(map[string]string),
		generations:  make(map[string]int),
	}
}

// Config returns the limits the gate was built with.
func (g *FuseMountGate) Config() FuseConfig {
	return g.cfg
}

// SetNow moves the module clock used for mount records.
func (g *FuseMountGate) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.mu.Unlock()
}

// SetAllowOther flips the global allow_other switch used by later mounts.
// Records already accepted keep the allow_other decision frozen.
func (g *FuseMountGate) SetAllowOther(enabled bool) error {
	g.mu.Lock()
	g.allowOther = enabled
	g.mu.Unlock()
	return nil
}

// AllowOther reports the global allow_other switch.
func (g *FuseMountGate) AllowOther() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.allowOther
}

// AddAllowedRoot registers one directory root whose subtree may be mounted.
func (g *FuseMountGate) AddAllowedRoot(root string) error {
	cleaned, ok := cleanAbsolutePath(root)
	if !ok {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.roots[cleaned]; exists {
		return ErrRootExists
	}
	g.roots[cleaned] = struct{}{}
	return nil
}

// RemoveAllowedRoot unregisters one allowed root. Existing mounts stay.
func (g *FuseMountGate) RemoveAllowedRoot(root string) error {
	cleaned, ok := cleanAbsolutePath(root)
	if !ok {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.roots[cleaned]; !exists {
		return ErrRootUnknown
	}
	delete(g.roots, cleaned)
	return nil
}

// RegisterLink records one symbolic link to be resolved while checking mount
// points. The link key must be an absolute path; the target may be absolute or
// relative (relative targets are interpreted next to the link directory).
func (g *FuseMountGate) RegisterLink(link, target string) error {
	cleanedLink, ok := cleanAbsolutePath(link)
	if !ok || target == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.links[cleanedLink]; exists {
		return ErrLinkExists
	}
	g.links[cleanedLink] = target
	return nil
}

// Mount validates one mount request and records the accepted mount.
func (g *FuseMountGate) Mount(req MountRequest) (MountRecord, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	deny := func(err error) (MountRecord, error) {
		g.denied++
		return MountRecord{}, err
	}

	caller := strings.TrimSpace(req.Caller)
	if caller == "" {
		return deny(ErrInvalidRequest)
	}
	mountPoint, ok := cleanAbsolutePath(req.MountPoint)
	if !ok {
		return deny(ErrInvalidRequest)
	}

	// Resolve every registered symbolic link first; all security decisions
	// below are made on the canonical real path.
	realPath := resolveThroughLinks(g.links, mountPoint)

	allowed := false
	for root := range g.roots {
		if pathWithin(realPath, root) {
			allowed = true
			break
		}
	}
	if !allowed {
		return deny(ErrMountDenied)
	}

	if g.cfg.MaxPathDepth > 0 && pathDepth(realPath) > g.cfg.MaxPathDepth {
		return deny(ErrDepthLimit)
	}

	if req.AllowOther {
		if !g.allowOther ||
			!path.IsAbs(g.cfg.AllowOtherRoot) ||
			!pathWithin(realPath, g.cfg.AllowOtherRoot) {
			return deny(ErrAllowOtherDenied)
		}
	}

	if g.cfg.MaxMountsPerCaller > 0 {
		activeForCaller := 0
		for _, record := range g.records {
			if record.Active && record.Caller == caller {
				activeForCaller++
			}
		}
		if activeForCaller >= g.cfg.MaxMountsPerCaller {
			return deny(ErrMountLimit)
		}
	}

	// Uniqueness is enforced on the real path, so a symlink alias cannot
	// produce a second active mount of the same tree.
	if _, exists := g.activeByReal[realPath]; exists {
		return deny(ErrMountExists)
	}

	generation := g.generations[realPath]
	if generation <= 0 {
		generation = 1
	}

	g.idSeq++
	now := g.now
	if now.IsZero() {
		now = time.Now()
	}
	record := MountRecord{
		ID:         newMountID(g.idSeq),
		Caller:     caller,
		MountPoint: mountPoint,
		RealPath:   realPath,
		AllowOther: req.AllowOther,
		Generation: generation,
		MountedAt:  now,
		Active:     true,
	}

	// Record publication, active index and generation registration happen in
	// the same critical section as every budget check above.
	g.records[record.ID] = record
	g.activeByReal[realPath] = record.ID
	g.generations[realPath] = generation

	return record, nil
}

// Unmount retires one active mount and advances its path generation.
func (g *FuseMountGate) Unmount(mountID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	record, ok := g.records[mountID]
	if !ok || !record.Active {
		return ErrMountNotFound
	}

	record.Active = false
	g.records[mountID] = record
	delete(g.activeByReal, record.RealPath)
	g.generations[record.RealPath] = record.Generation + 1
	g.genMoves++
	return nil
}

// Lookup returns the record of one mount, active or retired.
func (g *FuseMountGate) Lookup(mountID string) (MountRecord, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	record, ok := g.records[mountID]
	return record, ok
}

// DeviceRequest checks that a device descriptor still matches the active
// generation of its mount point. A stale or missing generation is never
// repaired by recreating a mount.
func (g *FuseMountGate) DeviceRequest(mountPoint string, generation int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	realPath := resolveThroughLinks(g.links, mountPoint)
	mountID, active := g.activeByReal[realPath]
	if !active {
		return ErrGenerationStale
	}
	record := g.records[mountID]
	if !record.Active || record.Generation != generation {
		return ErrGenerationStale
	}
	return nil
}

// Generation reports the current generation of a mount point (or its resolved
// real path). The returned value is the epoch the next descriptor must match;
// it is advanced once per successful unmount.
func (g *FuseMountGate) Generation(mountPoint string) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	realPath := resolveThroughLinks(g.links, mountPoint)
	generation, ok := g.generations[realPath]
	return generation, ok
}

// Stats reports mounts, roots, links and rejection counters.
func (g *FuseMountGate) Stats() MountStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := MountStats{
		Mounts:          len(g.records),
		Roots:           len(g.roots),
		Links:           len(g.links),
		Denied:          g.denied,
		GenerationMoves: g.genMoves,
	}
	for _, record := range g.records {
		if record.Active {
			stats.ActiveMounts++
		}
		if record.AllowOther {
			stats.AllowOther++
		}
	}
	return stats
}

// Snapshot exports roots, links, the allow_other switch, mounts and path
// generations together with the audit counters.
func (g *FuseMountGate) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := mountSnapshot{
		Format:          snapshotFormat,
		Version:         snapshotVersion,
		AllowOther:      g.allowOther,
		Roots:           make([]string, 0, len(g.roots)),
		Links:           make(map[string]string, len(g.links)),
		Records:         make([]MountRecord, 0, len(g.records)),
		Generations:     make(map[string]int, len(g.generations)),
		Denied:          g.denied,
		GenerationMoves: g.genMoves,
	}
	for root := range g.roots {
		snapshot.Roots = append(snapshot.Roots, root)
	}
	sort.Strings(snapshot.Roots)
	for link, target := range g.links {
		snapshot.Links[link] = target
	}
	for _, record := range g.records {
		snapshot.Records = append(snapshot.Records, record)
	}
	sort.Slice(snapshot.Records, func(i, j int) bool {
		if snapshot.Records[i].MountedAt.Equal(snapshot.Records[j].MountedAt) {
			return snapshot.Records[i].ID < snapshot.Records[j].ID
		}
		return snapshot.Records[i].MountedAt.Before(snapshot.Records[j].MountedAt)
	})
	for realPath, generation := range g.generations {
		snapshot.Generations[realPath] = generation
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("marshal fuse mount snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the whole gate state from a snapshot. Any empty or
// malformed payload is rejected with ErrBadSnapshot and leaves the current
// state untouched.
func (g *FuseMountGate) Restore(data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var rawFields map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawFields); err != nil {
		return ErrBadSnapshot
	}
	for _, required := range []string{
		"format", "version", "allow_other", "roots", "links",
		"records", "generations", "denied", "generation_moves",
	} {
		if _, present := rawFields[required]; !present {
			return ErrBadSnapshot
		}
	}

	var snapshot mountSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.Denied < 0 || snapshot.GenerationMoves < 0 {
		return ErrBadSnapshot
	}

	roots := make(map[string]struct{}, len(snapshot.Roots))
	for _, root := range snapshot.Roots {
		cleaned, ok := cleanAbsolutePath(root)
		if !ok {
			return ErrBadSnapshot
		}
		roots[cleaned] = struct{}{}
	}

	links := make(map[string]string, len(snapshot.Links))
	for link, target := range snapshot.Links {
		cleanedLink, ok := cleanAbsolutePath(link)
		if !ok || target == "" {
			return ErrBadSnapshot
		}
		links[cleanedLink] = target
	}

	records := make(map[string]MountRecord, len(snapshot.Records))
	activeByReal := make(map[string]string)
	for _, record := range snapshot.Records {
		if record.ID == "" || record.Caller == "" ||
			record.MountPoint == "" || record.RealPath == "" ||
			record.Generation <= 0 {
			return ErrBadSnapshot
		}
		if _, duplicate := records[record.ID]; duplicate {
			return ErrBadSnapshot
		}
		records[record.ID] = record
		if record.Active {
			if owner, exists := activeByReal[record.RealPath]; exists && owner != record.ID {
				return ErrBadSnapshot
			}
			activeByReal[record.RealPath] = record.ID
		}
	}

	generations := make(map[string]int, len(snapshot.Generations))
	for realPath, generation := range snapshot.Generations {
		if realPath == "" || generation <= 0 {
			return ErrBadSnapshot
		}
		generations[realPath] = generation
	}

	for _, record := range records {
		current, known := generations[record.RealPath]
		if !known || current < record.Generation {
			return ErrBadSnapshot
		}
		if record.Active && current != record.Generation {
			return ErrBadSnapshot
		}
	}

	// The payload is fully validated; only now is the live state replaced.
	g.allowOther = snapshot.AllowOther
	g.roots = roots
	g.links = links
	g.records = records
	g.activeByReal = activeByReal
	g.generations = generations
	g.denied = snapshot.Denied
	g.genMoves = snapshot.GenerationMoves
	return nil
}

// cleanAbsolutePath validates and normalizes an absolute, non-empty path.
func cleanAbsolutePath(value string) (string, bool) {
	if value == "" || !path.IsAbs(value) {
		return "", false
	}
	return path.Clean(value), true
}

// pathDepth counts the directory segments of a cleaned absolute path.
// "/" has depth zero; "/srv/a/b" has depth three.
func pathDepth(cleanedPath string) int {
	if cleanedPath == "/" {
		return 0
	}
	return strings.Count(strings.TrimPrefix(cleanedPath, "/"), "/") + 1
}

// pathWithin reports whether child is equal to parent or located below it.
// Segment boundaries are respected so "/srv/ab" is not treated as inside
// "/srv/a".
func pathWithin(child, parent string) bool {
	child = path.Clean(child)
	parent = path.Clean(parent)
	if parent == "/" {
		return path.IsAbs(child)
	}
	return child == parent || strings.HasPrefix(child, parent+"/")
}

// resolveLinkTarget resolves a link target. An absolute target is cleaned
// directly; a relative target is interpreted relative to the directory that
// contains the link, as a kernel symlink would be.
func resolveLinkTarget(linkPath, target string) string {
	if path.IsAbs(target) {
		return path.Clean(target)
	}
	return path.Clean(path.Join(path.Dir(linkPath), target))
}

// longestLinkPrefix returns the longest registered link that is a
// segment-aware prefix of requested.
func longestLinkPrefix(links map[string]string, requested string) (string, string, bool) {
	bestLink := ""
	bestTarget := ""
	for link, target := range links {
		if requested == link || strings.HasPrefix(requested, link+"/") {
			if len(link) > len(bestLink) {
				bestLink = link
				bestTarget = target
			}
		}
	}
	if bestLink == "" {
		return "", "", false
	}
	return bestLink, bestTarget, true
}

// resolveThroughLinks rewrites a requested mount point through the registered
// link table, following link chains and directory-link prefixes. The result is
// the canonical real path used for every security and generation decision.
func resolveThroughLinks(links map[string]string, requested string) string {
	current := path.Clean(requested)
	for step := 0; step <= len(links) && step < maxResolveSteps; step++ {
		if target, ok := links[current]; ok {
			current = resolveLinkTarget(current, target)
			continue
		}
		if link, target, ok := longestLinkPrefix(links, current); ok {
			rest := strings.TrimPrefix(current, link)
			base := resolveLinkTarget(link, target)
			if rest == "" {
				current = base
			} else {
				current = path.Clean(base + rest)
			}
			continue
		}
		return current
	}
	return current
}

// newMountID mints a unique, opaque mount identifier. The sequence prefix
// keeps audit output ordered; the random suffix guarantees uniqueness even
// after a snapshot restore resets the local sequence.
func newMountID(sequence uint64) string {
	var random [8]byte
	if _, err := rand.Read(random[:]); err != nil {
		return fmt.Sprintf("mount-%06d-%d", sequence, time.Now().UnixNano())
	}
	return fmt.Sprintf("mount-%06d-%s", sequence, hex.EncodeToString(random[:]))
}
