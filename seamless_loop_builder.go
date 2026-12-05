package task

import (
	"encoding/json"
	"errors"
	"sync"
)

// Errors reported while validating and building seamless loops.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrRequestReused  = errors.New("request identifier reused")
	ErrBuildActive    = errors.New("build already active")
	ErrNotBuilding    = errors.New("no active build")
	ErrInvalidState   = errors.New("invalid builder state")
	ErrBadSnapshot    = errors.New("malformed loop snapshot")
)

// Builder states.
const (
	LoopStateEmpty       = "未构建"
	LoopStateBuilding    = "构建中"
	LoopStateSealed      = "已封口"
	LoopStateInvalidated = "作废"
)

// LoopConfig carries the sample, loop and fade bounds.
type LoopConfig struct {
	MaxSamples int
	MaxLoops   int
	MaxFade    int
}

// LoopRequest is one seamless loop build request.
type LoopRequest struct {
	RequestID int
	Samples   []int
	LoopStart int
	LoopEnd   int
	FadeLen   int
	LoopCount int
	Weights   []int
}

// LoopResult is one sealed seamless loop.
type LoopResult struct {
	RequestID int
	Samples   []int
	LoopStart int
	LoopEnd   int
	FadeUsed  int
	Loops     int
	Sealed    bool
}

// LoopStats reports builder counters.
type LoopStats struct {
	Builds        int
	SealedBuilds  int
	Invalidated   int
	OutputSamples int
}

// SeamlessLoopBuilder owns the current request and the sealed loop result.
type SeamlessLoopBuilder struct {
	cfg       LoopConfig
	mu        sync.Mutex
	state     string
	req       LoopRequest
	hasReq    bool
	result    LoopResult
	hasResult bool
	lastID    int
	stats     LoopStats
}

// NewSeamlessLoopBuilder builds an empty builder with the given bounds.
func NewSeamlessLoopBuilder(cfg LoopConfig) *SeamlessLoopBuilder {
	return &SeamlessLoopBuilder{cfg: cfg, state: LoopStateEmpty}
}

// Config returns the bounds the builder was built with.
func (b *SeamlessLoopBuilder) Config() LoopConfig {
	return b.cfg
}

// Begin validates and stores a new loop request.
func (b *SeamlessLoopBuilder) Begin(req LoopRequest) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == LoopStateBuilding {
		return ErrBuildActive
	}
	if req.RequestID <= b.lastID {
		return ErrRequestReused
	}
	if err := validateLoopRequest(b.cfg, req); err != nil {
		return err
	}
	stored := req
	stored.Samples = append([]int(nil), req.Samples...)
	stored.Weights = append([]int(nil), req.Weights...)
	b.req = stored
	b.hasReq = true
	b.state = LoopStateBuilding
	b.stats.Builds++
	return nil
}

// Seal builds and seals the stored loop request.
func (b *SeamlessLoopBuilder) Seal() (LoopResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state != LoopStateBuilding || !b.hasReq {
		return LoopResult{}, ErrNotBuilding
	}
	result := buildLoop(b.req)
	b.result = result
	b.hasResult = true
	b.lastID = b.req.RequestID
	b.state = LoopStateSealed
	b.stats.SealedBuilds++
	b.stats.OutputSamples += len(result.Samples)
	return copyLoopResult(result), nil
}

// Output returns the sealed loop result.
func (b *SeamlessLoopBuilder) Output() (LoopResult, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state != LoopStateSealed || !b.hasResult {
		return LoopResult{}, false
	}
	return copyLoopResult(b.result), true
}

// Invalidate discards the current build or sealed result.
func (b *SeamlessLoopBuilder) Invalidate() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state != LoopStateBuilding && b.state != LoopStateSealed {
		return ErrInvalidState
	}
	b.lastID = b.req.RequestID
	b.result = LoopResult{}
	b.hasResult = false
	b.state = LoopStateInvalidated
	b.stats.Invalidated++
	return nil
}

// RequestID returns the last accepted request identifier.
func (b *SeamlessLoopBuilder) RequestID() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.lastID
}

// State returns the current builder state.
func (b *SeamlessLoopBuilder) State() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}

// Stats reports build, seal and invalidation counters.
func (b *SeamlessLoopBuilder) Stats() LoopStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.stats
}

// loopSnapshot is the serialized form of the whole builder state.
type loopSnapshot struct {
	Config    LoopConfig
	State     string
	Request   LoopRequest
	HasReq    bool
	Result    LoopResult
	HasResult bool
	LastID    int
	Stats     LoopStats
}

// Snapshot exports the request, the sealed result and counters.
func (b *SeamlessLoopBuilder) Snapshot() ([]byte, error) {
	b.mu.Lock()
	snap := loopSnapshot{
		Config:    b.cfg,
		State:     b.state,
		Request:   b.req,
		HasReq:    b.hasReq,
		Result:    b.result,
		HasResult: b.hasResult,
		LastID:    b.lastID,
		Stats:     b.stats,
	}
	b.mu.Unlock()
	return json.Marshal(snap)
}

// Restore replaces the whole builder state from a snapshot.
func (b *SeamlessLoopBuilder) Restore(data []byte) error {
	var snap loopSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	switch snap.State {
	case LoopStateEmpty, LoopStateBuilding, LoopStateSealed, LoopStateInvalidated:
	default:
		return ErrBadSnapshot
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cfg = snap.Config
	b.state = snap.State
	b.req = snap.Request
	b.hasReq = snap.HasReq
	b.result = snap.Result
	b.hasResult = snap.HasResult
	b.lastID = snap.LastID
	b.stats = snap.Stats
	return nil
}

// validateLoopRequest checks the request against the configured bounds.
func validateLoopRequest(cfg LoopConfig, req LoopRequest) error {
	if len(req.Samples) == 0 || len(req.Samples) > cfg.MaxSamples {
		return ErrInvalidRequest
	}
	if req.LoopStart < 0 || req.LoopEnd > len(req.Samples) || req.LoopStart >= req.LoopEnd {
		return ErrInvalidRequest
	}
	if req.FadeLen < 0 || req.FadeLen > cfg.MaxFade {
		return ErrInvalidRequest
	}
	if req.LoopCount < 0 || req.LoopCount > cfg.MaxLoops {
		return ErrInvalidRequest
	}
	if req.FadeLen == 0 {
		if len(req.Weights) > 1 || (len(req.Weights) == 1 && req.Weights[0] != 0) {
			return ErrInvalidRequest
		}
		return nil
	}
	if len(req.Weights) != req.FadeLen+1 {
		return ErrInvalidRequest
	}
	if req.Weights[0] != 0 || req.Weights[req.FadeLen] <= 0 {
		return ErrInvalidRequest
	}
	for i := 1; i < len(req.Weights); i++ {
		if req.Weights[i] < req.Weights[i-1] {
			return ErrInvalidRequest
		}
	}
	return nil
}

// buildLoop renders the head, the loop iterations and the weighted overlaps.
func buildLoop(req LoopRequest) LoopResult {
	bodyLen := req.LoopEnd - req.LoopStart
	fade := req.FadeLen
	if half := bodyLen / 2; half < fade {
		fade = half
	}
	out := make([]int, 0, req.LoopStart+req.LoopCount*bodyLen)
	out = append(out, req.Samples[:req.LoopStart]...)
	if req.LoopCount > 0 {
		body := req.Samples[req.LoopStart:req.LoopEnd]
		out = append(out, body[:bodyLen-fade]...)
		out = append(out, overlapRegion(body, fade, req.Weights)...)
		for i := 1; i < req.LoopCount; i++ {
			out = append(out, body[fade:bodyLen-fade]...)
			out = append(out, overlapRegion(body, fade, req.Weights)...)
		}
	}
	return LoopResult{
		RequestID: req.RequestID,
		Samples:   out,
		LoopStart: req.LoopStart,
		LoopEnd:   req.LoopEnd,
		FadeUsed:  fade,
		Loops:     req.LoopCount,
		Sealed:    true,
	}
}

// overlapRegion mixes the loop tail with the loop head using the weight table.
func overlapRegion(body []int, fade int, weights []int) []int {
	region := make([]int, fade)
	if fade == 0 {
		return region
	}
	reqFade := len(weights) - 1
	full := weights[reqFade]
	for i := 0; i < fade; i++ {
		idx := (i + 1) * reqFade / fade
		headWeight := weights[idx]
		tailWeight := full - headWeight
		tail := body[len(body)-fade+i]
		head := body[i]
		region[i] = (tail*tailWeight + head*headWeight) / full
	}
	return region
}

// copyLoopResult returns a deep copy so sealed results stay immutable.
func copyLoopResult(result LoopResult) LoopResult {
	copied := result
	copied.Samples = append([]int(nil), result.Samples...)
	return copied
}
