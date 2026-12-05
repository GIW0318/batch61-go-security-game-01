package task

import (
	"errors"
	"sync"
	"time"
)

var errNotImplemented = errors.New("not implemented")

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

// DeviceNodeAdmission owns user namespaces, the device number whitelist and
// the admitted device nodes.
type DeviceNodeAdmission struct {
	cfg AdmissionConfig
	now time.Time
	mu  sync.Mutex
}

// NewDeviceNodeAdmission builds an empty admission service.
func NewDeviceNodeAdmission(cfg AdmissionConfig) *DeviceNodeAdmission {
	return &DeviceNodeAdmission{cfg: cfg}
}

// Config returns the node and batch caps.
func (a *DeviceNodeAdmission) Config() AdmissionConfig {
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
	return errNotImplemented
}

// Namespace reports one declared namespace.
func (a *DeviceNodeAdmission) Namespace(id string) (NamespaceInfo, bool) {
	return NamespaceInfo{}, false
}

// UpdateWhitelist replaces the device number whitelist and advances its
// generation.
func (a *DeviceNodeAdmission) UpdateWhitelist(ranges []DeviceRange) (int, error) {
	return 0, errNotImplemented
}

// Whitelist returns the current generation and a copy of the ranges.
func (a *DeviceNodeAdmission) Whitelist() (int, []DeviceRange) {
	return 0, nil
}

// Submit admits or denies one device node creation request.
func (a *DeviceNodeAdmission) Submit(req CreateRequest) (Decision, error) {
	return Decision{}, errNotImplemented
}

// SubmitBatch admits or denies a structurally valid batch of requests.
func (a *DeviceNodeAdmission) SubmitBatch(reqs []CreateRequest) ([]Decision, error) {
	return nil, errNotImplemented
}

// DeleteNode removes one admitted device node.
func (a *DeviceNodeAdmission) DeleteNode(path string) error {
	return errNotImplemented
}

// Nodes returns admitted device nodes sorted by path.
func (a *DeviceNodeAdmission) Nodes() []DeviceNode {
	return nil
}

// Stats reports namespaces, nodes, requests and decision counters.
func (a *DeviceNodeAdmission) Stats() AdmissionStats {
	return AdmissionStats{}
}

// AuditLog returns namespace and admission events in sequence order.
func (a *DeviceNodeAdmission) AuditLog() []AdmissionEvent {
	return nil
}

// Snapshot exports namespaces, the whitelist, device nodes, recorded
// decisions and counters.
func (a *DeviceNodeAdmission) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole namespace, whitelist, node and decision state.
func (a *DeviceNodeAdmission) Restore(data []byte) error {
	return errNotImplemented
}
