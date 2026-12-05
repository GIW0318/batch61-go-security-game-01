package task

import (
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Errors reported while admitting users and managing scheduled entries.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrUserDenied       = errors.New("user is denied")
	ErrUserNotAllowed   = errors.New("user is not allowed")
	ErrEntryExists      = errors.New("entry already loaded")
	ErrEntryNotFound    = errors.New("entry not found")
	ErrEntryDisabled    = errors.New("entry is disabled")
	ErrEntryBudget      = errors.New("per-user entry budget exhausted")
	ErrRunBudget        = errors.New("per-user running instance budget exhausted")
	ErrInstanceNotFound = errors.New("instance not found")
	ErrBadSnapshot      = errors.New("malformed admission snapshot")
)

// Instance status values.
const (
	InstanceRunning  = "running"
	InstanceSkipped  = "skipped"
	InstanceFinished = "finished"
)

const (
	auditLoad    = "load"
	auditTrigger = "trigger"
	auditSkip    = "skip"
	auditFinish  = "finish"

	skipReasonOverlap = "entry already has a running instance"
)

// CronConfig carries the per-user entry and running instance bounds plus the
// environment variable whitelist.
type CronConfig struct {
	MaxEntriesPerUser int
	MaxRunningPerUser int
	EnvAllowlist      []string
}

// JobEntry is one scheduled entry submitted for loading.
type JobEntry struct {
	EntryID string
	Owner   string
	Command string
	Env     map[string]string
}

// EntryInfo describes one loaded entry.
type EntryInfo struct {
	EntryID  string
	Owner    string
	Command  string
	Disabled bool
	LoadedAt time.Time
}

// RunInstance describes one triggered, skipped or finished instance.
type RunInstance struct {
	EntryID    string
	InstanceID string
	Owner      string
	Status     string
	Reason     string
	Env        map[string]string
	StartedAt  time.Time
	FinishedAt time.Time
}

// CronEvent is one audit record for a load, trigger, skip or finish.
type CronEvent struct {
	Seq        int
	EntryID    string
	InstanceID string
	Action     string
	At         time.Time
}

// CronStats reports entries and instance states.
type CronStats struct {
	Entries     int
	Disabled    int
	Running     int
	Skipped     int
	Finished    int
	AuditEvents int
}

type cronEntry struct {
	info EntryInfo
	env  map[string]string
}

type instanceKey struct {
	entryID    string
	instanceID string
}

// CronAdmissionGuard owns users, loaded entries, running instances and the
// overlap policy.
type CronAdmissionGuard struct {
	mu           sync.Mutex
	cfg          CronConfig
	now          time.Time
	hasNow       bool
	allowUsers   map[string]struct{}
	denyUsers    map[string]struct{}
	envAllowlist map[string]struct{}
	entries      map[string]cronEntry
	instances    map[instanceKey]RunInstance
	audit        []CronEvent
	nextSeq      int
}

// NewCronAdmissionGuard builds an empty guard with the given bounds.
func NewCronAdmissionGuard(cfg CronConfig) *CronAdmissionGuard {
	return &CronAdmissionGuard{
		cfg:          copyConfig(cfg),
		allowUsers:   make(map[string]struct{}),
		denyUsers:    make(map[string]struct{}),
		envAllowlist: makeEnvAllowlist(cfg.EnvAllowlist),
		entries:      make(map[string]cronEntry),
		instances:    make(map[instanceKey]RunInstance),
	}
}

// Config returns the limits and environment whitelist the guard was built
// with.
func (g *CronAdmissionGuard) Config() CronConfig {
	g.mu.Lock()
	defer g.mu.Unlock()
	return copyConfig(g.cfg)
}

// SetNow moves the module clock used for instance and audit records.
func (g *CronAdmissionGuard) SetNow(now time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.now = now
	g.hasNow = true
}

func (g *CronAdmissionGuard) nowLocked() time.Time {
	if g.hasNow {
		return g.now
	}
	return time.Now()
}

// AllowUser adds one user to the allow list.
func (g *CronAdmissionGuard) AllowUser(user string) error {
	if strings.TrimSpace(user) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.allowUsers[user] = struct{}{}
	return nil
}

// DenyUser adds one user to the deny list.
func (g *CronAdmissionGuard) DenyUser(user string) error {
	if strings.TrimSpace(user) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.denyUsers[user] = struct{}{}
	return nil
}

// LoadEntry admits and loads one scheduled entry.
func (g *CronAdmissionGuard) LoadEntry(entry JobEntry) (EntryInfo, error) {
	if strings.TrimSpace(entry.EntryID) == "" ||
		strings.TrimSpace(entry.Owner) == "" ||
		strings.TrimSpace(entry.Command) == "" {
		return EntryInfo{}, ErrInvalidRequest
	}
	for name := range entry.Env {
		if strings.TrimSpace(name) == "" {
			return EntryInfo{}, ErrInvalidRequest
		}
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	if _, denied := g.denyUsers[entry.Owner]; denied {
		return EntryInfo{}, ErrUserDenied
	}
	if len(g.allowUsers) > 0 {
		if _, allowed := g.allowUsers[entry.Owner]; !allowed {
			return EntryInfo{}, ErrUserNotAllowed
		}
	}
	if _, exists := g.entries[entry.EntryID]; exists {
		return EntryInfo{}, ErrEntryExists
	}

	owned := 0
	for _, loaded := range g.entries {
		if loaded.info.Owner == entry.Owner {
			owned++
		}
	}
	if g.cfg.MaxEntriesPerUser <= 0 || owned >= g.cfg.MaxEntriesPerUser {
		return EntryInfo{}, ErrEntryBudget
	}

	now := g.nowLocked()
	info := EntryInfo{
		EntryID:  entry.EntryID,
		Owner:    entry.Owner,
		Command:  entry.Command,
		Disabled: false,
		LoadedAt: now,
	}
	g.entries[entry.EntryID] = cronEntry{info: info, env: copyStringMap(entry.Env)}
	g.appendAuditLocked(entry.EntryID, "", auditLoad, now)
	return info, nil
}

// DisableEntry stops new triggers of one loaded entry.
func (g *CronAdmissionGuard) DisableEntry(entryID string) error {
	if strings.TrimSpace(entryID) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.entries[entryID]
	if !ok {
		return ErrEntryNotFound
	}
	entry.info.Disabled = true
	g.entries[entryID] = entry
	return nil
}

// EnableEntry allows new triggers of one loaded entry again.
func (g *CronAdmissionGuard) EnableEntry(entryID string) error {
	if strings.TrimSpace(entryID) == "" {
		return ErrInvalidRequest
	}
	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.entries[entryID]
	if !ok {
		return ErrEntryNotFound
	}
	entry.info.Disabled = false
	g.entries[entryID] = entry
	return nil
}

// Trigger starts one instance or records a skipped overlap.
func (g *CronAdmissionGuard) Trigger(entryID, instanceID string, env map[string]string) (RunInstance, error) {
	if strings.TrimSpace(entryID) == "" || strings.TrimSpace(instanceID) == "" {
		return RunInstance{}, ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	entry, ok := g.entries[entryID]
	if !ok {
		return RunInstance{}, ErrEntryNotFound
	}
	if entry.info.Disabled {
		return RunInstance{}, ErrEntryDisabled
	}

	key := instanceKey{entryID: entryID, instanceID: instanceID}
	if existing, ok := g.instances[key]; ok {
		return copyInstance(existing), nil
	}

	now := g.nowLocked()
	if g.hasRunningEntryLocked(entryID) {
		instance := RunInstance{
			EntryID:    entryID,
			InstanceID: instanceID,
			Owner:      entry.info.Owner,
			Status:     InstanceSkipped,
			Reason:     skipReasonOverlap,
			Env:        g.sanitizeEnvLocked(env),
			StartedAt:  now,
		}
		g.instances[key] = instance
		g.appendAuditLocked(entryID, instanceID, auditSkip, now)
		return copyInstance(instance), nil
	}

	if g.cfg.MaxRunningPerUser <= 0 ||
		g.runningForOwnerLocked(entry.info.Owner) >= g.cfg.MaxRunningPerUser {
		return RunInstance{}, ErrRunBudget
	}

	instance := RunInstance{
		EntryID:    entryID,
		InstanceID: instanceID,
		Owner:      entry.info.Owner,
		Status:     InstanceRunning,
		Env:        g.sanitizeEnvLocked(env),
		StartedAt:  now,
	}
	g.instances[key] = instance
	g.appendAuditLocked(entryID, instanceID, auditTrigger, now)
	return copyInstance(instance), nil
}

// Finish ends one running instance.
func (g *CronAdmissionGuard) Finish(entryID, instanceID string) error {
	if strings.TrimSpace(entryID) == "" || strings.TrimSpace(instanceID) == "" {
		return ErrInvalidRequest
	}

	g.mu.Lock()
	defer g.mu.Unlock()

	key := instanceKey{entryID: entryID, instanceID: instanceID}
	instance, ok := g.instances[key]
	if !ok {
		return ErrInstanceNotFound
	}
	if instance.Status == InstanceFinished {
		return nil
	}
	if instance.Status != InstanceRunning {
		return ErrInstanceNotFound
	}

	now := g.nowLocked()
	instance.Status = InstanceFinished
	instance.FinishedAt = now
	g.instances[key] = instance
	g.appendAuditLocked(entryID, instanceID, auditFinish, now)
	return nil
}

// Instance returns one instance by entry and instance identifier.
func (g *CronAdmissionGuard) Instance(entryID, instanceID string) (RunInstance, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()

	instance, ok := g.instances[instanceKey{entryID: entryID, instanceID: instanceID}]
	if !ok {
		return RunInstance{}, false
	}
	return copyInstance(instance), true
}

// AuditLog returns audit records in sequence order.
func (g *CronAdmissionGuard) AuditLog() []CronEvent {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]CronEvent(nil), g.audit...)
}

// Stats reports entries and instance states.
func (g *CronAdmissionGuard) Stats() CronStats {
	g.mu.Lock()
	defer g.mu.Unlock()

	stats := CronStats{
		Entries:     len(g.entries),
		AuditEvents: len(g.audit),
	}
	for _, entry := range g.entries {
		if entry.info.Disabled {
			stats.Disabled++
		}
	}
	for _, instance := range g.instances {
		switch instance.Status {
		case InstanceRunning:
			stats.Running++
		case InstanceSkipped:
			stats.Skipped++
		case InstanceFinished:
			stats.Finished++
		}
	}
	return stats
}

type cronSnapshotEntry struct {
	EntryID  string            `json:"entry_id"`
	Owner    string            `json:"owner"`
	Command  string            `json:"command"`
	Disabled bool              `json:"disabled"`
	LoadedAt time.Time         `json:"loaded_at"`
	Env      map[string]string `json:"env,omitempty"`
}

type cronSnapshot struct {
	Version    int                 `json:"version"`
	Config     CronConfig          `json:"config"`
	AllowUsers []string            `json:"allow_users"`
	DenyUsers  []string            `json:"deny_users"`
	Entries    []cronSnapshotEntry `json:"entries"`
	Instances  []RunInstance       `json:"instances"`
	Audit      []CronEvent         `json:"audit"`
	NextSeq    int                 `json:"next_seq"`
}

// Snapshot exports users, entries, instances, configuration and audit
// records.
func (g *CronAdmissionGuard) Snapshot() ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	allowUsers := sortedSetKeys(g.allowUsers)
	denyUsers := sortedSetKeys(g.denyUsers)

	entryIDs := make([]string, 0, len(g.entries))
	for entryID := range g.entries {
		entryIDs = append(entryIDs, entryID)
	}
	sort.Strings(entryIDs)
	entries := make([]cronSnapshotEntry, 0, len(entryIDs))
	for _, entryID := range entryIDs {
		entry := g.entries[entryID]
		entries = append(entries, cronSnapshotEntry{
			EntryID:  entry.info.EntryID,
			Owner:    entry.info.Owner,
			Command:  entry.info.Command,
			Disabled: entry.info.Disabled,
			LoadedAt: entry.info.LoadedAt,
			Env:      copyStringMap(entry.env),
		})
	}

	keys := make([]instanceKey, 0, len(g.instances))
	for key := range g.instances {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].entryID != keys[j].entryID {
			return keys[i].entryID < keys[j].entryID
		}
		return keys[i].instanceID < keys[j].instanceID
	})
	instances := make([]RunInstance, 0, len(keys))
	for _, key := range keys {
		instances = append(instances, copyInstance(g.instances[key]))
	}

	payload := cronSnapshot{
		Version:    1,
		Config:     copyConfig(g.cfg),
		AllowUsers: allowUsers,
		DenyUsers:  denyUsers,
		Entries:    entries,
		Instances:  instances,
		Audit:      append([]CronEvent(nil), g.audit...),
		NextSeq:    g.nextSeq,
	}
	return json.Marshal(payload)
}

// Restore replaces the whole guard state from a snapshot.
func (g *CronAdmissionGuard) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var payload cronSnapshot
	if err := json.Unmarshal(data, &payload); err != nil || payload.Version != 1 {
		return ErrBadSnapshot
	}

	cfg := copyConfig(payload.Config)
	allowUsers := make(map[string]struct{}, len(payload.AllowUsers))
	for _, user := range payload.AllowUsers {
		if strings.TrimSpace(user) == "" {
			return ErrBadSnapshot
		}
		allowUsers[user] = struct{}{}
	}
	denyUsers := make(map[string]struct{}, len(payload.DenyUsers))
	for _, user := range payload.DenyUsers {
		if strings.TrimSpace(user) == "" {
			return ErrBadSnapshot
		}
		denyUsers[user] = struct{}{}
	}

	entries := make(map[string]cronEntry, len(payload.Entries))
	entriesPerOwner := make(map[string]int)
	for _, entry := range payload.Entries {
		if strings.TrimSpace(entry.EntryID) == "" ||
			strings.TrimSpace(entry.Owner) == "" ||
			strings.TrimSpace(entry.Command) == "" {
			return ErrBadSnapshot
		}
		if _, exists := entries[entry.EntryID]; exists {
			return ErrBadSnapshot
		}
		for name := range entry.Env {
			if strings.TrimSpace(name) == "" {
				return ErrBadSnapshot
			}
		}
		if cfg.MaxEntriesPerUser <= 0 || entriesPerOwner[entry.Owner] >= cfg.MaxEntriesPerUser {
			return ErrBadSnapshot
		}
		entriesPerOwner[entry.Owner]++
		entries[entry.EntryID] = cronEntry{
			info: EntryInfo{
				EntryID:  entry.EntryID,
				Owner:    entry.Owner,
				Command:  entry.Command,
				Disabled: entry.Disabled,
				LoadedAt: entry.LoadedAt,
			},
			env: copyStringMap(entry.Env),
		}
	}

	instances := make(map[instanceKey]RunInstance, len(payload.Instances))
	runningPerEntry := make(map[string]int)
	runningPerOwner := make(map[string]int)
	for _, instance := range payload.Instances {
		if strings.TrimSpace(instance.EntryID) == "" ||
			strings.TrimSpace(instance.InstanceID) == "" ||
			strings.TrimSpace(instance.Owner) == "" {
			return ErrBadSnapshot
		}
		if _, exists := entries[instance.EntryID]; !exists {
			return ErrBadSnapshot
		}
		switch instance.Status {
		case InstanceRunning:
			runningPerEntry[instance.EntryID]++
			runningPerOwner[instance.Owner]++
			if runningPerEntry[instance.EntryID] > 1 || runningPerOwner[instance.Owner] > cfg.MaxRunningPerUser {
				return ErrBadSnapshot
			}
		case InstanceSkipped, InstanceFinished:
		default:
			return ErrBadSnapshot
		}
		key := instanceKey{entryID: instance.EntryID, instanceID: instance.InstanceID}
		if _, exists := instances[key]; exists {
			return ErrBadSnapshot
		}
		instances[key] = copyInstance(instance)
	}

	nextSeq := payload.NextSeq
	if nextSeq < 0 {
		return ErrBadSnapshot
	}
	maxSeq := 0
	for i, event := range payload.Audit {
		if event.Seq <= 0 || (i > 0 && event.Seq <= payload.Audit[i-1].Seq) {
			return ErrBadSnapshot
		}
		if event.Seq > maxSeq {
			maxSeq = event.Seq
		}
	}
	if maxSeq > nextSeq {
		nextSeq = maxSeq
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.cfg = cfg
	g.allowUsers = allowUsers
	g.denyUsers = denyUsers
	g.envAllowlist = makeEnvAllowlist(cfg.EnvAllowlist)
	g.entries = entries
	g.instances = instances
	g.audit = append([]CronEvent(nil), payload.Audit...)
	g.nextSeq = nextSeq
	return nil
}

func (g *CronAdmissionGuard) appendAuditLocked(entryID, instanceID, action string, at time.Time) {
	g.nextSeq++
	g.audit = append(g.audit, CronEvent{
		Seq:        g.nextSeq,
		EntryID:    entryID,
		InstanceID: instanceID,
		Action:     action,
		At:         at,
	})
}

func (g *CronAdmissionGuard) hasRunningEntryLocked(entryID string) bool {
	for key, instance := range g.instances {
		if key.entryID == entryID && instance.Status == InstanceRunning {
			return true
		}
	}
	return false
}

func (g *CronAdmissionGuard) runningForOwnerLocked(owner string) int {
	running := 0
	for _, instance := range g.instances {
		if instance.Owner == owner && instance.Status == InstanceRunning {
			running++
		}
	}
	return running
}

func (g *CronAdmissionGuard) sanitizeEnvLocked(env map[string]string) map[string]string {
	result := make(map[string]string)
	if len(env) == 0 {
		return result
	}

	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		normalized := strings.ToLower(name)
		if normalized == "" {
			continue
		}
		if _, allowed := g.envAllowlist[normalized]; !allowed {
			continue
		}
		if _, exists := result[normalized]; exists {
			continue
		}
		result[normalized] = env[name]
	}
	return result
}

func copyConfig(cfg CronConfig) CronConfig {
	if cfg.EnvAllowlist != nil {
		cfg.EnvAllowlist = append([]string(nil), cfg.EnvAllowlist...)
	}
	return cfg
}

func makeEnvAllowlist(names []string) map[string]struct{} {
	allowlist := make(map[string]struct{}, len(names))
	for _, name := range names {
		normalized := strings.ToLower(name)
		if strings.TrimSpace(normalized) == "" {
			continue
		}
		allowlist[normalized] = struct{}{}
	}
	return allowlist
}

func copyStringMap(source map[string]string) map[string]string {
	if source == nil {
		return nil
	}
	result := make(map[string]string, len(source))
	for key, value := range source {
		result[key] = value
	}
	return result
}

func copyInstance(instance RunInstance) RunInstance {
	instance.Env = copyStringMap(instance.Env)
	return instance
}

func sortedSetKeys(set map[string]struct{}) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
