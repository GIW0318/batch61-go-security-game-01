package task

import (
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

// Errors reported while negotiating pre-authentication methods and while
// checking timestamp freshness and replay.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrRequestExists        = errors.New("preauth context already exists")
	ErrContextNotFound      = errors.New("preauth context not found")
	ErrContextClosed        = errors.New("preauth context closed")
	ErrContextOwnerMismatch = errors.New("preauth context owned by another client")
	ErrContextBudget        = errors.New("preauth context budget exhausted")
	ErrMethodNotOffered     = errors.New("preauth method not offered")
	ErrWeakMethod           = errors.New("preauth method weaker than offered maximum")
	ErrTimestampOutOfWindow = errors.New("preauth timestamp outside allowed clock skew")
	ErrReplayDetected       = errors.New("preauth timestamp replayed")
	ErrBadSnapshot          = errors.New("malformed preauth snapshot")
)

// PreauthMethod names one pre-authentication method. Larger values are
// stronger.
type PreauthMethod uint8

const (
	// PreauthPasswordDerived is the weaker password-derived method.
	PreauthPasswordDerived PreauthMethod = 1
	// PreauthEncryptedTimestamp is the stronger encrypted timestamp method.
	PreauthEncryptedTimestamp PreauthMethod = 2
)

// ContextState is the state of one negotiation context.
type ContextState string

const (
	// ContextPending awaits a submission.
	ContextPending ContextState = "pending"
	// ContextVerified accepted one submission and issued a credential.
	ContextVerified ContextState = "verified"
	// ContextRejected closed after a failed submission.
	ContextRejected ContextState = "rejected"
	// ContextAborted closed by the requester.
	ContextAborted ContextState = "aborted"
)

// PreauthConfig carries the offered methods and the time and context limits.
type PreauthConfig struct {
	OfferedMethods      []PreauthMethod
	ClockSkewSeconds    int64
	ReplayWindowSeconds int64
	MaxPendingContexts  int
}

// PreauthContext is the per-request negotiation state handed to the client.
type PreauthContext struct {
	RequestID string
	ClientID  string
	Offered   []PreauthMethod
	Strongest PreauthMethod
	State     ContextState
	Selected  PreauthMethod
}

// PreauthResult is the credential issued after a verified submission.
type PreauthResult struct {
	RequestID  string
	Method     PreauthMethod
	Credential string
}

// PreauthStats reports context and replay window occupancy.
type PreauthStats struct {
	Pending       int
	Verified      int
	Rejected      int
	Aborted       int
	Contexts      int
	ReplayEntries int
	Issued        int
}

// KerberosPreauthNegotiator owns the negotiation contexts and the timestamp
// replay window.
type KerberosPreauthNegotiator struct {
	cfg      PreauthConfig
	mu       sync.Mutex
	now      time.Time
	contexts map[string]PreauthContext
	replay   map[int64]time.Time
}

// NewKerberosPreauthNegotiator builds an empty negotiator with the given
// policy.
func NewKerberosPreauthNegotiator(cfg PreauthConfig) *KerberosPreauthNegotiator {
	return &KerberosPreauthNegotiator{
		cfg:      cloneConfig(cfg),
		contexts: make(map[string]PreauthContext),
		replay:   make(map[int64]time.Time),
	}
}

// Config returns the policy the negotiator was built with.
func (n *KerberosPreauthNegotiator) Config() PreauthConfig {
	n.mu.Lock()
	defer n.mu.Unlock()
	return cloneConfig(n.cfg)
}

// SetNow moves the injected clock used for timestamp checks.
func (n *KerberosPreauthNegotiator) SetNow(now time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.now = now
}

// Now returns the injected clock.
func (n *KerberosPreauthNegotiator) Now() time.Time {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.now
}

// Begin opens one negotiation context and returns the offered methods.
func (n *KerberosPreauthNegotiator) Begin(requestID, clientID string) (PreauthContext, error) {
	if strings.TrimSpace(requestID) == "" || strings.TrimSpace(clientID) == "" {
		return PreauthContext{}, ErrInvalidRequest
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	if n.now.IsZero() || len(n.cfg.OfferedMethods) == 0 ||
		n.cfg.ClockSkewSeconds <= 0 || n.cfg.ReplayWindowSeconds <= 0 {
		return PreauthContext{}, ErrInvalidRequest
	}
	if _, exists := n.contexts[requestID]; exists {
		return PreauthContext{}, ErrRequestExists
	}
	if n.cfg.MaxPendingContexts > 0 && n.pendingLocked() >= n.cfg.MaxPendingContexts {
		return PreauthContext{}, ErrContextBudget
	}

	offered := normalizeMethods(n.cfg.OfferedMethods)
	ctx := PreauthContext{
		RequestID: requestID,
		ClientID:  clientID,
		Offered:   offered,
		Strongest: offered[0],
		State:     ContextPending,
	}
	if n.contexts == nil {
		n.contexts = make(map[string]PreauthContext)
	}
	n.contexts[requestID] = ctx
	return cloneContext(ctx), nil
}

// Submit checks one method and timestamp against the context and issues a
// credential when the submission is accepted.
func (n *KerberosPreauthNegotiator) Submit(requestID, clientID string, method PreauthMethod, timestamp int64) (PreauthResult, error) {
	if strings.TrimSpace(requestID) == "" || strings.TrimSpace(clientID) == "" {
		return PreauthResult{}, ErrInvalidRequest
	}

	n.mu.Lock()
	defer n.mu.Unlock()

	ctx, ok := n.contexts[requestID]
	if !ok {
		return PreauthResult{}, ErrContextNotFound
	}
	if ctx.State != ContextPending {
		return PreauthResult{}, ErrContextClosed
	}
	if ctx.ClientID != clientID {
		return PreauthResult{}, ErrContextOwnerMismatch
	}

	if !methodOffered(ctx.Offered, method) {
		ctx.State = ContextRejected
		n.contexts[requestID] = ctx
		return PreauthResult{}, ErrMethodNotOffered
	}
	if method != ctx.Strongest {
		ctx.State = ContextRejected
		n.contexts[requestID] = ctx
		return PreauthResult{}, ErrWeakMethod
	}

	nowUnix := n.now.Unix()
	if !withinStrictSkew(nowUnix, timestamp, n.cfg.ClockSkewSeconds) {
		ctx.State = ContextRejected
		n.contexts[requestID] = ctx
		return PreauthResult{}, ErrTimestampOutOfWindow
	}

	if acceptedAt, exists := n.replay[timestamp]; exists && !n.replayExpiredLocked(acceptedAt) {
		ctx.State = ContextRejected
		n.contexts[requestID] = ctx
		return PreauthResult{}, ErrReplayDetected
	}

	ctx.State = ContextVerified
	ctx.Selected = method
	n.contexts[requestID] = ctx
	if n.replay == nil {
		n.replay = make(map[int64]time.Time)
	}
	n.replay[timestamp] = n.now

	return PreauthResult{
		RequestID:  requestID,
		Method:     method,
		Credential: credentialFor(requestID, clientID, method, timestamp),
	}, nil
}

// InspectContext returns one negotiation context.
func (n *KerberosPreauthNegotiator) InspectContext(requestID string) (PreauthContext, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	ctx, ok := n.contexts[requestID]
	if !ok {
		return PreauthContext{}, false
	}
	return cloneContext(ctx), true
}

// Abort closes one pending context.
func (n *KerberosPreauthNegotiator) Abort(requestID string) error {
	if strings.TrimSpace(requestID) == "" {
		return ErrInvalidRequest
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	ctx, ok := n.contexts[requestID]
	if !ok {
		return ErrContextNotFound
	}
	if ctx.State != ContextPending {
		return ErrContextClosed
	}
	ctx.State = ContextAborted
	n.contexts[requestID] = ctx
	return nil
}

// PruneReplay removes expired replay window entries and returns how many were
// removed.
func (n *KerberosPreauthNegotiator) PruneReplay() int {
	n.mu.Lock()
	defer n.mu.Unlock()
	removed := 0
	for timestamp, acceptedAt := range n.replay {
		if n.replayExpiredLocked(acceptedAt) {
			delete(n.replay, timestamp)
			removed++
		}
	}
	return removed
}

// Stats reports context and replay window occupancy.
func (n *KerberosPreauthNegotiator) Stats() PreauthStats {
	n.mu.Lock()
	defer n.mu.Unlock()
	stats := PreauthStats{
		Contexts:      len(n.contexts),
		ReplayEntries: len(n.replay),
	}
	for _, ctx := range n.contexts {
		switch ctx.State {
		case ContextPending:
			stats.Pending++
		case ContextVerified:
			stats.Verified++
			stats.Issued++
		case ContextRejected:
			stats.Rejected++
		case ContextAborted:
			stats.Aborted++
		}
	}
	return stats
}

// Snapshot exports the configuration, clock, contexts and replay entries.
func (n *KerberosPreauthNegotiator) Snapshot() ([]byte, error) {
	n.mu.Lock()
	defer n.mu.Unlock()

	snapshot := preauthSnapshot{
		Magic:    preauthSnapshotMagic,
		Version:  preauthSnapshotVersion,
		Config:   cloneConfig(n.cfg),
		Now:      n.now,
		Contexts: make(map[string]PreauthContext, len(n.contexts)),
	}
	for requestID, ctx := range n.contexts {
		snapshot.Contexts[requestID] = cloneContext(ctx)
	}
	snapshot.Replay = make([]replaySnapshotEntry, 0, len(n.replay))
	for timestamp, acceptedAt := range n.replay {
		snapshot.Replay = append(snapshot.Replay, replaySnapshotEntry{
			Timestamp:  timestamp,
			AcceptedAt: acceptedAt,
		})
	}
	sort.Slice(snapshot.Replay, func(i, j int) bool {
		return snapshot.Replay[i].Timestamp < snapshot.Replay[j].Timestamp
	})

	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the negotiator state from a snapshot.
func (n *KerberosPreauthNegotiator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot preauthSnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if snapshot.Magic != preauthSnapshotMagic || snapshot.Version != preauthSnapshotVersion {
		return ErrBadSnapshot
	}

	contexts, err := restoreContexts(snapshot.Contexts)
	if err != nil {
		return ErrBadSnapshot
	}
	replay, err := restoreReplay(snapshot.Replay)
	if err != nil {
		return ErrBadSnapshot
	}

	n.mu.Lock()
	defer n.mu.Unlock()
	n.cfg = cloneConfig(snapshot.Config)
	n.now = snapshot.Now
	n.contexts = contexts
	n.replay = replay
	return nil
}

const (
	preauthSnapshotMagic   = "gsb-batch61-go-safety-auth-05/preauth/v1"
	preauthSnapshotVersion = 1
)

type preauthSnapshot struct {
	Magic    string                    `json:"magic"`
	Version  int                       `json:"version"`
	Config   PreauthConfig             `json:"config"`
	Now      time.Time                 `json:"now"`
	Contexts map[string]PreauthContext `json:"contexts"`
	Replay   []replaySnapshotEntry     `json:"replay"`
}

type replaySnapshotEntry struct {
	Timestamp  int64     `json:"timestamp"`
	AcceptedAt time.Time `json:"accepted_at"`
}

func cloneConfig(cfg PreauthConfig) PreauthConfig {
	cfg.OfferedMethods = append([]PreauthMethod(nil), cfg.OfferedMethods...)
	return cfg
}

func cloneContext(ctx PreauthContext) PreauthContext {
	ctx.Offered = append([]PreauthMethod(nil), ctx.Offered...)
	return ctx
}

func normalizeMethods(methods []PreauthMethod) []PreauthMethod {
	unique := make(map[PreauthMethod]struct{}, len(methods))
	offered := make([]PreauthMethod, 0, len(methods))
	for _, method := range methods {
		if _, exists := unique[method]; exists {
			continue
		}
		unique[method] = struct{}{}
		offered = append(offered, method)
	}
	sort.Slice(offered, func(i, j int) bool {
		return offered[i] > offered[j]
	})
	return offered
}

func methodOffered(offered []PreauthMethod, method PreauthMethod) bool {
	for _, candidate := range offered {
		if candidate == method {
			return true
		}
	}
	return false
}

func withinStrictSkew(nowUnix, timestamp, skewSeconds int64) bool {
	if skewSeconds <= 0 {
		return false
	}
	if timestamp <= nowUnix {
		return uint64(nowUnix)-uint64(timestamp) < uint64(skewSeconds)
	}
	return uint64(timestamp)-uint64(nowUnix) < uint64(skewSeconds)
}

func (n *KerberosPreauthNegotiator) replayExpiredLocked(acceptedAt time.Time) bool {
	return n.now.Sub(acceptedAt) > time.Duration(n.cfg.ReplayWindowSeconds)*time.Second
}

func (n *KerberosPreauthNegotiator) pendingLocked() int {
	count := 0
	for _, ctx := range n.contexts {
		if ctx.State == ContextPending {
			count++
		}
	}
	return count
}

func credentialFor(requestID, clientID string, method PreauthMethod, timestamp int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q\x00%q\x00%d\x00%d", requestID, clientID, method, timestamp)))
	return hex.EncodeToString(sum[:])
}

func restoreContexts(saved map[string]PreauthContext) (map[string]PreauthContext, error) {
	contexts := make(map[string]PreauthContext, len(saved))
	for requestID, ctx := range saved {
		if strings.TrimSpace(requestID) == "" || ctx.RequestID != requestID ||
			strings.TrimSpace(ctx.ClientID) == "" || len(ctx.Offered) == 0 ||
			!validContextState(ctx.State) || !methodOffered(ctx.Offered, ctx.Strongest) {
			return nil, ErrBadSnapshot
		}
		contexts[requestID] = cloneContext(ctx)
	}
	return contexts, nil
}

func restoreReplay(saved []replaySnapshotEntry) (map[int64]time.Time, error) {
	replay := make(map[int64]time.Time, len(saved))
	for _, entry := range saved {
		if _, exists := replay[entry.Timestamp]; exists || entry.AcceptedAt.IsZero() {
			return nil, ErrBadSnapshot
		}
		replay[entry.Timestamp] = entry.AcceptedAt
	}
	return replay, nil
}

func validContextState(state ContextState) bool {
	switch state {
	case ContextPending, ContextVerified, ContextRejected, ContextAborted:
		return true
	default:
		return false
	}
}
