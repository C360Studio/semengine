//go:build integration

package rule

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/metric"
)

// labels is each recorded run's label, in order, for key, or every key when
// key is empty.
func labels(runs []actionRun, key string) []string {
	var got []string
	for _, run := range runs {
		if key == "" || run.key == key {
			got = append(got, run.label)
		}
	}
	return got
}

// Requirement: rule-processor/"Rules is a copy, and apply follows the
// lifecycle", scenario "An apply before Start". A set adding message rule
// added is applied before Start; Rules returns it, and the first message runs
// both rules' actions.
func TestApplyBeforeStart(t *testing.T) {
	rig := newRig(t)
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	p := rig.build(t, testPackID, ports, nil, scriptRule("boot", "boot", ""))
	require.NoError(t, p.ApplyRules(decoded(t, scriptRule("boot", "boot", ""), scriptRule("added", "added", ""))))
	assert.Equal(t, []string{"boot", "added"}, liveIDs(p))
	require.NoError(t, p.Start(t.Context()))

	seq := rig.publish(t, "rule.input.a", wireMessage(t, levelFor(drone("e1"), 5)))
	rig.awaitAcked(t, "in", seq)
	assert.Equal(t, []string{"boot", "added"}, labels(rig.script.recorded(), ""))
}

// Requirement: rule-processor/"Rules is a copy, and apply follows the
// lifecycle", scenario "An apply after Stop". Once Stop has returned, an apply
// is refused and the live set is unchanged, whether the processor ran or was
// stopped before Start.
func TestApplyAfterStopRefused(t *testing.T) {
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	t.Run("after it ran", func(t *testing.T) {
		rig := newStreamRig(t, ports, nil, scriptRule("a", "a", ""))
		require.NoError(t, rig.p.Stop(t.Context()))
		err := rig.p.ApplyRules(decoded(t, scriptRule("b", "b", "")))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stopped")
		assert.Equal(t, []string{"a"}, liveIDs(rig.p))
	})
	t.Run("before Start", func(t *testing.T) {
		rig := newRig(t)
		p := rig.build(t, testPackID, ports, nil, scriptRule("a", "a", ""))
		require.NoError(t, p.Stop(t.Context()))
		err := p.ApplyRules(decoded(t, scriptRule("b", "b", "")))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "stopped")
		assert.Equal(t, []string{"a"}, liveIDs(p))
	})
}

// Requirement: rule-processor/"Work in flight keeps its rule set", scenario
// "An apply during an evaluation". Rule a's action is held for the first
// message while a set changing a's condition and action is applied; the held
// message finishes under the old a, running only its action, and the next
// message is evaluated under the new a.
func TestApplyDuringEvaluation(t *testing.T) {
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	rig := newStreamRig(t, ports, nil, scriptRule("a", "old", ""))
	h := newHold(t)
	rig.script.on("old", h.do)

	first := rig.publish(t, "rule.input.a", wireMessage(t, levelFor(drone("e1"), 5)))
	<-h.entered
	changed := `{"id": "a", "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 4}],
	  "on_enter": ` + script("new") + `}`
	require.NoError(t, rig.p.ApplyRules(decoded(t, changed)), "an apply does not wait for work in flight")
	second := rig.publish(t, "rule.input.a", wireMessage(t, levelFor(drone("e2"), 5)))
	h.free()
	rig.awaitAcked(t, "in", max(first, second))

	runs := rig.script.recorded()
	assert.Equal(t, []string{"old"}, labels(runs, drone("e1")), "the held message ran the old a only")
	assert.Equal(t, []string{"new"}, labels(runs, drone("e2")), "the next message ran the new a")
}

// cooldownEntityRule is an enabled entity rule on drones with a one-hour
// cooldown, matching while test.status.level is 2 or more, its on_enter
// running script(label).
func cooldownEntityRule(id, label string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "entity": {"pattern": %q}, "cooldown": "1h",
	  "conditions": [{"field": %q, "operator": "gte", "value": 2}], "on_enter": %s}`,
		id, testEntityPattern, conditionPredicate, script(label))
}

// Requirement: rule-processor/"Saved records outlive a reload", scenario
// "Remove and re-add". Entity rule r enters and fires for drone a, then
// exits; r is removed and added again, which writes nothing to RULE_STATE;
// when a enters again, r's cooldown from the first firing still holds it.
func TestReloadKeepsRecords(t *testing.T) {
	rig := newEntityRig(t)
	p := rig.start(t, cooldownEntityRule("r", "enter"))
	rig.awaitIndexed(t, rig.put(t, drone("a"), 3))
	rig.awaitIndexed(t, rig.put(t, drone("a"), 0))
	require.Equal(t, []string{"enter"}, labels(rig.script.recorded(), drone("a")))
	records := rig.records(t)
	written := streamInfo(t, rig.client, "KV_"+graph.BucketRuleState).State.LastSeq

	require.NoError(t, p.ApplyRules(nil))
	require.NoError(t, p.ApplyRules(decoded(t, cooldownEntityRule("r", "enter"))))
	assert.Equal(t, written, streamInfo(t, rig.client, "KV_"+graph.BucketRuleState).State.LastSeq,
		"an apply writes no record")
	assert.Equal(t, records, rig.records(t), "an apply deletes no record")

	rig.awaitIndexed(t, rig.put(t, drone("a"), 3))
	assert.Equal(t, []string{"enter"}, labels(rig.script.recorded(), drone("a")),
		"the re-added rule's cooldown from the first firing holds the second entry")
}

// Requirement: rule-processor/"Work in flight keeps its rule set": a rule
// added is evaluated from the next delivery on, with no replay of entities
// that did not change. r1 fires for drone a; a set adding r2 is applied; r2
// runs for drone b, written after, and not for a.
func TestHotAddedEntityRule(t *testing.T) {
	rig := newEntityRig(t)
	r1 := entityLevelRule("r1", testEntityPattern, map[string]string{"on_enter": "r1"})
	p := rig.start(t, r1)
	rig.awaitIndexed(t, rig.put(t, drone("a"), 3))

	r2 := entityLevelRule("r2", testEntityPattern, map[string]string{"on_enter": "r2"})
	require.NoError(t, p.ApplyRules(decoded(t, r1, r2)))
	rig.awaitIndexed(t, rig.put(t, drone("b"), 3))

	runs := rig.script.recorded()
	assert.Equal(t, []string{"r1"}, labels(runs, drone("a")), "no replay of an entity that did not change")
	got := labels(runs, drone("b"))
	slices.Sort(got)
	assert.Equal(t, []string{"r1", "r2"}, got)
}

// Requirements: rule-processor/"Metrics are on the injected registry, per
// pack", scenario "Reloads are counted", and "Status reports the loaded
// rules", scenario "Status after an apply". A running processor is given a
// set of three rules, one enabled, which it accepts, then a set it refuses:
// its reloads counter reads one applied and one refused, its active rules
// and status the accepted set.
func TestReloadMetrics(t *testing.T) {
	rig := newRig(t)
	rig.metrics = metric.NewMetricsRegistry()
	ports := []map[string]any{streamPort("in", "rule.input.a", nil)}
	p := rig.build(t, testPackID, ports, nil, scriptRule("a", "a", ""), scriptRule("b", "b", ""))
	require.NoError(t, p.Start(t.Context()))
	series := func(family string, labels map[string]string) float64 {
		v, ok := registrySeries(t, rig.metrics, family, labels)
		require.True(t, ok, "%s %v exists", family, labels)
		return v
	}
	require.Equal(t, 2.0, series("semengine_rule_active_rules", map[string]string{"pack_id": testPackID}))

	require.NoError(t, p.ApplyRules(decoded(t, scriptRule("a", "a", ""), messageRule("b", false), messageRule("c", false))))
	require.Error(t, p.ApplyRules(decoded(t, unknownActionRule("bad", true))))

	reloadsFamily := "semengine_rule_reloads_total"
	assert.Equal(t, 1.0, series(reloadsFamily, map[string]string{"pack_id": testPackID, "outcome": "applied"}))
	assert.Equal(t, 1.0, series(reloadsFamily, map[string]string{"pack_id": testPackID, "outcome": "refused"}))
	assert.Equal(t, 1.0, series("semengine_rule_active_rules", map[string]string{"pack_id": testPackID}))
	assert.Equal(t, debugStatus{RulesLoaded: 3, RulesEnabled: 1}, p.DebugStatus())
}
