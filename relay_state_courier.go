package task

import (
	"encoding/json"
	"errors"
	"sync"
)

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

// snapshotFormat is the marker used to recognise snapshots produced here.
const snapshotFormat = "relay-state-courier-v1"

type snapshotPayload struct {
	Format    string                 `json:"format"`
	Config    CourierConfig          `json:"config"`
	Step      uint64                 `json:"step"`
	Whitelist []string               `json:"whitelist"`
	Records   map[string]RelayRecord `json:"records"`
	Counters  terminalCounters       `json:"counters"`
}

type terminalCounters struct {
	Consumed  int
	Discarded int
	Expired   int
}

// RelayStateCourier owns the relay state whitelist and the registered records.
type RelayStateCourier struct {
	cfg       CourierConfig
	mu        sync.Mutex
	step      uint64
	whitelist []string
	allowed   map[string]struct{}
	records   map[string]RelayRecord
	counters  terminalCounters
}

// NewRelayStateCourier builds an empty courier with the given limits.
func NewRelayStateCourier(cfg CourierConfig) *RelayStateCourier {
	return &RelayStateCourier{
		cfg:     cfg,
		allowed: map[string]struct{}{},
		records: map[string]RelayRecord{},
	}
}

// Config returns the limits the courier was built with.
func (c *RelayStateCourier) Config() CourierConfig {
	c.mu.Lock()
	defer c.mu.Unlock()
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
	if len(targets) == 0 {
		return ErrInvalidRequest
	}
	next := make([]string, len(targets))
	seen := make(map[string]struct{}, len(targets))
	for i, target := range targets {
		if target == "" || target != trimSpace(target) {
			return ErrInvalidRequest
		}
		if _, ok := seen[target]; ok {
			return ErrInvalidRequest
		}
		seen[target] = struct{}{}
		next[i] = target
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.whitelist = next
	c.allowed = seen
	return nil
}

// Whitelist returns the current destination whitelist in registration order.
func (c *RelayStateCourier) Whitelist() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.whitelist) == 0 {
		return nil
	}
	out := make([]string, len(c.whitelist))
	copy(out, c.whitelist)
	return out
}

// Register records one relay state value for a request identifier.
func (c *RelayStateCourier) Register(requestID, value, target string, ttlSteps int) (RelayRecord, error) {
	if requestID == "" || requestID != trimSpace(requestID) ||
		target == "" || target != trimSpace(target) || ttlSteps <= 0 {
		return RelayRecord{}, ErrInvalidRequest
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if _, ok := c.allowed[target]; !ok {
		return RelayRecord{}, ErrTargetNotAllowed
	}
	if c.cfg.MaxValueBytes > 0 && len(value) > c.cfg.MaxValueBytes {
		return RelayRecord{}, ErrRelayValueTooLong
	}

	c.sweepExpiredLocked()

	if _, ok := c.records[requestID]; ok {
		return RelayRecord{}, ErrRequestExists
	}
	if c.cfg.MaxRecords > 0 {
		pending := 0
		for _, record := range c.records {
			if record.Phase == RelayPending {
				pending++
			}
		}
		if pending >= c.cfg.MaxRecords {
			return RelayRecord{}, ErrRelayBudget
		}
	}

	record := RelayRecord{
		RequestID:      requestID,
		Value:          value,
		Target:         target,
		Phase:          RelayPending,
		RegisteredStep: c.step,
		ExpiresAtStep:  c.step + uint64(ttlSteps),
	}
	c.records[requestID] = record
	return record, nil
}

// Consume returns the relay state of one successful receipt and closes the
// record; an error receipt discards the record without returning its value.
func (c *RelayStateCourier) Consume(requestID, target string, success bool) (RelayRecord, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sweepExpiredLocked()

	record, ok := c.records[requestID]
	if !ok {
		return RelayRecord{}, ErrRequestNotFound
	}

	switch record.Phase {
	case RelayConsumed, RelayDiscarded:
		return RelayRecord{}, ErrRequestAlreadyConsumed
	case RelayExpired:
		return RelayRecord{}, ErrRelayExpired
	}

	if record.Target != target {
		return RelayRecord{}, ErrTargetMismatch
	}

	if !success {
		record.Phase = RelayDiscarded
		c.records[requestID] = record
		c.counters.Discarded++
		return RelayRecord{}, ErrRelayDiscarded
	}

	record.Phase = RelayConsumed
	c.records[requestID] = record
	c.counters.Consumed++
	return record, nil
}

// Inspect returns one relay record without consuming it.
func (c *RelayStateCourier) Inspect(requestID string) (RelayRecord, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sweepExpiredLocked()

	record, ok := c.records[requestID]
	if !ok {
		return RelayRecord{}, false
	}
	return record, true
}

// PurgeExpired removes expired records and returns how many were removed.
func (c *RelayStateCourier) PurgeExpired() int {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sweepExpiredLocked()

	removed := 0
	for requestID, record := range c.records {
		if record.Phase == RelayExpired {
			delete(c.records, requestID)
			removed++
		}
	}
	return removed
}

// Stats reports the relay record occupancy.
func (c *RelayStateCourier) Stats() CourierStats {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sweepExpiredLocked()

	stats := CourierStats{
		Consumed:  c.counters.Consumed,
		Discarded: c.counters.Discarded,
		Expired:   c.counters.Expired,
		Records:   len(c.records),
		Step:      c.step,
	}
	for _, record := range c.records {
		stats.StoredBytes += len(record.Value)
		if record.Phase == RelayPending {
			stats.Pending++
		}
	}
	return stats
}

// Snapshot exports the configuration, whitelist, logical step and records.
func (c *RelayStateCourier) Snapshot() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.sweepExpiredLocked()

	payload := snapshotPayload{
		Format:    snapshotFormat,
		Config:    c.cfg,
		Step:      c.step,
		Whitelist: append([]string(nil), c.whitelist...),
		Records:   make(map[string]RelayRecord, len(c.records)),
		Counters:  c.counters,
	}
	for requestID, record := range c.records {
		payload.Records[requestID] = record
	}

	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the courier state from a snapshot.
func (c *RelayStateCourier) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Format != snapshotFormat || payload.Records == nil {
		return ErrBadSnapshot
	}

	whitelist := append([]string(nil), payload.Whitelist...)
	allowed := make(map[string]struct{}, len(whitelist))
	for _, target := range whitelist {
		if target == "" || target != trimSpace(target) {
			return ErrBadSnapshot
		}
		if _, ok := allowed[target]; ok {
			return ErrBadSnapshot
		}
		allowed[target] = struct{}{}
	}

	records := make(map[string]RelayRecord, len(payload.Records))
	for requestID, record := range payload.Records {
		if requestID == "" || record.RequestID != requestID {
			return ErrBadSnapshot
		}
		switch record.Phase {
		case RelayPending, RelayConsumed, RelayDiscarded, RelayExpired:
		default:
			return ErrBadSnapshot
		}
		records[requestID] = record
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	c.cfg = payload.Config
	c.step = payload.Step
	c.whitelist = whitelist
	c.allowed = allowed
	c.records = records
	c.counters = payload.Counters
	return nil
}

// sweepExpiredLocked flips pending records whose expiry step has been reached.
// The caller must hold c.mu.
func (c *RelayStateCourier) sweepExpiredLocked() {
	for requestID, record := range c.records {
		if record.Phase == RelayPending && c.step >= record.ExpiresAtStep {
			record.Phase = RelayExpired
			c.records[requestID] = record
			c.counters.Expired++
		}
	}
}

// trimSpace returns s with leading and trailing ASCII whitespace removed.
func trimSpace(s string) string {
	start := 0
	for start < len(s) && isSpace(s[start]) {
		start++
	}
	end := len(s)
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isSpace(b byte) bool {
	switch b {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	default:
		return false
	}
}
