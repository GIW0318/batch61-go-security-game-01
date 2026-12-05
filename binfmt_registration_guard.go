package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering binary formats and interpreters.
var (
	ErrInvalidRequest        = errors.New("invalid request")
	ErrInvalidPath           = errors.New("interpreter path is not canonical")
	ErrPathTooLong           = errors.New("interpreter path is too long")
	ErrInterpreterUnverified = errors.New("interpreter path is not verified")
	ErrInterpreterWritable   = errors.New("interpreter path is writable")
	ErrSymlinkLoop           = errors.New("interpreter symlink loop")
	ErrSymlinkDepth          = errors.New("interpreter symlink depth exceeded")
	ErrNameExists            = errors.New("registration name already exists")
	ErrNameUnknown           = errors.New("registration name unknown")
	ErrRegistrationBudget    = errors.New("registration budget exhausted")
	ErrBadSnapshot           = errors.New("malformed registration snapshot")
)

const (
	snapshotVersion = 1
	snapshotHeader  = "gsb-binfmt-registration-guard-snapshot-v1\n"
)

// BinfmtConfig carries the registration count, path length and symlink depth
// bounds. Non-positive values mean no bound.
type BinfmtConfig struct {
	MaxRegistrations int
	MaxPathLength    int
	MaxSymlinkDepth  int
}

// PathFact records one resolved filesystem fact used during interpreter
// admission.
type PathFact struct {
	Path          string
	Writable      bool
	SymlinkTarget string
}

// FormatRegistration is one binary format and its interpreter.
type FormatRegistration struct {
	Name        string
	Magic       []byte
	Mask        []byte
	Interpreter string
}

// RegistrationInfo describes one stored registration.
type RegistrationInfo struct {
	Name        string
	Magic       []byte
	Mask        []byte
	Interpreter string
	Resolved    string
	Order       int
	Generation  int
	Active      bool
}

// MatchResult is the first active registration matching a magic prefix.
type MatchResult struct {
	Name        string
	Interpreter string
	Resolved    string
	Order       int
	Generation  int
}

// BinfmtEvent is one audit record for a registration change.
type BinfmtEvent struct {
	Seq    int
	Name   string
	Action string
	At     time.Time
}

// BinfmtStats reports registrations, path facts and audit records.
type BinfmtStats struct {
	Registrations int
	Active        int
	Disabled      int
	PathFacts     int
	AuditEvents   int
}

type guardedRegistration struct {
	Name        string
	Magic       []byte
	Mask        []byte
	Interpreter string
	Resolved    string
	Order       int
	Generation  int
	Active      bool
}

type snapshotRegistration struct {
	Name        string `json:"name"`
	Magic       []byte `json:"magic"`
	Mask        []byte `json:"mask"`
	Interpreter string `json:"interpreter"`
	Resolved    string `json:"resolved"`
	Order       int    `json:"order"`
	Generation  int    `json:"generation"`
	Active      bool   `json:"active"`
}

type snapshotState struct {
	Version       int                    `json:"version"`
	NextOrder     int                    `json:"next_order"`
	NextEventSeq  int                    `json:"next_event_seq"`
	Registrations []snapshotRegistration `json:"registrations"`
	PathFacts     []PathFact             `json:"path_facts"`
	Events        []BinfmtEvent          `json:"events"`
}

// BinfmtRegistrationGuard owns binary format registrations, interpreter path
// facts and the ordered matching policy.
type BinfmtRegistrationGuard struct {
	cfg BinfmtConfig
	now time.Time
	mu  sync.Mutex

	registrations map[string]*guardedRegistration
	order         []*guardedRegistration
	nextOrder     int
	facts         map[string]PathFact
	events        []BinfmtEvent
	nextEventSeq  int
}

// NewBinfmtRegistrationGuard builds an empty guard with the given bounds.
func NewBinfmtRegistrationGuard(cfg BinfmtConfig) *BinfmtRegistrationGuard {
	return &BinfmtRegistrationGuard{
		cfg:           cfg,
		registrations: make(map[string]*guardedRegistration),
		facts:         make(map[string]PathFact),
	}
}

// Config returns the limits the guard was built with.
func (g *BinfmtRegistrationGuard) Config() BinfmtConfig {
	return g.cfg
}

// SetNow moves the module clock used for audit records.
func (g *BinfmtRegistrationGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
}

// SetPathFact records one interpreter path fact.
func (g *BinfmtRegistrationGuard) SetPathFact(fact PathFact) error {
	if err := validateCanonicalPath(fact.Path, g.cfg.MaxPathLength); err != nil {
		return err
	}
	if fact.SymlinkTarget != "" {
		if err := validateCanonicalPath(fact.SymlinkTarget, g.cfg.MaxPathLength); err != nil {
			return err
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.facts[fact.Path] = fact
	return nil
}

// Register adds one active binary format registration.
func (g *BinfmtRegistrationGuard) Register(reg FormatRegistration) (RegistrationInfo, error) {
	if err := validateFormatRegistration(reg); err != nil {
		return RegistrationInfo{}, err
	}
	if err := validateCanonicalPath(reg.Interpreter, g.cfg.MaxPathLength); err != nil {
		return RegistrationInfo{}, err
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, exists := g.registrations[reg.Name]; exists {
		return RegistrationInfo{}, ErrNameExists
	}
	if g.cfg.MaxRegistrations > 0 && len(g.registrations) >= g.cfg.MaxRegistrations {
		return RegistrationInfo{}, ErrRegistrationBudget
	}

	resolved, err := g.resolveInterpreter(reg.Interpreter)
	if err != nil {
		return RegistrationInfo{}, err
	}

	g.nextOrder++
	entry := &guardedRegistration{
		Name:        reg.Name,
		Magic:       cloneBytes(reg.Magic),
		Mask:        cloneBytes(reg.Mask),
		Interpreter: reg.Interpreter,
		Resolved:    resolved,
		Order:       g.nextOrder,
		Generation:  1,
		Active:      true,
	}
	g.registrations[entry.Name] = entry
	g.order = append(g.order, entry)
	return registrationInfo(entry), nil
}

// Replace swaps the interpreter of an existing registration in place.
func (g *BinfmtRegistrationGuard) Replace(name string, reg FormatRegistration) (RegistrationInfo, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	old, exists := g.registrations[name]
	if !exists {
		return RegistrationInfo{}, ErrNameUnknown
	}
	if reg.Name != name {
		return RegistrationInfo{}, ErrInvalidRequest
	}
	if err := validateFormatRegistration(reg); err != nil {
		return RegistrationInfo{}, err
	}
	if err := validateCanonicalPath(reg.Interpreter, g.cfg.MaxPathLength); err != nil {
		return RegistrationInfo{}, err
	}

	resolved, err := g.resolveInterpreter(reg.Interpreter)
	if err != nil {
		return RegistrationInfo{}, err
	}

	entry := &guardedRegistration{
		Name:        name,
		Magic:       cloneBytes(reg.Magic),
		Mask:        cloneBytes(reg.Mask),
		Interpreter: reg.Interpreter,
		Resolved:    resolved,
		Order:       old.Order,
		Generation:  old.Generation + 1,
		Active:      true,
	}
	for i, current := range g.order {
		if current.Name == name {
			g.order[i] = entry
			break
		}
	}
	g.registrations[name] = entry
	g.recordEvent(name, "replace")
	return registrationInfo(entry), nil
}

// Disable removes one registration from matching while keeping its name.
func (g *BinfmtRegistrationGuard) Disable(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, exists := g.registrations[name]
	if !exists {
		return ErrNameUnknown
	}
	entry.Active = false
	return nil
}

// Enable returns one disabled registration to matching.
func (g *BinfmtRegistrationGuard) Enable(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, exists := g.registrations[name]
	if !exists {
		return ErrNameUnknown
	}
	entry.Active = true
	return nil
}

// Remove deletes one registration and frees its name.
func (g *BinfmtRegistrationGuard) Remove(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.registrations[name]; !exists {
		return ErrNameUnknown
	}
	delete(g.registrations, name)
	for i, entry := range g.order {
		if entry.Name == name {
			g.order = append(g.order[:i], g.order[i+1:]...)
			break
		}
	}
	return nil
}

// Match returns the first active registration matching the magic prefix.
func (g *BinfmtRegistrationGuard) Match(magic []byte) (MatchResult, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	for _, entry := range g.order {
		if !entry.Active || len(magic) < len(entry.Mask) {
			continue
		}
		matched := true
		for i, mask := range entry.Mask {
			if (magic[i]^entry.Magic[i])&mask != 0 {
				matched = false
				break
			}
		}
		if matched {
			return MatchResult{
				Name:        entry.Name,
				Interpreter: entry.Interpreter,
				Resolved:    entry.Resolved,
				Order:       entry.Order,
				Generation:  entry.Generation,
			}, true
		}
	}
	return MatchResult{}, false
}

// Inspect returns one registration by name.
func (g *BinfmtRegistrationGuard) Inspect(name string) (RegistrationInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	entry, exists := g.registrations[name]
	if !exists {
		return RegistrationInfo{}, false
	}
	return registrationInfo(entry), true
}

// List returns registrations sorted by registration order.
func (g *BinfmtRegistrationGuard) List() []RegistrationInfo {
	g.mu.Lock()
	defer g.mu.Unlock()
	result := make([]RegistrationInfo, len(g.order))
	for i, entry := range g.order {
		result[i] = registrationInfo(entry)
	}
	return result
}

// Stats reports registrations, path facts and audit records.
func (g *BinfmtRegistrationGuard) Stats() BinfmtStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	stats := BinfmtStats{
		Registrations: len(g.registrations),
		PathFacts:     len(g.facts),
		AuditEvents:   len(g.events),
	}
	for _, entry := range g.order {
		if entry.Active {
			stats.Active++
		}
	}
	stats.Disabled = stats.Registrations - stats.Active
	return stats
}

// Snapshot exports registrations, path facts and audit records.
func (g *BinfmtRegistrationGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := snapshotState{
		Version:       snapshotVersion,
		NextOrder:     g.nextOrder,
		NextEventSeq:  g.nextEventSeq,
		Registrations: make([]snapshotRegistration, 0, len(g.order)),
		PathFacts:     make([]PathFact, 0, len(g.facts)),
		Events:        cloneEvents(g.events),
	}
	for _, entry := range g.order {
		snap.Registrations = append(snap.Registrations, snapshotRegistration{
			Name:        entry.Name,
			Magic:       cloneBytes(entry.Magic),
			Mask:        cloneBytes(entry.Mask),
			Interpreter: entry.Interpreter,
			Resolved:    entry.Resolved,
			Order:       entry.Order,
			Generation:  entry.Generation,
			Active:      entry.Active,
		})
	}
	for _, fact := range g.facts {
		snap.PathFacts = append(snap.PathFacts, fact)
	}
	sort.Slice(snap.PathFacts, func(i, j int) bool {
		return snap.PathFacts[i].Path < snap.PathFacts[j].Path
	})

	data, err := json.Marshal(snap)
	if err != nil {
		return nil, err
	}
	return append([]byte(snapshotHeader), data...), nil
}

// Restore replaces the whole guard state from a snapshot.
func (g *BinfmtRegistrationGuard) Restore(data []byte) error {
	if len(data) == 0 || !bytes.HasPrefix(data, []byte(snapshotHeader)) {
		return ErrBadSnapshot
	}
	payload := data[len(snapshotHeader):]
	var snap snapshotState
	if err := json.Unmarshal(payload, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion {
		return ErrBadSnapshot
	}

	registrations, order, facts, events, err := g.validateSnapshot(snap)
	if err != nil {
		return ErrBadSnapshot
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.registrations = registrations
	g.order = order
	g.nextOrder = snap.NextOrder
	g.facts = facts
	g.events = events
	g.nextEventSeq = snap.NextEventSeq
	return nil
}

func (g *BinfmtRegistrationGuard) validateSnapshot(snap snapshotState) (map[string]*guardedRegistration, []*guardedRegistration, map[string]PathFact, []BinfmtEvent, error) {
	if snap.NextOrder < 0 || snap.NextEventSeq < 0 {
		return nil, nil, nil, nil, ErrBadSnapshot
	}
	if g.cfg.MaxRegistrations > 0 && len(snap.Registrations) > g.cfg.MaxRegistrations {
		return nil, nil, nil, nil, ErrBadSnapshot
	}

	registrations := make(map[string]*guardedRegistration, len(snap.Registrations))
	order := make([]*guardedRegistration, 0, len(snap.Registrations))
	maxOrder := 0
	for _, saved := range snap.Registrations {
		if err := validateFormatFields(saved.Name, saved.Magic, saved.Mask); err != nil {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if saved.Order <= 0 || saved.Generation <= 0 {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if err := validateCanonicalPath(saved.Interpreter, g.cfg.MaxPathLength); err != nil {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if err := validateCanonicalPath(saved.Resolved, g.cfg.MaxPathLength); err != nil {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := registrations[saved.Name]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		entry := &guardedRegistration{
			Name:        saved.Name,
			Magic:       cloneBytes(saved.Magic),
			Mask:        cloneBytes(saved.Mask),
			Interpreter: saved.Interpreter,
			Resolved:    saved.Resolved,
			Order:       saved.Order,
			Generation:  saved.Generation,
			Active:      saved.Active,
		}
		registrations[entry.Name] = entry
		order = append(order, entry)
		if entry.Order > maxOrder {
			maxOrder = entry.Order
		}
	}
	if snap.NextOrder < maxOrder {
		return nil, nil, nil, nil, ErrBadSnapshot
	}
	sort.Slice(order, func(i, j int) bool {
		return order[i].Order < order[j].Order
	})
	for i := 1; i < len(order); i++ {
		if order[i-1].Order == order[i].Order {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
	}

	facts := make(map[string]PathFact, len(snap.PathFacts))
	for _, fact := range snap.PathFacts {
		if err := validateCanonicalPath(fact.Path, g.cfg.MaxPathLength); err != nil {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if fact.SymlinkTarget != "" {
			if err := validateCanonicalPath(fact.SymlinkTarget, g.cfg.MaxPathLength); err != nil {
				return nil, nil, nil, nil, ErrBadSnapshot
			}
		}
		if _, exists := facts[fact.Path]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		facts[fact.Path] = fact
	}

	events := cloneEvents(snap.Events)
	maxSeq := 0
	seenSeq := make(map[int]struct{}, len(events))
	for _, event := range events {
		if event.Seq <= 0 {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		if _, exists := seenSeq[event.Seq]; exists {
			return nil, nil, nil, nil, ErrBadSnapshot
		}
		seenSeq[event.Seq] = struct{}{}
		if event.Seq > maxSeq {
			maxSeq = event.Seq
		}
	}
	if snap.NextEventSeq < maxSeq {
		return nil, nil, nil, nil, ErrBadSnapshot
	}
	return registrations, order, facts, events, nil
}

func (g *BinfmtRegistrationGuard) resolveInterpreter(interpreter string) (string, error) {
	current := interpreter
	visited := make(map[string]struct{})
	depth := 0
	for {
		fact, exists := g.facts[current]
		if !exists {
			return "", ErrInterpreterUnverified
		}
		if fact.Writable {
			return "", ErrInterpreterWritable
		}
		if fact.SymlinkTarget == "" {
			return current, nil
		}
		if _, seen := visited[fact.SymlinkTarget]; seen {
			return "", ErrSymlinkLoop
		}
		visited[current] = struct{}{}
		depth++
		if g.cfg.MaxSymlinkDepth > 0 && depth > g.cfg.MaxSymlinkDepth {
			return "", ErrSymlinkDepth
		}
		current = fact.SymlinkTarget
	}
}

func (g *BinfmtRegistrationGuard) recordEvent(name, action string) {
	g.nextEventSeq++
	g.events = append(g.events, BinfmtEvent{
		Seq:    g.nextEventSeq,
		Name:   name,
		Action: action,
		At:     g.now,
	})
}

func validateFormatRegistration(reg FormatRegistration) error {
	return validateFormatFields(reg.Name, reg.Magic, reg.Mask)
}

func validateFormatFields(name string, magic, mask []byte) error {
	if strings.TrimSpace(name) == "" {
		return ErrInvalidRequest
	}
	if len(magic) == 0 || len(mask) == 0 || len(magic) != len(mask) {
		return ErrInvalidRequest
	}
	for _, value := range mask {
		if value != 0 {
			return nil
		}
	}
	return ErrInvalidRequest
}

func validateCanonicalPath(value string, maxLength int) error {
	if value == "" || !strings.HasPrefix(value, "/") || path.Clean(value) != value {
		return ErrInvalidPath
	}
	if len(value) > 1 && strings.HasSuffix(value, "/") {
		return ErrInvalidPath
	}
	if strings.IndexByte(value, 0) >= 0 {
		return ErrInvalidPath
	}
	if maxLength > 0 && len(value) > maxLength {
		return ErrPathTooLong
	}
	return nil
}

func registrationInfo(entry *guardedRegistration) RegistrationInfo {
	return RegistrationInfo{
		Name:        entry.Name,
		Magic:       cloneBytes(entry.Magic),
		Mask:        cloneBytes(entry.Mask),
		Interpreter: entry.Interpreter,
		Resolved:    entry.Resolved,
		Order:       entry.Order,
		Generation:  entry.Generation,
		Active:      entry.Active,
	}
}

func cloneBytes(value []byte) []byte {
	if value == nil {
		return nil
	}
	return append([]byte(nil), value...)
}

func cloneEvents(events []BinfmtEvent) []BinfmtEvent {
	if events == nil {
		return nil
	}
	return append([]BinfmtEvent(nil), events...)
}
