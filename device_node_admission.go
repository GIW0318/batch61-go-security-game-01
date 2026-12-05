package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Errors reported while declaring namespaces, updating the device number
// whitelist and deleting device nodes.
var (
	ErrInvalidRequest    = errors.New("invalid request")
	ErrNamespaceExists   = errors.New("namespace already exists")
	ErrNamespaceNotFound = errors.New("namespace not found")
	ErrNodeNotFound      = errors.New("device node not found")
	ErrBatchTooLarge     = errors.New("request batch too large")
	ErrBadSnapshot       = errors.New("malformed snapshot")
)

// DeviceKind distinguishes character devices from block devices.
type DeviceKind int

// Device kinds admitted by the whitelist.
const (
	DeviceChar DeviceKind = iota
	DeviceBlock
)

// DeviceRange is one inclusive device number interval of a single kind.
type DeviceRange struct {
	Kind     DeviceKind
	MajorMin int
	MajorMax int
	MinorMin int
	MinorMax int
}

// NamespaceSpec declares one user namespace and the device intervals it owns.
type NamespaceSpec struct {
	ID       string
	ParentID string
	Ranges   []DeviceRange
	Disabled bool
}

// NamespaceInfo reports one declared user namespace.
type NamespaceInfo struct {
	ID       string
	ParentID string
	Ranges   []DeviceRange
	Nodes    int
	Disabled bool
}

// CreateRequest is one device node creation request.
type CreateRequest struct {
	RequestID   string
	Namespace   string
	Path        string
	Kind        DeviceKind
	Major       int
	Minor       int
	Permissions uint32
	Replace     bool
}

// RejectReason is the policy reason for a denied request.
type RejectReason int

// Policy denial reasons.
const (
	ReasonNone RejectReason = iota
	ReasonUnknownNamespace
	ReasonNotWhitelisted
	ReasonNotOwned
	ReasonPathExists
	ReasonNodeLimit
	ReasonNamespaceDisabled
)

// String returns a stable label for a rejection reason.
func (r RejectReason) String() string {
	switch r {
	case ReasonUnknownNamespace:
		return "unknown namespace"
	case ReasonNotWhitelisted:
		return "not whitelisted"
	case ReasonNotOwned:
		return "not owned"
	case ReasonPathExists:
		return "path exists"
	case ReasonNodeLimit:
		return "node limit"
	case ReasonNamespaceDisabled:
		return "namespace disabled"
	default:
		return "none"
	}
}

// Decision is the recorded outcome of one request.
type Decision struct {
	Seq                 int
	RequestID           string
	Allowed             bool
	Reason              RejectReason
	WhitelistGeneration int
}

// DeviceNode is one admitted device node.
type DeviceNode struct {
	Path        string
	Namespace   string
	Kind        DeviceKind
	Major       int
	Minor       int
	Permissions uint32
}

// AdmissionConfig carries the per-namespace node cap and the batch cap.
type AdmissionConfig struct {
	MaxNodesPerNamespace int
	MaxBatchRequests     int
}

// AdmissionEvent is one namespace, whitelist, admission or deletion event.
type AdmissionEvent struct {
	Seq    int
	Action string
	Detail string
	At     time.Time
}

// AdmissionStats reports namespaces, nodes, requests and counters.
type AdmissionStats struct {
	Namespaces  int
	Nodes       int
	Requests    int
	Allowed     int
	Denied      int
	Whitelist   int
	AuditEvents int
}

const (
	snapshotMagic   = "gsb/batch61-go-safety-sys-06/device_node_admission"
	snapshotVersion = 1

	auditActionDeclare   = "declare"
	auditActionWhitelist = "whitelist"
	auditActionAdmit     = "admit"
	auditActionDelete    = "delete"
)

// namespaceState is the mutable internal record of one declared namespace.
type namespaceState struct {
	id       string
	parentID string
	disabled bool
	ranges   []DeviceRange
}

// snapshotNamespace is the serializable form of a namespace record.
type snapshotNamespace struct {
	ID       string        `json:"id"`
	ParentID string        `json:"parent_id"`
	Disabled bool          `json:"disabled"`
	Ranges   []DeviceRange `json:"ranges"`
}

// snapshotPayload is the versioned full-state envelope.
type snapshotPayload struct {
	Magic        string              `json:"magic"`
	Version      int                 `json:"version"`
	Config       AdmissionConfig     `json:"config"`
	WhitelistGen int                 `json:"whitelist_generation"`
	Whitelist    []DeviceRange       `json:"whitelist"`
	Namespaces   []snapshotNamespace `json:"namespaces"`
	Nodes        []DeviceNode        `json:"nodes"`
	Decisions    []Decision          `json:"decisions"`
	RequestSeq   int                 `json:"request_seq"`
	Audit        []AdmissionEvent    `json:"audit"`
	AuditSeq     int                 `json:"audit_seq"`
}

// DeviceNodeAdmission owns user namespaces, the device number whitelist and
// the admitted device nodes. All state transitions happen under mu so that
// generation switches, adjudication and idempotent replay are atomic.
type DeviceNodeAdmission struct {
	cfg AdmissionConfig
	now time.Time
	mu  sync.Mutex

	namespaces map[string]*namespaceState
	nsOrder    []string

	whitelistGen int
	whitelist    []DeviceRange

	nodes map[string]DeviceNode

	decisions     map[string]Decision
	decisionOrder []string
	requestSeq    int

	audit    []AdmissionEvent
	auditSeq int
}

// NewDeviceNodeAdmission builds an empty admission service.
func NewDeviceNodeAdmission(cfg AdmissionConfig) *DeviceNodeAdmission {
	return &DeviceNodeAdmission{
		cfg:        cfg,
		now:        time.Now(),
		namespaces: make(map[string]*namespaceState),
		nodes:      make(map[string]DeviceNode),
		decisions:  make(map[string]Decision),
	}
}

// Config returns the node and batch caps.
func (a *DeviceNodeAdmission) Config() AdmissionConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// SetNow moves the module clock used for audit records.
func (a *DeviceNodeAdmission) SetNow(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.now = now
}

// DeclareNamespace registers one user namespace and its owned intervals.
func (a *DeviceNodeAdmission) DeclareNamespace(spec NamespaceSpec) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if spec.ID == "" {
		return ErrInvalidRequest
	}
	for _, r := range spec.Ranges {
		if !validDeviceRange(r) {
			return ErrInvalidRequest
		}
	}
	if _, exists := a.namespaces[spec.ID]; exists {
		return ErrNamespaceExists
	}
	if spec.ParentID != "" {
		parent, ok := a.namespaces[spec.ParentID]
		if !ok {
			return ErrNamespaceNotFound
		}
		for _, child := range spec.Ranges {
			if !rangeContainedIn(child, parent.ranges) {
				return ErrInvalidRequest
			}
		}
	}

	a.namespaces[spec.ID] = &namespaceState{
		id:       spec.ID,
		parentID: spec.ParentID,
		disabled: spec.Disabled,
		ranges:   cloneDeviceRanges(spec.Ranges),
	}
	a.nsOrder = append(a.nsOrder, spec.ID)
	a.appendAuditLocked(auditActionDeclare,
		fmt.Sprintf("namespace %q declared with parent %q and %d range(s)", spec.ID, spec.ParentID, len(spec.Ranges)))
	return nil
}

// Namespace reports one declared namespace.
func (a *DeviceNodeAdmission) Namespace(id string) (NamespaceInfo, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()

	ns, ok := a.namespaces[id]
	if !ok {
		return NamespaceInfo{}, false
	}
	return NamespaceInfo{
		ID:       ns.id,
		ParentID: ns.parentID,
		Ranges:   cloneDeviceRanges(ns.ranges),
		Nodes:    a.countNamespaceNodesLocked(id),
		Disabled: ns.disabled,
	}, true
}

// UpdateWhitelist replaces the device number whitelist and advances its
// generation. Every range is validated before the table is swapped.
func (a *DeviceNodeAdmission) UpdateWhitelist(ranges []DeviceRange) (int, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	for _, r := range ranges {
		if !validDeviceRange(r) {
			return a.whitelistGen, ErrInvalidRequest
		}
	}

	a.whitelist = cloneDeviceRanges(ranges)
	a.whitelistGen++
	a.appendAuditLocked(auditActionWhitelist,
		fmt.Sprintf("whitelist replaced with %d range(s) at generation %d", len(a.whitelist), a.whitelistGen))
	return a.whitelistGen, nil
}

// Whitelist returns the current generation and a copy of the ranges.
func (a *DeviceNodeAdmission) Whitelist() (int, []DeviceRange) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.whitelistGen, cloneDeviceRanges(a.whitelist)
}

// Submit admits or denies one device node creation request. A request ID
// already adjudicated replays its original decision and sequence.
func (a *DeviceNodeAdmission) Submit(req CreateRequest) (Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if !validCreateRequest(req) {
		return Decision{}, ErrInvalidRequest
	}
	return a.processRequestLocked(req), nil
}

// SubmitBatch validates the whole group before any adjudication and keeps
// one critical section (and therefore one whitelist generation) for the
// entire group.
func (a *DeviceNodeAdmission) SubmitBatch(reqs []CreateRequest) ([]Decision, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	seenIDs := make(map[string]struct{}, len(reqs))
	for _, req := range reqs {
		if !validCreateRequest(req) {
			return nil, ErrInvalidRequest
		}
		if _, duplicate := seenIDs[req.RequestID]; duplicate {
			return nil, ErrInvalidRequest
		}
		seenIDs[req.RequestID] = struct{}{}
	}
	if a.cfg.MaxBatchRequests > 0 && len(reqs) > a.cfg.MaxBatchRequests {
		return nil, ErrBatchTooLarge
	}

	decisions := make([]Decision, 0, len(reqs))
	for _, req := range reqs {
		decisions = append(decisions, a.processRequestLocked(req))
	}
	return decisions, nil
}

// DeleteNode removes one admitted device node.
func (a *DeviceNodeAdmission) DeleteNode(path string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if path == "" {
		return ErrInvalidRequest
	}
	if _, ok := a.nodes[path]; !ok {
		return ErrNodeNotFound
	}
	delete(a.nodes, path)
	a.appendAuditLocked(auditActionDelete, fmt.Sprintf("device node %q deleted", path))
	return nil
}

// Nodes returns admitted device nodes sorted by path.
func (a *DeviceNodeAdmission) Nodes() []DeviceNode {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sortedNodesLocked()
}

// Stats reports namespaces, nodes, requests and decision counters.
func (a *DeviceNodeAdmission) Stats() AdmissionStats {
	a.mu.Lock()
	defer a.mu.Unlock()

	stats := AdmissionStats{
		Namespaces:  len(a.namespaces),
		Nodes:       len(a.nodes),
		Requests:    len(a.decisions),
		Whitelist:   a.whitelistGen,
		AuditEvents: len(a.audit),
	}
	for _, decision := range a.decisions {
		if decision.Allowed {
			stats.Allowed++
		} else {
			stats.Denied++
		}
	}
	return stats
}

// AuditLog returns the audit events in occurrence order.
func (a *DeviceNodeAdmission) AuditLog() []AdmissionEvent {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]AdmissionEvent(nil), a.audit...)
}

// Snapshot exports namespaces, the whitelist, device nodes, recorded
// decisions and the audit trail as a versioned JSON payload.
func (a *DeviceNodeAdmission) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	payload := snapshotPayload{
		Magic:        snapshotMagic,
		Version:      snapshotVersion,
		Config:       a.cfg,
		WhitelistGen: a.whitelistGen,
		Whitelist:    cloneDeviceRanges(a.whitelist),
		Namespaces:   make([]snapshotNamespace, 0, len(a.nsOrder)),
		Nodes:        a.sortedNodesLocked(),
		Decisions:    make([]Decision, 0, len(a.decisionOrder)),
		RequestSeq:   a.requestSeq,
		Audit:        append([]AdmissionEvent(nil), a.audit...),
		AuditSeq:     a.auditSeq,
	}
	for _, id := range a.nsOrder {
		ns := a.namespaces[id]
		payload.Namespaces = append(payload.Namespaces, snapshotNamespace{
			ID:       ns.id,
			ParentID: ns.parentID,
			Disabled: ns.disabled,
			Ranges:   cloneDeviceRanges(ns.ranges),
		})
	}
	for _, id := range a.decisionOrder {
		payload.Decisions = append(payload.Decisions, a.decisions[id])
	}

	data, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode admission snapshot: %w", err)
	}
	return data, nil
}

// Restore validates and replaces the whole admission state. Any malformed
// or unrecognized payload leaves the existing state untouched.
func (a *DeviceNodeAdmission) Restore(data []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}
	if payload.Magic != snapshotMagic || payload.Version != snapshotVersion {
		return fmt.Errorf("%w: unrecognized snapshot payload", ErrBadSnapshot)
	}
	if err := validateSnapshotPayload(&payload); err != nil {
		return fmt.Errorf("%w: %v", ErrBadSnapshot, err)
	}

	namespaces := make(map[string]*namespaceState, len(payload.Namespaces))
	nsOrder := make([]string, 0, len(payload.Namespaces))
	for _, record := range payload.Namespaces {
		namespaces[record.ID] = &namespaceState{
			id:       record.ID,
			parentID: record.ParentID,
			disabled: record.Disabled,
			ranges:   cloneDeviceRanges(record.Ranges),
		}
		nsOrder = append(nsOrder, record.ID)
	}

	nodes := make(map[string]DeviceNode, len(payload.Nodes))
	for _, node := range payload.Nodes {
		nodes[node.Path] = node
	}

	decisions := make(map[string]Decision, len(payload.Decisions))
	decisionOrder := make([]string, 0, len(payload.Decisions))
	for _, decision := range payload.Decisions {
		decisions[decision.RequestID] = decision
		decisionOrder = append(decisionOrder, decision.RequestID)
	}

	a.cfg = payload.Config
	a.whitelistGen = payload.WhitelistGen
	a.whitelist = cloneDeviceRanges(payload.Whitelist)
	a.namespaces = namespaces
	a.nsOrder = nsOrder
	a.nodes = nodes
	a.decisions = decisions
	a.decisionOrder = decisionOrder
	a.requestSeq = payload.RequestSeq
	a.audit = append([]AdmissionEvent(nil), payload.Audit...)
	a.auditSeq = payload.AuditSeq
	return nil
}

// processRequestLocked returns the cached decision for a known request ID or
// adjudicates, sequences, records and applies a new request. The caller must
// hold a.mu and must have validated the request structurally.
func (a *DeviceNodeAdmission) processRequestLocked(req CreateRequest) Decision {
	if cached, ok := a.decisions[req.RequestID]; ok {
		return cached
	}

	decision := a.adjudicateLocked(req)
	a.requestSeq++
	decision.Seq = a.requestSeq

	if decision.Allowed {
		if existing, ok := a.nodes[req.Path]; ok && req.Replace && existing.Namespace == req.Namespace {
			delete(a.nodes, req.Path)
		}
		a.nodes[req.Path] = DeviceNode{
			Path:        req.Path,
			Namespace:   req.Namespace,
			Kind:        req.Kind,
			Major:       req.Major,
			Minor:       req.Minor,
			Permissions: req.Permissions,
		}
	}

	a.decisions[req.RequestID] = decision
	a.decisionOrder = append(a.decisionOrder, req.RequestID)
	a.appendAuditLocked(auditActionAdmit, describeDecision(req, decision))
	return decision
}

// adjudicateLocked applies the fixed rejection order. It is a pure policy
// evaluation against the current state and performs no mutation.
func (a *DeviceNodeAdmission) adjudicateLocked(req CreateRequest) Decision {
	decision := Decision{
		RequestID:           req.RequestID,
		WhitelistGeneration: a.whitelistGen,
	}

	namespace, known := a.namespaces[req.Namespace]
	if !known {
		decision.Reason = ReasonUnknownNamespace
		return decision
	}
	if namespace.disabled {
		decision.Reason = ReasonNamespaceDisabled
		return decision
	}
	if !rangesCover(a.whitelist, req.Kind, req.Major, req.Minor) {
		decision.Reason = ReasonNotWhitelisted
		return decision
	}
	if !rangesCover(namespace.ranges, req.Kind, req.Major, req.Minor) {
		decision.Reason = ReasonNotOwned
		return decision
	}

	existing, pathTaken := a.nodes[req.Path]
	replacement := pathTaken && req.Replace && existing.Namespace == req.Namespace
	if pathTaken && !replacement {
		decision.Reason = ReasonPathExists
		return decision
	}

	if a.cfg.MaxNodesPerNamespace > 0 {
		nodeCount := a.countNamespaceNodesLocked(req.Namespace)
		if !replacement && nodeCount >= a.cfg.MaxNodesPerNamespace {
			decision.Reason = ReasonNodeLimit
			return decision
		}
	}

	decision.Allowed = true
	return decision
}

func (a *DeviceNodeAdmission) countNamespaceNodesLocked(namespaceID string) int {
	count := 0
	for _, node := range a.nodes {
		if node.Namespace == namespaceID {
			count++
		}
	}
	return count
}

func (a *DeviceNodeAdmission) sortedNodesLocked() []DeviceNode {
	nodes := make([]DeviceNode, 0, len(a.nodes))
	for _, node := range a.nodes {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].Path < nodes[j].Path
	})
	return nodes
}

func (a *DeviceNodeAdmission) appendAuditLocked(action, detail string) {
	a.auditSeq++
	a.audit = append(a.audit, AdmissionEvent{
		Seq:    a.auditSeq,
		Action: action,
		Detail: detail,
		At:     a.clockLocked(),
	})
}

func (a *DeviceNodeAdmission) clockLocked() time.Time {
	if a.now.IsZero() {
		return time.Now()
	}
	return a.now
}

func describeDecision(req CreateRequest, decision Decision) string {
	if decision.Allowed {
		return fmt.Sprintf("request %q admitted: kind=%d major=%d minor=%d path=%q seq=%d generation=%d",
			req.RequestID, req.Kind, req.Major, req.Minor, req.Path, decision.Seq, decision.WhitelistGeneration)
	}
	return fmt.Sprintf("request %q rejected: reason=%s kind=%d major=%d minor=%d path=%q seq=%d generation=%d",
		req.RequestID, decision.Reason.String(), req.Kind, req.Major, req.Minor, req.Path, decision.Seq, decision.WhitelistGeneration)
}

func validCreateRequest(req CreateRequest) bool {
	return req.RequestID != "" &&
		req.Path != "" &&
		req.Major >= 0 &&
		req.Minor >= 0 &&
		(req.Kind == DeviceChar || req.Kind == DeviceBlock)
}

func validDeviceRange(r DeviceRange) bool {
	return r.MajorMin >= 0 &&
		r.MajorMax >= r.MajorMin &&
		r.MinorMin >= 0 &&
		r.MinorMax >= r.MinorMin
}

func rangeMatches(r DeviceRange, kind DeviceKind, major, minor int) bool {
	return r.Kind == kind &&
		major >= r.MajorMin && major <= r.MajorMax &&
		minor >= r.MinorMin && minor <= r.MinorMax
}

func rangesCover(ranges []DeviceRange, kind DeviceKind, major, minor int) bool {
	for _, r := range ranges {
		if rangeMatches(r, kind, major, minor) {
			return true
		}
	}
	return false
}

// rangeContainedIn reports whether child is fully covered by at least one
// parent range of the same device kind.
func rangeContainedIn(child DeviceRange, parents []DeviceRange) bool {
	for _, parent := range parents {
		if parent.Kind != child.Kind {
			continue
		}
		if child.MajorMin >= parent.MajorMin && child.MajorMax <= parent.MajorMax &&
			child.MinorMin >= parent.MinorMin && child.MinorMax <= parent.MinorMax {
			return true
		}
	}
	return false
}

func cloneDeviceRanges(ranges []DeviceRange) []DeviceRange {
	if len(ranges) == 0 {
		return nil
	}
	cloned := make([]DeviceRange, len(ranges))
	copy(cloned, ranges)
	return cloned
}

func validateSnapshotPayload(payload *snapshotPayload) error {
	for _, r := range payload.Whitelist {
		if !validDeviceRange(r) {
			return errors.New("whitelist contains an invalid device range")
		}
	}

	namespaceIDs := make(map[string]struct{}, len(payload.Namespaces))
	for _, record := range payload.Namespaces {
		if record.ID == "" {
			return errors.New("namespace record has an empty id")
		}
		if _, duplicate := namespaceIDs[record.ID]; duplicate {
			return fmt.Errorf("duplicate namespace id %q", record.ID)
		}
		namespaceIDs[record.ID] = struct{}{}
		for _, r := range record.Ranges {
			if !validDeviceRange(r) {
				return fmt.Errorf("namespace %q has an invalid device range", record.ID)
			}
		}
	}
	for _, record := range payload.Namespaces {
		if record.ParentID != "" {
			if _, ok := namespaceIDs[record.ParentID]; !ok {
				return fmt.Errorf("namespace %q references unknown parent %q", record.ID, record.ParentID)
			}
		}
	}
	for _, node := range payload.Nodes {
		if node.Path == "" || node.Namespace == "" {
			return errors.New("device node record is missing path or namespace")
		}
	}
	for _, decision := range payload.Decisions {
		if decision.RequestID == "" {
			return errors.New("decision record has an empty request id")
		}
	}
	return nil
}
