package task

import "errors"

var errNotImplemented = errors.New("not implemented")

// Errors reported while building entity graphs and evaluating documents.
var (
	ErrInvalidRequest     = errors.New("invalid request")
	ErrDocumentTooLarge   = errors.New("document exceeds the byte budget")
	ErrMalformedEntity    = errors.New("malformed entity declaration")
	ErrEntityLimit        = errors.New("entity budget exhausted")
	ErrEntityCycle        = errors.New("entity graph contains a cycle")
	ErrDepthBudget        = errors.New("entity expansion depth budget exhausted")
	ErrExpandedBudget     = errors.New("expanded byte budget exhausted")
	ErrExternalDenied     = errors.New("external entity is not allowed")
	ErrExternalUnresolved = errors.New("external entity has no resolution")
	ErrParameterReference = errors.New("parameter entity referenced outside the internal subset")
	ErrUnknownEntity      = errors.New("unknown entity reference")
	ErrDocConflict        = errors.New("document identifier reused for different payload")
	ErrBadSnapshot        = errors.New("malformed entity gate snapshot")
)

// Entity kinds collected from a document type declaration.
const (
	EntityInternal  = "internal"
	EntityExternal  = "external"
	EntityParameter = "parameter"
)

// XxeConfig carries the document, expansion, depth and entity budgets.
type XxeConfig struct {
	MaxDocumentBytes int64
	MaxExpandedBytes int64
	MaxEntityDepth   int
	MaxEntities      int
}

// EntityDecl is one entity declaration from the internal subset.
type EntityDecl struct {
	Name  string
	Kind  string
	Value string
	URI   string
}

// EntityGraph is the declaration view built before any document body is
// expanded.
type EntityGraph struct {
	Declarations []EntityDecl
	External     int
	Parameter    int
}

// ExternalResolution carries the content obtained for one external entity, as
// addressed by the final location after any redirects.
type ExternalResolution struct {
	Name     string
	FinalURI string
	Content  []byte
}

// XxeRequest is one document evaluation request.
type XxeRequest struct {
	DocID    string
	Payload  []byte
	External []ExternalResolution
}

// Document is the fully expanded result kept for one document identifier.
type Document struct {
	DocID         string
	Body          string
	EntityCount   int
	ExpandedBytes int64
	Depth         int
}

// XxeStats reports document and expansion occupancy.
type XxeStats struct {
	Documents       int
	Rejected        int
	ExpandedBytes   int64
	PeakDepth       int
	ExternalFetches int
}

// XxeEntityGate owns the entity allowlist, the declaration graph and the
// expanded documents.
type XxeEntityGate struct {
	cfg XxeConfig
}

// NewXxeEntityGate builds an empty gate with the given budgets.
func NewXxeEntityGate(cfg XxeConfig) *XxeEntityGate {
	return &XxeEntityGate{cfg: cfg}
}

// Config returns the budgets the gate was built with.
func (g *XxeEntityGate) Config() XxeConfig {
	return g.cfg
}

// AddAllowedScheme adds one scheme that external entities may use.
func (g *XxeEntityGate) AddAllowedScheme(scheme string) error {
	return errNotImplemented
}

// AddAllowedHost adds one host that external entities may address.
func (g *XxeEntityGate) AddAllowedHost(host string) error {
	return errNotImplemented
}

// ParseEntities collects the entity declarations of a document without
// expanding its body.
func (g *XxeEntityGate) ParseEntities(payload []byte) (EntityGraph, error) {
	return EntityGraph{}, errNotImplemented
}

// Entity returns one declaration from the most recently parsed graph.
func (g *XxeEntityGate) Entity(name string) (EntityDecl, bool) {
	return EntityDecl{}, false
}

// Evaluate expands a document inside the configured budgets and stores the
// result under the document identifier.
func (g *XxeEntityGate) Evaluate(req XxeRequest) (Document, error) {
	return Document{}, errNotImplemented
}

// Lookup returns the stored document for an identifier.
func (g *XxeEntityGate) Lookup(docID string) (Document, bool) {
	return Document{}, false
}

// Stats reports document and expansion occupancy.
func (g *XxeEntityGate) Stats() XxeStats {
	return XxeStats{}
}

// Snapshot exports allowlists, the last declaration graph, documents and
// counters.
func (g *XxeEntityGate) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the whole gate state from a snapshot.
func (g *XxeEntityGate) Restore(data []byte) error {
	return errNotImplemented
}
