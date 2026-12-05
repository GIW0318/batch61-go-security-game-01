package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering and consuming relay state records.
var (
	ErrInvalidRequest         = errors.New("invalid request")
	ErrTargetNotAllowed       = errors.New("target not allowed")
	ErrRelayValueTooLong      = errors.New("relay state value too long")
	ErrRequestExists          = errors.New("relay state request already registered")
	ErrRequestNotFound        = errors.New("relay state request not found")
	ErrTargetMismatch         = errors.New("relay state target mismatch")
	ErrRelayBudget            = errors.New("relay state record budget exhausted")
	ErrRelayExpired           = errors.New("relay state expired")
	ErrRelayDiscarded         = errors.New("relay state discarded")
	ErrRequestAlreadyConsumed = errors.New("relay state already consumed")
	ErrBadSnapshot            = errors.New("malformed relay state snapshot")
)

// RelayPhase is the state of one relay state record.
type RelayPhase string

const (
	// RelayPending marks a record still waiting for its receipt.
	RelayPending RelayPhase = "pending"
	// RelayConsumed marks a record returned by a successful receipt.
	RelayConsumed RelayPhase = "consumed"
	// RelayDiscarded marks a record dropped by an error receipt.
	RelayDiscarded RelayPhase = "discarded"
	// RelayExpired marks a record past its expiry step.
	RelayExpired RelayPhase = "expired"
)

// CourierConfig carries the value byte limit and the live record bound.
type CourierConfig struct {
	MaxValueBytes int
	MaxRecords    int
}

// RelayRecord is one registered relay state value and its destination.
type RelayRecord struct {
	RequestID      string
	Value          string
	Target         string
	Phase          RelayPhase
	RegisteredStep uint64
	ExpiresAtStep  uint64
}

// CourierStats reports the relay record occupancy.
type CourierStats struct {
	Pending     int
	Consumed    int
	Discarded   int
	Expired     int
	Records     int
	StoredBytes int
	Step        uint64
}

// RelayStateCourier owns the relay state whitelist and the registered records.
type RelayStateCourier struct {
	cfg  CourierConfig
	mu   sync.Mutex
	step uint64
}

// NewRelayStateCourier builds an empty courier with the given limits.
func NewRelayStateCourier(cfg CourierConfig) *RelayStateCourier {
	return &RelayStateCourier{cfg: cfg}
}

// Config returns the limits the courier was built with.
func (c *RelayStateCourier) Config() CourierConfig {
	return c.cfg
}

// SetStep moves the logical step used for expiry decisions.
func (c *RelayStateCourier) SetStep(step uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.step = step
}

// Step returns the current logical step.
func (c *RelayStateCourier) Step() uint64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.step
}

// SetWhitelist replaces the exact destination whitelist.
func (c *RelayStateCourier) SetWhitelist(targets []string) error {
	return errNotImplemented
}

// Whitelist returns the current destination whitelist in registration order.
func (c *RelayStateCourier) Whitelist() []string {
	return nil
}

// Register records one relay state value for a request identifier.
func (c *RelayStateCourier) Register(requestID, value, target string, ttlSteps int) (RelayRecord, error) {
	return RelayRecord{}, errNotImplemented
}

// Consume returns the relay state of one successful receipt and closes the
// record; an error receipt discards the record without returning its value.
func (c *RelayStateCourier) Consume(requestID, target string, success bool) (RelayRecord, error) {
	return RelayRecord{}, errNotImplemented
}

// Inspect returns one relay record without consuming it.
func (c *RelayStateCourier) Inspect(requestID string) (RelayRecord, bool) {
	return RelayRecord{}, false
}

// PurgeExpired removes expired records and returns how many were removed.
func (c *RelayStateCourier) PurgeExpired() int {
	return 0
}

// Stats reports the relay record occupancy.
func (c *RelayStateCourier) Stats() CourierStats {
	return CourierStats{}
}

// Snapshot exports the configuration, whitelist, logical step and records.
func (c *RelayStateCourier) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the courier state from a snapshot.
func (c *RelayStateCourier) Restore(data []byte) error {
	return errNotImplemented
}
