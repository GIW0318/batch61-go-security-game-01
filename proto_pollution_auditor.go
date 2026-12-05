package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
)

// Errors reported while registering sanitizers and auditing merge paths.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrSanitizerExists  = errors.New("sanitizer already registered")
	ErrSanitizerUnknown = errors.New("sanitizer not registered")
	ErrRequestConflict  = errors.New("request id reused with different content")
	ErrLimitExceeded    = errors.New("merge request exceeds configured bound")
	ErrBadSnapshot      = errors.New("malformed audit snapshot")
)

// AuditConfig carries the path depth and key count bounds together with the
// sanitizer registration bound. Non-positive values mean no bound.
type AuditConfig struct {
	MaxPathDepth      int
	MaxKeysPerRequest int
	MaxSanitizers     int
}

// Sanitizer registers the key names one source and sink combination is
// allowed to carry up to Depth levels deep.
type Sanitizer struct {
	ID     string
	Source string
	Sink   string
	Keys   []string
	Depth  int
}

// MergeRequest is one object merge to audit.
type MergeRequest struct {
	RequestID string
	Source    string
	Sink      string
	Paths     []string
}

// AuditResult is the conclusion kept for one merge request.
type AuditResult struct {
	RequestID  string
	Allowed    bool
	Path       []string
	Reason     string
	Generation int
}

// AuditStats reports request and sanitizer counters.
type AuditStats struct {
	Requests   int
	Allowed    int
	Rejected   int
	Sanitizers int
	Generation int
}

// storedResult pairs a conclusion with the request content that produced it
// so resubmissions can be compared and snapshots can be restored.
type storedResult struct {
	Request MergeRequest
	Result  AuditResult
}

// snapshotPayload is the on-wire representation of the auditor state.
type snapshotPayload struct {
	Version    int                     `json:"version"`
	Generation int                     `json:"generation"`
	Sanitizers []Sanitizer             `json:"sanitizers"`
	Results    map[string]storedResult `json:"results"`
}

// ProtoPollutionAuditor owns the sanitizer coverage registrations and the
// policy generation used to judge merge key paths.
type ProtoPollutionAuditor struct {
	cfg        AuditConfig
	mu         sync.Mutex
	generation int
	sanitizers []Sanitizer
	results    map[string]storedResult
}

// NewProtoPollutionAuditor builds an empty auditor with the given bounds.
func NewProtoPollutionAuditor(cfg AuditConfig) *ProtoPollutionAuditor {
	return &ProtoPollutionAuditor{
		cfg:     cfg,
		results: make(map[string]storedResult),
	}
}

// Config returns the limits the auditor was built with.
func (a *ProtoPollutionAuditor) Config() AuditConfig {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

// RegisterSanitizer registers one sanitizer and advances the policy
// generation.
func (a *ProtoPollutionAuditor) RegisterSanitizer(s Sanitizer) error {
	if err := validateSanitizer(s); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, registered := range a.sanitizers {
		if registered.ID == s.ID {
			return ErrSanitizerExists
		}
	}
	if a.cfg.MaxSanitizers > 0 && len(a.sanitizers) >= a.cfg.MaxSanitizers {
		return ErrLimitExceeded
	}
	a.sanitizers = append(a.sanitizers, cloneSanitizer(s))
	a.generation++
	return nil
}

// RemoveSanitizer removes one sanitizer and advances the policy generation.
func (a *ProtoPollutionAuditor) RemoveSanitizer(id string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	for index, registered := range a.sanitizers {
		if registered.ID == id {
			a.sanitizers = append(a.sanitizers[:index], a.sanitizers[index+1:]...)
			a.generation++
			return nil
		}
	}
	return ErrSanitizerUnknown
}

// AdvancePolicy starts a new policy generation and returns it.
func (a *ProtoPollutionAuditor) AdvancePolicy() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation++
	return a.generation
}

// Normalize splits one key path into its segment sequence. Dot and bracket
// separators are equivalent, so "items[0].name" and "items.0.name" produce
// the same sequence. Empty paths, empty segments and separator-only inputs
// are rejected.
func (a *ProtoPollutionAuditor) Normalize(path string) ([]string, error) {
	if path == "" {
		return nil, ErrInvalidRequest
	}
	var segments []string
	var current strings.Builder
	inBracket := false
	bracketClosed := false
	flush := func() error {
		if current.Len() == 0 {
			return ErrInvalidRequest
		}
		segments = append(segments, current.String())
		current.Reset()
		return nil
	}
	for index := 0; index < len(path); index++ {
		char := path[index]
		switch char {
		case '[':
			if inBracket {
				return nil, ErrInvalidRequest
			}
			if current.Len() > 0 {
				if err := flush(); err != nil {
					return nil, err
				}
			}
			bracketClosed = false
			inBracket = true
		case ']':
			if !inBracket {
				return nil, ErrInvalidRequest
			}
			if err := flush(); err != nil {
				return nil, err
			}
			inBracket = false
			bracketClosed = true
		case '.':
			if inBracket {
				return nil, ErrInvalidRequest
			}
			if bracketClosed {
				bracketClosed = false
				continue
			}
			if err := flush(); err != nil {
				return nil, err
			}
		default:
			if bracketClosed {
				return nil, ErrInvalidRequest
			}
			current.WriteByte(char)
		}
	}
	if inBracket {
		return nil, ErrInvalidRequest
	}
	if current.Len() > 0 {
		if err := flush(); err != nil {
			return nil, err
		}
	} else if !bracketClosed {
		return nil, ErrInvalidRequest
	}
	return segments, nil
}

// Audit evaluates one merge request and records its conclusion.
func (a *ProtoPollutionAuditor) Audit(req MergeRequest) (AuditResult, error) {
	if req.RequestID == "" || req.Source == "" || req.Sink == "" || len(req.Paths) == 0 {
		return AuditResult{}, ErrInvalidRequest
	}
	normalized := make([][]string, len(req.Paths))
	for index, path := range req.Paths {
		segments, err := a.Normalize(path)
		if err != nil {
			return AuditResult{}, err
		}
		normalized[index] = segments
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.MaxKeysPerRequest > 0 && len(normalized) > a.cfg.MaxKeysPerRequest {
		return AuditResult{}, ErrLimitExceeded
	}
	if a.cfg.MaxPathDepth > 0 {
		for _, segments := range normalized {
			if len(segments) > a.cfg.MaxPathDepth {
				return AuditResult{}, ErrLimitExceeded
			}
		}
	}
	if previous, ok := a.results[req.RequestID]; ok {
		if !sameRequestContent(previous.Request, req) {
			return AuditResult{}, ErrRequestConflict
		}
		return cloneResult(previous.Result), nil
	}
	result := AuditResult{
		RequestID:  req.RequestID,
		Allowed:    true,
		Generation: a.generation,
	}
	for _, segments := range normalized {
		if key, _ := a.pollutedSegment(req.Source, req.Sink, segments); key != "" {
			result.Allowed = false
			result.Path = append([]string(nil), segments...)
			result.Reason = "proto pollution"
			break
		}
	}
	a.results[req.RequestID] = storedResult{
		Request: cloneRequest(req),
		Result:  cloneResult(result),
	}
	return cloneResult(result), nil
}

// Result returns the recorded conclusion when it still belongs to the current
// policy generation.
func (a *ProtoPollutionAuditor) Result(requestID string) (AuditResult, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	stored, ok := a.results[requestID]
	if !ok || stored.Result.Generation != a.generation {
		return AuditResult{}, false
	}
	return cloneResult(stored.Result), true
}

// Generation returns the current policy generation.
func (a *ProtoPollutionAuditor) Generation() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.generation
}

// Stats reports request and sanitizer counters.
func (a *ProtoPollutionAuditor) Stats() AuditStats {
	a.mu.Lock()
	defer a.mu.Unlock()
	stats := AuditStats{
		Requests:   len(a.results),
		Sanitizers: len(a.sanitizers),
		Generation: a.generation,
	}
	for _, stored := range a.results {
		if stored.Result.Allowed {
			stats.Allowed++
		} else {
			stats.Rejected++
		}
	}
	return stats
}

// Snapshot exports sanitizers, the policy generation, request conclusions and
// counters.
func (a *ProtoPollutionAuditor) Snapshot() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	payload := snapshotPayload{
		Version:    1,
		Generation: a.generation,
		Sanitizers: make([]Sanitizer, 0, len(a.sanitizers)),
		Results:    make(map[string]storedResult, len(a.results)),
	}
	for _, sanitizer := range a.sanitizers {
		payload.Sanitizers = append(payload.Sanitizers, cloneSanitizer(sanitizer))
	}
	for id, stored := range a.results {
		payload.Results[id] = storedResult{
			Request: cloneRequest(stored.Request),
			Result:  cloneResult(stored.Result),
		}
	}
	data, err := json.Marshal(&payload)
	if err != nil {
		return nil, ErrBadSnapshot
	}
	return data, nil
}

// Restore replaces the whole auditor state from a snapshot. Empty or
// malformed payloads are rejected and the existing state is left untouched.
func (a *ProtoPollutionAuditor) Restore(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return ErrBadSnapshot
	}
	var payload snapshotPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return ErrBadSnapshot
	}
	if payload.Version != 1 || payload.Results == nil {
		return ErrBadSnapshot
	}
	sanitizers := make([]Sanitizer, 0, len(payload.Sanitizers))
	seen := make(map[string]struct{}, len(payload.Sanitizers))
	for _, sanitizer := range payload.Sanitizers {
		if err := validateSanitizer(sanitizer); err != nil {
			return ErrBadSnapshot
		}
		if _, dup := seen[sanitizer.ID]; dup {
			return ErrBadSnapshot
		}
		seen[sanitizer.ID] = struct{}{}
		sanitizers = append(sanitizers, cloneSanitizer(sanitizer))
	}
	results := make(map[string]storedResult, len(payload.Results))
	for id, stored := range payload.Results {
		if id == "" {
			return ErrBadSnapshot
		}
		results[id] = storedResult{
			Request: cloneRequest(stored.Request),
			Result:  cloneResult(stored.Result),
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.generation = payload.Generation
	a.sanitizers = sanitizers
	a.results = results
	return nil
}

// pollutedSegment returns the first proto key segment that no matching
// sanitizer covers together with its 1-based position.
func (a *ProtoPollutionAuditor) pollutedSegment(source, sink string, segments []string) (string, int) {
	for position, segment := range segments {
		if !isProtoKey(segment) {
			continue
		}
		level := position + 1
		covered := false
		for _, sanitizer := range a.sanitizers {
			if sanitizer.Source != source || sanitizer.Sink != sink || sanitizer.Depth < level {
				continue
			}
			for _, key := range sanitizer.Keys {
				if strings.EqualFold(key, segment) {
					covered = true
					break
				}
			}
			if covered {
				break
			}
		}
		if !covered {
			return segment, level
		}
	}
	return "", 0
}

func validateSanitizer(s Sanitizer) error {
	if s.ID == "" || s.Source == "" || s.Sink == "" || s.Depth <= 0 || len(s.Keys) == 0 {
		return ErrInvalidRequest
	}
	for _, key := range s.Keys {
		if key == "" {
			return ErrInvalidRequest
		}
	}
	return nil
}

func isProtoKey(segment string) bool {
	return strings.EqualFold(segment, "__proto__") ||
		strings.EqualFold(segment, "constructor") ||
		strings.EqualFold(segment, "prototype")
}

func sameRequestContent(left, right MergeRequest) bool {
	return left.Source == right.Source &&
		left.Sink == right.Sink &&
		reflect.DeepEqual(left.Paths, right.Paths)
}

func cloneRequest(req MergeRequest) MergeRequest {
	return MergeRequest{
		RequestID: req.RequestID,
		Source:    req.Source,
		Sink:      req.Sink,
		Paths:     append([]string(nil), req.Paths...),
	}
}

func cloneResult(result AuditResult) AuditResult {
	if result.Path != nil {
		result.Path = append([]string(nil), result.Path...)
	}
	return result
}

func cloneSanitizer(sanitizer Sanitizer) Sanitizer {
	sanitizer.Keys = append([]string(nil), sanitizer.Keys...)
	return sanitizer
}
