//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
)

const (
	activeRulesFamily     = "semengine_rule_active_rules"
	eventsPublishedFamily = "semengine_rule_events_published_total"
)

// gathered is each series of family on metrics by the value of its label
// label: a gauge's or a counter's value. A family with no series is empty.
func gathered(t *testing.T, metrics *metric.MetricsRegistry, family, label string) map[string]float64 {
	t.Helper()
	families, err := metrics.PrometheusRegistry().Gather()
	require.NoError(t, err)
	series := map[string]float64{}
	for _, f := range families {
		if f.GetName() != family {
			continue
		}
		for _, m := range f.GetMetric() {
			value := m.GetGauge().GetValue() + m.GetCounter().GetValue()
			for _, l := range m.GetLabel() {
				if l.GetName() == label {
					series[l.GetValue()] = value
				}
			}
		}
	}
	return series
}

// seriesOf is each series of the counter family on metrics by its whole label
// set, written name=value in name order and joined by commas.
func seriesOf(t *testing.T, metrics *metric.MetricsRegistry, family string) map[string]float64 {
	t.Helper()
	families, err := metrics.PrometheusRegistry().Gather()
	require.NoError(t, err)
	series := map[string]float64{}
	for _, f := range families {
		if f.GetName() != family {
			continue
		}
		for _, m := range f.GetMetric() {
			labels := make([]string, 0, len(m.GetLabel()))
			for _, l := range m.GetLabel() {
				labels = append(labels, l.GetName()+"="+l.GetValue())
			}
			slices.Sort(labels)
			series[strings.Join(labels, ",")] = m.GetCounter().GetValue()
		}
	}
	return series
}

// packOf is a configuration of pack packID holding three disabled rules: the
// second publishes to a subject no port declares, and the third, x, publishes
// there at most once and has an action whose guard cannot be evaluated.
func packOf(t *testing.T, packID string) string {
	t.Helper()
	declareTestPredicates()
	raw, err := json.Marshal(map[string]any{"pack_id": packID, "inline_rules": []any{
		rawRule(t, entityRule("first", false)),
		rawRule(t, ruleWithAction("announce", `{"type": "publish", "subject": "rule.metrics.announced"}`)),
		rawRule(t, `{"id": "x", "type": "expression", "enabled": false,
		  "conditions": [{"field": "$message.name", "operator": "eq", "value": "text"}],
		  "on_enter": [{"type": "publish", "subject": "rule.metrics.announced", "max_iterations": 1},
		    {"type": "update_kv", "bucket": "unused", "key": "unused", "payload": {},
		     "when": [{"field": "$message.name", "operator": "length_eq", "value": "abc"}]}]}`),
	}})
	require.NoError(t, err)
	return string(raw)
}

// publishOnce runs p's announce rule's publish action through the executor
// Start built.
func publishOnce(t *testing.T, p *Processor) {
	t.Helper()
	r := p.set.Load().rules[1]
	require.Equal(t, "announce", r.def.ID)
	require.NoError(t, p.executor.run(t.Context(), r.def.ID, r.onEnter[0], &ExecutionContext{EntityID: droneID(t)}))
}

// enterX fires p's rule x as n entries of one key, through the executor Start
// built: the first publishes, each later one is skipped at the cap, and the
// guard fails at every one.
func enterX(t *testing.T, p *Processor, n int) {
	t.Helper()
	r := p.set.Load().rules[2]
	require.Equal(t, "x", r.def.ID)
	var st FireState
	for i := range n {
		publish := actionSkippedCap
		if i == 0 {
			publish = actionRan
		}
		got := p.executor.fire(t.Context(), r, fireEntry, &st, &ExecutionContext{MessageData: map[string]any{"name": "text"}}, fireAt)
		require.Equal(t, []actionStatus{publish, actionGuardFailed}, statuses(got))
	}
}

// Requirement: rule-processor/"Metrics are on the injected registry, per
// pack", scenarios "Two packs, one registry" and "Two packs with the same rule
// ID". Both packs build and start on one
// registry. Each has its own active-rules series from Start until its Stop,
// valued at its enabled rules (none: no enabled rule is accepted yet). The
// publish counter has both its series for each pack from construction. Both
// executors hold the one pair of firing
// counters the registry holds under the executor's keys, which a second
// registration under those keys is handed back. Each pack then does a
// different amount of work with its own rule x, and every series of the three
// counters holds one pack's count.
func TestMetricsTwoPacksOneRegistry(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	metrics := metric.NewMetricsRegistry()
	a := onServerWithMetrics(t, client, metrics, Register, packOf(t, "pack-a"))
	b := onServerWithMetrics(t, client, metrics, Register, packOf(t, "pack-b"))
	assert.Empty(t, gathered(t, metrics, activeRulesFamily, "pack_id"), "no series before Start")
	assert.Equal(t, map[string]float64{
		"event_type=action_publish,pack_id=pack-a": 0, "event_type=rule_event,pack_id=pack-a": 0,
		"event_type=action_publish,pack_id=pack-b": 0, "event_type=rule_event,pack_id=pack-b": 0,
	}, seriesOf(t, metrics, eventsPublishedFamily))

	require.NoError(t, a.Start(t.Context()))
	require.NoError(t, b.Start(t.Context()))
	assert.Equal(t, map[string]float64{"pack-a": 0, "pack-b": 0}, gathered(t, metrics, activeRulesFamily, "pack_id"))

	held, err := newFireMetrics(metrics)
	require.NoError(t, err)
	for name, pair := range map[string][2]*prometheus.CounterVec{
		"action_capped_total":   {a.executor.metrics.capped, b.executor.metrics.capped},
		"action_failures_total": {a.executor.metrics.failures, b.executor.metrics.failures},
	} {
		want := map[string]*prometheus.CounterVec{"action_capped_total": held.capped, "action_failures_total": held.failures}[name]
		assert.Same(t, want, pair[0], "pack-a's executor holds the registered %s", name)
		assert.Same(t, want, pair[1], "pack-b's executor holds the registered %s", name)
	}

	enterX(t, a, 2)
	enterX(t, b, 3)
	publishOnce(t, b)
	assert.Equal(t, map[string]float64{
		"event_type=action_publish,pack_id=pack-a": 1, "event_type=rule_event,pack_id=pack-a": 0,
		"event_type=action_publish,pack_id=pack-b": 2, "event_type=rule_event,pack_id=pack-b": 0,
	}, seriesOf(t, metrics, eventsPublishedFamily))
	assert.Equal(t, map[string]float64{
		"action_type=publish,pack_id=pack-a,rule_id=x": 1,
		"action_type=publish,pack_id=pack-b,rule_id=x": 2,
	}, seriesOf(t, metrics, cappedTotal))
	assert.Equal(t, map[string]float64{
		"action_type=update_kv,class=fatal,pack_id=pack-a": 2,
		"action_type=update_kv,class=fatal,pack_id=pack-b": 3,
	}, seriesOf(t, metrics, failuresTotal))

	require.NoError(t, a.Stop(t.Context()))
	assert.Equal(t, map[string]float64{"pack-b": 0}, gathered(t, metrics, activeRulesFamily, "pack_id"))
	require.NoError(t, b.Stop(t.Context()))
	assert.Empty(t, gathered(t, metrics, activeRulesFamily, "pack_id"))
}

// Requirement: rule-processor/"Metrics are on the injected registry, per
// pack": none without one. A processor built with no registry and one built
// with a registry both start and publish; Prometheus' process-global registry
// gathers none of the rule processor's series, and the registry counts only
// its own processor's message.
func TestNoGlobalRegistration(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	metrics := metric.NewMetricsRegistry()
	without := onServer(t, client, Register, packOf(t, "pack-a"))
	with := onServerWithMetrics(t, client, metrics, Register, packOf(t, "pack-b"))
	require.NoError(t, without.Start(t.Context()))
	require.NoError(t, with.Start(t.Context()))
	publishOnce(t, without)
	publishOnce(t, with)

	families, err := prometheus.DefaultGatherer.Gather()
	require.NoError(t, err)
	for _, f := range families {
		assert.False(t, strings.HasPrefix(f.GetName(), "semengine_rule_"),
			"Prometheus' global registry gathers %s", f.GetName())
	}
	assert.Equal(t, map[string]float64{"action_publish": 1, "rule_event": 0}, gathered(t, metrics, eventsPublishedFamily, "event_type"))
	assert.Equal(t, map[string]float64{"pack-b": 0}, gathered(t, metrics, activeRulesFamily, "pack_id"))
}

// Requirement: rule-processor/"Status reports the loaded rules", scenario
// "Status across the lifecycle". The status the component manager's debug
// route reads (component.DebugStatusProvider, encoded as JSON) reports two
// rules loaded and none enabled before Start, after Start, after an apply of
// the same set and after Stop.
func TestDebugStatus(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	p := onServer(t, client, Register, disabledPack(t))
	var built component.Discoverable = p
	provider, ok := built.(component.DebugStatusProvider)
	require.True(t, ok, "the rule processor reports a debug status")
	status := func() string {
		raw, err := json.Marshal(provider.DebugStatus())
		require.NoError(t, err)
		return string(raw)
	}
	const want = `{"rules_loaded": 2, "rules_enabled": 0}`

	assert.JSONEq(t, want, status(), "before Start")
	require.NoError(t, p.Start(t.Context()))
	assert.JSONEq(t, want, status(), "after Start")
	require.NoError(t, p.ApplyRules(p.Rules()))
	assert.JSONEq(t, want, status(), "after an apply of the same set")
	require.NoError(t, p.Stop(t.Context()))
	assert.JSONEq(t, want, status(), "after Stop")
}

// Requirement: rule-processor/"The message path is counted". A keyed message
// on the jetstream input in matches one of two rules, whose on_enter
// publishes: on the component's registry the messages counter for in, keyed,
// the firings counter for that rule and the publish count each rise by one,
// and the rule that did not match counts no firing. The component's data
// flow counts each message the processor reads, with its bytes: the keyed
// one, a core message on the nats input, unkeyed, and a message that does
// not decode, which also counts one error and nothing on the messages
// counter.
func TestMessageMetrics(t *testing.T) {
	rig := newRig(t)
	rig.metrics = metric.NewMetricsRegistry()
	raised := `{"id": "raised", "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": [{"type": "publish", "subject": "rule.alerts.raised"}]}`
	quiet := `{"id": "quiet", "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 100}],
	  "on_enter": [{"type": "publish", "subject": "rule.alerts.quiet"}]}`
	rig.p = rig.build(t, testPackID, []map[string]any{
		streamPort("in", "rule.input.events", nil), natsInput("core", "rule.core.events"),
	}, nil, raised, quiet)
	require.NoError(t, rig.p.Start(t.Context()))
	family := func(name, label string) map[string]float64 { return gathered(t, rig.metrics, name, label) }

	keyed := wireMessage(t, levelFor(droneID(t), 5))
	rig.awaitAcked(t, "in", rig.publish(t, "rule.input.events", keyed))
	// The acknowledgement follows the message's evaluation and its counts.
	assert.Equal(t, map[string]float64{"in": 1}, family("semengine_rule_messages_total", "port"))
	assert.Equal(t, map[string]float64{"true": 1}, family("semengine_rule_messages_total", "keyed"))
	assert.Equal(t, map[string]float64{"raised": 1}, family("semengine_rule_firings_total", "rule_id"))
	assert.Equal(t, map[string]float64{"action_publish": 1, "rule_event": 0}, family(eventsPublishedFamily, "event_type"))
	flow := rig.p.DataFlow()
	assert.Equal(t, int64(1), flow.Messages)
	assert.Equal(t, int64(len(keyed)), flow.Bytes)

	unkeyed := wireMessage(t, message.NewGenericJSON(map[string]any{"level": 1}))
	require.NoError(t, rig.client.Publish(t.Context(), "rule.core.events", unkeyed))
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) {
		return messagesRead(rig.p, "core", false), nil
	}, func(n float64) bool { return n >= 1 })
	require.NoError(t, err)
	// The input is counted before the message is read, and the read before
	// the messages counter.
	flow = rig.p.DataFlow()
	assert.Equal(t, int64(2), flow.Messages)
	assert.Equal(t, int64(len(keyed)+len(unkeyed)), flow.Bytes)

	garbage := []byte("not a message")
	advisories := rig.terminations(t, "in")
	seq := rig.publish(t, "rule.input.events", garbage)
	awaitFailures(t, rig.p, reasonDecode, 1)
	assert.Equal(t, seq, (<-advisories).StreamSeq, "the message that does not decode is terminated")
	flow = rig.p.DataFlow()
	assert.Equal(t, int64(3), flow.Messages)
	assert.Equal(t, int64(len(keyed)+len(unkeyed)+len(garbage)), flow.Bytes)
	assert.Equal(t, 1, rig.p.Health().ErrorCount)
	assert.Equal(t, map[string]float64{"true": 1, "false": 1}, family("semengine_rule_messages_total", "keyed"))
	assert.Equal(t, map[string]float64{"raised": 1}, family("semengine_rule_firings_total", "rule_id"))
}
