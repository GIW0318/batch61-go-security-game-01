package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while registering sessions and terminals and while judging
// injection requests.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrSessionExists      = errors.New("session already exists")
	ErrSessionNotFound    = errors.New("session not found")
	ErrTerminalExists     = errors.New("terminal already exists")
	ErrTerminalNotFound   = errors.New("terminal not found")
	ErrTerminalOwned      = errors.New("terminal already owned")
	ErrSessionHasTerminal = errors.New("session already owns a terminal")
	ErrNotOwner           = errors.New("caller is not the terminal owner")
	ErrNotForeground      = errors.New("process group is not in the foreground")
	ErrTerminalUnowned    = errors.New("terminal has no owner")
	ErrNoTerminal         = errors.New("session has no terminal")
	ErrBudgetExhausted    = errors.New("terminal injection budget exhausted")
	ErrBadSnapshot        = errors.New("malformed tty snapshot")
)

// Audit action labels stored in TtyEvent.Action.
const (
	actionAttach         = "attach"
	actionDetach         = "detach"
	actionSetForeground  = "set_foreground"
	actionInjectAccepted = "inject_accepted"
	actionInjectRejected = "inject_rejected"
)

// snapshotFormatVersion identifies the on-disk snapshot layout.
const snapshotFormatVersion = 1

// TtyConfig carries the upper bound applied to every terminal injection
// budget. A non-positive value means no bound.
type TtyConfig struct {
	MaxBudget int
}

// TerminalInfo describes one controlling terminal and its current owner.
type TerminalInfo struct {
	TerminalID      string
	OwnerSession    string
	ForegroundGroup string
	Budget          int
	Remaining       int
	Generation      int
}

// InjectionReceipt is returned for one accepted injection.
type InjectionReceipt struct {
	TerminalID string
	SessionID  string
	GroupID    string
	Seq        int
	Remaining  int
	At         time.Time
}

// TtyEvent is one audit record for an accepted or rejected operation.
type TtyEvent struct {
	Seq        int
	TerminalID string
	SessionID  string
	GroupID    string
	Action     string
	At         time.Time
}

// TtyStats reports the current guard occupancy.
type TtyStats struct {
	Sessions    int
	Terminals   int
	Owned       int
	Injections  int
	Rejected    int
	AuditEvents int
}

type sessionRecord struct {
	ID         string
	LeaderPID  string
	TerminalID string
}

type terminalRecord struct {
	ID              string
	Budget          int
	Remaining       int
	Seq             int
	Generation      int
	OwnerSession    string
	ForegroundGroup string
}

// TtyInjectionGuard owns sessions, controlling terminals and the foreground
// process group used to admit injections. Every piece of mutable state is
// guarded by mu so ownership transitions, foreground switches and budget
// adjudication are atomic with respect to concurrent callers.
type TtyInjectionGuard struct {
	cfg TtyConfig

	mu  sync.Mutex
	now time.Time

	sessions  map[string]*sessionRecord
	terminals map[string]*terminalRecord

	events     []TtyEvent
	eventSeq   int
	injections int
	rejected   int
}

// NewTtyInjectionGuard builds an empty guard with the given budget bound.
func NewTtyInjectionGuard(cfg TtyConfig) *TtyInjectionGuard {
	return &TtyInjectionGuard{
		cfg:       cfg,
		sessions:  make(map[string]*sessionRecord),
		terminals: make(map[string]*terminalRecord),
	}
}

// Config returns the limits the guard was built with.
func (g *TtyInjectionGuard) Config() TtyConfig {
	return g.cfg
}

// SetNow moves the module clock used for audit records and receipts.
func (g *TtyInjectionGuard) SetNow(now time.Time) {
	g.mu.Lock()
	g.now = now
	g.mu.Unlock()
}

// clockLocked returns the configured clock, falling back to wall-clock time
// when no explicit clock has been installed. Callers must hold g.mu.
func (g *TtyInjectionGuard) clockLocked() time.Time {
	if !g.now.IsZero() {
		return g.now
	}
	return time.Now()
}

// isBlank reports whether s is empty or contains only whitespace.
func isBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}

// appendEventLocked appends one audit record and assigns its global sequence
// number. Callers must hold g.mu.
func (g *TtyInjectionGuard) appendEventLocked(terminalID, sessionID, groupID, action string) TtyEvent {
	g.eventSeq++
	event := TtyEvent{
		Seq:        g.eventSeq,
		TerminalID: terminalID,
		SessionID:  sessionID,
		GroupID:    groupID,
		Action:     action,
		At:         g.clockLocked(),
	}
	g.events = append(g.events, event)
	return event
}

// rejectInjectLocked records a rejected injection attempt: it bumps the
// rejection counter and writes an audit record without touching budget or
// the terminal injection sequence. Callers must hold g.mu.
func (g *TtyInjectionGuard) rejectInjectLocked(terminalID, sessionID, groupID string) {
	g.rejected++
	g.appendEventLocked(terminalID, sessionID, groupID, actionInjectRejected)
}

// releaseTerminalLocked detaches a session from its terminal, making the
// terminal unowned and clearing its foreground group. Budget balance and
// injection sequence are preserved. The terminal generation advances to
// mark the new ownership epoch. Callers must hold g.mu.
func (g *TtyInjectionGuard) releaseTerminalLocked(session *sessionRecord) {
	terminalID := session.TerminalID
	session.TerminalID = ""
	if terminalID == "" {
		return
	}
	terminal := g.terminals[terminalID]
	if terminal == nil {
		return
	}
	terminal.OwnerSession = ""
	terminal.ForegroundGroup = ""
	terminal.Generation++
}

// CreateSession registers one session and its leader.
func (g *TtyInjectionGuard) CreateSession(sessionID, leaderPID string) error {
	if isBlank(sessionID) || isBlank(leaderPID) {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.sessions[sessionID]; exists {
		return ErrSessionExists
	}
	g.sessions[sessionID] = &sessionRecord{ID: sessionID, LeaderPID: leaderPID}
	return nil
}

// EndSession removes a session. When the session still owns a terminal the
// terminal is released back to the unowned pool (leader exit) and its
// foreground group is revoked.
func (g *TtyInjectionGuard) EndSession(sessionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	session, ok := g.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if session.TerminalID != "" {
		if terminal := g.terminals[session.TerminalID]; terminal != nil {
			// Leader exit revokes ownership and the foreground group, but the
			// generation counter only advances on explicit attach/detach
			// transitions per the terminal-generation contract.
			terminal.OwnerSession = ""
			terminal.ForegroundGroup = ""
		}
	}
	delete(g.sessions, sessionID)
	return nil
}

// CreateTerminal registers one controlling terminal with a requested budget.
// A positive configured MaxBudget clamps the effective budget to the smaller
// of the request and the bound; the remaining budget starts at that value.
func (g *TtyInjectionGuard) CreateTerminal(terminalID string, budget int) error {
	if isBlank(terminalID) || budget <= 0 {
		return ErrInvalidRequest
	}
	effective := budget
	if g.cfg.MaxBudget > 0 && effective > g.cfg.MaxBudget {
		effective = g.cfg.MaxBudget
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.terminals[terminalID]; exists {
		return ErrTerminalExists
	}
	g.terminals[terminalID] = &terminalRecord{
		ID:        terminalID,
		Budget:    effective,
		Remaining: effective,
	}
	return nil
}

// AttachTerminal binds an unowned terminal to a session. Attaching the same
// terminal to its current owner is an idempotent success and does not
// advance the generation.
func (g *TtyInjectionGuard) AttachTerminal(sessionID, terminalID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	session, ok := g.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	terminal, ok := g.terminals[terminalID]
	if !ok {
		return ErrTerminalNotFound
	}
	if terminal.OwnerSession == sessionID {
		return nil
	}
	if session.TerminalID != "" {
		return ErrSessionHasTerminal
	}
	if terminal.OwnerSession != "" {
		return ErrTerminalOwned
	}

	terminal.OwnerSession = sessionID
	terminal.ForegroundGroup = ""
	terminal.Generation++
	session.TerminalID = terminalID
	g.appendEventLocked(terminalID, sessionID, "", actionAttach)
	return nil
}

// DetachTerminal releases the terminal owned by a session. The terminal
// becomes unowned, its foreground group is cleared and its budget balance
// and injection sequence are retained.
func (g *TtyInjectionGuard) DetachTerminal(sessionID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	session, ok := g.sessions[sessionID]
	if !ok {
		return ErrSessionNotFound
	}
	if session.TerminalID == "" {
		return ErrNoTerminal
	}
	terminalID := session.TerminalID
	if _, ok := g.terminals[terminalID]; !ok {
		session.TerminalID = ""
		return ErrNoTerminal
	}

	g.releaseTerminalLocked(session)
	g.appendEventLocked(terminalID, sessionID, "", actionDetach)
	return nil
}

// SetForegroundGroup switches the foreground process group of a terminal.
// The ownership check and the group replacement happen in the same critical
// section as injection adjudication, so the old group loses foreground
// identity atomically when the new group takes over.
func (g *TtyInjectionGuard) SetForegroundGroup(terminalID, sessionID, groupID string) error {
	g.mu.Lock()
	defer g.mu.Unlock()

	terminal, ok := g.terminals[terminalID]
	if !ok {
		return ErrTerminalNotFound
	}
	if terminal.OwnerSession != sessionID {
		return ErrNotOwner
	}
	if isBlank(groupID) {
		return ErrInvalidRequest
	}

	terminal.ForegroundGroup = groupID
	g.appendEventLocked(terminalID, sessionID, groupID, actionSetForeground)
	return nil
}

// Inject admits one injection request and consumes a unit of terminal
// budget. Admission requires the terminal to exist, be owned by the calling
// session, carry a non-empty payload and have the caller's group as the
// current foreground group. Every failed attempt is counted and audited but
// never consumes budget or advances the terminal sequence.
func (g *TtyInjectionGuard) Inject(terminalID, sessionID, groupID, payload string) (InjectionReceipt, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	terminal, ok := g.terminals[terminalID]
	if !ok {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrTerminalNotFound
	}
	if terminal.OwnerSession == "" {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrTerminalUnowned
	}
	if terminal.OwnerSession != sessionID {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrNotOwner
	}
	if isBlank(payload) {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrInvalidRequest
	}
	if terminal.ForegroundGroup == "" || groupID != terminal.ForegroundGroup {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrNotForeground
	}
	if terminal.Remaining <= 0 {
		g.rejectInjectLocked(terminalID, sessionID, groupID)
		return InjectionReceipt{}, ErrBudgetExhausted
	}

	terminal.Remaining--
	terminal.Seq++
	g.injections++
	at := g.clockLocked()
	g.appendEventLocked(terminalID, sessionID, groupID, actionInjectAccepted)

	return InjectionReceipt{
		TerminalID: terminalID,
		SessionID:  sessionID,
		GroupID:    groupID,
		Seq:        terminal.Seq,
		Remaining:  terminal.Remaining,
		At:         at,
	}, nil
}

// TerminalState returns the current state of one terminal.
func (g *TtyInjectionGuard) TerminalState(terminalID string) (TerminalInfo, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	terminal, ok := g.terminals[terminalID]
	if !ok {
		return TerminalInfo{}, false
	}
	return TerminalInfo{
		TerminalID:      terminal.ID,
		OwnerSession:    terminal.OwnerSession,
		ForegroundGroup: terminal.ForegroundGroup,
		Budget:          terminal.Budget,
		Remaining:       terminal.Remaining,
		Generation:      terminal.Generation,
	}, true
}

// RemainingBudget returns the remaining injection budget of one terminal.
func (g *TtyInjectionGuard) RemainingBudget(terminalID string) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	terminal, ok := g.terminals[terminalID]
	if !ok {
		return 0, false
	}
	return terminal.Remaining, true
}

// AuditLog returns audit records in sequence order as an independent copy.
func (g *TtyInjectionGuard) AuditLog() []TtyEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	events := make([]TtyEvent, len(g.events))
	copy(events, g.events)
	return events
}

// Stats reports sessions, terminals, injections and rejections.
func (g *TtyInjectionGuard) Stats() TtyStats {
	g.mu.Lock()
	defer g.mu.Unlock()
	owned := 0
	for _, terminal := range g.terminals {
		if terminal.OwnerSession != "" {
			owned++
		}
	}
	return TtyStats{
		Sessions:    len(g.sessions),
		Terminals:   len(g.terminals),
		Owned:       owned,
		Injections:  g.injections,
		Rejected:    g.rejected,
		AuditEvents: len(g.events),
	}
}

type snapshotFile struct {
	Format     int                `json:"format"`
	Sessions   []snapshotSession  `json:"sessions"`
	Terminals  []snapshotTerminal `json:"terminals"`
	Events     []TtyEvent         `json:"events"`
	EventSeq   int                `json:"event_seq"`
	Injections int                `json:"injections"`
	Rejected   int                `json:"rejected"`
}

type snapshotSession struct {
	ID         string `json:"id"`
	LeaderPID  string `json:"leader_pid"`
	TerminalID string `json:"terminal_id"`
}

type snapshotTerminal struct {
	ID              string `json:"id"`
	Budget          int    `json:"budget"`
	Remaining       int    `json:"remaining"`
	Seq             int    `json:"seq"`
	Generation      int    `json:"generation"`
	OwnerSession    string `json:"owner_session"`
	ForegroundGroup string `json:"foreground_group"`
}

// Snapshot exports sessions, terminal ownership, budgets, sequences and the
// audit record as a versioned JSON blob.
func (g *TtyInjectionGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	snap := snapshotFile{
		Format:     snapshotFormatVersion,
		Sessions:   make([]snapshotSession, 0, len(g.sessions)),
		Terminals:  make([]snapshotTerminal, 0, len(g.terminals)),
		Events:     append([]TtyEvent(nil), g.events...),
		EventSeq:   g.eventSeq,
		Injections: g.injections,
		Rejected:   g.rejected,
	}
	for _, session := range g.sessions {
		snap.Sessions = append(snap.Sessions, snapshotSession{
			ID:         session.ID,
			LeaderPID:  session.LeaderPID,
			TerminalID: session.TerminalID,
		})
	}
	for _, terminal := range g.terminals {
		snap.Terminals = append(snap.Terminals, snapshotTerminal{
			ID:              terminal.ID,
			Budget:          terminal.Budget,
			Remaining:       terminal.Remaining,
			Seq:             terminal.Seq,
			Generation:      terminal.Generation,
			OwnerSession:    terminal.OwnerSession,
			ForegroundGroup: terminal.ForegroundGroup,
		})
	}
	sort.Slice(snap.Sessions, func(i, j int) bool { return snap.Sessions[i].ID < snap.Sessions[j].ID })
	sort.Slice(snap.Terminals, func(i, j int) bool { return snap.Terminals[i].ID < snap.Terminals[j].ID })
	return json.Marshal(snap)
}

// Restore replaces the whole guard state from a snapshot. A nil/empty or
// unrecognizable payload returns ErrBadSnapshot and leaves the current state
// untouched.
func (g *TtyInjectionGuard) Restore(data []byte) error {
	if len(strings.TrimSpace(string(data))) == 0 {
		return ErrBadSnapshot
	}

	var snap snapshotFile
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snap); err != nil {
		return ErrBadSnapshot
	}

	sessions := make(map[string]*sessionRecord, len(snap.Sessions))
	for _, item := range snap.Sessions {
		sessions[item.ID] = &sessionRecord{
			ID:         item.ID,
			LeaderPID:  item.LeaderPID,
			TerminalID: item.TerminalID,
		}
	}
	terminals := make(map[string]*terminalRecord, len(snap.Terminals))
	for _, item := range snap.Terminals {
		terminals[item.ID] = &terminalRecord{
			ID:              item.ID,
			Budget:          item.Budget,
			Remaining:       item.Remaining,
			Seq:             item.Seq,
			Generation:      item.Generation,
			OwnerSession:    item.OwnerSession,
			ForegroundGroup: item.ForegroundGroup,
		}
	}
	events := append([]TtyEvent(nil), snap.Events...)

	injections := 0
	rejected := 0
	for _, terminal := range terminals {
		injections += terminal.Seq
	}
	for _, event := range events {
		if event.Action == actionInjectRejected {
			rejected++
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.sessions = sessions
	g.terminals = terminals
	g.events = events
	g.eventSeq = len(events)
	g.injections = injections
	g.rejected = rejected
	return nil
}

// validateSnapshot checks structural integrity and the ownership
// invariants of a decoded snapshot before it is allowed to replace live
// state.
func validateSnapshot(snap *snapshotFile) error {
	if snap.Format != snapshotFormatVersion {
		return errors.New("unsupported snapshot format")
	}

	sessionIDs := make(map[string]struct{}, len(snap.Sessions))
	for _, session := range snap.Sessions {
		if isBlank(session.ID) || isBlank(session.LeaderPID) {
			return errors.New("invalid session record")
		}
		if _, dup := sessionIDs[session.ID]; dup {
			return errors.New("duplicate session")
		}
		sessionIDs[session.ID] = struct{}{}
	}

	terminalIDs := make(map[string]struct{}, len(snap.Terminals))
	ownerCount := make(map[string]int)
	for _, terminal := range snap.Terminals {
		if isBlank(terminal.ID) {
			return errors.New("invalid terminal record")
		}
		if _, dup := terminalIDs[terminal.ID]; dup {
			return errors.New("duplicate terminal")
		}
		terminalIDs[terminal.ID] = struct{}{}
		if terminal.Budget <= 0 || terminal.Remaining < 0 || terminal.Remaining > terminal.Budget {
			return errors.New("invalid budget balance")
		}
		if terminal.Seq < 0 || terminal.Generation < 0 {
			return errors.New("invalid sequence")
		}
		if terminal.OwnerSession != "" {
			if _, ok := sessionIDs[terminal.OwnerSession]; !ok {
				return errors.New("terminal owner missing")
			}
			ownerCount[terminal.OwnerSession]++
			if ownerCount[terminal.OwnerSession] > 1 {
				return errors.New("session owns multiple terminals")
			}
		}
	}

	for _, session := range snap.Sessions {
		if session.TerminalID == "" {
			continue
		}
		terminal, ok := terminalLookup(snap.Terminals, session.TerminalID)
		if !ok {
			return errors.New("session terminal missing")
		}
		if terminal.OwnerSession != session.ID {
			return errors.New("ownership link mismatch")
		}
	}

	for index, event := range snap.Events {
		if event.Seq != index+1 || event.Action == "" {
			return errors.New("invalid audit record")
		}
	}
	return nil
}

func terminalLookup(terminals []snapshotTerminal, id string) (snapshotTerminal, bool) {
	for _, terminal := range terminals {
		if terminal.ID == id {
			return terminal, true
		}
	}
	return snapshotTerminal{}, false
}
