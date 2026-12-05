package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering targets and validating authentication
// messages.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrTargetExists       = errors.New("target already registered")
	ErrTargetUnknown      = errors.New("target not registered")
	ErrTargetBudget       = errors.New("target budget exhausted")
	ErrNegotiationUnknown = errors.New("negotiation not found")
	ErrChallengeIssued    = errors.New("challenge already issued")
	ErrChallengeUnknown   = errors.New("challenge not found")
	ErrBadSnapshot        = errors.New("malformed relay snapshot")
)

// Verdict reasons reported by Authenticate.
const (
	ReasonAccepted              = "accepted"
	ReasonIntegrityMissing      = "integrity_missing"
	ReasonChannelDigestMissing  = "channel_digest_missing"
	ReasonChannelBindingMissing = "channel_binding_missing"
	ReasonTargetMismatch        = "target_mismatch"
	ReasonPeerMismatch          = "peer_mismatch"
	ReasonChallengeUsed         = "challenge_used"
)

const (
	relaySnapshotMagic   = "gsb/batch61-go-safety-auth-17:ntlm-relay-guard"
	relaySnapshotVersion = 1
	negotiationIDPrefix  = "neg-"
	challengeIDPrefix    = "ch-"
)

// RelayConfig carries the bound on registered targets.
type RelayConfig struct {
	MaxTargets int
}

// Negotiation is one started authentication exchange.
type Negotiation struct {
	ID          string
	PeerID      string
	CreatedAt   time.Time
	ChallengeID string
}

// Challenge is one issued challenge bound to a negotiation and target.
type Challenge struct {
	ID            string
	NegotiationID string
	PeerID        string
	TargetName    string
	IssuedAt      time.Time
	Used          bool
}

// AuthMessage is the authentication message presented for one challenge.
type AuthMessage struct {
	ChallengeID      string
	PeerID           string
	TargetName       string
	Integrity        []byte
	ChannelDigest    []byte
	TransportBinding []byte
}

// Verdict is the outcome of one authentication message.
type Verdict struct {
	Accepted bool
	Reason   string
}

// RelayStats summarizes the tracked exchanges.
type RelayStats struct {
	Targets          int
	Negotiations     int
	ChallengesIssued int
	ChallengesUsed   int
	Accepted         int
	Rejected         int
	Replays          int
}

type relaySnapshot struct {
	Magic              string                 `json:"magic"`
	Version            int                    `json:"version"`
	Config             RelayConfig            `json:"config"`
	Now                time.Time              `json:"now"`
	Targets            []string               `json:"targets"`
	Negotiations       map[string]Negotiation `json:"negotiations"`
	Challenges         map[string]Challenge   `json:"challenges"`
	Stats              RelayStats             `json:"stats"`
	NextNegotiationSeq uint64                 `json:"next_negotiation_seq"`
	NextChallengeSeq   uint64                 `json:"next_challenge_seq"`
}

// NtlmRelayGuard validates NTLM authentication messages against registered
// targets and one-time challenges.
type NtlmRelayGuard struct {
	cfg          RelayConfig
	now          time.Time
	mu           sync.Mutex
	targets      map[string]struct{}
	negotiations map[string]Negotiation
	challenges   map[string]Challenge
	verdictStats RelayStats
	nextNegSeq   uint64
	nextChSeq    uint64
}

// NewNtlmRelayGuard builds an empty guard with the given target bound.
func NewNtlmRelayGuard(cfg RelayConfig) *NtlmRelayGuard {
	return &NtlmRelayGuard{
		cfg:          cfg,
		targets:      make(map[string]struct{}),
		negotiations: make(map[string]Negotiation),
		challenges:   make(map[string]Challenge),
	}
}

// Config returns the configured target bound.
func (g *NtlmRelayGuard) Config() RelayConfig {
	return g.cfg
}

// SetNow sets the module clock used for negotiation and challenge records.
func (g *NtlmRelayGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// RegisterTarget adds one target service name to the registry.
func (g *NtlmRelayGuard) RegisterTarget(name string) error {
	if !isNonBlankIdentifier(name) {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.targets[name]; exists {
		return ErrTargetExists
	}
	if len(g.targets) >= g.cfg.MaxTargets {
		return ErrTargetBudget
	}

	g.targets[name] = struct{}{}
	return nil
}

// RegisteredTargets returns the registered target names in lexical order.
func (g *NtlmRelayGuard) RegisteredTargets() []string {
	g.mu.Lock()
	defer g.mu.Unlock()

	targets := make([]string, 0, len(g.targets))
	for name := range g.targets {
		targets = append(targets, name)
	}
	sort.Strings(targets)
	return targets
}

// StartNegotiation starts one negotiation for a peer.
func (g *NtlmRelayGuard) StartNegotiation(peerID string) (Negotiation, error) {
	if !isNonBlankIdentifier(peerID) {
		return Negotiation{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.nextNegSeq++
	negotiation := Negotiation{
		ID:        fmt.Sprintf("%s%d", negotiationIDPrefix, g.nextNegSeq),
		PeerID:    peerID,
		CreatedAt: g.now,
	}
	g.negotiations[negotiation.ID] = negotiation
	return negotiation, nil
}

// IssueChallenge issues the single challenge of one negotiation.
func (g *NtlmRelayGuard) IssueChallenge(negotiationID, targetName string) (Challenge, error) {
	if !isNonBlankIdentifier(negotiationID) || !isNonBlankIdentifier(targetName) {
		return Challenge{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	negotiation, exists := g.negotiations[negotiationID]
	if !exists {
		return Challenge{}, ErrNegotiationUnknown
	}
	if negotiation.ChallengeID != "" {
		return Challenge{}, ErrChallengeIssued
	}
	if _, registered := g.targets[targetName]; !registered {
		return Challenge{}, ErrTargetUnknown
	}

	g.nextChSeq++
	challenge := Challenge{
		ID:            fmt.Sprintf("%s%d", challengeIDPrefix, g.nextChSeq),
		NegotiationID: negotiation.ID,
		PeerID:        negotiation.PeerID,
		TargetName:    targetName,
		IssuedAt:      g.now,
	}
	g.challenges[challenge.ID] = challenge

	negotiation.ChallengeID = challenge.ID
	g.negotiations[negotiation.ID] = negotiation
	return challenge, nil
}

// Authenticate validates one authentication message against a challenge.
func (g *NtlmRelayGuard) Authenticate(msg AuthMessage) (Verdict, error) {
	if !isNonBlankIdentifier(msg.ChallengeID) ||
		!isNonBlankIdentifier(msg.PeerID) ||
		!isNonBlankIdentifier(msg.TargetName) {
		return Verdict{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	challenge, exists := g.challenges[msg.ChallengeID]
	if !exists {
		return Verdict{}, ErrChallengeUnknown
	}

	if challenge.Used {
		g.verdictStats.Rejected++
		g.verdictStats.Replays++
		return Verdict{Accepted: false, Reason: ReasonChallengeUsed}, nil
	}

	if msg.PeerID != challenge.PeerID {
		g.verdictStats.Rejected++
		return Verdict{Accepted: false, Reason: ReasonPeerMismatch}, nil
	}
	if msg.TargetName != challenge.TargetName {
		g.verdictStats.Rejected++
		return Verdict{Accepted: false, Reason: ReasonTargetMismatch}, nil
	}
	if len(msg.Integrity) == 0 {
		g.verdictStats.Rejected++
		return Verdict{Accepted: false, Reason: ReasonIntegrityMissing}, nil
	}
	if len(msg.ChannelDigest) == 0 {
		g.verdictStats.Rejected++
		return Verdict{Accepted: false, Reason: ReasonChannelDigestMissing}, nil
	}
	if len(msg.TransportBinding) == 0 {
		g.verdictStats.Rejected++
		return Verdict{Accepted: false, Reason: ReasonChannelBindingMissing}, nil
	}

	challenge.Used = true
	g.challenges[challenge.ID] = challenge
	g.verdictStats.Accepted++
	return Verdict{Accepted: true, Reason: ReasonAccepted}, nil
}

// LookupChallenge returns one challenge by identifier.
func (g *NtlmRelayGuard) LookupChallenge(challengeID string) (Challenge, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	challenge, exists := g.challenges[challengeID]
	return challenge, exists
}

// Stats reports targets, negotiations, challenges and verdicts.
func (g *NtlmRelayGuard) Stats() RelayStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.statsLocked()
}

// Snapshot exports targets, negotiations, challenges and counters.
func (g *NtlmRelayGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snapshot := relaySnapshot{
		Magic:              relaySnapshotMagic,
		Version:            relaySnapshotVersion,
		Config:             g.cfg,
		Now:                g.now,
		Targets:            g.registeredTargetsLocked(),
		Negotiations:       g.negotiations,
		Challenges:         g.challenges,
		Stats:              g.statsLocked(),
		NextNegotiationSeq: g.nextNegSeq,
		NextChallengeSeq:   g.nextChSeq,
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return nil, fmt.Errorf("encode NTLM relay snapshot: %w", err)
	}
	return data, nil
}

// Restore replaces the guard state from a snapshot.
func (g *NtlmRelayGuard) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}

	var snapshot relaySnapshot
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateRelaySnapshot(&snapshot); err != nil {
		return err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	g.now = snapshot.Now
	g.targets = make(map[string]struct{}, len(snapshot.Targets))
	for _, name := range snapshot.Targets {
		g.targets[name] = struct{}{}
	}
	g.negotiations = snapshot.Negotiations
	g.challenges = snapshot.Challenges
	g.verdictStats = RelayStats{
		Accepted: snapshot.Stats.Accepted,
		Rejected: snapshot.Stats.Rejected,
		Replays:  snapshot.Stats.Replays,
	}
	g.nextNegSeq = snapshot.NextNegotiationSeq
	g.nextChSeq = snapshot.NextChallengeSeq
	return nil
}

func (g *NtlmRelayGuard) registeredTargetsLocked() []string {
	targets := make([]string, 0, len(g.targets))
	for name := range g.targets {
		targets = append(targets, name)
	}
	sort.Strings(targets)
	return targets
}

func (g *NtlmRelayGuard) statsLocked() RelayStats {
	usedChallenges := 0
	for _, challenge := range g.challenges {
		if challenge.Used {
			usedChallenges++
		}
	}

	return RelayStats{
		Targets:          len(g.targets),
		Negotiations:     len(g.negotiations),
		ChallengesIssued: len(g.challenges),
		ChallengesUsed:   usedChallenges,
		Accepted:         g.verdictStats.Accepted,
		Rejected:         g.verdictStats.Rejected,
		Replays:          g.verdictStats.Replays,
	}
}

func isNonBlankIdentifier(value string) bool {
	return strings.TrimSpace(value) != ""
}

func validateRelaySnapshot(snapshot *relaySnapshot) error {
	if snapshot.Magic != relaySnapshotMagic || snapshot.Version != relaySnapshotVersion {
		return ErrBadSnapshot
	}
	if snapshot.NextNegotiationSeq != uint64(len(snapshot.Negotiations)) ||
		snapshot.NextChallengeSeq != uint64(len(snapshot.Challenges)) {
		return ErrBadSnapshot
	}

	targets := make(map[string]struct{}, len(snapshot.Targets))
	for _, name := range snapshot.Targets {
		if !isNonBlankIdentifier(name) {
			return ErrBadSnapshot
		}
		if _, exists := targets[name]; exists {
			return ErrBadSnapshot
		}
		targets[name] = struct{}{}
	}

	negotiations := snapshot.Negotiations
	if negotiations == nil {
		negotiations = make(map[string]Negotiation)
	}
	challenges := snapshot.Challenges
	if challenges == nil {
		challenges = make(map[string]Challenge)
	}

	for negotiationID, negotiation := range negotiations {
		if negotiationID == "" ||
			negotiation.ID != negotiationID ||
			!isNonBlankIdentifier(negotiation.PeerID) {
			return ErrBadSnapshot
		}
		if negotiation.ChallengeID != "" {
			challenge, exists := challenges[negotiation.ChallengeID]
			if !exists ||
				challenge.ID != negotiation.ChallengeID ||
				challenge.NegotiationID != negotiationID {
				return ErrBadSnapshot
			}
		}
	}

	for challengeID, challenge := range challenges {
		if challengeID == "" ||
			challenge.ID != challengeID ||
			!isNonBlankIdentifier(challenge.NegotiationID) ||
			!isNonBlankIdentifier(challenge.PeerID) ||
			!isNonBlankIdentifier(challenge.TargetName) {
			return ErrBadSnapshot
		}

		negotiation, exists := negotiations[challenge.NegotiationID]
		if !exists || negotiation.PeerID != challenge.PeerID {
			return ErrBadSnapshot
		}
		if _, registered := targets[challenge.TargetName]; !registered {
			return ErrBadSnapshot
		}
		if negotiation.ChallengeID != challenge.ID {
			return ErrBadSnapshot
		}
	}

	return nil
}
