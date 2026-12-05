package task

import (
	"errors"
	"sync"
)

var errNotImplemented = errors.New("not implemented")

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

// LootFilterEvaluator owns the per-player ordered rulesets and the decisions
// produced by evaluating loot items.
type LootFilterEvaluator struct {
	cfg FilterConfig
	mu  sync.Mutex
}

// NewLootFilterEvaluator builds an empty evaluator with the given limits.
func NewLootFilterEvaluator(cfg FilterConfig) *LootFilterEvaluator {
	return &LootFilterEvaluator{cfg: cfg}
}

// Config returns the limits the evaluator was built with.
func (e *LootFilterEvaluator) Config() FilterConfig {
	return e.cfg
}

// RegisterRule appends one rule to the player's ordered ruleset.
func (e *LootFilterEvaluator) RegisterRule(playerID string, rule FilterRule) error {
	return errNotImplemented
}

// RemoveRule removes one rule from the player's ruleset.
func (e *LootFilterEvaluator) RemoveRule(playerID, ruleID string) error {
	return errNotImplemented
}

// Enable activates the player's ruleset.
func (e *LootFilterEvaluator) Enable(playerID string) error {
	return errNotImplemented
}

// Stop deactivates the player's ruleset.
func (e *LootFilterEvaluator) Stop(playerID string) error {
	return errNotImplemented
}

// State returns the lifecycle state of the player's ruleset.
func (e *LootFilterEvaluator) State(playerID string) (RulesetState, bool) {
	return "", false
}

// Evaluate applies the player's ruleset to one item.
func (e *LootFilterEvaluator) Evaluate(playerID string, item LootItem) (FilterDecision, error) {
	return FilterDecision{}, errNotImplemented
}

// DecisionFor returns the last recorded decision for one item.
func (e *LootFilterEvaluator) DecisionFor(playerID, itemID string) (FilterDecision, bool) {
	return FilterDecision{}, false
}

// ForgetDecision removes one recorded decision.
func (e *LootFilterEvaluator) ForgetDecision(playerID, itemID string) error {
	return errNotImplemented
}

// Stats reports player, rule and evaluation counters.
func (e *LootFilterEvaluator) Stats() FilterStats {
	return FilterStats{}
}

// Snapshot exports the evaluator state.
func (e *LootFilterEvaluator) Snapshot() ([]byte, error) {
	return nil, errNotImplemented
}

// Restore replaces the evaluator state from a snapshot.
func (e *LootFilterEvaluator) Restore(data []byte) error {
	return errNotImplemented
}
