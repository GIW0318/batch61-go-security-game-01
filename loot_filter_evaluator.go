package task

import (
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

// Errors reported while registering loot filter rules and evaluating items.
var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPlayerNotFound   = errors.New("player not found")
	ErrRuleExists       = errors.New("rule already exists")
	ErrRuleNotFound     = errors.New("rule not found")
	ErrRuleBudget       = errors.New("rule budget exhausted")
	ErrExceptionBudget  = errors.New("exception budget exhausted")
	ErrRulesetEnabled   = errors.New("ruleset is enabled")
	ErrRulesetStopped   = errors.New("ruleset is stopped")
	ErrRulesetDisabled  = errors.New("ruleset is disabled")
	ErrDecisionNotFound = errors.New("decision not found")
	ErrBadSnapshot      = errors.New("malformed filter snapshot")
)

// FilterConfig carries the per-player rule bounds and the verdict used when no
// rule matches.
type FilterConfig struct {
	MaxRulesPerPlayer    int
	MaxExceptionsPerRule int
	DefaultVerdict       FilterVerdict
}

// FilterVerdict is the outcome of one filter rule.
type FilterVerdict string

const (
	VerdictKeep FilterVerdict = "keep"
	VerdictDrop FilterVerdict = "drop"
)

// RulesetState is the lifecycle state of one player's filter ruleset.
type RulesetState string

const (
	RulesetDisabled RulesetState = "disabled"
	RulesetEnabled  RulesetState = "enabled"
	RulesetStopped  RulesetState = "stopped"
)

// FilterRule is one ordered loot filter rule. Empty Category or Rarity means
// the rule does not restrict that field. Exceptions flips the verdict for the
// listed item categories.
type FilterRule struct {
	RuleID     string
	Category   string
	Rarity     string
	Verdict    FilterVerdict
	Exceptions []string
}

// LootItem is one item submitted to a ruleset.
type LootItem struct {
	ItemID   string
	Category string
	Rarity   string
}

// FilterDecision is the recorded outcome of one evaluation.
type FilterDecision struct {
	ItemID       string
	PlayerID     string
	Verdict      FilterVerdict
	RuleID       string
	MatchedRules int
	Default      bool
}

// FilterStats reports registry and evaluation counters.
type FilterStats struct {
	Players     int
	Rules       int
	Exceptions  int
	Evaluations int
	Keeps       int
	Drops       int
}

// playerRuleset holds one player's ordered rules, lifecycle state and the
// decisions recorded for that player.
type playerRuleset struct {
	state     RulesetState
	rules     []FilterRule
	decisions map[string]FilterDecision
}

// LootFilterEvaluator owns the per-player ordered rulesets and the decisions
// produced by evaluating loot items.
type LootFilterEvaluator struct {
	cfg         FilterConfig
	mu          sync.Mutex
	players     map[string]*playerRuleset
	evaluations int
	keeps       int
	drops       int
}

// NewLootFilterEvaluator builds an empty evaluator with the given limits.
func NewLootFilterEvaluator(cfg FilterConfig) *LootFilterEvaluator {
	return &LootFilterEvaluator{
		cfg:     cfg,
		players: make(map[string]*playerRuleset),
	}
}

// Config returns the limits the evaluator was built with.
func (e *LootFilterEvaluator) Config() FilterConfig {
	return e.cfg
}

func validVerdict(v FilterVerdict) bool {
	return v == VerdictKeep || v == VerdictDrop
}

func validateRule(rule FilterRule) error {
	if strings.TrimSpace(rule.RuleID) == "" || !validVerdict(rule.Verdict) {
		return ErrInvalidRequest
	}
	seen := make(map[string]struct{}, len(rule.Exceptions))
	for _, category := range rule.Exceptions {
		if strings.TrimSpace(category) == "" {
			return ErrInvalidRequest
		}
		if _, dup := seen[category]; dup {
			return ErrInvalidRequest
		}
		seen[category] = struct{}{}
	}
	return nil
}

// RegisterRule appends one rule to the player's ordered ruleset.
func (e *LootFilterEvaluator) RegisterRule(playerID string, rule FilterRule) error {
	if strings.TrimSpace(playerID) == "" {
		return ErrInvalidRequest
	}
	if err := validateRule(rule); err != nil {
		return err
	}
	if e.cfg.MaxExceptionsPerRule > 0 && len(rule.Exceptions) > e.cfg.MaxExceptionsPerRule {
		return ErrExceptionBudget
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if ok {
		switch rs.state {
		case RulesetEnabled:
			return ErrRulesetEnabled
		case RulesetStopped:
			return ErrRulesetStopped
		}
		for _, existing := range rs.rules {
			if existing.RuleID == rule.RuleID {
				return ErrRuleExists
			}
		}
		if e.cfg.MaxRulesPerPlayer > 0 && len(rs.rules) >= e.cfg.MaxRulesPerPlayer {
			return ErrRuleBudget
		}
	} else {
		if e.cfg.MaxRulesPerPlayer > 0 && e.cfg.MaxRulesPerPlayer < 1 {
			return ErrRuleBudget
		}
		rs = &playerRuleset{
			state:     RulesetDisabled,
			decisions: make(map[string]FilterDecision),
		}
		e.players[playerID] = rs
	}
	rs.rules = append(rs.rules, rule)
	return nil
}

// RemoveRule removes one rule from the player's ruleset.
func (e *LootFilterEvaluator) RemoveRule(playerID, ruleID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return ErrPlayerNotFound
	}
	switch rs.state {
	case RulesetEnabled:
		return ErrRulesetEnabled
	case RulesetStopped:
		return ErrRulesetStopped
	}
	for i, rule := range rs.rules {
		if rule.RuleID == ruleID {
			rs.rules = append(rs.rules[:i], rs.rules[i+1:]...)
			return nil
		}
	}
	return ErrRuleNotFound
}

// Enable activates the player's ruleset.
func (e *LootFilterEvaluator) Enable(playerID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return ErrPlayerNotFound
	}
	switch rs.state {
	case RulesetEnabled:
		return ErrRulesetEnabled
	case RulesetStopped:
		return ErrRulesetStopped
	}
	rs.state = RulesetEnabled
	return nil
}

// Stop deactivates the player's ruleset.
func (e *LootFilterEvaluator) Stop(playerID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return ErrPlayerNotFound
	}
	switch rs.state {
	case RulesetDisabled:
		return ErrRulesetDisabled
	case RulesetStopped:
		return ErrRulesetStopped
	}
	rs.state = RulesetStopped
	return nil
}

// State returns the lifecycle state of the player's ruleset.
func (e *LootFilterEvaluator) State(playerID string) (RulesetState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return "", false
	}
	return rs.state, true
}

// Evaluate applies the player's ruleset to one item.
func (e *LootFilterEvaluator) Evaluate(playerID string, item LootItem) (FilterDecision, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return FilterDecision{}, ErrPlayerNotFound
	}
	switch rs.state {
	case RulesetDisabled:
		return FilterDecision{}, ErrRulesetDisabled
	case RulesetStopped:
		return FilterDecision{}, ErrRulesetStopped
	}
	if strings.TrimSpace(item.ItemID) == "" {
		return FilterDecision{}, ErrInvalidRequest
	}

	decision := FilterDecision{
		ItemID:   item.ItemID,
		PlayerID: playerID,
		Verdict:  e.cfg.DefaultVerdict,
		Default:  true,
	}
	for _, rule := range rs.rules {
		verdict, matched := matchRule(rule, item)
		if !matched {
			continue
		}
		decision.MatchedRules++
		decision.Verdict = verdict
		decision.RuleID = rule.RuleID
		decision.Default = false
	}

	rs.decisions[item.ItemID] = decision
	e.evaluations++
	switch decision.Verdict {
	case VerdictKeep:
		e.keeps++
	case VerdictDrop:
		e.drops++
	}
	return decision, nil
}

// matchRule reports whether the rule matches the item and the verdict it
// produces, flipped when the item category is in the rule's exception list.
func matchRule(rule FilterRule, item LootItem) (FilterVerdict, bool) {
	exception := false
	for _, category := range rule.Exceptions {
		if item.Category == category {
			exception = true
			break
		}
	}
	categoryOK := rule.Category == "" || item.Category == rule.Category || exception
	if !categoryOK {
		return "", false
	}
	if rule.Rarity != "" && item.Rarity != rule.Rarity {
		return "", false
	}
	verdict := rule.Verdict
	if exception {
		switch verdict {
		case VerdictKeep:
			verdict = VerdictDrop
		case VerdictDrop:
			verdict = VerdictKeep
		}
	}
	return verdict, true
}

// DecisionFor returns the last recorded decision for one item.
func (e *LootFilterEvaluator) DecisionFor(playerID, itemID string) (FilterDecision, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return FilterDecision{}, false
	}
	decision, ok := rs.decisions[itemID]
	return decision, ok
}

// ForgetDecision removes one recorded decision.
func (e *LootFilterEvaluator) ForgetDecision(playerID, itemID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	rs, ok := e.players[playerID]
	if !ok {
		return ErrPlayerNotFound
	}
	if _, ok := rs.decisions[itemID]; !ok {
		return ErrDecisionNotFound
	}
	delete(rs.decisions, itemID)
	return nil
}

// Stats reports player, rule and evaluation counters.
func (e *LootFilterEvaluator) Stats() FilterStats {
	e.mu.Lock()
	defer e.mu.Unlock()

	stats := FilterStats{
		Players:     len(e.players),
		Evaluations: e.evaluations,
		Keeps:       e.keeps,
		Drops:       e.drops,
	}
	for _, rs := range e.players {
		stats.Rules += len(rs.rules)
		for _, rule := range rs.rules {
			stats.Exceptions += len(rule.Exceptions)
		}
	}
	return stats
}

const snapshotVersion = 1

type snapshotPlayer struct {
	State     RulesetState              `json:"state"`
	Rules     []FilterRule              `json:"rules"`
	Decisions map[string]FilterDecision `json:"decisions"`
}

type snapshot struct {
	Version     int                       `json:"version"`
	Config      FilterConfig              `json:"config"`
	Players     map[string]snapshotPlayer `json:"players"`
	Evaluations int                       `json:"evaluations"`
	Keeps       int                       `json:"keeps"`
	Drops       int                       `json:"drops"`
}

// Snapshot exports the evaluator state.
func (e *LootFilterEvaluator) Snapshot() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	snap := snapshot{
		Version:     snapshotVersion,
		Config:      e.cfg,
		Players:     make(map[string]snapshotPlayer, len(e.players)),
		Evaluations: e.evaluations,
		Keeps:       e.keeps,
		Drops:       e.drops,
	}
	for playerID, rs := range e.players {
		rules := make([]FilterRule, len(rs.rules))
		copy(rules, rs.rules)
		decisions := make(map[string]FilterDecision, len(rs.decisions))
		for itemID, decision := range rs.decisions {
			decisions[itemID] = decision
		}
		snap.Players[playerID] = snapshotPlayer{
			State:     rs.state,
			Rules:     rules,
			Decisions: decisions,
		}
	}
	return json.Marshal(snap)
}

// Restore replaces the evaluator state from a snapshot.
func (e *LootFilterEvaluator) Restore(data []byte) error {
	if len(data) == 0 {
		return ErrBadSnapshot
	}
	var snap snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return ErrBadSnapshot
	}
	if snap.Version != snapshotVersion || snap.Players == nil {
		return ErrBadSnapshot
	}

	players := make(map[string]*playerRuleset, len(snap.Players))
	for playerID, sp := range snap.Players {
		rules := make([]FilterRule, len(sp.Rules))
		copy(rules, sp.Rules)
		decisions := make(map[string]FilterDecision, len(sp.Decisions))
		for itemID, decision := range sp.Decisions {
			decisions[itemID] = decision
		}
		players[playerID] = &playerRuleset{
			state:     sp.State,
			rules:     rules,
			decisions: decisions,
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	e.cfg = snap.Config
	e.players = players
	e.evaluations = snap.Evaluations
	e.keeps = snap.Keeps
	e.drops = snap.Drops
	return nil
}
