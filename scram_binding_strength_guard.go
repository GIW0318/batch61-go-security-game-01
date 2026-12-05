package task

import (
	"errors"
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
	cfg ScramConfig
	mu  sync.Mutex
}

// NewScramBindingStrengthGuard builds an exchange manager with the given bounds.
func NewScramBindingStrengthGuard(cfg ScramConfig) (*ScramBindingStrengthGuard, error) {
	return &ScramBindingStrengthGuard{cfg: cfg}, nil
}

// Config returns the iteration bounds and channel binding capability.
func (s *ScramBindingStrengthGuard) Config() ScramConfig {
	return s.cfg
}

// Begin starts one exchange context with a client nonce and binding data.
func (s *ScramBindingStrengthGuard) Begin(clientNonce string, bindingData []byte) (ScramExchange, error) {
	return ScramExchange{}, errNotImplemented
}

// ServerFirst consumes the server first message and selects one mechanism.
func (s *ScramBindingStrengthGuard) ServerFirst(exchangeID string, mechanisms []string, serverNonce string, iterations int, salt string) (ScramExchange, error) {
	return ScramExchange{}, errNotImplemented
}

// ClientFinal consumes the client final message and checks binding data.
func (s *ScramBindingStrengthGuard) ClientFinal(exchangeID string, proof string, bindingData []byte) (ScramExchange, error) {
	return ScramExchange{}, errNotImplemented
}

// ServerFinal consumes the server final message and completes the exchange.
func (s *ScramBindingStrengthGuard) ServerFinal(exchangeID string, verifier string) (ScramExchange, error) {
	return ScramExchange{}, errNotImplemented
}

// Exchange returns the current context of one exchange.
func (s *ScramBindingStrengthGuard) Exchange(exchangeID string) (ScramExchange, bool) {
	return ScramExchange{}, false
}

// Terminate marks an active exchange as terminated with a reason.
func (s *ScramBindingStrengthGuard) Terminate(exchangeID string, reason string) error {
	return errNotImplemented
}

// Stats reports exchange counts and weakend marks.
func (s *ScramBindingStrengthGuard) Stats() ScramStats {
	return ScramStats{}
}

// Snapshot exports every exchange context and the counters.
func (s *ScramBindingStrengthGuard) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole exchange state from a snapshot.
func (s *ScramBindingStrengthGuard) Restore(data []byte) error {
	return errNotImplemented
}
