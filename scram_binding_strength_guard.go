package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while advancing a credential exchange.
var (
	ErrInvalidRequest      = errors.New("invalid request")
	ErrExchangeNotFound    = errors.New("exchange not found")
	ErrUnexpectedState     = errors.New("unexpected exchange state")
	ErrNonceMismatch       = errors.New("server nonce does not extend client nonce")
	ErrIterationOutOfRange = errors.New("iteration count out of range")
	ErrNoUsableMechanism   = errors.New("no usable mechanism offered")
	ErrBindingMismatch     = errors.New("channel binding data mismatch")
	ErrBadSnapshot         = errors.New("malformed scram snapshot")
)

// Mechanism names recognized by the exchange.
const (
	MechanismSHA256     = "SCRAM-SHA-256"
	MechanismSHA256Plus = "SCRAM-SHA-256-PLUS"
)

// Exchange states reported on a scram exchange context.
const (
	StateClientFirst = "client-first-sent"
	StateServerFirst = "server-first-received"
	StateClientFinal = "client-final-sent"
	StateCompleted   = "completed"
	StateTerminated  = "terminated"
)

// ScramConfig carries the iteration bounds and whether the local side is able
// to use channel binding.
type ScramConfig struct {
	MinIterations          int
	MaxIterations          int
	SupportsChannelBinding bool
}

// ScramExchange is one credential exchange context.
type ScramExchange struct {
	ID          string
	State       string
	ClientNonce string
	ServerNonce string
	Iterations  int
	Mechanism   string
	Salt        string
	BindingData []byte
	Downgraded  bool
	Reason      string
}

// ScramStats reports exchange counts and weakend mechanism marks.
type ScramStats struct {
	Exchanges  int
	Active     int
	Completed  int
	Terminated int
	Downgraded int
}

// ScramBindingStrengthGuard owns multiple credential exchange contexts.
type ScramBindingStrengthGuard struct {
	cfg       ScramConfig
	mu        sync.Mutex
	nextSeq   uint64
	order     []string
	exchanges map[string]ScramExchange
}

// NewScramBindingStrengthGuard builds an exchange manager with the given bounds.
func NewScramBindingStrengthGuard(cfg ScramConfig) (*ScramBindingStrengthGuard, error) {
	if cfg.MinIterations < 1 || cfg.MaxIterations < cfg.MinIterations {
		return nil, ErrInvalidRequest
	}
	return &ScramBindingStrengthGuard{
		cfg:       cfg,
		exchanges: make(map[string]ScramExchange),
	}, nil
}

// Config returns the iteration bounds and channel binding capability.
func (s *ScramBindingStrengthGuard) Config() ScramConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// Begin starts one exchange context with a client nonce and binding data.
func (s *ScramBindingStrengthGuard) Begin(clientNonce string, bindingData []byte) (ScramExchange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(clientNonce) == "" {
		return ScramExchange{}, ErrInvalidRequest
	}
	if s.cfg.SupportsChannelBinding {
		if len(bindingData) == 0 {
			return ScramExchange{}, ErrInvalidRequest
		}
	} else if len(bindingData) > 0 {
		return ScramExchange{}, ErrInvalidRequest
	}

	s.nextSeq++
	exchangeID := fmt.Sprintf("exchange-%d", s.nextSeq)
	exchange := ScramExchange{
		ID:          exchangeID,
		State:       StateClientFirst,
		ClientNonce: clientNonce,
		BindingData: append([]byte(nil), bindingData...),
	}
	s.exchanges[exchangeID] = exchange
	s.order = append(s.order, exchangeID)
	return cloneExchange(exchange), nil
}

// ServerFirst consumes the server first message and selects one mechanism.
func (s *ScramBindingStrengthGuard) ServerFirst(exchangeID string, mechanisms []string, serverNonce string, iterations int, salt string) (ScramExchange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchange, ok := s.exchanges[exchangeID]
	if !ok {
		return ScramExchange{}, ErrExchangeNotFound
	}
	if exchange.State != StateClientFirst {
		return cloneExchange(exchange), ErrUnexpectedState
	}

	selected, downgraded, usable := selectMechanism(s.cfg.SupportsChannelBinding, mechanisms)
	if !usable {
		return cloneExchange(exchange), ErrNoUsableMechanism
	}
	if downgraded {
		exchange.Downgraded = true
		exchange.State = StateTerminated
		exchange.Reason = "channel binding required by local configuration but the server offered no SCRAM-SHA-256-PLUS mechanism"
		s.exchanges[exchangeID] = exchange
		return cloneExchange(exchange), nil
	}

	if !strings.HasPrefix(serverNonce, exchange.ClientNonce) {
		exchange.State = StateTerminated
		exchange.Reason = fmt.Sprintf("server nonce %q is not an extension of client nonce %q", serverNonce, exchange.ClientNonce)
		s.exchanges[exchangeID] = exchange
		return cloneExchange(exchange), ErrNonceMismatch
	}

	if iterations < s.cfg.MinIterations || iterations > s.cfg.MaxIterations {
		exchange.State = StateTerminated
		exchange.Reason = fmt.Sprintf("iterations %d outside configured range [%d, %d]", iterations, s.cfg.MinIterations, s.cfg.MaxIterations)
		s.exchanges[exchangeID] = exchange
		return cloneExchange(exchange), ErrIterationOutOfRange
	}

	exchange.State = StateServerFirst
	exchange.Mechanism = selected
	exchange.ServerNonce = serverNonce
	exchange.Iterations = iterations
	exchange.Salt = salt
	s.exchanges[exchangeID] = exchange
	return cloneExchange(exchange), nil
}

// ClientFinal consumes the client final message and checks binding data.
func (s *ScramBindingStrengthGuard) ClientFinal(exchangeID string, proof string, bindingData []byte) (ScramExchange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchange, ok := s.exchanges[exchangeID]
	if !ok {
		return ScramExchange{}, ErrExchangeNotFound
	}
	if exchange.State != StateServerFirst {
		return cloneExchange(exchange), ErrUnexpectedState
	}
	if proof == "" {
		return cloneExchange(exchange), ErrInvalidRequest
	}

	if exchange.Mechanism == MechanismSHA256Plus {
		if !bytes.Equal(bindingData, exchange.BindingData) {
			exchange.State = StateTerminated
			exchange.Reason = "channel binding data in client final does not byte-match the binding data registered at Begin"
			s.exchanges[exchangeID] = exchange
			return cloneExchange(exchange), ErrBindingMismatch
		}
	} else if len(bindingData) > 0 {
		exchange.State = StateTerminated
		exchange.Reason = fmt.Sprintf("binding data must not be carried over the non-binding mechanism %s", exchange.Mechanism)
		s.exchanges[exchangeID] = exchange
		return cloneExchange(exchange), ErrBindingMismatch
	}

	exchange.State = StateClientFinal
	s.exchanges[exchangeID] = exchange
	return cloneExchange(exchange), nil
}

// ServerFinal consumes the server final message and completes the exchange.
func (s *ScramBindingStrengthGuard) ServerFinal(exchangeID string, verifier string) (ScramExchange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exchange, ok := s.exchanges[exchangeID]
	if !ok {
		return ScramExchange{}, ErrExchangeNotFound
	}
	if exchange.State != StateClientFinal {
		return cloneExchange(exchange), ErrUnexpectedState
	}
	if verifier == "" {
		return cloneExchange(exchange), ErrInvalidRequest
	}

	exchange.State = StateCompleted
	s.exchanges[exchangeID] = exchange
	return cloneExchange(exchange), nil
}

// Exchange returns the current context of one exchange.
func (s *ScramBindingStrengthGuard) Exchange(exchangeID string) (ScramExchange, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exchange, ok := s.exchanges[exchangeID]
	if !ok {
		return ScramExchange{}, false
	}
	return cloneExchange(exchange), true
}

// Terminate marks an active exchange as terminated with a reason.
func (s *ScramBindingStrengthGuard) Terminate(exchangeID string, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	exchange, ok := s.exchanges[exchangeID]
	if !ok {
		return ErrExchangeNotFound
	}
	if exchange.State == StateCompleted || exchange.State == StateTerminated {
		return nil
	}
	exchange.State = StateTerminated
	exchange.Reason = reason
	s.exchanges[exchangeID] = exchange
	return nil
}

// Stats reports exchange counts and weakend marks.
func (s *ScramBindingStrengthGuard) Stats() ScramStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statsLocked()
}

// Snapshot exports every exchange context and the counters.
func (s *ScramBindingStrengthGuard) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	envelope := snapshotEnvelope{
		Magic:     snapshotMagic,
		Version:   snapshotVersion,
		Config:    s.cfg,
		NextSeq:   s.nextSeq,
		Order:     append([]string(nil), s.order...),
		Exchanges: make([]ScramExchange, 0, len(s.order)),
		Stats:     s.statsLocked(),
	}
	for _, exchangeID := range s.order {
		envelope.Exchanges = append(envelope.Exchanges, cloneExchange(s.exchanges[exchangeID]))
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole exchange state from a snapshot.
func (s *ScramBindingStrengthGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot format", ErrBadSnapshot)
	}
	if envelope.Config.MinIterations < 1 || envelope.Config.MaxIterations < envelope.Config.MinIterations {
		return fmt.Errorf("%w: snapshot config violates iteration bounds", ErrBadSnapshot)
	}
	if len(envelope.Exchanges) != len(envelope.Order) {
		return fmt.Errorf("%w: exchange/order length mismatch", ErrBadSnapshot)
	}

	restored := make(map[string]ScramExchange, len(envelope.Exchanges))
	for _, exchange := range envelope.Exchanges {
		if exchange.ID == "" {
			return fmt.Errorf("%w: snapshot exchange has empty id", ErrBadSnapshot)
		}
		if !knownExchangeState(exchange.State) {
			return fmt.Errorf("%w: unknown exchange state %q", ErrBadSnapshot, exchange.State)
		}
		if _, exists := restored[exchange.ID]; exists {
			return fmt.Errorf("%w: duplicate exchange id %q", ErrBadSnapshot, exchange.ID)
		}
		restored[exchange.ID] = cloneExchange(exchange)
	}
	for _, exchangeID := range envelope.Order {
		if _, exists := restored[exchangeID]; !exists {
			return fmt.Errorf("%w: ordered exchange %q is missing", ErrBadSnapshot, exchangeID)
		}
	}
	if envelope.NextSeq < uint64(len(envelope.Exchanges)) {
		return fmt.Errorf("%w: sequence counter precedes exchange count", ErrBadSnapshot)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg = envelope.Config
	s.nextSeq = envelope.NextSeq
	s.order = append([]string(nil), envelope.Order...)
	s.exchanges = restored
	return nil
}

const snapshotMagic = "gsb-batch61-go-safety-auth-09-scram-binding-strength-guard"
const snapshotVersion = 1

// snapshotEnvelope is the versioned, self-describing snapshot payload.
type snapshotEnvelope struct {
	Magic     string          `json:"magic"`
	Version   int             `json:"version"`
	Config    ScramConfig     `json:"config"`
	NextSeq   uint64          `json:"next_seq"`
	Order     []string        `json:"order"`
	Exchanges []ScramExchange `json:"exchanges"`
	Stats     ScramStats      `json:"stats"`
}

// cloneExchange returns a context copy whose binding bytes do not alias the
// guard's internal storage.
func cloneExchange(exchange ScramExchange) ScramExchange {
	if exchange.BindingData != nil {
		exchange.BindingData = append([]byte(nil), exchange.BindingData...)
	}
	return exchange
}

func knownExchangeState(state string) bool {
	switch state {
	case StateClientFirst, StateServerFirst, StateClientFinal, StateCompleted, StateTerminated:
		return true
	default:
		return false
	}
}

func (s *ScramBindingStrengthGuard) statsLocked() ScramStats {
	var stats ScramStats
	stats.Exchanges = len(s.exchanges)
	for _, exchangeID := range s.order {
		exchange := s.exchanges[exchangeID]
		switch exchange.State {
		case StateCompleted:
			stats.Completed++
		case StateTerminated:
			stats.Terminated++
		default:
			stats.Active++
		}
		if exchange.Downgraded {
			stats.Downgraded++
		}
	}
	return stats
}

// selectMechanism resolves the mechanism from the local capability and the
// server offer. The decision depends only on the configuration and the set of
// recognized names, never on the order of the offered list.
func selectMechanism(supportsBinding bool, mechanisms []string) (selected string, downgraded bool, usable bool) {
	var offersBase, offersPlus bool
	for _, mechanism := range mechanisms {
		switch mechanism {
		case MechanismSHA256Plus:
			offersPlus = true
		case MechanismSHA256:
			offersBase = true
		}
	}

	if supportsBinding {
		if offersPlus {
			return MechanismSHA256Plus, false, true
		}
		if offersBase {
			return "", true, true
		}
		return "", false, false
	}
	if offersBase {
		return MechanismSHA256, false, true
	}
	return "", false, false
}
