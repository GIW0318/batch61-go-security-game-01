package task

import (
	"encoding/json"
	"errors"
	"sort"
	"sync"
)

// Errors reported while registering material balances and substitute rules
// and while planning, committing or releasing reservations.
var (
	ErrInvalidRequest = errors.New("invalid request")
	ErrRuleExists     = errors.New("substitute rule already exists")
	ErrUnsatisfiable  = errors.New("demand cannot be satisfied")
	ErrPlanBudget     = errors.New("plan budget exhausted")
	ErrPlanNotFound   = errors.New("plan not found")
	ErrPlanCommitted  = errors.New("plan already committed")
	ErrBadSnapshot    = errors.New("malformed planner snapshot")
)

// SubstituteConfig carries the substitution depth and plan line bounds. A
// non-positive value means no bound.
type SubstituteConfig struct {
	MaxDepth        int
	MaxPlanBranches int
}

// MaterialDemand asks for a quantity of one material.
type MaterialDemand struct {
	MaterialID string
	Quantity   int
}

// PlanLine is one reserved material in a plan.
type PlanLine struct {
	MaterialID string
	Quantity   int
	Direct     bool
	Depth      int
}

// PlanState is the lifecycle state of one plan.
type PlanState int

const (
	PlanReserved PlanState = iota
	PlanCommitted
	PlanReleased
)

// PlanResult reports one reserved plan.
type PlanResult struct {
	RequestID     string
	State         PlanState
	Lines         []PlanLine
	TotalReserved int
	Replay        bool
}

// PlannerStats reports material balances and plan counts.
type PlannerStats struct {
	Materials      int
	AvailableTotal int
	ReservedLines  int
	CommittedPlans int
	ReleasedPlans  int
	Unsatisfiable  int
	Requests       int
}

type substituteRule struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Numerator   int    `json:"numerator"`
	Denominator int    `json:"denominator"`
}

type planRecord struct {
	Result PlanResult `json:"result"`
}

type snapshotState struct {
	Magic         string                      `json:"magic"`
	Version       int                         `json:"version"`
	Config        SubstituteConfig            `json:"config"`
	Stock         map[string]int              `json:"stock"`
	Rules         map[string][]substituteRule `json:"rules"`
	Plans         map[string]*planRecord      `json:"plans"`
	Unsatisfiable int                         `json:"unsatisfiable"`
}

const snapshotMagic = "gsb-batch61-go-game-dev-03-material-substitute-planner"
const snapshotVersion = 1

// MaterialSubstitutePlanner owns material balances, substitute rules and
// reserved plans.
type MaterialSubstitutePlanner struct {
	cfg                SubstituteConfig
	mu                 sync.Mutex
	stock              map[string]int
	rules              map[string][]substituteRule
	plans              map[string]*planRecord
	unsatisfiableCount int
}

// NewMaterialSubstitutePlanner builds an empty planner with the given bounds.
func NewMaterialSubstitutePlanner(cfg SubstituteConfig) *MaterialSubstitutePlanner {
	return &MaterialSubstitutePlanner{
		cfg:   cfg,
		stock: make(map[string]int),
		rules: make(map[string][]substituteRule),
		plans: make(map[string]*planRecord),
	}
}

// Config returns the bounds the planner was built with.
func (p *MaterialSubstitutePlanner) Config() SubstituteConfig {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cfg
}

// SetAvailable overwrites the available quantity of one material.
func (p *MaterialSubstitutePlanner) SetAvailable(materialID string, quantity int) error {
	if materialID == "" || quantity < 0 {
		return ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stock == nil {
		p.stock = make(map[string]int)
	}
	p.stock[materialID] = quantity
	return nil
}

// Available returns the available quantity of one material.
func (p *MaterialSubstitutePlanner) Available(materialID string) (int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	quantity, ok := p.stock[materialID]
	return quantity, ok
}

// AddSubstitute registers one directed substitute rule.
func (p *MaterialSubstitutePlanner) AddSubstitute(fromID, toID string, num, den int) error {
	if fromID == "" || toID == "" || num <= 0 || den <= 0 {
		return ErrInvalidRequest
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rules == nil {
		p.rules = make(map[string][]substituteRule)
	}
	for _, rule := range p.rules[fromID] {
		if rule.To == toID {
			return ErrRuleExists
		}
	}
	p.rules[fromID] = append(p.rules[fromID], substituteRule{
		From:        fromID,
		To:          toID,
		Numerator:   num,
		Denominator: den,
	})
	return nil
}

func validateDemands(demands []MaterialDemand) error {
	if len(demands) == 0 {
		return ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(demands))
	for _, demand := range demands {
		if demand.MaterialID == "" || demand.Quantity <= 0 {
			return ErrInvalidRequest
		}
		if _, exists := seen[demand.MaterialID]; exists {
			return ErrInvalidRequest
		}
		seen[demand.MaterialID] = struct{}{}
	}
	return nil
}

func clonePlanLines(lines []PlanLine) []PlanLine {
	if lines == nil {
		return nil
	}
	cloned := make([]PlanLine, len(lines))
	copy(cloned, lines)
	return cloned
}

func clonePlanResult(result PlanResult) PlanResult {
	result.Lines = clonePlanLines(result.Lines)
	return result
}

func (record *planRecord) replayResult() PlanResult {
	result := clonePlanResult(record.Result)
	result.Replay = true
	return result
}

func ceilRatio(quantity, numerator, denominator int) int {
	return (quantity*numerator + denominator - 1) / denominator
}

type planningBuilder struct {
	stock  map[string]int
	rules  map[string][]substituteRule
	cfg    SubstituteConfig
	lines  []PlanLine
	active map[string]bool
}

type stockCheckpoint struct {
	stock     map[string]int
	lineCount int
}

func newPlanningBuilder(stock map[string]int, rules map[string][]substituteRule, cfg SubstituteConfig) *planningBuilder {
	workingStock := make(map[string]int, len(stock))
	for materialID, quantity := range stock {
		workingStock[materialID] = quantity
	}
	return &planningBuilder{
		stock:  workingStock,
		rules:  rules,
		cfg:    cfg,
		active: make(map[string]bool),
	}
}

func (b *planningBuilder) addLine(line PlanLine) error {
	if b.cfg.MaxPlanBranches > 0 && len(b.lines) >= b.cfg.MaxPlanBranches {
		return ErrPlanBudget
	}
	b.lines = append(b.lines, line)
	return nil
}

func (b *planningBuilder) checkpoint() stockCheckpoint {
	stockCopy := make(map[string]int, len(b.stock))
	for materialID, quantity := range b.stock {
		stockCopy[materialID] = quantity
	}
	return stockCheckpoint{stock: stockCopy, lineCount: len(b.lines)}
}

func (b *planningBuilder) restore(checkpoint stockCheckpoint) {
	b.stock = checkpoint.stock
	b.lines = b.lines[:checkpoint.lineCount]
}

func (b *planningBuilder) planMaterial(materialID string, required int, depth int) error {
	if b.cfg.MaxDepth > 0 && depth > b.cfg.MaxDepth {
		return ErrUnsatisfiable
	}
	if required <= 0 {
		return ErrInvalidRequest
	}
	if b.active[materialID] {
		return ErrUnsatisfiable
	}
	b.active[materialID] = true
	defer delete(b.active, materialID)

	available := b.stock[materialID]
	if available >= required {
		if err := b.addLine(PlanLine{
			MaterialID: materialID,
			Quantity:   required,
			Direct:     depth == 0,
			Depth:      depth,
		}); err != nil {
			return err
		}
		b.stock[materialID] = available - required
		return nil
	}

	if available > 0 {
		if err := b.addLine(PlanLine{
			MaterialID: materialID,
			Quantity:   available,
			Direct:     depth == 0,
			Depth:      depth,
		}); err != nil {
			return err
		}
		b.stock[materialID] = 0
		required -= available
	}

	rules := b.rules[materialID]
	if len(rules) == 0 {
		return ErrUnsatisfiable
	}

	for _, rule := range rules {
		childRequired := ceilRatio(required, rule.Numerator, rule.Denominator)
		checkpoint := b.checkpoint()
		err := b.planMaterial(rule.To, childRequired, depth+1)
		if err == nil {
			return nil
		}
		b.restore(checkpoint)
		if errors.Is(err, ErrPlanBudget) {
			return err
		}
	}
	return ErrUnsatisfiable
}

func (b *planningBuilder) planDemands(demands []MaterialDemand) ([]PlanLine, map[string]int, error) {
	for _, demand := range demands {
		if err := b.planMaterial(demand.MaterialID, demand.Quantity, 0); err != nil {
			return nil, nil, err
		}
	}
	sort.SliceStable(b.lines, func(i, j int) bool {
		return b.lines[i].MaterialID < b.lines[j].MaterialID
	})
	return clonePlanLines(b.lines), b.stock, nil
}

func (p *MaterialSubstitutePlanner) buildPlan(requestID string, demands []MaterialDemand, baseStock map[string]int) (PlanResult, map[string]int, error) {
	builder := newPlanningBuilder(baseStock, p.rules, p.cfg)
	lines, nextStock, err := builder.planDemands(demands)
	if err != nil {
		return PlanResult{}, nil, err
	}

	totalReserved := 0
	for _, line := range lines {
		totalReserved += line.Quantity
	}
	return PlanResult{
		RequestID:     requestID,
		State:         PlanReserved,
		Lines:         lines,
		TotalReserved: totalReserved,
		Replay:        false,
	}, nextStock, nil
}

func cloneStock(stock map[string]int) map[string]int {
	cloned := make(map[string]int, len(stock))
	for materialID, quantity := range stock {
		cloned[materialID] = quantity
	}
	return cloned
}

// Plan reserves every material of one demand ticket atomically.
func (p *MaterialSubstitutePlanner) Plan(requestID string, demands []MaterialDemand) (PlanResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if requestID == "" {
		return PlanResult{}, ErrInvalidRequest
	}
	if err := validateDemands(demands); err != nil {
		return PlanResult{}, err
	}
	if record, exists := p.plans[requestID]; exists {
		return record.replayResult(), nil
	}

	result, nextStock, err := p.buildPlan(requestID, demands, p.stock)
	if err != nil {
		if errors.Is(err, ErrUnsatisfiable) {
			p.unsatisfiableCount++
		}
		return PlanResult{}, err
	}

	p.stock = nextStock
	p.plans[requestID] = &planRecord{Result: result}
	return clonePlanResult(result), nil
}

// Commit turns one reservation into a committed plan.
func (p *MaterialSubstitutePlanner) Commit(requestID string) (PlanResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.plans[requestID]
	if !exists || record.Result.State == PlanReleased {
		return PlanResult{}, ErrPlanNotFound
	}
	if record.Result.State == PlanCommitted {
		return clonePlanResult(record.Result), nil
	}

	record.Result.State = PlanCommitted
	return clonePlanResult(record.Result), nil
}

// Release returns one reservation to the available quantities.
func (p *MaterialSubstitutePlanner) Release(requestID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.plans[requestID]
	if !exists || record.Result.State == PlanReleased {
		return ErrPlanNotFound
	}
	if record.Result.State == PlanCommitted {
		return ErrPlanCommitted
	}

	for _, line := range record.Result.Lines {
		p.stock[line.MaterialID] += line.Quantity
	}
	record.Result.State = PlanReleased
	return nil
}

// AdjustDemand replaces one reservation with a freshly planned demand list.
func (p *MaterialSubstitutePlanner) AdjustDemand(requestID string, demands []MaterialDemand) (PlanResult, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if err := validateDemands(demands); err != nil {
		return PlanResult{}, err
	}
	record, exists := p.plans[requestID]
	if !exists || record.Result.State == PlanReleased {
		return PlanResult{}, ErrPlanNotFound
	}
	if record.Result.State == PlanCommitted {
		return PlanResult{}, ErrPlanCommitted
	}

	candidateStock := cloneStock(p.stock)
	for _, line := range record.Result.Lines {
		candidateStock[line.MaterialID] += line.Quantity
	}

	result, nextStock, err := p.buildPlan(requestID, demands, candidateStock)
	if err != nil {
		if errors.Is(err, ErrUnsatisfiable) {
			p.unsatisfiableCount++
		}
		return PlanResult{}, err
	}

	p.stock = nextStock
	record.Result = result
	return clonePlanResult(result), nil
}

// Inspect returns the recorded plan of one request.
func (p *MaterialSubstitutePlanner) Inspect(requestID string) (PlanResult, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	record, exists := p.plans[requestID]
	if !exists {
		return PlanResult{}, false
	}
	return clonePlanResult(record.Result), true
}

// Stats reports material balances and plan counts.
func (p *MaterialSubstitutePlanner) Stats() PlannerStats {
	p.mu.Lock()
	defer p.mu.Unlock()

	stats := PlannerStats{
		Materials:     len(p.stock),
		Unsatisfiable: p.unsatisfiableCount,
		Requests:      len(p.plans),
	}
	for _, quantity := range p.stock {
		stats.AvailableTotal += quantity
	}
	for _, record := range p.plans {
		switch record.Result.State {
		case PlanReserved:
			stats.ReservedLines += len(record.Result.Lines)
		case PlanCommitted:
			stats.CommittedPlans++
		case PlanReleased:
			stats.ReleasedPlans++
		}
	}
	return stats
}

// Snapshot exports balances, rules, plans and request records.
func (p *MaterialSubstitutePlanner) Snapshot() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	snapshot := snapshotState{
		Magic:         snapshotMagic,
		Version:       snapshotVersion,
		Config:        p.cfg,
		Stock:         p.stock,
		Rules:         p.rules,
		Plans:         p.plans,
		Unsatisfiable: p.unsatisfiableCount,
	}
	return json.Marshal(snapshot)
}

func validateSnapshot(snapshot *snapshotState) error {
	if snapshot.Magic != snapshotMagic || snapshot.Version != snapshotVersion {
		return ErrBadSnapshot
	}
	for materialID, quantity := range snapshot.Stock {
		if materialID == "" || quantity < 0 {
			return ErrBadSnapshot
		}
	}
	for fromID, rules := range snapshot.Rules {
		if fromID == "" {
			return ErrBadSnapshot
		}
		seenTargets := make(map[string]struct{}, len(rules))
		for _, rule := range rules {
			if rule.From != fromID || rule.To == "" || rule.Numerator <= 0 || rule.Denominator <= 0 {
				return ErrBadSnapshot
			}
			if _, exists := seenTargets[rule.To]; exists {
				return ErrBadSnapshot
			}
			seenTargets[rule.To] = struct{}{}
		}
	}
	for requestID, record := range snapshot.Plans {
		if requestID == "" || record == nil {
			return ErrBadSnapshot
		}
		result := record.Result
		if result.RequestID != requestID || result.State < PlanReserved || result.State > PlanReleased {
			return ErrBadSnapshot
		}
		lineTotal := 0
		for _, line := range result.Lines {
			if line.MaterialID == "" || line.Quantity <= 0 || line.Depth < 0 {
				return ErrBadSnapshot
			}
			if line.Direct != (line.Depth == 0) {
				return ErrBadSnapshot
			}
			lineTotal += line.Quantity
		}
		if lineTotal != result.TotalReserved {
			return ErrBadSnapshot
		}
	}
	return nil
}

// Restore replaces the whole planner state from a snapshot.
func (p *MaterialSubstitutePlanner) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}

	var snapshot snapshotState
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return ErrBadSnapshot
	}
	if err := validateSnapshot(&snapshot); err != nil {
		return ErrBadSnapshot
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.cfg = snapshot.Config
	p.stock = snapshot.Stock
	p.rules = snapshot.Rules
	p.plans = snapshot.Plans
	p.unsatisfiableCount = snapshot.Unsatisfiable

	if p.stock == nil {
		p.stock = make(map[string]int)
	}
	if p.rules == nil {
		p.rules = make(map[string][]substituteRule)
	}
	if p.plans == nil {
		p.plans = make(map[string]*planRecord)
	}
	return nil
}
