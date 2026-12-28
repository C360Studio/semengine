//go:build integration

package smoke

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/readiness"
)

// The rules a stack with a rule pack runs: each drone in alert mode gets one statement from the rule.
const (
	rulePack      = "smoke-rules"
	modePredicate = "fleet.status.mode"
	flagPredicate = "fleet.status.flag"
	alertMode     = "alert"
	flagRaised    = "raised"
	// ruleDrones is how many drones each test needs the rule to fire for.
	ruleDrones = 20
)

// flagRule is the pack's one rule, writing the graph on entry with the action type actionType.
func flagRule(actionType string) string {
	return fmt.Sprintf(`[{"id": "flag", "type": "expression", "enabled": true,
	  "entity": {"pattern": "c360.*.fleet.ops.drone.*"},
	  "conditions": [{"field": %q, "operator": "eq", "value": %q}],
	  "on_enter": [{"type": %q, "predicate": %q, "object": %q}]}]`,
		modePredicate, alertMode, actionType, flagPredicate, flagRaised)
}

// withRulePack is c with the rule pack among the keys its readiness waits cover.
func withRulePack(c composition) composition {
	c.indexKeys = append(slices.Clone(c.indexKeys), readiness.RuleKey(rulePack))
	return c
}

// alertDrones are the drones the rule matches.
func (f fixture) alertDrones() []entityInput {
	drones := make([]entityInput, 0, ruleDrones)
	for i := range ruleDrones {
		drones = append(drones, entityInput{id: f.id(fmt.Sprintf("drone.%03d", i)),
			statements: []statement{{modePredicate, alertMode}}})
	}
	return drones
}

// requireFlagged waits until the pack has dealt with every drone's update, then fails naming each
// drone that does not hold the rule's statement. An update is dealt with only after its actions
// ran, so a statement absent then was lost.
func requireFlagged(t *testing.T, o observer, s stack, drones []entityInput) {
	t.Helper()
	o.awaitBootstrapped(t, s, readiness.RuleKey(rulePack), o.awaitIndexed(t, s))
	kv, err := o.js.KeyValue(t.Context(), graph.BucketEntityStates)
	if err != nil {
		t.Fatalf("open %s: %v", graph.BucketEntityStates, err)
	}
	var missing []string
	for _, drone := range drones {
		entry, err := kv.Get(t.Context(), drone.id)
		if err != nil {
			t.Fatalf("get %s: %v", drone.id, err)
		}
		var entity graph.EntityState
		if err := json.Unmarshal(entry.Value(), &entity); err != nil {
			t.Fatalf("decode %s: %v", drone.id, err)
		}
		if triple := entity.GetTriple(flagPredicate); triple == nil || triple.Object != flagRaised {
			missing = append(missing, drone.id)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d of %d matching drones never got the rule's %s: %v", len(missing), len(drones), flagPredicate, missing)
	}
}

// TestSmoke_RuleWritesForInputsWaitingAtStart: entities published while the stack was down match a
// graph-writing rule as soon as graph-ingest applies them at the next start. Each gets the rule's
// statement.
func TestSmoke_RuleWritesForInputsWaitingAtStart(t *testing.T) {
	url := shared.Reset(t)
	o := newObserver(t, url)
	rules := envRules + "=" + flagRule("update_triple")
	first := startStackOn(t, o, url, withRulePack(tierZeroStack), pickPorts(t), 0, rules)
	f := fixture{platform: first.platform}
	stopStack(t, first)

	drones := f.alertDrones()
	last := o.publishBatch(t, drones)
	second := restartStack(t, o, url, first, rules)
	o.awaitAcknowledged(t, second, last)
	requireFlagged(t, o, second, drones)
	stopStack(t, second)
}

// TestSmoke_NewRuleWritesForStoredEntities: a graph-writing rule added to the configuration of a
// deployment that already stores matching entities fires for each of them at the next start. Each
// gets the rule's statement.
func TestSmoke_NewRuleWritesForStoredEntities(t *testing.T) {
	url := shared.Reset(t)
	o := newObserver(t, url)
	first := startStack(t, o, url)
	drones := fixture{platform: first.platform}.alertDrones()
	o.awaitAcknowledged(t, first, o.publishBatch(t, drones))
	o.awaitIndexed(t, first)
	stopStack(t, first)

	first.composition = withRulePack(first.composition)
	first.configPatch++ // a raised version is how an operator's edited file reaches the deployment
	second := restartStack(t, o, url, first, envRules+"="+flagRule("add_triple"))
	requireFlagged(t, o, second, drones)
	stopStack(t, second)
}
