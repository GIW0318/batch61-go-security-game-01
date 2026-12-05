package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while driving the transport session.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrInvalidState      = errors.New("invalid session state")
	ErrNoCommonAlgorithm = errors.New("no common algorithm")
	ErrRekeyBudget       = errors.New("rekey budget exhausted")
	ErrBadPermit         = errors.New("invalid rekey permit")
	ErrUnknownDirection  = errors.New("unknown sequence direction")
	ErrBadSnapshot       = errors.New("malformed transport snapshot")
)

const (
	phaseInit       = "init"
	phaseVersion    = "version"
	phaseNegotiated = "negotiated"
	phaseData       = "data"
	phaseRekey      = "rekey"

	directionOut = "out"
	directionIn  = "in"

	sshVersionPrefix = "SSH-2.0-"
	maxPacketSize    = 65536

	snapshotFormat  = "gsb/batch61-go-safety-net-06/ssh-strict-kex"
	snapshotVersion = 1
)

// StrictKexConfig bounds the number of rekeys allowed on one transport
// session. A non-positive value means no bound.
type StrictKexConfig struct {
	MaxRekeys int
}

// Negotiated reports the algorithm chosen by the negotiation and the indexes
// it occupied in the local and peer lists.
type Negotiated struct {
	Algorithm  string
	LocalIndex int
	PeerIndex  int
}

// StrictStatus reports whether strict rekey handling is in effect.
type StrictStatus struct {
	Strict   bool
	Weakened bool
	Reason   string
}

// PacketRecord is one sequence assignment made for a sent or received packet.
type PacketRecord struct {
	Direction  string
	Sequence   uint64
	Generation int
	Size       int
}

// RekeyPermit authorizes one in-flight rekey for the generation it targets.
type RekeyPermit struct {
	TargetGeneration int
}

// RekeyResult reports the generation reached by a completed rekey and the
// sequence numbers the session starts from afterwards.
type RekeyResult struct {
	Generation    int
	SequenceReset bool
	OutSequence   uint64
	InSequence    uint64
}

// SessionStatus is the observable state of the transport session.
type SessionStatus struct {
	VersionDone bool
	Negotiated  bool
	Algorithm   string
	Strict      bool
	Weakened    bool
	Phase       string
	Generation  int
	OutSequence uint64
	InSequence  uint64
}

// StrictKexStats counts packets, bytes and rekeys handled by the session.
type StrictKexStats struct {
	PacketsOut int
	PacketsIn  int
	BytesOut   int
	BytesIn    int
	Rekeys     int
}

type snapshotEnvelope struct {
	Format  string        `json:"format"`
	Version int           `json:"version"`
	State   snapshotState `json:"state"`
}

type snapshotState struct {
	Config                  StrictKexConfig `json:"config"`
	LocalVersion            string          `json:"local_version"`
	PeerVersion             string          `json:"peer_version"`
	Phase                   string          `json:"phase"`
	Algorithm               string          `json:"algorithm"`
	LocalAlgorithmIndex     int             `json:"local_algorithm_index"`
	PeerAlgorithmIndex      int             `json:"peer_algorithm_index"`
	Negotiated              bool            `json:"negotiated"`
	Strict                  bool            `json:"strict"`
	Weakened                bool            `json:"weakened"`
	WeakenedReason          string          `json:"weakened_reason"`
	Generation              int             `json:"generation"`
	OutSequence             uint64          `json:"out_sequence"`
	InSequence              uint64          `json:"in_sequence"`
	PacketsOut              int             `json:"packets_out"`
	PacketsIn               int             `json:"packets_in"`
	BytesOut                int             `json:"bytes_out"`
	BytesIn                 int             `json:"bytes_in"`
	CompletedRekeys         int             `json:"completed_rekeys"`
	PendingTargetGeneration int             `json:"pending_target_generation"`
}

// SshStrictKex models one SSH transport session from version exchange through
// algorithm negotiation, strict mode confirmation, rekeying and data transfer.
type SshStrictKex struct {
	cfg              StrictKexConfig
	mu               sync.Mutex
	localVersion     string
	peerVersion      string
	phase            string
	algorithm        string
	localAlgoIndex   int
	peerAlgoIndex    int
	negotiated       bool
	strict           bool
	weakened         bool
	weakenedReason   string
	generation       int
	outSequence      uint64
	inSequence       uint64
	packetsOut       int
	packetsIn        int
	bytesOut         int
	bytesIn          int
	completedRekeys  int
	pendingTargetGen int
}

// NewSshStrictKex builds a session in its initial phase with the given bound.
func NewSshStrictKex(cfg StrictKexConfig) *SshStrictKex {
	return &SshStrictKex{
		cfg:   cfg,
		phase: phaseInit,
	}
}

// Config returns the limits the session was built with.
func (s *SshStrictKex) Config() StrictKexConfig {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// StartVersion records the local and peer version strings.
func (s *SshStrictKex) StartVersion(local, peer string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseInit {
		return ErrInvalidState
	}
	if !validSSHVersion(local) || !validSSHVersion(peer) {
		return ErrInvalidRequest
	}

	s.localVersion = local
	s.peerVersion = peer
	s.phase = phaseVersion
	return nil
}

// Negotiate picks the first locally preferred algorithm the peer also lists.
func (s *SshStrictKex) Negotiate(local, peer []string) (Negotiated, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseVersion {
		return Negotiated{}, ErrInvalidState
	}
	if len(local) == 0 || len(peer) == 0 {
		return Negotiated{}, ErrInvalidRequest
	}

	choice, ok := selectNegotiatedAlgorithm(local, peer)
	if !ok {
		return Negotiated{}, ErrNoCommonAlgorithm
	}

	s.algorithm = choice.Algorithm
	s.localAlgoIndex = choice.LocalIndex
	s.peerAlgoIndex = choice.PeerIndex
	s.negotiated = true
	s.phase = phaseNegotiated
	return choice, nil
}

// SetStrictSupport confirms whether the peer supports strict rekey handling.
func (s *SshStrictKex) SetStrictSupport(peerSupports bool) (StrictStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseNegotiated {
		return StrictStatus{}, ErrInvalidState
	}

	status := StrictStatus{}
	if peerSupports {
		s.strict = true
		s.weakened = false
		s.weakenedReason = ""
		status.Strict = true
	} else {
		reason := "peer does not support the SSH strict key-exchange extension; session continues in explicitly weakened compatibility mode"
		s.strict = false
		s.weakened = true
		s.weakenedReason = reason
		status.Weakened = true
		status.Reason = reason
	}

	s.phase = phaseData
	s.generation = 1
	s.outSequence = 0
	s.inSequence = 0
	return status, nil
}

// BeginRekey opens the in-flight rekey and returns its permit.
func (s *SshStrictKex) BeginRekey() (RekeyPermit, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseData {
		return RekeyPermit{}, ErrInvalidState
	}
	if s.cfg.MaxRekeys > 0 && s.completedRekeys >= s.cfg.MaxRekeys {
		return RekeyPermit{}, ErrRekeyBudget
	}

	targetGeneration := s.generation + 1
	s.phase = phaseRekey
	s.pendingTargetGen = targetGeneration
	return RekeyPermit{TargetGeneration: targetGeneration}, nil
}

// FinishRekey completes the in-flight rekey when the permit still matches.
func (s *SshStrictKex) FinishRekey(permit RekeyPermit) (RekeyResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseRekey {
		return RekeyResult{}, ErrInvalidState
	}
	if permit.TargetGeneration != s.pendingTargetGen {
		return RekeyResult{}, ErrBadPermit
	}

	s.generation = permit.TargetGeneration
	s.pendingTargetGen = 0
	s.phase = phaseData
	s.completedRekeys++

	result := RekeyResult{
		Generation:  s.generation,
		OutSequence: s.outSequence,
		InSequence:  s.inSequence,
	}

	if s.strict {
		s.outSequence = 0
		s.inSequence = 0
		result.SequenceReset = true
		result.OutSequence = 0
		result.InSequence = 0
	}

	return result, nil
}

// SendPacket assigns the next outgoing sequence number to a packet.
func (s *SshStrictKex) SendPacket(size int) (PacketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseData {
		return PacketRecord{}, ErrInvalidState
	}
	if !validPacketSize(size) {
		return PacketRecord{}, ErrInvalidRequest
	}

	sequence := s.outSequence
	s.outSequence++
	s.packetsOut++
	s.bytesOut += size

	return PacketRecord{
		Direction:  directionOut,
		Sequence:   sequence,
		Generation: s.generation,
		Size:       size,
	}, nil
}

// ReceivePacket assigns the next incoming sequence number to a packet.
// Packets arriving while a rekey is in progress remain on the old generation.
func (s *SshStrictKex) ReceivePacket(size int) (PacketRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.phase != phaseData && s.phase != phaseRekey {
		return PacketRecord{}, ErrInvalidState
	}
	if !validPacketSize(size) {
		return PacketRecord{}, ErrInvalidRequest
	}

	sequence := s.inSequence
	s.inSequence++
	s.packetsIn++
	s.bytesIn += size

	return PacketRecord{
		Direction:  directionIn,
		Sequence:   sequence,
		Generation: s.generation,
		Size:       size,
	}, nil
}

// Sequence returns the next sequence number for one direction.
func (s *SshStrictKex) Sequence(direction string) (uint64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch direction {
	case directionOut:
		return s.outSequence, nil
	case directionIn:
		return s.inSequence, nil
	default:
		return 0, ErrUnknownDirection
	}
}

// Status returns the observable session state.
func (s *SshStrictKex) Status() SessionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()

	return SessionStatus{
		VersionDone: s.phase != phaseInit,
		Negotiated:  s.negotiated,
		Algorithm:   s.algorithm,
		Strict:      s.strict,
		Weakened:    s.weakened,
		Phase:       s.phase,
		Generation:  s.generation,
		OutSequence: s.outSequence,
		InSequence:  s.inSequence,
	}
}

// Stats returns packet, byte and rekey counters.
func (s *SshStrictKex) Stats() StrictKexStats {
	s.mu.Lock()
	defer s.mu.Unlock()

	return StrictKexStats{
		PacketsOut: s.packetsOut,
		PacketsIn:  s.packetsIn,
		BytesOut:   s.bytesOut,
		BytesIn:    s.bytesIn,
		Rekeys:     s.completedRekeys,
	}
}

// Snapshot exports the whole session state, including any unfinished permit.
func (s *SshStrictKex) Snapshot() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	state := snapshotState{
		Config:                  s.cfg,
		LocalVersion:            s.localVersion,
		PeerVersion:             s.peerVersion,
		Phase:                   s.phase,
		Algorithm:               s.algorithm,
		LocalAlgorithmIndex:     s.localAlgoIndex,
		PeerAlgorithmIndex:      s.peerAlgoIndex,
		Negotiated:              s.negotiated,
		Strict:                  s.strict,
		Weakened:                s.weakened,
		WeakenedReason:          s.weakenedReason,
		Generation:              s.generation,
		OutSequence:             s.outSequence,
		InSequence:              s.inSequence,
		PacketsOut:              s.packetsOut,
		PacketsIn:               s.packetsIn,
		BytesOut:                s.bytesOut,
		BytesIn:                 s.bytesIn,
		CompletedRekeys:         s.completedRekeys,
		PendingTargetGeneration: s.pendingTargetGen,
	}

	data, err := json.Marshal(snapshotEnvelope{
		Format:  snapshotFormat,
		Version: snapshotVersion,
		State:   state,
	})
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Restore replaces the whole session state from a snapshot.
func (s *SshStrictKex) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Format != snapshotFormat || envelope.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	if err := envelope.State.validate(); err != nil {
		return ErrBadSnapshot
	}

	state := envelope.State
	s.mu.Lock()
	defer s.mu.Unlock()

	s.cfg = state.Config
	s.localVersion = state.LocalVersion
	s.peerVersion = state.PeerVersion
	s.phase = state.Phase
	s.algorithm = state.Algorithm
	s.localAlgoIndex = state.LocalAlgorithmIndex
	s.peerAlgoIndex = state.PeerAlgorithmIndex
	s.negotiated = state.Negotiated
	s.strict = state.Strict
	s.weakened = state.Weakened
	s.weakenedReason = state.WeakenedReason
	s.generation = state.Generation
	s.outSequence = state.OutSequence
	s.inSequence = state.InSequence
	s.packetsOut = state.PacketsOut
	s.packetsIn = state.PacketsIn
	s.bytesOut = state.BytesOut
	s.bytesIn = state.BytesIn
	s.completedRekeys = state.CompletedRekeys
	s.pendingTargetGen = state.PendingTargetGeneration
	return nil
}

func validSSHVersion(version string) bool {
	return strings.HasPrefix(version, sshVersionPrefix)
}

func validPacketSize(size int) bool {
	return size >= 1 && size <= maxPacketSize
}

func selectNegotiatedAlgorithm(local, peer []string) (Negotiated, bool) {
	peerIndexes := make(map[string]int, len(peer))
	for index, algorithm := range peer {
		if _, exists := peerIndexes[algorithm]; !exists {
			peerIndexes[algorithm] = index
		}
	}

	for localIndex, algorithm := range local {
		if peerIndex, supported := peerIndexes[algorithm]; supported {
			return Negotiated{
				Algorithm:  algorithm,
				LocalIndex: localIndex,
				PeerIndex:  peerIndex,
			}, true
		}
	}
	return Negotiated{}, false
}

func (state snapshotState) validate() error {
	if state.CompletedRekeys < 0 || state.PacketsOut < 0 || state.PacketsIn < 0 ||
		state.BytesOut < 0 || state.BytesIn < 0 || state.LocalAlgorithmIndex < 0 ||
		state.PeerAlgorithmIndex < 0 {
		return ErrBadSnapshot
	}

	switch state.Phase {
	case phaseInit:
		if state.LocalVersion != "" || state.PeerVersion != "" || state.Algorithm != "" ||
			state.Negotiated || state.Strict || state.Weakened || state.Generation != 0 ||
			state.OutSequence != 0 || state.InSequence != 0 || state.PendingTargetGeneration != 0 {
			return ErrBadSnapshot
		}
	case phaseVersion:
		if !validSSHVersion(state.LocalVersion) || !validSSHVersion(state.PeerVersion) ||
			state.Algorithm != "" || state.Negotiated || state.Strict || state.Weakened ||
			state.Generation != 0 || state.OutSequence != 0 || state.InSequence != 0 ||
			state.PendingTargetGeneration != 0 {
			return ErrBadSnapshot
		}
	case phaseNegotiated:
		if !validSSHVersion(state.LocalVersion) || !validSSHVersion(state.PeerVersion) ||
			!state.Negotiated || state.Algorithm == "" || state.Strict || state.Weakened ||
			state.Generation != 0 || state.OutSequence != 0 || state.InSequence != 0 ||
			state.PendingTargetGeneration != 0 {
			return ErrBadSnapshot
		}
	case phaseData:
		if !validSSHVersion(state.LocalVersion) || !validSSHVersion(state.PeerVersion) ||
			!state.Negotiated || state.Algorithm == "" || state.Strict == state.Weakened ||
			state.Generation < 1 || state.PendingTargetGeneration != 0 {
			return ErrBadSnapshot
		}
	case phaseRekey:
		if !validSSHVersion(state.LocalVersion) || !validSSHVersion(state.PeerVersion) ||
			!state.Negotiated || state.Algorithm == "" || state.Strict == state.Weakened ||
			state.Generation < 1 || state.PendingTargetGeneration != state.Generation+1 {
			return ErrBadSnapshot
		}
	default:
		return ErrBadSnapshot
	}

	if state.Weakened && state.WeakenedReason == "" {
		return ErrBadSnapshot
	}
	return nil
}
