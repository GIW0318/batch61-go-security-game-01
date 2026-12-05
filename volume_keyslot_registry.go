package task

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

// Errors reported while registering keyslots, rotating material and
// unlocking a volume.
var (
	ErrInvalidRequest       = errors.New("invalid request")
	ErrVolumeInitialized    = errors.New("volume already initialized")
	ErrVolumeNotInitialized = errors.New("volume not initialized")
	ErrHeaderMismatch       = errors.New("volume header digest mismatch")
	ErrNoFreeSlot           = errors.New("no free keyslot")
	ErrSlotNotActive        = errors.New("keyslot not active")
	ErrSlotNotRetired       = errors.New("keyslot not retired")
	ErrLastUsableSlot       = errors.New("last usable keyslot")
	ErrPassphraseMismatch   = errors.New("passphrase mismatch")
	ErrUnlockDenied         = errors.New("unlock denied")
	ErrVolumeLocked         = errors.New("volume not unlockable")
	ErrBadSnapshot          = errors.New("malformed snapshot")
)

// SlotState is the lifecycle state of one keyslot.
type SlotState int

// Keyslot states.
const (
	SlotFree SlotState = iota
	SlotActive
	SlotRetired
)

// SlotPurpose is the intended use of one keyslot.
type SlotPurpose int

// Keyslot purposes.
const (
	PurposeUnlock SlotPurpose = iota
	PurposeRecovery
)

// Keyslot is the externally visible state of one keyslot.
type Keyslot struct {
	ID         int
	State      SlotState
	Purpose    SlotPurpose
	Generation int
	FailCount  int
	Throttled  bool
}

// UnlockResult reports which keyslot unlocked the volume.
type UnlockResult struct {
	SlotID     int
	Purpose    SlotPurpose
	Generation int
}

// VolumeStatus reports volume level state.
type VolumeStatus struct {
	Initialized  bool
	HeaderDigest string
	Unlocked     bool
	Slots        int
	Active       int
	Usable       int
	Generation   int
}

// KeyslotConfig carries the fixed keyslot count and the per-slot attempt cap.
type KeyslotConfig struct {
	SlotCount          int
	MaxAttemptsPerSlot int
}

// KeyslotEvent is one keyslot or unlock decision.
type KeyslotEvent struct {
	Seq    int
	Action string
	SlotID int
	Detail string
	At     time.Time
}

// KeyslotStats reports the current keyslot occupancy and counters.
type KeyslotStats struct {
	Slots       int
	Active      int
	Retired     int
	Free        int
	Unlocks     int
	Denials     int
	AuditEvents int
}

// VolumeKeyslotRegistry owns the fixed keyslot table, the volume header
// digest and the unlock attempt accounting.
type VolumeKeyslotRegistry struct {
	cfg KeyslotConfig
	now time.Time

	mu           sync.Mutex
	initialized  bool
	headerDigest string
	unlocked     bool
	generation   int
	slots        []keyslotRecord
	audit        []KeyslotEvent
	nextSeq      int
	unlocks      int
	denials      int
}

type keyslotRecord struct {
	id         int
	state      SlotState
	purpose    SlotPurpose
	generation int
	failCount  int
	throttled  bool
	credential string
}

const (
	snapshotMagic   = "gsb-volume-keyslot-registry"
	snapshotVersion = 1
)

type snapshotEnvelope struct {
	Magic    string          `json:"magic"`
	Version  int             `json:"version"`
	Checksum string          `json:"checksum"`
	Payload  json.RawMessage `json:"payload"`
}

type snapshotPayload struct {
	Config       KeyslotConfig  `json:"config"`
	Initialized  bool           `json:"initialized"`
	HeaderDigest string         `json:"header_digest"`
	Unlocked     bool           `json:"unlocked"`
	Generation   int            `json:"generation"`
	Slots        []snapshotSlot `json:"slots"`
	Audit        []KeyslotEvent `json:"audit"`
	Unlocks      int            `json:"unlocks"`
	Denials      int            `json:"denials"`
}

type snapshotSlot struct {
	ID         int         `json:"id"`
	State      SlotState   `json:"state"`
	Purpose    SlotPurpose `json:"purpose"`
	Generation int         `json:"generation"`
	FailCount  int         `json:"fail_count"`
	Throttled  bool        `json:"throttled"`
	Credential string      `json:"credential"`
}

// NewVolumeKeyslotRegistry builds an uninitialized registry with the given
// keyslot count.
func NewVolumeKeyslotRegistry(cfg KeyslotConfig) *VolumeKeyslotRegistry {
	return &VolumeKeyslotRegistry{cfg: cfg}
}

// Config returns the fixed keyslot count and attempt cap.
func (k *VolumeKeyslotRegistry) Config() KeyslotConfig {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.cfg
}

// SetNow moves the module clock used for audit records.
func (k *VolumeKeyslotRegistry) SetNow(now time.Time) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.now = now
}

// Initialize binds the volume header digest and creates the free keyslots.
func (k *VolumeKeyslotRegistry) Initialize(headerDigest string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.initialized {
		return ErrVolumeInitialized
	}
	if strings.TrimSpace(headerDigest) == "" || k.cfg.SlotCount <= 0 || k.cfg.MaxAttemptsPerSlot <= 0 {
		return ErrInvalidRequest
	}

	k.initialized = true
	k.headerDigest = headerDigest
	k.unlocked = false
	k.generation = 1
	k.slots = make([]keyslotRecord, k.cfg.SlotCount)
	for i := range k.slots {
		k.slots[i] = keyslotRecord{id: i, state: SlotFree, purpose: PurposeUnlock}
	}
	k.audit = nil
	k.nextSeq = 0
	k.unlocks = 0
	k.denials = 0
	k.appendEvent("initialize", -1, "volume initialized")
	return nil
}

// Status returns the volume level state.
func (k *VolumeKeyslotRegistry) Status() VolumeStatus {
	k.mu.Lock()
	defer k.mu.Unlock()

	active, usable := k.slotCounts()
	return VolumeStatus{
		Initialized:  k.initialized,
		HeaderDigest: k.headerDigest,
		Unlocked:     k.unlocked,
		Slots:        k.cfg.SlotCount,
		Active:       active,
		Usable:       usable,
		Generation:   k.generation,
	}
}

// Enroll adds one passphrase in the lowest free keyslot.
func (k *VolumeKeyslotRegistry) Enroll(passphrase string, purpose SlotPurpose, headerDigest string) (Keyslot, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return Keyslot{}, ErrVolumeNotInitialized
	}
	if headerDigest != k.headerDigest {
		return Keyslot{}, ErrHeaderMismatch
	}
	if strings.TrimSpace(passphrase) == "" || !validPurpose(purpose) {
		return Keyslot{}, ErrInvalidRequest
	}

	free := k.lowestFreeSlot()
	if free < 0 {
		return Keyslot{}, ErrNoFreeSlot
	}

	k.generation++
	k.slots[free] = keyslotRecord{
		id:         free,
		state:      SlotActive,
		purpose:    purpose,
		generation: k.generation,
		credential: credentialHash(passphrase),
	}
	k.appendEvent("enroll", free, fmt.Sprintf("purpose=%d", purpose))
	return k.publicSlot(k.slots[free]), nil
}

// Rotate writes a new passphrase into a free keyslot before retiring the old
// keyslot.
func (k *VolumeKeyslotRegistry) Rotate(slotID int, newPassphrase string, headerDigest string) (Keyslot, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return Keyslot{}, ErrVolumeNotInitialized
	}
	if headerDigest != k.headerDigest {
		return Keyslot{}, ErrHeaderMismatch
	}
	if strings.TrimSpace(newPassphrase) == "" {
		return Keyslot{}, ErrInvalidRequest
	}
	if !k.validSlotID(slotID) {
		return Keyslot{}, ErrInvalidRequest
	}
	if k.slots[slotID].state != SlotActive {
		return Keyslot{}, ErrSlotNotActive
	}

	free := k.lowestFreeSlot()
	if free < 0 {
		return Keyslot{}, ErrNoFreeSlot
	}

	oldPurpose := k.slots[slotID].purpose
	newGeneration := k.generation + 1
	k.slots[free] = keyslotRecord{
		id:         free,
		state:      SlotActive,
		purpose:    oldPurpose,
		generation: newGeneration,
		credential: credentialHash(newPassphrase),
	}
	k.slots[slotID].state = SlotRetired
	k.slots[slotID].credential = ""
	k.generation = newGeneration
	k.appendEvent("rotate", free, fmt.Sprintf("replaces slot %d", slotID))
	return k.publicSlot(k.slots[free]), nil
}

// ChangePassphrase replaces the material of one active keyslot.
func (k *VolumeKeyslotRegistry) ChangePassphrase(slotID int, oldPassphrase, newPassphrase, headerDigest string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return ErrVolumeNotInitialized
	}
	if headerDigest != k.headerDigest {
		return ErrHeaderMismatch
	}
	if strings.TrimSpace(newPassphrase) == "" {
		return ErrInvalidRequest
	}
	if !k.validSlotID(slotID) {
		return ErrInvalidRequest
	}
	if k.slots[slotID].state != SlotActive {
		return ErrSlotNotActive
	}
	if !credentialsEqual(k.slots[slotID].credential, credentialHash(oldPassphrase)) {
		return ErrPassphraseMismatch
	}

	k.generation++
	k.slots[slotID].credential = credentialHash(newPassphrase)
	k.slots[slotID].generation = k.generation
	k.slots[slotID].failCount = 0
	k.slots[slotID].throttled = false
	k.appendEvent("change-passphrase", slotID, "passphrase changed")
	return nil
}

// Retire removes one active keyslot while keeping another usable keyslot.
func (k *VolumeKeyslotRegistry) Retire(slotID int, headerDigest string) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return ErrVolumeNotInitialized
	}
	if headerDigest != k.headerDigest {
		return ErrHeaderMismatch
	}
	if !k.validSlotID(slotID) {
		return ErrInvalidRequest
	}
	if k.slots[slotID].state != SlotActive {
		return ErrSlotNotActive
	}

	remainingUsable := 0
	for i := range k.slots {
		if i == slotID {
			continue
		}
		if k.slots[i].state == SlotActive && !k.slots[i].throttled {
			remainingUsable++
		}
	}
	if remainingUsable == 0 {
		return ErrLastUsableSlot
	}

	k.slots[slotID].state = SlotRetired
	k.slots[slotID].credential = ""
	k.appendEvent("retire", slotID, "keyslot retired")
	return nil
}

// Wipe clears a retired keyslot and returns it to the free pool.
func (k *VolumeKeyslotRegistry) Wipe(slotID int) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return ErrVolumeNotInitialized
	}
	if !k.validSlotID(slotID) {
		return ErrInvalidRequest
	}
	if k.slots[slotID].state != SlotRetired {
		return ErrSlotNotRetired
	}

	k.slots[slotID] = keyslotRecord{id: slotID, state: SlotFree, purpose: PurposeUnlock}
	k.appendEvent("wipe", slotID, "keyslot wiped")
	return nil
}

// Unlock tries each usable active keyslot in ascending identifier order.
func (k *VolumeKeyslotRegistry) Unlock(passphrase string) (UnlockResult, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if !k.initialized {
		return UnlockResult{}, ErrVolumeNotInitialized
	}

	hasUsable := false
	for i := range k.slots {
		if k.slots[i].state == SlotActive && !k.slots[i].throttled {
			hasUsable = true
			break
		}
	}
	if !hasUsable {
		return UnlockResult{}, ErrVolumeLocked
	}

	candidate := credentialHash(passphrase)
	attempted := 0
	for i := range k.slots {
		slot := &k.slots[i]
		if slot.state != SlotActive || slot.throttled {
			continue
		}
		attempted++
		if credentialsEqual(slot.credential, candidate) {
			slot.failCount = 0
			slot.throttled = false
			k.unlocked = true
			k.unlocks++
			k.appendEvent("unlock", slot.id, fmt.Sprintf("purpose=%d generation=%d", slot.purpose, slot.generation))
			return UnlockResult{SlotID: slot.id, Purpose: slot.purpose, Generation: slot.generation}, nil
		}
		slot.failCount++
		if slot.failCount >= k.cfg.MaxAttemptsPerSlot {
			slot.throttled = true
		}
	}

	k.denials++
	k.appendEvent("unlock-denied", -1, fmt.Sprintf("attempted=%d", attempted))
	return UnlockResult{}, ErrUnlockDenied
}

// Slots returns keyslot states in identifier order.
func (k *VolumeKeyslotRegistry) Slots() []Keyslot {
	k.mu.Lock()
	defer k.mu.Unlock()

	out := make([]Keyslot, len(k.slots))
	for i := range k.slots {
		out[i] = k.publicSlot(k.slots[i])
	}
	return out
}

// AuditLog returns keyslot decisions in sequence order.
func (k *VolumeKeyslotRegistry) AuditLog() []KeyslotEvent {
	k.mu.Lock()
	defer k.mu.Unlock()

	out := make([]KeyslotEvent, len(k.audit))
	copy(out, k.audit)
	return out
}

// Stats reports keyslot occupancy and unlock counters.
func (k *VolumeKeyslotRegistry) Stats() KeyslotStats {
	k.mu.Lock()
	defer k.mu.Unlock()

	active, retired := 0, 0
	for i := range k.slots {
		switch k.slots[i].state {
		case SlotActive:
			active++
		case SlotRetired:
			retired++
		}
	}
	return KeyslotStats{
		Slots:       k.cfg.SlotCount,
		Active:      active,
		Retired:     retired,
		Free:        len(k.slots) - active - retired,
		Unlocks:     k.unlocks,
		Denials:     k.denials,
		AuditEvents: len(k.audit),
	}
}

// Snapshot exports volume state, keyslots and the audit trail.
func (k *VolumeKeyslotRegistry) Snapshot() ([]byte, error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	payload := snapshotPayload{
		Config:       k.cfg,
		Initialized:  k.initialized,
		HeaderDigest: k.headerDigest,
		Unlocked:     k.unlocked,
		Generation:   k.generation,
		Slots:        make([]snapshotSlot, len(k.slots)),
		Audit:        append([]KeyslotEvent(nil), k.audit...),
		Unlocks:      k.unlocks,
		Denials:      k.denials,
	}
	for i := range k.slots {
		payload.Slots[i] = snapshotSlot{
			ID:         k.slots[i].id,
			State:      k.slots[i].state,
			Purpose:    k.slots[i].purpose,
			Generation: k.slots[i].generation,
			FailCount:  k.slots[i].failCount,
			Throttled:  k.slots[i].throttled,
			Credential: k.slots[i].credential,
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	checksum := sha256.Sum256(raw)
	envelope := snapshotEnvelope{
		Magic:    snapshotMagic,
		Version:  snapshotVersion,
		Checksum: hex.EncodeToString(checksum[:]),
		Payload:  raw,
	}
	return json.Marshal(envelope)
}

// Restore replaces the whole volume, keyslot and audit state.
func (k *VolumeKeyslotRegistry) Restore(data []byte) error {
	k.mu.Lock()
	defer k.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var envelope snapshotEnvelope
	if err := json.Unmarshal(data, &envelope); err != nil {
		return ErrBadSnapshot
	}
	if envelope.Magic != snapshotMagic || envelope.Version != snapshotVersion || len(envelope.Payload) == 0 {
		return ErrBadSnapshot
	}
	checksum := sha256.Sum256(envelope.Payload)
	if !credentialsEqual(envelope.Checksum, hex.EncodeToString(checksum[:])) {
		return ErrBadSnapshot
	}

	var payload snapshotPayload
	if err := json.Unmarshal(envelope.Payload, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Config.SlotCount <= 0 || payload.Config.MaxAttemptsPerSlot <= 0 {
		return ErrBadSnapshot
	}
	if payload.Unlocks < 0 || payload.Denials < 0 || payload.Generation < 0 {
		return ErrBadSnapshot
	}
	if payload.Initialized {
		if strings.TrimSpace(payload.HeaderDigest) == "" || payload.Generation < 1 ||
			len(payload.Slots) != payload.Config.SlotCount {
			return ErrBadSnapshot
		}
	} else if payload.HeaderDigest != "" || payload.Unlocked || payload.Generation != 0 || len(payload.Slots) != 0 {
		return ErrBadSnapshot
	}

	slots := make([]keyslotRecord, len(payload.Slots))
	for i, slot := range payload.Slots {
		if slot.ID != i || !validState(slot.State) || !validPurpose(slot.Purpose) ||
			slot.Generation < 0 || slot.FailCount < 0 ||
			slot.FailCount > payload.Config.MaxAttemptsPerSlot {
			return ErrBadSnapshot
		}
		switch slot.State {
		case SlotFree:
			if slot.Credential != "" || slot.FailCount != 0 || slot.Throttled {
				return ErrBadSnapshot
			}
		case SlotActive:
			if slot.Credential == "" || slot.Generation < 1 {
				return ErrBadSnapshot
			}
		case SlotRetired:
			if slot.Credential != "" {
				return ErrBadSnapshot
			}
		}
		slots[i] = keyslotRecord{
			id:         slot.ID,
			state:      slot.State,
			purpose:    slot.Purpose,
			generation: slot.Generation,
			failCount:  slot.FailCount,
			throttled:  slot.Throttled,
			credential: slot.Credential,
		}
	}
	for i := range payload.Audit {
		if payload.Audit[i].Seq != i+1 || payload.Audit[i].Action == "" {
			return ErrBadSnapshot
		}
	}

	k.initialized = payload.Initialized
	k.cfg = payload.Config
	k.headerDigest = payload.HeaderDigest
	k.unlocked = payload.Unlocked
	k.generation = payload.Generation
	k.slots = slots
	k.audit = append([]KeyslotEvent(nil), payload.Audit...)
	k.nextSeq = len(k.audit)
	k.unlocks = payload.Unlocks
	k.denials = payload.Denials
	return nil
}

func (k *VolumeKeyslotRegistry) appendEvent(action string, slotID int, detail string) {
	k.nextSeq++
	k.audit = append(k.audit, KeyslotEvent{
		Seq:    k.nextSeq,
		Action: action,
		SlotID: slotID,
		Detail: detail,
		At:     k.now,
	})
}

func (k *VolumeKeyslotRegistry) slotCounts() (active int, usable int) {
	for i := range k.slots {
		if k.slots[i].state == SlotActive {
			active++
			if !k.slots[i].throttled {
				usable++
			}
		}
	}
	return active, usable
}

func (k *VolumeKeyslotRegistry) lowestFreeSlot() int {
	for i := range k.slots {
		if k.slots[i].state == SlotFree {
			return i
		}
	}
	return -1
}

func (k *VolumeKeyslotRegistry) validSlotID(id int) bool {
	return id >= 0 && id < len(k.slots)
}

func (k *VolumeKeyslotRegistry) publicSlot(slot keyslotRecord) Keyslot {
	return Keyslot{
		ID:         slot.id,
		State:      slot.state,
		Purpose:    slot.purpose,
		Generation: slot.generation,
		FailCount:  slot.failCount,
		Throttled:  slot.throttled,
	}
}

func validPurpose(purpose SlotPurpose) bool {
	return purpose == PurposeUnlock || purpose == PurposeRecovery
}

func validState(state SlotState) bool {
	return state == SlotFree || state == SlotActive || state == SlotRetired
}

func credentialHash(passphrase string) string {
	sum := sha256.Sum256([]byte(passphrase))
	return hex.EncodeToString(sum[:])
}

func credentialsEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
