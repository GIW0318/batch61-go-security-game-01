package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while registering gems and equipment and while binding,
// replacing or removing socketed gems.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrGemFamilyMismatch = errors.New("gem family mismatch")
	ErrBackpackFull      = errors.New("backpack full")
	ErrEquipmentExists   = errors.New("equipment already exists")
	ErrEquipmentNotFound = errors.New("equipment not found")
	ErrGemNotFound       = errors.New("gem not found")
	ErrInsufficientGems  = errors.New("insufficient gems")
	ErrSocketOccupied    = errors.New("socket occupied")
	ErrSocketEmpty       = errors.New("socket empty")
	ErrFamilyLimit       = errors.New("gem family limit reached")
	ErrBadSnapshot       = errors.New("malformed gem snapshot")
)

// SocketConfig carries the socket, family and backpack bounds plus the
// percentage of a gem returned after removal. A non-positive bound means no
// bound.
type SocketConfig struct {
	MaxSockets    int
	MaxFamilyGems int
	BackpackSlots int
	ReturnPercent int
}

// GemStack is one gem stack held in the backpack.
type GemStack struct {
	GemID    string
	Family   string
	Quantity int
}

// GemSocket reports one socket of an equipment.
type GemSocket struct {
	Index    int
	GemID    string
	Family   string
	Quantity int
	Filled   bool
}

// Equipment describes one equipment and its sockets.
type Equipment struct {
	EquipmentID string
	Sockets     []GemSocket
}

// BindResult is returned by Bind and Replace for a fresh settlement or a
// replay.
type BindResult struct {
	RequestID     string
	EquipmentID   string
	SocketIndex   int
	GemID         string
	Family        string
	Quantity      int
	ReplacedGemID string
	Replay        bool
}

// RemoveResult is returned by Remove for a fresh settlement or a replay.
type RemoveResult struct {
	RequestID   string
	EquipmentID string
	SocketIndex int
	GemID       string
	Returned    int
	Replay      bool
}

// SocketStats reports equipment, socket and backpack occupancy.
type SocketStats struct {
	Equipments     int
	Sockets        int
	Filled         int
	BackpackStacks int
	BackpackGems   int
	Binds          int
	Replaces       int
	Removes        int
}

type equipmentState struct {
	equipmentID string
	sockets     []GemSocket
}

type requestRecord struct {
	bind   *BindResult
	remove *RemoveResult
}

const (
	snapshotMagic   = "gsb/batch61-go-game-dev-04/socket-gem-binder"
	snapshotVersion = 1
)

type snapshotDTO struct {
	Magic      string        `json:"magic"`
	Version    int           `json:"version"`
	Config     SocketConfig  `json:"config"`
	Backpack   []GemStack    `json:"backpack"`
	Equipments []Equipment   `json:"equipments"`
	Requests   []snapshotReq `json:"requests"`
	Binds      int           `json:"binds"`
	Replaces   int           `json:"replaces"`
	Removes    int           `json:"removes"`
}

type snapshotReq struct {
	RequestID string        `json:"request_id"`
	Bind      *BindResult   `json:"bind,omitempty"`
	Remove    *RemoveResult `json:"remove,omitempty"`
}

// SocketGemBinder owns the backpack, equipment sockets and request records.
type SocketGemBinder struct {
	cfg       SocketConfig
	mu        sync.Mutex
	backpack  map[string]*GemStack
	equipment map[string]*equipmentState
	requests  map[string]*requestRecord
	binds     int
	replaces  int
	removes   int
}

// NewSocketGemBinder builds an empty binder with the given bounds.
func NewSocketGemBinder(cfg SocketConfig) *SocketGemBinder {
	return &SocketGemBinder{
		cfg:       cfg,
		backpack:  make(map[string]*GemStack),
		equipment: make(map[string]*equipmentState),
		requests:  make(map[string]*requestRecord),
	}
}

// Config returns the bounds the binder was built with.
func (b *SocketGemBinder) Config() SocketConfig {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.cfg
}

func (b *SocketGemBinder) ensureLocked() {
	if b.backpack == nil {
		b.backpack = make(map[string]*GemStack)
	}
	if b.equipment == nil {
		b.equipment = make(map[string]*equipmentState)
	}
	if b.requests == nil {
		b.requests = make(map[string]*requestRecord)
	}
}

// discountQuantity returns the discounted quantity using floor rounding.
func discountQuantity(quantity, percent int) int {
	if quantity <= 0 || percent <= 0 {
		return 0
	}
	return quantity * percent / 100
}

// liveBackpackCountLocked counts stacks that currently hold gems. A stack
// whose quantity reached zero is retained only as an identity tombstone and
// no longer occupies a backpack slot.
func (b *SocketGemBinder) liveBackpackCountLocked() int {
	count := 0
	for _, stack := range b.backpack {
		if stack.Quantity > 0 {
			count++
		}
	}
	return count
}

// backpackRoomForLocked reports whether a returned quantity of gemID fits. A
// live stack merges into it; a missing or depleted identifier needs a free
// slot.
func (b *SocketGemBinder) backpackRoomForLocked(gemID string, returned int) bool {
	if returned <= 0 {
		return true
	}
	if stack, exists := b.backpack[gemID]; exists && stack.Quantity > 0 {
		return true
	}
	return b.cfg.BackpackSlots <= 0 || b.liveBackpackCountLocked() < b.cfg.BackpackSlots
}

// familySocketCountLocked counts filled sockets carrying family, skipping
// exceptIndex so a replace accounts for the old socket removal first. Each
// socket is one family-gem entry regardless of its stack quantity.
func (b *SocketGemBinder) familySocketCountLocked(equipmentID, family string, exceptIndex int) int {
	eq := b.equipment[equipmentID]
	if eq == nil {
		return 0
	}
	count := 0
	for index := range eq.sockets {
		if index == exceptIndex {
			continue
		}
		socket := &eq.sockets[index]
		if socket.Filled && socket.Family == family {
			count++
		}
	}
	return count
}

func replayBind(record *BindResult) BindResult {
	result := *record
	result.Replay = true
	return result
}

func replayRemove(record *RemoveResult) RemoveResult {
	result := *record
	result.Replay = true
	return result
}

// AddGem adds gems to the backpack, merging stacks with the same identifier.
func (b *SocketGemBinder) AddGem(gemID, family string, quantity int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if gemID == "" || family == "" || quantity <= 0 {
		return ErrInvalidRequest
	}
	if stack, exists := b.backpack[gemID]; exists {
		if stack.Family != family {
			return ErrGemFamilyMismatch
		}
		stack.Quantity += quantity
		return nil
	}
	if b.cfg.BackpackSlots > 0 && b.liveBackpackCountLocked() >= b.cfg.BackpackSlots {
		return ErrBackpackFull
	}
	b.backpack[gemID] = &GemStack{GemID: gemID, Family: family, Quantity: quantity}
	return nil
}

// Backpack returns the live backpack stacks sorted by gem identifier as a
// read-only snapshot copy.
func (b *SocketGemBinder) Backpack() []GemStack {
	b.mu.Lock()
	defer b.mu.Unlock()

	ids := make([]string, 0, len(b.backpack))
	for gemID, stack := range b.backpack {
		if stack.Quantity > 0 {
			ids = append(ids, gemID)
		}
	}
	sort.Strings(ids)

	stacks := make([]GemStack, 0, len(ids))
	for _, gemID := range ids {
		stacks = append(stacks, *b.backpack[gemID])
	}
	return stacks
}

// RegisterEquipment registers one equipment with empty sockets.
func (b *SocketGemBinder) RegisterEquipment(equipmentID string, socketCount int) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if equipmentID == "" || socketCount <= 0 ||
		(b.cfg.MaxSockets > 0 && socketCount > b.cfg.MaxSockets) {
		return ErrInvalidRequest
	}
	if _, exists := b.equipment[equipmentID]; exists {
		return ErrEquipmentExists
	}
	sockets := make([]GemSocket, socketCount)
	for index := range sockets {
		sockets[index] = GemSocket{Index: index}
	}
	b.equipment[equipmentID] = &equipmentState{equipmentID: equipmentID, sockets: sockets}
	return nil
}

// Bind installs a gem quantity into one empty socket.
func (b *SocketGemBinder) Bind(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if record, exists := b.requests[requestID]; exists && record.bind != nil {
		return replayBind(record.bind), nil
	}
	if requestID == "" || equipmentID == "" || gemID == "" || quantity <= 0 {
		return BindResult{}, ErrInvalidRequest
	}
	eq, exists := b.equipment[equipmentID]
	if !exists {
		return BindResult{}, ErrEquipmentNotFound
	}
	if socketIndex < 0 || socketIndex >= len(eq.sockets) {
		return BindResult{}, ErrInvalidRequest
	}
	stack, exists := b.backpack[gemID]
	if !exists {
		return BindResult{}, ErrGemNotFound
	}
	if quantity > stack.Quantity {
		return BindResult{}, ErrInsufficientGems
	}
	socket := &eq.sockets[socketIndex]
	if socket.Filled {
		return BindResult{}, ErrSocketOccupied
	}
	family := stack.Family
	if b.cfg.MaxFamilyGems > 0 &&
		b.familySocketCountLocked(equipmentID, family, -1)+1 > b.cfg.MaxFamilyGems {
		return BindResult{}, ErrFamilyLimit
	}

	stack.Quantity -= quantity
	socket.Filled = true
	socket.GemID = gemID
	socket.Family = family
	socket.Quantity = quantity

	b.binds++
	result := BindResult{
		RequestID:   requestID,
		EquipmentID: equipmentID,
		SocketIndex: socketIndex,
		GemID:       gemID,
		Family:      family,
		Quantity:    quantity,
	}
	b.requests[requestID] = &requestRecord{bind: &result}
	return result, nil
}

// Replace swaps the gem of one filled socket with a gem from the backpack.
// Every precondition is checked before any state change, so a failed replace
// leaves the slot, backpack and request records untouched.
func (b *SocketGemBinder) Replace(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if record, exists := b.requests[requestID]; exists && record.bind != nil {
		return replayBind(record.bind), nil
	}
	if requestID == "" || equipmentID == "" || gemID == "" || quantity <= 0 {
		return BindResult{}, ErrInvalidRequest
	}
	eq, exists := b.equipment[equipmentID]
	if !exists {
		return BindResult{}, ErrEquipmentNotFound
	}
	if socketIndex < 0 || socketIndex >= len(eq.sockets) {
		return BindResult{}, ErrInvalidRequest
	}
	socket := &eq.sockets[socketIndex]
	if !socket.Filled {
		return BindResult{}, ErrSocketEmpty
	}
	newStack, exists := b.backpack[gemID]
	if !exists {
		return BindResult{}, ErrGemNotFound
	}
	if quantity > newStack.Quantity {
		return BindResult{}, ErrInsufficientGems
	}

	oldGemID := socket.GemID
	oldFamily := socket.Family
	returned := discountQuantity(socket.Quantity, b.cfg.ReturnPercent)
	if !b.backpackRoomForLocked(oldGemID, returned) {
		return BindResult{}, ErrBackpackFull
	}
	if b.cfg.MaxFamilyGems > 0 &&
		b.familySocketCountLocked(equipmentID, newStack.Family, socketIndex)+1 > b.cfg.MaxFamilyGems {
		return BindResult{}, ErrFamilyLimit
	}

	newStack.Quantity -= quantity
	if returned > 0 {
		if oldStack, exists := b.backpack[oldGemID]; exists {
			oldStack.Quantity += returned
		} else {
			b.backpack[oldGemID] = &GemStack{GemID: oldGemID, Family: oldFamily, Quantity: returned}
		}
	}
	socket.GemID = gemID
	socket.Family = newStack.Family
	socket.Quantity = quantity

	b.replaces++
	result := BindResult{
		RequestID:     requestID,
		EquipmentID:   equipmentID,
		SocketIndex:   socketIndex,
		GemID:         gemID,
		Family:        newStack.Family,
		Quantity:      quantity,
		ReplacedGemID: oldGemID,
	}
	b.requests[requestID] = &requestRecord{bind: &result}
	return result, nil
}

// Remove clears one filled socket and returns the discounted gem quantity.
func (b *SocketGemBinder) Remove(requestID, equipmentID string, socketIndex int) (RemoveResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ensureLocked()

	if record, exists := b.requests[requestID]; exists && record.remove != nil {
		return replayRemove(record.remove), nil
	}
	if requestID == "" || equipmentID == "" {
		return RemoveResult{}, ErrInvalidRequest
	}
	eq, exists := b.equipment[equipmentID]
	if !exists {
		return RemoveResult{}, ErrEquipmentNotFound
	}
	if socketIndex < 0 || socketIndex >= len(eq.sockets) {
		return RemoveResult{}, ErrInvalidRequest
	}
	socket := &eq.sockets[socketIndex]
	if !socket.Filled {
		return RemoveResult{}, ErrSocketEmpty
	}

	gemID := socket.GemID
	family := socket.Family
	returned := discountQuantity(socket.Quantity, b.cfg.ReturnPercent)
	if !b.backpackRoomForLocked(gemID, returned) {
		return RemoveResult{}, ErrBackpackFull
	}

	if returned > 0 {
		if stack, exists := b.backpack[gemID]; exists {
			stack.Quantity += returned
		} else {
			b.backpack[gemID] = &GemStack{GemID: gemID, Family: family, Quantity: returned}
		}
	}
	socket.Filled = false
	socket.GemID = ""
	socket.Family = ""
	socket.Quantity = 0

	b.removes++
	result := RemoveResult{
		RequestID:   requestID,
		EquipmentID: equipmentID,
		SocketIndex: socketIndex,
		GemID:       gemID,
		Returned:    returned,
	}
	b.requests[requestID] = &requestRecord{remove: &result}
	return result, nil
}

// Inspect returns the current sockets of one equipment as a copy.
func (b *SocketGemBinder) Inspect(equipmentID string) (Equipment, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	eq, exists := b.equipment[equipmentID]
	if !exists {
		return Equipment{}, false
	}
	sockets := make([]GemSocket, len(eq.sockets))
	copy(sockets, eq.sockets)
	return Equipment{EquipmentID: eq.equipmentID, Sockets: sockets}, true
}

// Stats reports equipment, socket and backpack occupancy plus settlement
// counters.
func (b *SocketGemBinder) Stats() SocketStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := SocketStats{
		Equipments:     len(b.equipment),
		BackpackStacks: b.liveBackpackCountLocked(),
		Binds:          b.binds,
		Replaces:       b.replaces,
		Removes:        b.removes,
	}
	for _, eq := range b.equipment {
		stats.Sockets += len(eq.sockets)
		for index := range eq.sockets {
			if eq.sockets[index].Filled {
				stats.Filled++
			}
		}
	}
	for _, stack := range b.backpack {
		stats.BackpackGems += stack.Quantity
	}
	return stats
}

// Snapshot exports the config, backpack, equipment sockets and request records.
func (b *SocketGemBinder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	dto := snapshotDTO{
		Magic:      snapshotMagic,
		Version:    snapshotVersion,
		Config:     b.cfg,
		Backpack:   make([]GemStack, 0, b.liveBackpackCountLocked()),
		Equipments: make([]Equipment, 0, len(b.equipment)),
		Requests:   make([]snapshotReq, 0, len(b.requests)),
		Binds:      b.binds,
		Replaces:   b.replaces,
		Removes:    b.removes,
	}

	gemIDs := make([]string, 0, len(b.backpack))
	for gemID, stack := range b.backpack {
		if stack.Quantity > 0 {
			gemIDs = append(gemIDs, gemID)
		}
	}
	sort.Strings(gemIDs)
	for _, gemID := range gemIDs {
		dto.Backpack = append(dto.Backpack, *b.backpack[gemID])
	}

	equipmentIDs := make([]string, 0, len(b.equipment))
	for equipmentID := range b.equipment {
		equipmentIDs = append(equipmentIDs, equipmentID)
	}
	sort.Strings(equipmentIDs)
	for _, equipmentID := range equipmentIDs {
		eq := b.equipment[equipmentID]
		sockets := make([]GemSocket, len(eq.sockets))
		copy(sockets, eq.sockets)
		dto.Equipments = append(dto.Equipments, Equipment{
			EquipmentID: eq.equipmentID,
			Sockets:     sockets,
		})
	}

	requestIDs := make([]string, 0, len(b.requests))
	for requestID := range b.requests {
		requestIDs = append(requestIDs, requestID)
	}
	sort.Strings(requestIDs)
	for _, requestID := range requestIDs {
		record := b.requests[requestID]
		dto.Requests = append(dto.Requests, snapshotReq{
			RequestID: requestID,
			Bind:      record.bind,
			Remove:    record.remove,
		})
	}

	data, err := json.Marshal(dto)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole binder state from a snapshot. A rejected payload
// leaves the current state untouched.
func (b *SocketGemBinder) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var dto snapshotDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return ErrBadSnapshot
	}
	if dto.Magic != snapshotMagic || dto.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&dto); err != nil {
		return ErrBadSnapshot
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	backpack := make(map[string]*GemStack, len(dto.Backpack))
	for index := range dto.Backpack {
		stack := dto.Backpack[index]
		backpack[stack.GemID] = &GemStack{
			GemID:    stack.GemID,
			Family:   stack.Family,
			Quantity: stack.Quantity,
		}
	}

	equipment := make(map[string]*equipmentState, len(dto.Equipments))
	for _, eq := range dto.Equipments {
		sockets := make([]GemSocket, len(eq.Sockets))
		copy(sockets, eq.Sockets)
		equipment[eq.EquipmentID] = &equipmentState{
			equipmentID: eq.EquipmentID,
			sockets:     sockets,
		}
	}

	requests := make(map[string]*requestRecord, len(dto.Requests))
	for _, req := range dto.Requests {
		requests[req.RequestID] = &requestRecord{bind: req.Bind, remove: req.Remove}
	}

	b.cfg = dto.Config
	b.backpack = backpack
	b.equipment = equipment
	b.requests = requests
	b.binds = dto.Binds
	b.replaces = dto.Replaces
	b.removes = dto.Removes
	return nil
}

func validateSnapshot(dto *snapshotDTO) error {
	seenGems := make(map[string]struct{}, len(dto.Backpack))
	for _, stack := range dto.Backpack {
		if stack.GemID == "" || stack.Family == "" || stack.Quantity <= 0 {
			return errors.New("invalid backpack stack")
		}
		if _, duplicate := seenGems[stack.GemID]; duplicate {
			return errors.New("duplicate backpack stack")
		}
		seenGems[stack.GemID] = struct{}{}
	}

	seenEquipment := make(map[string]struct{}, len(dto.Equipments))
	for _, eq := range dto.Equipments {
		if eq.EquipmentID == "" || len(eq.Sockets) == 0 {
			return errors.New("invalid equipment")
		}
		if _, duplicate := seenEquipment[eq.EquipmentID]; duplicate {
			return errors.New("duplicate equipment")
		}
		seenEquipment[eq.EquipmentID] = struct{}{}
		for index, socket := range eq.Sockets {
			if socket.Index != index {
				return errors.New("socket index mismatch")
			}
			if socket.Filled && (socket.GemID == "" || socket.Family == "" || socket.Quantity <= 0) {
				return errors.New("invalid filled socket")
			}
		}
	}

	seenRequests := make(map[string]struct{}, len(dto.Requests))
	for _, req := range dto.Requests {
		if req.RequestID == "" {
			return errors.New("invalid request")
		}
		if _, duplicate := seenRequests[req.RequestID]; duplicate {
			return errors.New("duplicate request")
		}
		seenRequests[req.RequestID] = struct{}{}
		if (req.Bind == nil) == (req.Remove == nil) {
			return errors.New("request record kind mismatch")
		}
	}
	return nil
}
