package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// SocketGemBinder owns the backpack, equipment sockets and request records.
type SocketGemBinder struct {
	cfg SocketConfig
	mu  sync.Mutex
}

// NewSocketGemBinder builds an empty binder with the given bounds.
func NewSocketGemBinder(cfg SocketConfig) *SocketGemBinder {
	return &SocketGemBinder{cfg: cfg}
}

// Config returns the bounds the binder was built with.
func (b *SocketGemBinder) Config() SocketConfig {
	return b.cfg
}

// AddGem adds gems to the backpack, merging stacks with the same identifier.
func (b *SocketGemBinder) AddGem(gemID, family string, quantity int) error {
	return errNotImplemented
}

// Backpack returns the backpack stacks sorted by gem identifier.
func (b *SocketGemBinder) Backpack() []GemStack {
	return nil
}

// RegisterEquipment registers one equipment with empty sockets.
func (b *SocketGemBinder) RegisterEquipment(equipmentID string, socketCount int) error {
	return errNotImplemented
}

// Bind installs a gem quantity into one empty socket.
func (b *SocketGemBinder) Bind(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error) {
	return BindResult{}, errNotImplemented
}

// Replace swaps the gem of one filled socket with a gem from the backpack.
func (b *SocketGemBinder) Replace(requestID, equipmentID string, socketIndex, quantity int, gemID string) (BindResult, error) {
	return BindResult{}, errNotImplemented
}

// Remove clears one filled socket and returns the discounted gem quantity.
func (b *SocketGemBinder) Remove(requestID, equipmentID string, socketIndex int) (RemoveResult, error) {
	return RemoveResult{}, errNotImplemented
}

// Inspect returns the current sockets of one equipment.
func (b *SocketGemBinder) Inspect(equipmentID string) (Equipment, bool) {
	return Equipment{}, false
}

// Stats reports equipment, socket and backpack occupancy.
func (b *SocketGemBinder) Stats() SocketStats {
	return SocketStats{}
}

// Snapshot exports the backpack, equipment sockets and request records.
func (b *SocketGemBinder) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole binder state from a snapshot.
func (b *SocketGemBinder) Restore(data []byte) error {
	return errNotImplemented
}
