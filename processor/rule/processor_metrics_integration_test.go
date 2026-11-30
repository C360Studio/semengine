//go:build integration

package rule

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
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

// packOf is a configuration of pack packID holding two disabled rules, the
// second publishing to a subject no port declares.
func packOf(t *testing.T, packID string) string {
	t.Helper()
	declareTestPredicates()
	raw, err := json.Marshal(map[string]any{"pack_id": packID, "inline_rules": []any{
		rawRule(t, entityRule("first", false)),
		rawRule(t, ruleWithAction("announce", `{"type": "publish", "subject": "rule.metrics.announced"}`)),
	}})
	require.NoError(t, err)
	return string(raw)
}

// publishOnce runs p's announce rule's publish action through the executor
// Start built.
func publishOnce(t *testing.T, p *Processor) {
	t.Helper()
	r := p.rules[1]
	require.Equal(t, "announce", r.def.ID)
	require.NoError(t, p.executor.run(t.Context(), r.def.ID, r.onEnter[0], &ExecutionContext{EntityID: droneID(t)}))
}

// Requirement: rule-processor/"Metrics are on the injected registry, per
// pack", scenario "Two packs, one registry". Both packs build and start on one
// registry. Each has its own active-rules series from Start until its Stop,
// valued at its enabled rules (none: no enabled rule is accepted yet). The
// publish counter has one series. Both executors hold the one pair of firing
// counters the registry holds under the executor's keys, which a second
// registration under those keys is handed back.
func TestMetricsTwoPacksOneRegistry(t *testing.T) {
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	metrics := metric.NewMetricsRegistry()
	a := onServerWithMetrics(t, client, metrics, Register, packOf(t, "pack-a"))
	b := onServerWithMetrics(t, client, metrics, Register, packOf(t, "pack-b"))
	assert.Empty(t, gathered(t, metrics, activeRulesFamily, "pack_id"), "no series before Start")

	require.NoError(t, a.Start(t.Context()))
	require.NoError(t, b.Start(t.Context()))
	assert.Equal(t, map[string]float64{"pack-a": 0, "pack-b": 0}, gathered(t, metrics, activeRulesFamily, "pack_id"))
	assert.Equal(t, map[string]float64{"action_publish": 0}, gathered(t, metrics, eventsPublishedFamily, "event_type"))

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

	publishOnce(t, a)
	publishOnce(t, b)
	assert.Equal(t, map[string]float64{"action_publish": 2}, gathered(t, metrics, eventsPublishedFamily, "event_type"))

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
	assert.Equal(t, map[string]float64{"action_publish": 1}, gathered(t, metrics, eventsPublishedFamily, "event_type"))
	assert.Equal(t, map[string]float64{"pack-b": 0}, gathered(t, metrics, activeRulesFamily, "pack_id"))
}

// Requirement: rule-processor/"Status reports the loaded rules", scenario
// "Status across the lifecycle". The status the component manager's debug
// route reads (component.DebugStatusProvider, encoded as JSON) reports two
// rules loaded and none enabled before Start, after Start and after Stop.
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
	require.NoError(t, p.Stop(t.Context()))
	assert.JSONEq(t, want, status(), "after Stop")
}
