package task

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while building volumes and verifying block reads.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrVolumeExists       = errors.New("volume already exists")
	ErrVolumeNotFound     = errors.New("volume not found")
	ErrVolumeSealed       = errors.New("volume already sealed")
	ErrVolumeNotSealed    = errors.New("volume not sealed")
	ErrIncompleteVolume   = errors.New("volume blocks are incomplete")
	ErrVolumeBudget       = errors.New("volume count exceeds the configured bound")
	ErrBlockNotFound      = errors.New("block not found")
	ErrNodeNotFound       = errors.New("tree node not found")
	ErrBlockDamaged       = errors.New("block is quarantined as damaged")
	ErrVerificationBudget = errors.New("verification node budget exhausted")
	ErrTreeDepth          = errors.New("hash tree depth exceeds the configured bound")
	ErrRootMismatch       = errors.New("computed root does not match the anchored root")
	ErrBadSnapshot        = errors.New("malformed volume snapshot")
)

const (
	snapshotFormat  = "gsb/batch61-go-safety-sys-10/verity-tree-guard"
	snapshotVersion = 1

	auditLeafMismatch   = "leaf_hash_mismatch"
	auditNodeMismatch   = "internal_node_hash_mismatch"
	auditRootReplaced   = "anchored_root_replaced"
	auditRootMismatch   = "anchored_root_mismatch"
	rootAuditBlockIndex = -1
)

// VerityConfig carries the volume, block, tree depth and per-read node bounds.
// Non-positive values mean no bound where noted.
type VerityConfig struct {
	MaxBlocks       int
	MaxBlockSize    int
	MaxTreeDepth    int
	MaxNodesPerRead int
	MaxVolumes      int
}

// RootInfo describes the anchored root hash of one volume generation.
type RootInfo struct {
	VolumeID   string
	RootHash   string
	Generation int
	Blocks     int
}

// ReadResult is returned for one accepted block read.
type ReadResult struct {
	VolumeID   string
	BlockIndex int
	Data       []byte
	Verified   bool
	Nodes      int
	CacheHit   bool
}

// DamageRecord is one quarantined block and the reason it was isolated.
type DamageRecord struct {
	VolumeID   string
	BlockIndex int
	NodeID     int
	Reason     string
	At         time.Time
}

// VerityEvent is one audit record for a volume change.
type VerityEvent struct {
	Seq        int
	VolumeID   string
	BlockIndex int
	Action     string
	At         time.Time
}

// VerityStats reports volumes, blocks, damage and cache activity.
type VerityStats struct {
	Volumes       int
	Sealed        int
	Blocks        int
	Damaged       int
	CacheHits     int
	Verifications int
	AuditEvents   int
}

type treeNode struct {
	ID        int `json:"id"`
	Level     int `json:"level"`
	Parent    int `json:"parent"`
	Left      int `json:"left"`
	Right     int `json:"right"`
	LeafStart int `json:"leaf_start"`
	LeafEnd   int `json:"leaf_end"`
}

type volumeState struct {
	ID         string               `json:"id"`
	BlockCount int                  `json:"block_count"`
	BlockSize  int                  `json:"block_size"`
	Sealed     bool                 `json:"sealed"`
	Generation int                  `json:"generation"`
	RootHash   string               `json:"root_hash"`
	Blocks     [][]byte             `json:"blocks"`
	Written    []bool               `json:"written"`
	NodeHashes []string             `json:"node_hashes"`
	Nodes      []treeNode           `json:"nodes"`
	Damaged    map[int]DamageRecord `json:"damaged"`
	Cached     map[int]bool         `json:"cached"`
}

type snapshotEnvelope struct {
	Format        string         `json:"format"`
	Version       int            `json:"version"`
	Config        VerityConfig   `json:"config"`
	Volumes       []*volumeState `json:"volumes"`
	Events        []VerityEvent  `json:"events"`
	NextEventSeq  int            `json:"next_event_seq"`
	CacheHits     int            `json:"cache_hits"`
	Verifications int            `json:"verifications"`
}

// VerityTreeGuard owns read-only volumes, their block hash trees and the
// anchored root hash used to verify every read.
type VerityTreeGuard struct {
	cfg           VerityConfig
	now           time.Time
	mu            sync.Mutex
	volumes       map[string]*volumeState
	events        []VerityEvent
	nextEventSeq  int
	cacheHits     int
	verifications int
}

// NewVerityTreeGuard builds an empty guard with the given bounds.
func NewVerityTreeGuard(cfg VerityConfig) *VerityTreeGuard {
	return &VerityTreeGuard{
		cfg:     cfg,
		volumes: make(map[string]*volumeState),
		events:  make([]VerityEvent, 0),
	}
}

// Config returns the limits the guard was built with.
func (g *VerityTreeGuard) Config() VerityConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

// SetNow moves the module clock used for audit records.
func (g *VerityTreeGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// CreateVolume registers one unsealed read-only volume.
func (g *VerityTreeGuard) CreateVolume(volumeID string, blockCount, blockSize int) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	if strings.TrimSpace(volumeID) == "" {
		return ErrInvalidRequest
	}
	if blockCount <= 0 || !isPowerOfTwo(blockCount) {
		return ErrInvalidRequest
	}
	if g.cfg.MaxBlocks > 0 && blockCount > g.cfg.MaxBlocks {
		return ErrVolumeBudget
	}
	if blockSize <= 0 {
		return ErrInvalidRequest
	}
	if g.cfg.MaxBlockSize > 0 && blockSize > g.cfg.MaxBlockSize {
		return ErrInvalidRequest
	}
	if _, exists := g.volumes[volumeID]; exists {
		return ErrVolumeExists
	}
	if g.cfg.MaxVolumes > 0 && len(g.volumes) >= g.cfg.MaxVolumes {
		return ErrVolumeBudget
	}

	g.volumes[volumeID] = &volumeState{
		ID:         volumeID,
		BlockCount: blockCount,
		BlockSize:  blockSize,
		Blocks:     make([][]byte, blockCount),
		Written:    make([]bool, blockCount),
		Damaged:    make(map[int]DamageRecord),
		Cached:     make(map[int]bool),
	}
	return nil
}

// WriteBlock stores one block image before the volume is sealed.
func (g *VerityTreeGuard) WriteBlock(volumeID string, index int, data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return ErrVolumeNotFound
	}
	if volume.Sealed {
		return ErrVolumeSealed
	}
	if index < 0 || index >= volume.BlockCount {
		return ErrBlockNotFound
	}
	if len(data) != volume.BlockSize {
		return ErrInvalidRequest
	}

	volume.Blocks[index] = cloneBytes(data)
	volume.Written[index] = true
	return nil
}

// SealVolume builds the hash tree and anchors the root hash.
func (g *VerityTreeGuard) SealVolume(volumeID string) (RootInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return RootInfo{}, ErrVolumeNotFound
	}
	if volume.Sealed {
		return RootInfo{}, ErrVolumeSealed
	}
	for index, written := range volume.Written {
		if !written || volume.Blocks[index] == nil || len(volume.Blocks[index]) != volume.BlockSize {
			return RootInfo{}, ErrIncompleteVolume
		}
	}
	depth := treeDepth(volume.BlockCount)
	if g.cfg.MaxTreeDepth > 0 && depth > g.cfg.MaxTreeDepth {
		return RootInfo{}, ErrTreeDepth
	}

	buildHashTree(volume)
	volume.Sealed = true
	volume.Generation = 1
	volume.RootHash = volume.NodeHashes[len(volume.NodeHashes)-1]

	return RootInfo{
		VolumeID:   volume.ID,
		RootHash:   volume.RootHash,
		Generation: volume.Generation,
		Blocks:     volume.BlockCount,
	}, nil
}

// ReadBlock verifies and returns one block of a sealed volume.
func (g *VerityTreeGuard) ReadBlock(volumeID string, index int) (ReadResult, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return ReadResult{}, ErrVolumeNotFound
	}
	if !volume.Sealed {
		return ReadResult{}, ErrVolumeNotSealed
	}
	if index < 0 || index >= volume.BlockCount {
		return ReadResult{}, ErrBlockNotFound
	}
	if _, damaged := volume.Damaged[index]; damaged {
		return ReadResult{}, ErrBlockDamaged
	}
	if volume.Cached[index] {
		g.cacheHits++
		return ReadResult{
			VolumeID:   volume.ID,
			BlockIndex: index,
			Data:       cloneBytes(volume.Blocks[index]),
			Verified:   true,
			Nodes:      0,
			CacheHit:   true,
		}, nil
	}

	pathNodes := treeDepth(volume.BlockCount) + 1
	if g.cfg.MaxNodesPerRead > 0 && pathNodes > g.cfg.MaxNodesPerRead {
		return ReadResult{}, ErrVerificationBudget
	}

	g.verifications++
	return g.verifyAndReturnLocked(volume, index)
}

// CorruptBlock replaces one block image and invalidates its cached verdict.
func (g *VerityTreeGuard) CorruptBlock(volumeID string, index int, data []byte) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return ErrVolumeNotFound
	}
	if !volume.Sealed {
		return ErrVolumeNotSealed
	}
	if index < 0 || index >= volume.BlockCount {
		return ErrBlockNotFound
	}
	if len(data) != volume.BlockSize {
		return ErrInvalidRequest
	}

	volume.Blocks[index] = cloneBytes(data)
	delete(volume.Cached, index)
	return nil
}

// CorruptNode replaces one tree node hash and invalidates its subtree cache.
func (g *VerityTreeGuard) CorruptNode(volumeID string, nodeID int, hash string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return ErrVolumeNotFound
	}
	if !volume.Sealed {
		return ErrVolumeNotSealed
	}
	if nodeID < 0 || nodeID >= len(volume.NodeHashes) {
		return ErrNodeNotFound
	}
	if hash == "" {
		return ErrInvalidRequest
	}

	volume.NodeHashes[nodeID] = hash
	node := volume.Nodes[nodeID]
	for blockIndex := node.LeafStart; blockIndex < node.LeafEnd; blockIndex++ {
		delete(volume.Cached, blockIndex)
	}
	return nil
}

// ReplaceRoot changes the anchored root hash and starts a new generation.
func (g *VerityTreeGuard) ReplaceRoot(volumeID, rootHash string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return ErrVolumeNotFound
	}
	if !isHex64(rootHash) {
		return ErrInvalidRequest
	}
	if rootHash == volume.RootHash {
		return nil
	}

	volume.RootHash = rootHash
	volume.Generation++
	volume.Cached = make(map[int]bool)
	volume.Damaged = make(map[int]DamageRecord)
	g.appendEventLocked(volume, rootAuditBlockIndex, auditRootReplaced)
	return nil
}

// Root returns the current anchored root information.
func (g *VerityTreeGuard) Root(volumeID string) (RootInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return RootInfo{}, false
	}
	return RootInfo{
		VolumeID:   volume.ID,
		RootHash:   volume.RootHash,
		Generation: volume.Generation,
		Blocks:     volume.BlockCount,
	}, true
}

// DamageReport returns quarantined blocks of one volume.
func (g *VerityTreeGuard) DamageReport(volumeID string) []DamageRecord {
	g.mu.Lock()
	defer g.mu.Unlock()

	volume, ok := g.volumes[volumeID]
	if !ok {
		return nil
	}
	records := make([]DamageRecord, 0, len(volume.Damaged))
	for _, record := range volume.Damaged {
		records = append(records, record)
	}
	sort.Slice(records, func(i, j int) bool {
		return records[i].BlockIndex < records[j].BlockIndex
	})
	return records
}

// Stats reports volumes, blocks, damage and cache activity.
func (g *VerityTreeGuard) Stats() VerityStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := VerityStats{
		Volumes:       len(g.volumes),
		CacheHits:     g.cacheHits,
		Verifications: g.verifications,
		AuditEvents:   len(g.events),
	}
	for _, volume := range g.volumes {
		stats.Blocks += volume.BlockCount
		if volume.Sealed {
			stats.Sealed++
		}
		stats.Damaged += len(volume.Damaged)
	}
	return stats
}

// Snapshot exports volumes, trees, root generations, damage and audit records.
func (g *VerityTreeGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := snapshotEnvelope{
		Format:        snapshotFormat,
		Version:       snapshotVersion,
		Config:        g.cfg,
		Volumes:       make([]*volumeState, 0, len(g.volumes)),
		Events:        append([]VerityEvent(nil), g.events...),
		NextEventSeq:  g.nextEventSeq,
		CacheHits:     g.cacheHits,
		Verifications: g.verifications,
	}
	volumeIDs := make([]string, 0, len(g.volumes))
	for volumeID := range g.volumes {
		volumeIDs = append(volumeIDs, volumeID)
	}
	sort.Strings(volumeIDs)
	for _, volumeID := range volumeIDs {
		snapshot.Volumes = append(snapshot.Volumes, g.volumes[volumeID])
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	return data, nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *VerityTreeGuard) Restore(data []byte) error {
	snapshot, err := decodeSnapshot(data)
	if err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.cfg = snapshot.Config
	g.volumes = make(map[string]*volumeState, len(snapshot.Volumes))
	for _, volume := range snapshot.Volumes {
		g.volumes[volume.ID] = volume
	}
	g.events = snapshot.Events
	if g.events == nil {
		g.events = make([]VerityEvent, 0)
	}
	g.nextEventSeq = snapshot.NextEventSeq
	g.cacheHits = snapshot.CacheHits
	g.verifications = snapshot.Verifications
	return nil
}

func (g *VerityTreeGuard) verifyAndReturnLocked(volume *volumeState, index int) (ReadResult, error) {
	computedLeaf := hashBlock(volume.Blocks[index])
	if computedLeaf != volume.NodeHashes[index] {
		g.quarantineNodeLocked(volume, index, auditLeafMismatch, "leaf hash mismatch")
		return ReadResult{}, ErrBlockDamaged
	}

	currentID := index
	currentHash := computedLeaf
	nodesVisited := 1
	for volume.Nodes[currentID].Parent != -1 {
		parentID := volume.Nodes[currentID].Parent
		parent := volume.Nodes[parentID]
		var leftHash, rightHash string
		if currentID == parent.Left {
			leftHash = currentHash
			rightHash = volume.NodeHashes[parent.Right]
		} else {
			leftHash = volume.NodeHashes[parent.Left]
			rightHash = currentHash
		}
		computedParent := combineNodeHashes(leftHash, rightHash)
		nodesVisited++
		if computedParent != volume.NodeHashes[parentID] {
			g.quarantineNodeLocked(volume, parentID, auditNodeMismatch, fmt.Sprintf("tree node %d hash mismatch", parentID))
			return ReadResult{}, ErrBlockDamaged
		}
		currentID = parentID
		currentHash = computedParent
	}

	if currentHash != volume.RootHash {
		g.appendEventLocked(volume, index, auditRootMismatch)
		return ReadResult{}, ErrRootMismatch
	}

	volume.Cached[index] = true
	return ReadResult{
		VolumeID:   volume.ID,
		BlockIndex: index,
		Data:       cloneBytes(volume.Blocks[index]),
		Verified:   true,
		Nodes:      nodesVisited,
		CacheHit:   false,
	}, nil
}

func (g *VerityTreeGuard) quarantineNodeLocked(volume *volumeState, nodeID int, action, reason string) {
	node := volume.Nodes[nodeID]
	now := g.currentTime()
	for blockIndex := node.LeafStart; blockIndex < node.LeafEnd; blockIndex++ {
		record := DamageRecord{
			VolumeID:   volume.ID,
			BlockIndex: blockIndex,
			NodeID:     nodeID,
			Reason:     reason,
			At:         now,
		}
		volume.Damaged[blockIndex] = record
		g.appendEventLocked(volume, blockIndex, action)
	}
}

func (g *VerityTreeGuard) appendEventLocked(volume *volumeState, blockIndex int, action string) {
	g.nextEventSeq++
	g.events = append(g.events, VerityEvent{
		Seq:        g.nextEventSeq,
		VolumeID:   volume.ID,
		BlockIndex: blockIndex,
		Action:     action,
		At:         g.currentTime(),
	})
}

func (g *VerityTreeGuard) currentTime() time.Time {
	if g.now.IsZero() {
		return time.Now().UTC()
	}
	return g.now
}

func buildHashTree(volume *volumeState) {
	blockCount := volume.BlockCount
	nodeCount := 2*blockCount - 1
	volume.Nodes = make([]treeNode, nodeCount)
	volume.NodeHashes = make([]string, nodeCount)

	for index := 0; index < blockCount; index++ {
		volume.Nodes[index] = treeNode{
			ID:        index,
			Level:     0,
			Parent:    -1,
			Left:      -1,
			Right:     -1,
			LeafStart: index,
			LeafEnd:   index + 1,
		}
		volume.NodeHashes[index] = hashBlock(volume.Blocks[index])
	}

	nextID := blockCount
	childStart := 0
	childCount := blockCount
	level := 1
	for childCount > 1 {
		parentCount := childCount / 2
		parentStart := nextID
		for offset := 0; offset < parentCount; offset++ {
			leftID := childStart + 2*offset
			rightID := leftID + 1
			parentID := nextID
			nextID++

			volume.Nodes[parentID] = treeNode{
				ID:        parentID,
				Level:     level,
				Parent:    -1,
				Left:      leftID,
				Right:     rightID,
				LeafStart: volume.Nodes[leftID].LeafStart,
				LeafEnd:   volume.Nodes[rightID].LeafEnd,
			}
			volume.Nodes[leftID].Parent = parentID
			volume.Nodes[rightID].Parent = parentID
			volume.NodeHashes[parentID] = combineNodeHashes(
				volume.NodeHashes[leftID],
				volume.NodeHashes[rightID],
			)
		}
		childStart = parentStart
		childCount = parentCount
		level++
	}
}

func decodeSnapshot(data []byte) (*snapshotEnvelope, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ErrBadSnapshot
	}

	var snapshot snapshotEnvelope
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Format != snapshotFormat || snapshot.Version != snapshotVersion {
		return nil, ErrBadSnapshot
	}
	if snapshot.CacheHits < 0 || snapshot.Verifications < 0 || snapshot.NextEventSeq < 0 {
		return nil, ErrBadSnapshot
	}
	if snapshot.Volumes == nil {
		snapshot.Volumes = make([]*volumeState, 0)
	}

	seenVolumes := make(map[string]struct{}, len(snapshot.Volumes))
	for _, volume := range snapshot.Volumes {
		if err := validateVolumeSnapshot(volume, seenVolumes); err != nil {
			return nil, err
		}
	}
	if snapshot.NextEventSeq != len(snapshot.Events) {
		return nil, ErrBadSnapshot
	}
	for index, event := range snapshot.Events {
		if event.Seq != index+1 || event.Action == "" || strings.TrimSpace(event.VolumeID) == "" {
			return nil, ErrBadSnapshot
		}
		if _, ok := seenVolumes[event.VolumeID]; !ok {
			return nil, ErrBadSnapshot
		}
	}
	return &snapshot, nil
}

func validateVolumeSnapshot(volume *volumeState, seen map[string]struct{}) error {
	if volume == nil || strings.TrimSpace(volume.ID) == "" {
		return ErrBadSnapshot
	}
	if _, exists := seen[volume.ID]; exists {
		return ErrBadSnapshot
	}
	seen[volume.ID] = struct{}{}

	if volume.BlockCount <= 0 || !isPowerOfTwo(volume.BlockCount) || volume.BlockSize <= 0 {
		return ErrBadSnapshot
	}
	if len(volume.Blocks) != volume.BlockCount || len(volume.Written) != volume.BlockCount {
		return ErrBadSnapshot
	}
	for index, block := range volume.Blocks {
		if block != nil && len(block) != volume.BlockSize {
			return ErrBadSnapshot
		}
		if volume.Written[index] && (block == nil || len(block) != volume.BlockSize) {
			return ErrBadSnapshot
		}
	}

	nodeCount := 2*volume.BlockCount - 1
	if volume.Sealed {
		if volume.Generation < 1 || !isHex64(volume.RootHash) {
			return ErrBadSnapshot
		}
		for _, written := range volume.Written {
			if !written {
				return ErrBadSnapshot
			}
		}
		if len(volume.NodeHashes) != nodeCount || len(volume.Nodes) != nodeCount {
			return ErrBadSnapshot
		}
		for nodeID, hash := range volume.NodeHashes {
			if hash == "" || volume.Nodes[nodeID].ID != nodeID {
				return ErrBadSnapshot
			}
		}
		if err := validateNodeReferences(volume); err != nil {
			return err
		}
		if volume.Damaged == nil {
			volume.Damaged = make(map[int]DamageRecord)
		}
		for blockIndex, record := range volume.Damaged {
			if blockIndex < 0 || blockIndex >= volume.BlockCount || record.BlockIndex != blockIndex ||
				record.VolumeID != volume.ID || record.NodeID < 0 || record.NodeID >= nodeCount ||
				record.Reason == "" {
				return ErrBadSnapshot
			}
			node := volume.Nodes[record.NodeID]
			if blockIndex < node.LeafStart || blockIndex >= node.LeafEnd {
				return ErrBadSnapshot
			}
		}
		if volume.Cached == nil {
			volume.Cached = make(map[int]bool)
		}
		for blockIndex, cached := range volume.Cached {
			if blockIndex < 0 || blockIndex >= volume.BlockCount || !cached {
				return ErrBadSnapshot
			}
		}
		return nil
	}

	if volume.Generation != 0 || volume.RootHash != "" || len(volume.NodeHashes) != 0 || len(volume.Nodes) != 0 {
		return ErrBadSnapshot
	}
	if len(volume.Damaged) != 0 || len(volume.Cached) != 0 {
		return ErrBadSnapshot
	}
	return nil
}

func validateNodeReferences(volume *volumeState) error {
	count := volume.BlockCount
	nodes := volume.Nodes
	rootID := len(nodes) - 1

	for index := 0; index < count; index++ {
		node := nodes[index]
		if node.ID != index || node.Level != 0 || node.Parent < -1 || node.Left != -1 || node.Right != -1 ||
			node.LeafStart != index || node.LeafEnd != index+1 {
			return ErrBadSnapshot
		}
		if count == 1 {
			if node.Parent != -1 {
				return ErrBadSnapshot
			}
			continue
		}
		if node.Parent < count || node.Parent >= len(nodes) {
			return ErrBadSnapshot
		}
	}

	for nodeID := count; nodeID < len(nodes); nodeID++ {
		node := nodes[nodeID]
		if node.ID != nodeID || node.Left < 0 || node.Right < 0 || node.Left != node.Right &&
			(node.Left >= nodeID || node.Right >= nodeID) {
			return ErrBadSnapshot
		}
		if nodeID == rootID {
			if node.Parent != -1 {
				return ErrBadSnapshot
			}
		} else if node.Parent <= nodeID || node.Parent >= len(nodes) {
			return ErrBadSnapshot
		}
		left := nodes[node.Left]
		right := nodes[node.Right]
		if left.Parent != nodeID || right.Parent != nodeID {
			return ErrBadSnapshot
		}
		if node.LeafStart != left.LeafStart || node.LeafEnd != right.LeafEnd ||
			right.LeafStart != left.LeafEnd || node.LeafStart >= node.LeafEnd {
			return ErrBadSnapshot
		}
	}

	for nodeID := 0; nodeID < len(nodes); nodeID++ {
		current := nodeID
		for steps := 0; steps <= len(nodes); steps++ {
			if current == rootID {
				break
			}
			parent := nodes[current].Parent
			if parent < 0 || parent >= len(nodes) {
				return ErrBadSnapshot
			}
			if nodes[parent].Left != current && nodes[parent].Right != current {
				return ErrBadSnapshot
			}
			current = parent
		}
		if current != rootID {
			return ErrBadSnapshot
		}
	}
	return nil
}

func hashBlock(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func combineNodeHashes(left, right string) string {
	hasher := sha256.New()
	if decoded, err := hex.DecodeString(left); err == nil {
		_, _ = hasher.Write(decoded)
	} else {
		_, _ = hasher.Write([]byte(left))
	}
	if decoded, err := hex.DecodeString(right); err == nil {
		_, _ = hasher.Write(decoded)
	} else {
		_, _ = hasher.Write([]byte(right))
	}
	return hex.EncodeToString(hasher.Sum(nil))
}

func treeDepth(blockCount int) int {
	depth := 0
	for count := blockCount; count > 1; count >>= 1 {
		depth++
	}
	return depth
}

func isPowerOfTwo(value int) bool {
	return value > 0 && value&(value-1) == 0
}

func isHex64(value string) bool {
	if len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func cloneBytes(data []byte) []byte {
	return append([]byte(nil), data...)
}
