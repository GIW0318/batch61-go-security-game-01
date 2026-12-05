package task

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while starting hybrid authorization flows, issuing front
// tokens and exchanging authorization codes.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrFlowUnknown        = errors.New("flow unknown")
	ErrFlowRevoked        = errors.New("flow revoked")
	ErrFlowExpired        = errors.New("flow expired")
	ErrTokenAlreadyIssued = errors.New("front token already issued")
	ErrTokenNotIssued     = errors.New("front token not issued")
	ErrCodeInvalid        = errors.New("authorization code invalid")
	ErrCodeUsed           = errors.New("authorization code already used")
	ErrPairingMissing     = errors.New("pairing record missing")
	ErrPairingMismatch    = errors.New("pairing digest mismatch")
	ErrMissingDigest      = errors.New("pairing digest missing")
	ErrBadSnapshot        = errors.New("malformed hybrid flow snapshot")
)

// HybridConfig carries the front token, authorization code and backend
// credential lifetimes used by the binder.
type HybridConfig struct {
	FrontTokenTTL time.Duration
	CodeTTL       time.Duration
	CredentialTTL time.Duration
}

// Flow is one hybrid authorization attempt with its front token, code and
// backend credential slots.
type Flow struct {
	FlowID            string
	ClientID          string
	Subject           string
	Code              string
	FrontToken        string
	FrontDigest       string
	BackendCredential string
	State             string
	CreatedAt         time.Time
	ExpiresAt         time.Time
}

// FrontToken is the front-channel identity token issued for one flow.
type FrontToken struct {
	Token     string
	FlowID    string
	Digest    string
	IssuedAt  time.Time
	ExpiresAt time.Time
}

// BackendCredential is the access credential returned by the back-channel
// exchange of one flow.
type BackendCredential struct {
	Credential string
	FlowID     string
	Subject    string
	ExpiresAt  time.Time
}

// Pairing is the binding between one front token, its authorization code and
// the backend credential produced by the exchange.
type Pairing struct {
	FlowID            string
	FrontToken        string
	BackendCredential string
	Digest            string
	Subject           string
	Valid             bool
}

// FlowRecord is the externally visible state of one flow.
type FlowRecord struct {
	FlowID      string
	State       string
	FrontIssued bool
	Redeemed    bool
	ExpiresAt   time.Time
}

// HybridStats reports flow activity across the binder.
type HybridStats struct {
	Flows       int
	FrontIssued int
	Redeemed    int
	Revoked     int
}

const (
	flowStatePending  = "pending"
	flowStateRedeemed = "redeemed"
	flowStateRevoked  = "revoked"

	snapshotVersion = 1
)

// hybridFlow stores the public flow snapshot together with the validity and
// single-use markers that must survive a snapshot round trip.
type hybridFlow struct {
	Flow
	FrontIssuedAt       time.Time
	FrontExpiresAt      time.Time
	CodeExpiresAt       time.Time
	CredentialIssuedAt  time.Time
	CredentialExpiresAt time.Time
	Redeemed            bool
	CodeUsed            bool
	CodeRevoked         bool
}

type snapshotFile struct {
	Version int            `json:"version"`
	Flows   []snapshotFlow `json:"flows"`
}

type snapshotFlow struct {
	FlowID              string    `json:"flow_id"`
	ClientID            string    `json:"client_id"`
	Subject             string    `json:"subject"`
	Code                string    `json:"code"`
	State               string    `json:"state"`
	CreatedAt           time.Time `json:"created_at"`
	ExpiresAt           time.Time `json:"expires_at"`
	FrontToken          string    `json:"front_token"`
	FrontDigest         string    `json:"front_digest"`
	FrontIssuedAt       time.Time `json:"front_issued_at"`
	FrontExpiresAt      time.Time `json:"front_expires_at"`
	CodeExpiresAt       time.Time `json:"code_expires_at"`
	BackendCredential   string    `json:"backend_credential"`
	CredentialIssuedAt  time.Time `json:"credential_issued_at"`
	CredentialExpiresAt time.Time `json:"credential_expires_at"`
	Redeemed            bool      `json:"redeemed"`
	CodeUsed            bool      `json:"code_used"`
	CodeRevoked         bool      `json:"code_revoked"`
}

// HybridFlowBinder owns hybrid authorization flows and their front/back
// pairing records.
type HybridFlowBinder struct {
	cfg   HybridConfig
	now   time.Time
	mu    sync.Mutex
	flows map[string]hybridFlow
}

// NewHybridFlowBinder builds an empty binder with the given lifetimes.
func NewHybridFlowBinder(cfg HybridConfig) *HybridFlowBinder {
	return &HybridFlowBinder{
		cfg:   cfg,
		flows: make(map[string]hybridFlow),
	}
}

// Config returns the lifetimes the binder was built with.
func (b *HybridFlowBinder) Config() HybridConfig {
	return b.cfg
}

// SetNow moves the module clock used for flow and token validity.
func (b *HybridFlowBinder) SetNow(now time.Time) {
	b.mu.Lock()
	b.now = now
	b.mu.Unlock()
}

func (b *HybridFlowBinder) currentTimeLocked() time.Time {
	if b.now.IsZero() {
		return time.Now()
	}
	return b.now
}

func newSecret(prefix string) (string, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return prefix + hex.EncodeToString(raw), nil
}

func uniqueFlowIDLocked(b *HybridFlowBinder) (string, error) {
	for attempt := 0; attempt < 4; attempt++ {
		flowID, err := newSecret("flow-")
		if err != nil {
			return "", err
		}
		if _, exists := b.flows[flowID]; !exists {
			return flowID, nil
		}
	}
	return "", errors.New("unable to generate a unique flow identifier")
}

func (f hybridFlow) effectiveDeadline() time.Time {
	deadline := f.ExpiresAt
	if !f.CodeExpiresAt.IsZero() && f.CodeExpiresAt.Before(deadline) {
		deadline = f.CodeExpiresAt
	}
	if !f.FrontExpiresAt.IsZero() && f.FrontExpiresAt.Before(deadline) {
		deadline = f.FrontExpiresAt
	}
	return deadline
}

func (f hybridFlow) isExpired(now time.Time) bool {
	return now.After(f.effectiveDeadline())
}

func revokeFlow(flow *hybridFlow) {
	flow.State = flowStateRevoked
	flow.CodeRevoked = true
}

// StartFlow creates one hybrid authorization flow and its single-use code.
func (b *HybridFlowBinder) StartFlow(clientID, subject string, ttl time.Duration) (Flow, error) {
	client := strings.TrimSpace(clientID)
	principal := strings.TrimSpace(subject)
	if client == "" || principal == "" || ttl <= 0 {
		return Flow{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.currentTimeLocked()
	flowID, err := uniqueFlowIDLocked(b)
	if err != nil {
		return Flow{}, fmt.Errorf("generate flow identifier: %w", err)
	}
	code, err := newSecret("code-")
	if err != nil {
		return Flow{}, fmt.Errorf("generate authorization code: %w", err)
	}

	codeTTL := b.cfg.CodeTTL
	requestTTL := ttl
	flowTTL := requestTTL
	if codeTTL < flowTTL {
		flowTTL = codeTTL
	}

	flow := hybridFlow{
		Flow: Flow{
			FlowID:    flowID,
			ClientID:  client,
			Subject:   principal,
			Code:      code,
			State:     flowStatePending,
			CreatedAt: now,
			ExpiresAt: now.Add(flowTTL),
		},
		CodeExpiresAt: now.Add(codeTTL),
	}
	b.flows[flowID] = flow
	return flow.Flow, nil
}

// IssueFrontToken issues the front-channel identity token of one flow.
func (b *HybridFlowBinder) IssueFrontToken(flowID, digest string) (FrontToken, error) {
	if strings.TrimSpace(flowID) == "" {
		return FrontToken{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	flow, ok := b.flows[flowID]
	if !ok {
		return FrontToken{}, ErrFlowUnknown
	}
	if flow.State == flowStateRevoked || flow.CodeRevoked {
		return FrontToken{}, ErrFlowRevoked
	}
	if flow.FrontToken != "" {
		return FrontToken{}, ErrTokenAlreadyIssued
	}

	now := b.currentTimeLocked()
	token, err := newSecret("front-")
	if err != nil {
		return FrontToken{}, fmt.Errorf("generate front token: %w", err)
	}
	expiresAt := now.Add(b.cfg.FrontTokenTTL)

	flow.FrontToken = token
	flow.FrontDigest = digest
	flow.FrontIssuedAt = now
	flow.FrontExpiresAt = expiresAt
	b.flows[flowID] = flow

	return FrontToken{
		Token:     token,
		FlowID:    flowID,
		Digest:    digest,
		IssuedAt:  now,
		ExpiresAt: expiresAt,
	}, nil
}

// RedeemCode exchanges the authorization code and checks the pairing digest.
func (b *HybridFlowBinder) RedeemCode(flowID, code, digest string) (BackendCredential, error) {
	if strings.TrimSpace(flowID) == "" {
		return BackendCredential{}, ErrInvalidRequest
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	flow, ok := b.flows[flowID]
	if !ok {
		return BackendCredential{}, ErrFlowUnknown
	}
	if flow.State == flowStateRevoked || flow.CodeRevoked {
		return BackendCredential{}, ErrFlowRevoked
	}
	if flow.CodeUsed || flow.Redeemed {
		return BackendCredential{}, ErrCodeUsed
	}

	now := b.currentTimeLocked()
	if flow.isExpired(now) {
		return BackendCredential{}, ErrFlowExpired
	}

	if subtle.ConstantTimeCompare([]byte(code), []byte(flow.Code)) != 1 {
		return BackendCredential{}, ErrCodeInvalid
	}

	if flow.FrontToken == "" {
		revokeFlow(&flow)
		b.flows[flowID] = flow
		return BackendCredential{}, ErrPairingMissing
	}

	if strings.TrimSpace(digest) == "" || strings.TrimSpace(flow.FrontDigest) == "" {
		revokeFlow(&flow)
		b.flows[flowID] = flow
		return BackendCredential{}, ErrMissingDigest
	}

	if digest != flow.FrontDigest {
		revokeFlow(&flow)
		b.flows[flowID] = flow
		return BackendCredential{}, ErrPairingMismatch
	}

	credential, err := newSecret("cred-")
	if err != nil {
		return BackendCredential{}, fmt.Errorf("generate backend credential: %w", err)
	}
	credentialExpiresAt := now.Add(b.cfg.CredentialTTL)

	flow.CodeUsed = true
	flow.Redeemed = true
	flow.State = flowStateRedeemed
	flow.BackendCredential = credential
	flow.CredentialIssuedAt = now
	flow.CredentialExpiresAt = credentialExpiresAt
	b.flows[flowID] = flow

	return BackendCredential{
		Credential: credential,
		FlowID:     flowID,
		Subject:    flow.Subject,
		ExpiresAt:  credentialExpiresAt,
	}, nil
}

// Pairing returns the binding record of one redeemed flow.
func (b *HybridFlowBinder) Pairing(flowID string) (Pairing, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	flow, ok := b.flows[flowID]
	if !ok {
		return Pairing{}, ErrFlowUnknown
	}
	if flow.State == flowStateRevoked || flow.CodeRevoked {
		return Pairing{}, ErrFlowRevoked
	}
	if flow.FrontToken == "" {
		return Pairing{}, ErrTokenNotIssued
	}
	if !flow.Redeemed || flow.BackendCredential == "" {
		return Pairing{}, ErrPairingMissing
	}

	return Pairing{
		FlowID:            flow.FlowID,
		FrontToken:        flow.FrontToken,
		BackendCredential: flow.BackendCredential,
		Digest:            flow.FrontDigest,
		Subject:           flow.Subject,
		Valid:             true,
	}, nil
}

// Revoke invalidates one flow and its authorization code immediately.
func (b *HybridFlowBinder) Revoke(flowID string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	flow, ok := b.flows[flowID]
	if !ok {
		return ErrFlowUnknown
	}
	if flow.State == flowStateRevoked || flow.CodeRevoked {
		return nil
	}

	revokeFlow(&flow)
	b.flows[flowID] = flow
	return nil
}

// Status returns the current state of one flow.
func (b *HybridFlowBinder) Status(flowID string) (FlowRecord, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	flow, ok := b.flows[flowID]
	if !ok {
		return FlowRecord{}, false
	}

	state := flow.State
	if state == flowStatePending && !flow.CodeUsed && flow.isExpired(b.currentTimeLocked()) {
		state = "expired"
	}

	return FlowRecord{
		FlowID:      flow.FlowID,
		State:       state,
		FrontIssued: flow.FrontToken != "",
		Redeemed:    flow.Redeemed,
		ExpiresAt:   flow.ExpiresAt,
	}, true
}

// Stats reports flow, front token, redemption and revocation counters.
func (b *HybridFlowBinder) Stats() HybridStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	var stats HybridStats
	for _, flow := range b.flows {
		stats.Flows++
		if flow.FrontToken != "" {
			stats.FrontIssued++
		}
		if flow.Redeemed {
			stats.Redeemed++
		}
		if flow.State == flowStateRevoked {
			stats.Revoked++
		}
	}
	return stats
}

func newSnapshotFlow(flow hybridFlow) snapshotFlow {
	return snapshotFlow{
		FlowID:              flow.FlowID,
		ClientID:            flow.ClientID,
		Subject:             flow.Subject,
		Code:                flow.Code,
		State:               flow.State,
		CreatedAt:           flow.CreatedAt,
		ExpiresAt:           flow.ExpiresAt,
		FrontToken:          flow.FrontToken,
		FrontDigest:         flow.FrontDigest,
		FrontIssuedAt:       flow.FrontIssuedAt,
		FrontExpiresAt:      flow.FrontExpiresAt,
		CodeExpiresAt:       flow.CodeExpiresAt,
		BackendCredential:   flow.BackendCredential,
		CredentialIssuedAt:  flow.CredentialIssuedAt,
		CredentialExpiresAt: flow.CredentialExpiresAt,
		Redeemed:            flow.Redeemed,
		CodeUsed:            flow.CodeUsed,
		CodeRevoked:         flow.CodeRevoked,
	}
}

// Snapshot exports flows, front tokens, pairing digests and redemption state.
func (b *HybridFlowBinder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	flows := make([]snapshotFlow, 0, len(b.flows))
	for _, flow := range b.flows {
		flows = append(flows, newSnapshotFlow(flow))
	}
	b.mu.Unlock()

	sort.Slice(flows, func(i, j int) bool {
		return flows[i].FlowID < flows[j].FlowID
	})

	data, err := json.Marshal(snapshotFile{Version: snapshotVersion, Flows: flows})
	if err != nil {
		return nil, fmt.Errorf("encode hybrid flow snapshot: %w", err)
	}
	return data, nil
}

func validateSnapshotFlow(flow snapshotFlow) error {
	if strings.TrimSpace(flow.FlowID) == "" || strings.TrimSpace(flow.Code) == "" {
		return errors.New("missing flow identifier or authorization code")
	}
	switch flow.State {
	case flowStatePending, flowStateRedeemed, flowStateRevoked:
	default:
		return fmt.Errorf("unknown flow state %q", flow.State)
	}
	if flow.CreatedAt.IsZero() || flow.ExpiresAt.IsZero() {
		return errors.New("missing flow timestamps")
	}
	if flow.FrontToken != "" && (flow.FrontIssuedAt.IsZero() || flow.FrontExpiresAt.IsZero()) {
		return errors.New("incomplete front token validity")
	}
	if flow.Redeemed || flow.CodeUsed || flow.BackendCredential != "" {
		if !flow.Redeemed || !flow.CodeUsed || flow.BackendCredential == "" {
			return errors.New("incomplete redemption record")
		}
		if flow.CredentialIssuedAt.IsZero() || flow.CredentialExpiresAt.IsZero() {
			return errors.New("missing backend credential validity")
		}
	}
	if flow.State == flowStateRevoked && !flow.CodeRevoked {
		return errors.New("revoked flow is missing code revocation marker")
	}
	return nil
}

func snapshotFlowToHybridFlow(flow snapshotFlow) hybridFlow {
	return hybridFlow{
		Flow: Flow{
			FlowID:            flow.FlowID,
			ClientID:          flow.ClientID,
			Subject:           flow.Subject,
			Code:              flow.Code,
			FrontToken:        flow.FrontToken,
			FrontDigest:       flow.FrontDigest,
			BackendCredential: flow.BackendCredential,
			State:             flow.State,
			CreatedAt:         flow.CreatedAt,
			ExpiresAt:         flow.ExpiresAt,
		},
		FrontIssuedAt:       flow.FrontIssuedAt,
		FrontExpiresAt:      flow.FrontExpiresAt,
		CodeExpiresAt:       flow.CodeExpiresAt,
		CredentialIssuedAt:  flow.CredentialIssuedAt,
		CredentialExpiresAt: flow.CredentialExpiresAt,
		Redeemed:            flow.Redeemed,
		CodeUsed:            flow.CodeUsed,
		CodeRevoked:         flow.CodeRevoked,
	}
}

// Restore replaces the whole binder state from a snapshot.
func (b *HybridFlowBinder) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotFile
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if snapshot.Version != snapshotVersion {
		return fmt.Errorf("%w: unsupported snapshot version", ErrBadSnapshot)
	}

	restoredFlows := make(map[string]hybridFlow, len(snapshot.Flows))
	for index, item := range snapshot.Flows {
		if err := validateSnapshotFlow(item); err != nil {
			return fmt.Errorf("%w: flow %d: %v", ErrBadSnapshot, index, err)
		}
		if _, exists := restoredFlows[item.FlowID]; exists {
			return fmt.Errorf("%w: duplicate flow identifier", ErrBadSnapshot)
		}
		restoredFlows[item.FlowID] = snapshotFlowToHybridFlow(item)
	}

	b.mu.Lock()
	b.flows = restoredFlows
	b.mu.Unlock()
	return nil
}
