package task

import (
	"errors"
	"sync"
	"testing"

	impl "gsb/batch61-go-game-dev-07"
)

func newLootFilterEvaluator(maxRules, maxExceptions int) *impl.LootFilterEvaluator {
	return impl.NewLootFilterEvaluator(impl.FilterConfig{
		MaxRulesPerPlayer:    maxRules,
		MaxExceptionsPerRule: maxExceptions,
		DefaultVerdict:       impl.VerdictKeep,
	})
}

func mustRegisterFilterRule(t *testing.T, e *impl.LootFilterEvaluator, playerID string, rule impl.FilterRule) {
	t.Helper()
	if err := e.RegisterRule(playerID, rule); err != nil {
		t.Fatalf("RegisterRule(%q, %q) failed: %v", playerID, rule.RuleID, err)
	}
}

func mustEnableFilter(t *testing.T, e *impl.LootFilterEvaluator, playerID string) {
	t.Helper()
	if err := e.Enable(playerID); err != nil {
		t.Fatalf("Enable(%q) failed: %v", playerID, err)
	}
}

func mustEvaluateFilter(t *testing.T, e *impl.LootFilterEvaluator, playerID string, item impl.LootItem) impl.FilterDecision {
	t.Helper()
	decision, err := e.Evaluate(playerID, item)
	if err != nil {
		t.Fatalf("Evaluate(%q, %q) failed: %v", playerID, item.ItemID, err)
	}
	return decision
}

func TestRegisterRuleCreatesDisabledRuleset(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	if err := e.RegisterRule(" ", impl.FilterRule{RuleID: "rule-1", Verdict: impl.VerdictDrop}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank player error = %v, want ErrInvalidRequest", err)
	}
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: " ", Verdict: impl.VerdictDrop}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank rule error = %v, want ErrInvalidRequest", err)
	}
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: "rule-1", Verdict: "maybe"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("invalid verdict error = %v, want ErrInvalidRequest", err)
	}
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: "rule-1", Verdict: impl.VerdictDrop, Exceptions: []string{"shield", "shield"}}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("duplicate exception error = %v, want ErrInvalidRequest", err)
	}
	rule := impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop}
	mustRegisterFilterRule(t, e, "player-1", rule)
	state, ok := e.State("player-1")
	if !ok || state != impl.RulesetDisabled {
		t.Fatalf("state = %q/%v, want disabled", state, ok)
	}
	stats := e.Stats()
	if stats.Players != 1 || stats.Rules != 1 || stats.Exceptions != 0 {
		t.Fatalf("stats = %+v, want one player and one rule", stats)
	}
}

func TestRegisterRuleEnforcesBudgets(t *testing.T) {
	e := newLootFilterEvaluator(1, 1)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop, Exceptions: []string{"shield"}})
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: "rule-2", Verdict: impl.VerdictKeep}); !errors.Is(err, impl.ErrRuleBudget) {
		t.Fatalf("second rule error = %v, want ErrRuleBudget", err)
	}
	if err := e.RegisterRule("player-2", impl.FilterRule{RuleID: "rule-3", Verdict: impl.VerdictKeep, Exceptions: []string{"a", "b"}}); !errors.Is(err, impl.ErrExceptionBudget) {
		t.Fatalf("two exception error = %v, want ErrExceptionBudget", err)
	}
	stats := e.Stats()
	if stats.Players != 1 || stats.Rules != 1 || stats.Exceptions != 1 {
		t.Fatalf("stats after rejected rules = %+v, want one player, one rule and one exception", stats)
	}
}

func TestEnableAndStopStateMachine(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	if err := e.Enable("player-ghost"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown enable error = %v, want ErrPlayerNotFound", err)
	}
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	item := impl.LootItem{ItemID: "item-1", Category: "weapon"}
	if _, err := e.Evaluate("player-1", item); !errors.Is(err, impl.ErrRulesetDisabled) {
		t.Fatalf("evaluate disabled error = %v, want ErrRulesetDisabled", err)
	}
	mustEnableFilter(t, e, "player-1")
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: "rule-2", Verdict: impl.VerdictKeep}); !errors.Is(err, impl.ErrRulesetEnabled) {
		t.Fatalf("register while enabled error = %v, want ErrRulesetEnabled", err)
	}
	if err := e.Enable("player-1"); !errors.Is(err, impl.ErrRulesetEnabled) {
		t.Fatalf("second enable error = %v, want ErrRulesetEnabled", err)
	}
	if err := e.Stop("player-1"); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if _, err := e.Evaluate("player-1", item); !errors.Is(err, impl.ErrRulesetStopped) {
		t.Fatalf("evaluate stopped error = %v, want ErrRulesetStopped", err)
	}
	if err := e.Stop("player-1"); !errors.Is(err, impl.ErrRulesetStopped) {
		t.Fatalf("second stop error = %v, want ErrRulesetStopped", err)
	}
	if err := e.Enable("player-1"); !errors.Is(err, impl.ErrRulesetStopped) {
		t.Fatalf("enable stopped error = %v, want ErrRulesetStopped", err)
	}
	if err := e.RegisterRule("player-1", impl.FilterRule{RuleID: "rule-1", Verdict: impl.VerdictKeep}); !errors.Is(err, impl.ErrRulesetStopped) {
		t.Fatalf("register stopped error = %v, want ErrRulesetStopped", err)
	}
}

func TestEvaluateUsesLastMatchingRule(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-keep", Category: "weapon", Verdict: impl.VerdictKeep})
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-drop", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	decision := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	if decision.Verdict != impl.VerdictDrop || decision.RuleID != "rule-drop" {
		t.Fatalf("decision = %+v, want drop from rule-drop", decision)
	}
	if decision.MatchedRules != 2 || decision.Default {
		t.Fatalf("decision metadata = %+v, want two matches and no default", decision)
	}
}

func TestEvaluateMatchesWildcardAndRarity(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rare-keep", Rarity: "rare", Verdict: impl.VerdictKeep})
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "weapon-drop", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	rareSword := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon", Rarity: "rare"})
	if rareSword.Verdict != impl.VerdictDrop || rareSword.RuleID != "weapon-drop" || rareSword.MatchedRules != 2 {
		t.Fatalf("rare sword decision = %+v, want the later weapon rule", rareSword)
	}
	rareShield := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-2", Category: "shield", Rarity: "rare"})
	if rareShield.Verdict != impl.VerdictKeep || rareShield.RuleID != "rare-keep" || rareShield.MatchedRules != 1 {
		t.Fatalf("rare shield decision = %+v, want the wildcard rare rule", rareShield)
	}
}

func TestRemoveRuleKeepsRemainingOrder(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-2", Category: "weapon", Verdict: impl.VerdictKeep})
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-3", Rarity: "rare", Verdict: impl.VerdictKeep})
	if err := e.RemoveRule("player-ghost", "rule-1"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player remove error = %v, want ErrPlayerNotFound", err)
	}
	if err := e.RemoveRule("player-1", "rule-ghost"); !errors.Is(err, impl.ErrRuleNotFound) {
		t.Fatalf("unknown rule remove error = %v, want ErrRuleNotFound", err)
	}
	if err := e.RemoveRule("player-1", "rule-2"); err != nil {
		t.Fatalf("RemoveRule failed: %v", err)
	}
	mustEnableFilter(t, e, "player-1")
	decision := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	if decision.Verdict != impl.VerdictDrop || decision.RuleID != "rule-1" || decision.MatchedRules != 1 {
		t.Fatalf("decision after removal = %+v, want rule-1 only", decision)
	}
}

func TestRepeatEvaluateIsStable(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	item := impl.LootItem{ItemID: "item-1", Category: "weapon"}
	first := mustEvaluateFilter(t, e, "player-1", item)
	second := mustEvaluateFilter(t, e, "player-1", item)
	if first.Verdict != second.Verdict || first.RuleID != second.RuleID || first.MatchedRules != second.MatchedRules || first.Default != second.Default {
		t.Fatalf("repeated decisions differ: %+v vs %+v", first, second)
	}
	stats := e.Stats()
	if stats.Evaluations != 2 || stats.Drops != 2 || stats.Keeps != 0 {
		t.Fatalf("stats after repeat = %+v, want two drop evaluations", stats)
	}
}

func TestExceptionFlipsVerdictForCategory(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-drop", Category: "weapon", Verdict: impl.VerdictDrop, Exceptions: []string{"shield"}})
	mustEnableFilter(t, e, "player-1")
	shield := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "shield"})
	if shield.Verdict != impl.VerdictKeep || shield.RuleID != "rule-drop" || shield.MatchedRules != 1 {
		t.Fatalf("shield decision = %+v, want a flipped keep from the weapon rule", shield)
	}
	sword := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-2", Category: "weapon"})
	if sword.Verdict != impl.VerdictDrop {
		t.Fatalf("sword decision = %+v, want drop", sword)
	}
}

func TestDecisionLookupAndForget(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictKeep})
	mustEnableFilter(t, e, "player-1")
	mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	stored, ok := e.DecisionFor("player-1", "item-1")
	if !ok || stored.Verdict != impl.VerdictKeep || stored.RuleID != "rule-1" {
		t.Fatalf("stored decision = %+v/%v, want keep from rule-1", stored, ok)
	}
	if _, ok := e.DecisionFor("player-1", "item-ghost"); ok {
		t.Fatal("DecisionFor returned an unknown item")
	}
	if err := e.ForgetDecision("player-ghost", "item-1"); !errors.Is(err, impl.ErrPlayerNotFound) {
		t.Fatalf("unknown player forget error = %v, want ErrPlayerNotFound", err)
	}
	if err := e.ForgetDecision("player-1", "item-1"); err != nil {
		t.Fatalf("ForgetDecision failed: %v", err)
	}
	if _, ok := e.DecisionFor("player-1", "item-1"); ok {
		t.Fatal("forgotten decision is still queryable")
	}
	if err := e.ForgetDecision("player-1", "item-1"); !errors.Is(err, impl.ErrDecisionNotFound) {
		t.Fatalf("second forget error = %v, want ErrDecisionNotFound", err)
	}
}

func TestStatsCountRulesAndVerdicts(t *testing.T) {
	e := newLootFilterEvaluator(5, 3)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-2", Category: "armor", Verdict: impl.VerdictKeep})
	mustRegisterFilterRule(t, e, "player-2", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictKeep})
	mustEnableFilter(t, e, "player-1")
	mustEnableFilter(t, e, "player-2")
	mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	mustEvaluateFilter(t, e, "player-2", impl.LootItem{ItemID: "item-2", Category: "weapon"})
	mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-3", Category: "armor"})
	stats := e.Stats()
	if stats.Players != 2 || stats.Rules != 3 || stats.Exceptions != 0 {
		t.Fatalf("registry stats = %+v, want two players and three rules", stats)
	}
	if stats.Evaluations != 3 || stats.Keeps != 2 || stats.Drops != 1 {
		t.Fatalf("evaluation stats = %+v, want three evaluations with two keeps and one drop", stats)
	}
}

func TestPlayerRulesetsAreIndependent(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustRegisterFilterRule(t, e, "player-2", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictKeep})
	mustEnableFilter(t, e, "player-1")
	item := impl.LootItem{ItemID: "item-1", Category: "weapon"}
	first := mustEvaluateFilter(t, e, "player-1", item)
	if first.Verdict != impl.VerdictDrop {
		t.Fatalf("player-1 decision = %+v, want drop", first)
	}
	if _, err := e.Evaluate("player-2", item); !errors.Is(err, impl.ErrRulesetDisabled) {
		t.Fatalf("disabled player-2 error = %v, want ErrRulesetDisabled", err)
	}
	mustEnableFilter(t, e, "player-2")
	second := mustEvaluateFilter(t, e, "player-2", item)
	if second.Verdict != impl.VerdictKeep {
		t.Fatalf("player-2 decision = %+v, want keep", second)
	}
}

func TestSnapshotRestoreKeepsRulesAndDecisions(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop, Exceptions: []string{"shield"}})
	mustEnableFilter(t, e, "player-1")
	mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-2", Category: "shield"})
	before := e.Stats()
	data, err := e.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot failed: %v", err)
	}
	restored := impl.NewLootFilterEvaluator(impl.FilterConfig{DefaultVerdict: impl.VerdictKeep})
	if err := restored.Restore(data); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if restored.Config() != e.Config() {
		t.Fatalf("restored config = %+v, want %+v", restored.Config(), e.Config())
	}
	if after := restored.Stats(); after != before {
		t.Fatalf("restored stats = %+v, want %+v", after, before)
	}
	state, ok := restored.State("player-1")
	if !ok || state != impl.RulesetEnabled {
		t.Fatalf("restored state = %q/%v, want enabled", state, ok)
	}
	stored, ok := restored.DecisionFor("player-1", "item-1")
	if !ok || stored.Verdict != impl.VerdictDrop || stored.RuleID != "rule-1" {
		t.Fatalf("restored decision = %+v/%v, want the drop from rule-1", stored, ok)
	}
	decision := mustEvaluateFilter(t, restored, "player-1", impl.LootItem{ItemID: "item-3", Category: "shield"})
	if decision.Verdict != impl.VerdictKeep || decision.RuleID != "rule-1" {
		t.Fatalf("evaluation after restore = %+v, want the exception keep", decision)
	}
}

func TestRestoreRejectsMalformedSnapshot(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	if err := e.Restore([]byte("not-a-snapshot")); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("malformed restore error = %v, want ErrBadSnapshot", err)
	}
	if err := e.Restore(nil); !errors.Is(err, impl.ErrBadSnapshot) {
		t.Fatalf("nil restore error = %v, want ErrBadSnapshot", err)
	}
	state, ok := e.State("player-1")
	if !ok || state != impl.RulesetEnabled {
		t.Fatalf("state after rejected restore = %q/%v, want enabled", state, ok)
	}
	decision := mustEvaluateFilter(t, e, "player-1", impl.LootItem{ItemID: "item-1", Category: "weapon"})
	if decision.Verdict != impl.VerdictDrop {
		t.Fatalf("decision after rejected restore = %+v, want drop", decision)
	}
}

func TestEvaluateRejectsEmptyItemID(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	if _, err := e.Evaluate("player-1", impl.LootItem{ItemID: " ", Category: "weapon"}); !errors.Is(err, impl.ErrInvalidRequest) {
		t.Fatalf("blank item error = %v, want ErrInvalidRequest", err)
	}
	if stats := e.Stats(); stats.Evaluations != 0 {
		t.Fatalf("evaluations after rejected item = %d, want 0", stats.Evaluations)
	}
}

func TestConcurrentEvaluateIsStable(t *testing.T) {
	e := newLootFilterEvaluator(4, 2)
	mustRegisterFilterRule(t, e, "player-1", impl.FilterRule{RuleID: "rule-1", Category: "weapon", Verdict: impl.VerdictDrop})
	mustEnableFilter(t, e, "player-1")
	const workers = 32
	var wg sync.WaitGroup
	decisions := make(chan impl.FilterDecision, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			decision, err := e.Evaluate("player-1", impl.LootItem{ItemID: "shared", Category: "weapon"})
			if err != nil {
				errs <- err
				return
			}
			decisions <- decision
		}()
	}
	wg.Wait()
	close(decisions)
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent evaluate error = %v, want nil", err)
	}
	count := 0
	for decision := range decisions {
		count++
		if decision.Verdict != impl.VerdictDrop || decision.RuleID != "rule-1" || decision.MatchedRules != 1 {
			t.Fatalf("concurrent decision = %+v, want drop from rule-1", decision)
		}
	}
	if count != workers {
		t.Fatalf("decisions = %d, want %d", count, workers)
	}
	stats := e.Stats()
	if stats.Evaluations != workers || stats.Drops != workers {
		t.Fatalf("stats after concurrent evaluate = %+v, want %d drop evaluations", stats, workers)
	}
}
