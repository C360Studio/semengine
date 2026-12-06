//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/lifecycletest"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
)

// tickType is a product action type that records each run: its label, the
// key it ran for and the $schedule.last_fired_at its context fills, then
// does what the test scripted for its label, if anything.
const tickType = "test_tick"

// tickRun is one run of a tickType action.
type tickRun struct {
	label     string
	key       string
	lastFired string
}

// tickAction is the tickType handler. Each run is sent on runs, whose buffer
// outlasts any test here. Safe for concurrent use.
type tickAction struct {
	runs chan tickRun
	mu   sync.Mutex
	do   map[string]func(context.Context) error
}

func newTickAction() *tickAction { return &tickAction{runs: make(chan tickRun, 256)} }

func (a *tickAction) Check(Action) error { return nil }

func (a *tickAction) Run(ctx context.Context, act Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label string `json:"label"`
	}
	if err := json.Unmarshal(act.Body, &body); err != nil {
		return err
	}
	a.runs <- tickRun{label: body.Label, key: ec.EntityID, lastFired: ec.SubstituteVariables(ctx, "$schedule.last_fired_at")}
	a.mu.Lock()
	do := a.do[body.Label]
	a.mu.Unlock()
	if do != nil {
		return do(ctx)
	}
	return nil
}

// on scripts what a run labelled label does after it is recorded.
func (a *tickAction) on(label string, do func(context.Context) error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.do == nil {
		a.do = map[string]func(context.Context) error{}
	}
	a.do[label] = do
}

// ran returns the runs recorded and not yet received, without waiting.
func (a *tickAction) ran() []tickRun {
	var out []tickRun
	for {
		select {
		case run := <-a.runs:
			out = append(out, run)
		default:
			return out
		}
	}
}

// cronRule is an enabled cron rule id on schedule with the given cooldown
// ("" for none), running one tickType action labelled label.
func cronRule(id, schedule, cooldown, label string) string {
	cool := ""
	if cooldown != "" {
		cool = fmt.Sprintf(`"cooldown": %q, `, cooldown)
	}
	return fmt.Sprintf(`{"id": %q, "type": "cron", "schedule": %q, %s"actions": [{"type": %q, "label": %q}]}`,
		id, schedule, cool, tickType, label)
}

// cronRig is the package's shared server, reset, with a metrics registry and
// the tickType and scriptType actions, on which each test builds the
// processors it starts.
type cronRig struct {
	*streamRig
	tick *tickAction
}

func newCronRig(t *testing.T) *cronRig {
	t.Helper()
	rig := newRig(t)
	rig.metrics = metric.NewMetricsRegistry()
	return &cronRig{streamRig: rig, tick: newTickAction()}
}

// build builds, unstarted, a processor of pack testPackID with the given
// input ports and inline rules.
func (r *cronRig) build(t *testing.T, ports []map[string]any, rules ...string) *Processor {
	t.Helper()
	register := func(registry *component.Registry) error {
		return RegisterWith(registry, Extensions{Handlers: map[string]ActionHandler{tickType: r.tick, scriptType: r.script}})
	}
	return onServerWithMetrics(t, r.client, r.metrics, register, r.packConfig(t, testPackID, ports, nil, rules...))
}

// bucket is RULE_STATE.
func (r *cronRig) bucket(t *testing.T) jetstream.KeyValue {
	t.Helper()
	bucket, err := r.js.KeyValue(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	return bucket
}

// record reads rule's cron record and the revision it is stored at.
func (r *cronRig) record(t *testing.T, rule string) (MatchState, uint64) {
	t.Helper()
	entry, err := r.bucket(t).Get(t.Context(), testPackID+"."+rule+".schedule")
	require.NoError(t, err)
	var state MatchState
	require.NoError(t, json.Unmarshal(entry.Value(), &state))
	return state, entry.Revision()
}

// rewrite stores state as rule's cron record at revision, standing in for
// time that passed while no processor ran.
func (r *cronRig) rewrite(t *testing.T, rule string, state MatchState, revision uint64) {
	t.Helper()
	data, err := json.Marshal(state)
	require.NoError(t, err)
	_, err = r.bucket(t).Update(t.Context(), testPackID+"."+rule+".schedule", data, revision)
	require.NoError(t, err)
}

// series is family's value on the rig's registry for the series with
// exactly labels, and whether it exists.
func (r *cronRig) series(t *testing.T, family string, labels map[string]string) (float64, bool) {
	t.Helper()
	return registrySeries(t, r.metrics, family, labels)
}

// registrySeries is family's value on metrics for the series with exactly
// labels, and whether it exists.
func registrySeries(t *testing.T, metrics *metric.MetricsRegistry, family string, labels map[string]string) (float64, bool) {
	t.Helper()
	families, err := metrics.PrometheusRegistry().Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != family {
			continue
		}
	series:
		for _, m := range f.GetMetric() {
			if len(m.GetLabel()) != len(labels) {
				continue
			}
			for _, l := range m.GetLabel() {
				if labels[l.GetName()] != l.GetValue() {
					continue series
				}
			}
			return m.GetGauge().GetValue() + m.GetCounter().GetValue(), true
		}
	}
	return 0, false
}

const (
	cronTicksFamily    = "semengine_rule_cron_ticks_total"
	cronFailuresFamily = "semengine_rule_cron_failures_total"
	cronMissedFamily   = "semengine_rule_cron_missed_ticks_total"
	cronNextTickFamily = "semengine_rule_cron_next_tick_timestamp_seconds"
)

// ticks is the count of rule's ticks with status.
func (r *cronRig) ticks(t *testing.T, rule, status string) float64 {
	t.Helper()
	v, _ := r.series(t, cronTicksFamily, map[string]string{"pack_id": testPackID, "rule_id": rule, "status": status})
	return v
}

// missed is rule's missed-tick count, and whether the series exists.
func (r *cronRig) missed(t *testing.T, rule string) (float64, bool) {
	t.Helper()
	return r.series(t, cronMissedFamily, map[string]string{"pack_id": testPackID, "rule_id": rule})
}

// awaitTicks waits until rule has at least n ticks with status.
func (r *cronRig) awaitTicks(t *testing.T, rule, status string, n float64) {
	t.Helper()
	_, err := probe.Await(t.Context(), func(context.Context) (float64, error) { return r.ticks(t, rule, status), nil },
		func(got float64) bool { return got >= n })
	require.NoError(t, err)
}

// everySecondBetween counts the instants of an `@every 1s` schedule after
// last and through report: the whole seconds in (last, report].
func everySecondBetween(last, report time.Time) float64 {
	return float64(report.Truncate(time.Second).Sub(last.Truncate(time.Second)) / time.Second)
}

// Requirement: rule-processor/"An enabled cron rule fires on its schedule",
// scenario "A rule fires on a running processor". The action runs with no
// entity, and the first tick's $schedule.last_fired_at is empty.
func TestCronRuleFires(t *testing.T) {
	rig := newCronRig(t)
	p := rig.build(t, nil, cronRule("pulse", "@every 1s", "", "pulse"))
	require.NoError(t, p.Start(t.Context()))
	run := <-rig.tick.runs
	assert.Equal(t, tickRun{label: "pulse"}, run)
	require.NoError(t, p.Stop(t.Context()))
}

// Requirement: rule-state/"A cron tick reads and saves the rule's one
// record", scenario "Cooldown and fired time survive a restart", and
// rule-processor/"The startup report is logged, counted and runs nothing",
// scenario "The first live tick after a restart". A first processor fires
// the rule once; its cooldown of an hour holds every later tick. The stored
// record is moved three seconds back, standing in for three seconds the
// processor was not running. A second processor reports the ticks of that
// gap at startup; its first live tick runs no action, inside the cooldown,
// and leaves the missed counter at its startup value. The stored fired time
// is then moved an hour back, standing in for the cooldown passing, and a
// third processor's first tick fires with $schedule.last_fired_at the
// stored fired time.
func TestCronStateSurvivesRestart(t *testing.T) {
	rig := newCronRig(t)
	rule := cronRule("pulse", "@every 1s", "1h", "pulse")

	first := rig.build(t, nil, rule)
	require.NoError(t, first.Start(t.Context()))
	assert.Equal(t, tickRun{label: "pulse"}, <-rig.tick.runs)
	require.NoError(t, first.Stop(t.Context()))
	fired, revision := rig.record(t, "pulse")
	require.False(t, fired.FiredAt.IsZero(), "the fired time is saved")
	require.False(t, fired.LastChecked.Before(fired.FiredAt), "the last check is the fire's tick or later")
	_, counted := rig.missed(t, "pulse")
	require.False(t, counted, "a first start reports nothing")

	gap := fired
	gap.FiredAt = fired.FiredAt.Add(-3 * time.Second)
	gap.LastChecked = fired.LastChecked.Add(-3 * time.Second)
	rig.rewrite(t, "pulse", gap, revision)

	second := rig.build(t, nil, rule)
	before := time.Now()
	require.NoError(t, second.Start(t.Context()))
	after := time.Now()
	// Start reported the gap before it returned.
	atStartup, counted := rig.missed(t, "pulse")
	require.True(t, counted, "the gap is reported")
	assert.GreaterOrEqual(t, atStartup, everySecondBetween(gap.LastChecked, before))
	assert.LessOrEqual(t, atStartup, everySecondBetween(gap.LastChecked, after))
	skipped := rig.ticks(t, "pulse", cronStatusCooldownSkipped)
	rig.awaitTicks(t, "pulse", cronStatusCooldownSkipped, skipped+1)
	stillMissed, _ := rig.missed(t, "pulse")
	assert.Equal(t, atStartup, stillMissed, "a live tick adds nothing to the missed counter")
	require.NoError(t, second.Stop(t.Context()))
	assert.Empty(t, rig.tick.ran(), "no tick inside the cooldown ran an action")

	cooled, revision := rig.record(t, "pulse")
	assert.True(t, gap.FiredAt.Equal(cooled.FiredAt), "a tick the cooldown held keeps the fired time")
	assert.True(t, cooled.LastChecked.After(gap.LastChecked), "and takes its own check time")
	cooled.FiredAt = cooled.FiredAt.Add(-time.Hour)
	rig.rewrite(t, "pulse", cooled, revision)

	third := rig.build(t, nil, rule)
	require.NoError(t, third.Start(t.Context()))
	assert.Equal(t, tickRun{label: "pulse", lastFired: cooled.FiredAt.UTC().Format(time.RFC3339)}, <-rig.tick.runs)
	require.NoError(t, third.Stop(t.Context()))
}

// Requirement: rule-processor/"Stop finishes every accepted message before
// the run context ends", scenario "A cron tick held in an action". A first
// Stop under a context the test cancels returns that error with the action
// still held and its context live; once released, the record reads back as
// saved and a second Stop returns nil.
func TestStopFinishesHeldCronFire(t *testing.T) {
	rig := newCronRig(t)
	held := newHold(t)
	rig.tick.on("hold", held.do)
	p := rig.build(t, nil, cronRule("held", "@every 1s", "", "hold"))
	require.NoError(t, p.Start(t.Context()))
	<-held.entered

	stopCtx, cancel := context.WithCancel(t.Context())
	stopped := make(chan error, 1)
	go func() { stopped <- p.Stop(stopCtx) }()
	cancel()
	require.ErrorIs(t, <-stopped, context.Canceled, "Stop waits for the held action")
	_, err := rig.bucket(t).Get(t.Context(), testPackID+".held.schedule")
	require.ErrorIs(t, err, jetstream.ErrKeyNotFound, "nothing is saved while the action is held")

	held.free()
	require.NoError(t, p.Stop(t.Context()))
	// Stop returned nil after the action returned and the record was saved.
	require.NoError(t, held.ctxErr, "the action saw its context live")
	record, _ := rig.record(t, "held")
	assert.False(t, record.FiredAt.IsZero(), "the record was saved")
	assert.Equal(t, []tickRun{{label: "hold"}}, rig.tick.ran(), "the action ran once")
}

// Requirement: rule-processor/"Cron ticks are admitted in order", scenario
// "A pack whose last cron rule was removed". A pack's cron rule fires, the
// processor is stopped and its record moved three seconds back, standing in
// for time not running. A processor for the pack started without that rule,
// or with it disabled, runs no timer, counts no missed tick and leaves the
// record as it was.
func TestRestartWithoutCronRules(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rules []string
	}{
		{"removed", []string{scriptRule("other", "other", "")}},
		{"disabled", []string{strings.Replace(cronRule("pulse", "@every 1s", "", "pulse"), `"type": "cron"`,
			`"type": "cron", "enabled": false`, 1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rig := newCronRig(t)
			first := rig.build(t, nil, cronRule("pulse", "@every 1s", "", "pulse"))
			require.NoError(t, first.Start(t.Context()))
			<-rig.tick.runs
			require.NoError(t, first.Stop(t.Context()))
			fired, revision := rig.record(t, "pulse")
			fired.LastChecked = fired.LastChecked.Add(-3 * time.Second)
			rig.rewrite(t, "pulse", fired, revision)
			stored, err := rig.bucket(t).Get(t.Context(), testPackID+".pulse.schedule")
			require.NoError(t, err)

			ports := []map[string]any{natsInput("in", "rule.core.events")}
			later := rig.build(t, ports, tc.rules...)
			require.NoError(t, later.Start(t.Context()))
			assert.NotContains(t, held(later), "cron timer", "no timer runs")
			_, counted := rig.missed(t, "pulse")
			assert.False(t, counted, "no missed tick is counted")
			_, scheduled := rig.series(t, cronNextTickFamily, map[string]string{"pack_id": testPackID, "rule_id": "pulse"})
			assert.False(t, scheduled, "no next tick is scheduled")
			require.NoError(t, later.Stop(t.Context()))

			after, err := rig.bucket(t).Get(t.Context(), testPackID+".pulse.schedule")
			require.NoError(t, err)
			assert.Equal(t, stored.Revision(), after.Revision(), "the record is left as it was")
			assert.Equal(t, stored.Value(), after.Value())
			for _, run := range rig.tick.ran() {
				assert.NotEqual(t, "pulse", run.label, "the removed rule never runs again")
			}
		})
	}
}

// Requirement: rule-processor/"A startup read error fails Start", scenario
// "A record that does not decode". Start fails naming the rule, the read
// failure is counted, no cron action ran, nothing is held, and the stored
// bytes remain.
func TestCronBootReadFails(t *testing.T) {
	rig := newCronRig(t)
	bucket, err := kvcatalog.EnsureCatalogBucket(t.Context(), rig.client, graph.BucketRuleState)
	require.NoError(t, err)
	undecodable := []byte("{not a record")
	_, err = bucket.Put(t.Context(), testPackID+".pulse.schedule", undecodable)
	require.NoError(t, err)

	p := rig.build(t, nil, cronRule("pulse", "@every 1s", "", "pulse"))
	err = p.Start(t.Context())
	require.Error(t, err)
	assert.Contains(t, err.Error(), `cron rule "pulse"`)
	assert.Contains(t, err.Error(), "decode rule state")
	failed, _ := rig.series(t, cronFailuresFamily, map[string]string{"pack_id": testPackID, "reason": reasonRead})
	assert.Equal(t, 1.0, failed, "the read failure is counted")
	assert.Empty(t, held(p), "the failed Start's cleanup released everything")
	assert.Empty(t, rig.tick.ran(), "no cron action ran")
	entry, err := rig.bucket(t).Get(t.Context(), testPackID+".pulse.schedule")
	require.NoError(t, err)
	assert.Equal(t, undecodable, entry.Value(), "the stored bytes remain")
	require.NoError(t, p.Stop(t.Context()))
}

// cancelOnLog cancels the startup context when the missed-tick report logs
// its Warn line: the moment the report has read every record and is still
// running, so a Start that checks its context only on a failed read misses it.
type cancelOnLog struct {
	slog.Handler
	cancel context.CancelFunc
}

func (h cancelOnLog) Handle(ctx context.Context, r slog.Record) error {
	if strings.HasPrefix(r.Message, "rule processor: cron rule missed ticks") {
		h.cancel()
	}
	return h.Handler.Handle(ctx, r)
}

// Requirement: rule-processor/"A startup read error fails Start": if the
// startup context ends, Start returns its error and starts no timer. The
// context is cancelled while the report logs a successful read's missed
// ticks; Start returns the cancellation, its cleanup releases everything, and
// no action runs.
func TestCronBootCancelledDuringReport(t *testing.T) {
	rig := newCronRig(t)
	bucket, err := kvcatalog.EnsureCatalogBucket(t.Context(), rig.client, graph.BucketRuleState)
	require.NoError(t, err)
	data, err := json.Marshal(MatchState{RuleID: "pulse", EntityKey: scheduleRecordKey,
		LastChecked: time.Now().Add(-2 * time.Hour)})
	require.NoError(t, err)
	_, err = bucket.Put(t.Context(), testPackID+".pulse.schedule", data)
	require.NoError(t, err)

	p := rig.build(t, nil, cronRule("pulse", "@every 1s", "", "pulse"))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	previous := slog.Default()
	slog.SetDefault(slog.New(cancelOnLog{Handler: previous.Handler(), cancel: cancel}))
	defer slog.SetDefault(previous)

	err = p.Start(ctx)
	require.ErrorIs(t, ctx.Err(), context.Canceled, "the report's Warn line cancelled the startup context")
	require.ErrorIs(t, err, context.Canceled, "Start returns the startup context's error")
	assert.Empty(t, held(p), "the failed Start's cleanup released everything, the timer included")
	assert.Empty(t, rig.tick.ran(), "no cron action ran")
	require.NoError(t, p.Stop(t.Context()))
}

// Requirement: rule-processor/"The cron path is counted", scenario "One
// tick". A rule fires once, its cooldown holding the ticks after; its success
// series reads 1, its next-tick series is set while it runs and is gone after
// Stop, and nothing failed.
func TestCronMetrics(t *testing.T) {
	rig := newCronRig(t)
	p := rig.build(t, nil, cronRule("pulse", "@every 1s", "1h", "pulse"))
	started := time.Now()
	require.NoError(t, p.Start(t.Context()))
	<-rig.tick.runs
	// The tick's callback set the next-tick series before it submitted the
	// tick whose action has run.
	next, scheduled := rig.series(t, cronNextTickFamily, map[string]string{"pack_id": testPackID, "rule_id": "pulse"})
	require.True(t, scheduled, "the next tick is set while the rule runs")
	assert.Greater(t, next, float64(started.Unix()), "the next tick is after the start")
	require.NoError(t, p.Stop(t.Context()))

	// Stop returned nil after the tick was counted.
	assert.Equal(t, 1.0, rig.ticks(t, "pulse", cronStatusSuccess))
	for _, status := range []string{cronStatusError, cronStatusDenied, cronStatusEveryNSkipped, cronStatusHalted} {
		assert.Zero(t, rig.ticks(t, "pulse", status), status)
	}
	for _, reason := range []string{reasonRead, reasonSave, reasonPanic} {
		failed, _ := rig.series(t, cronFailuresFamily, map[string]string{"pack_id": testPackID, "reason": reason})
		assert.Zero(t, failed, reason)
	}
	_, scheduled = rig.series(t, cronNextTickFamily, map[string]string{"pack_id": testPackID, "rule_id": "pulse"})
	assert.False(t, scheduled, "Stop removes the next-tick series")
}

// Requirement: rule-processor/"Only what an input can feed is accepted",
// scenario "A pack of cron rules alone". A pack of one enabled cron rule and
// no input port is built, reports one rule loaded and one enabled, and runs
// with an active-rules series of one.
func TestConstructionAdmitsCronOnlyPack(t *testing.T) {
	rig := newCronRig(t)
	p := rig.build(t, nil, cronRule("pulse", "0 0 1 1 *", "", "pulse"))
	assert.Empty(t, p.InputPorts())
	assert.Equal(t, debugStatus{RulesLoaded: 1, RulesEnabled: 1}, p.DebugStatus())
	require.NoError(t, p.Start(t.Context()))
	active, _ := rig.series(t, activeRulesFamily, map[string]string{"pack_id": testPackID})
	assert.Equal(t, 1.0, active)
	require.NoError(t, p.Stop(t.Context()))
}

// Requirement: rule-processor/"A message is decoded and reaches every message
// rule", scenario "Message delivery in a pack with a cron rule". A pack holds
// an enabled message rule and an enabled cron rule whose next tick is months
// away; a keyed message evaluates the message rule only, so the cron rule
// keeps no record for the message's entity.
func TestMessageDeliverySkipsCronRules(t *testing.T) {
	rig := newCronRig(t)
	p := rig.build(t, []map[string]any{streamPort("in", "rule.input.events", defaultTiming)},
		scriptRule("on-messages", "enter", ""), cronRule("yearly", "0 0 1 1 *", "", "yearly"))
	require.NoError(t, p.Start(t.Context()))
	rig.p = p
	entity := droneID(t)
	seq := rig.publish(t, "rule.input.events", wireMessage(t, levelFor(entity, 5)))
	// The message is acknowledged once every rule it reached was evaluated.
	rig.awaitAcked(t, "in", seq)
	require.NoError(t, p.Stop(t.Context()))

	lister, err := rig.bucket(t).ListKeys(t.Context())
	require.NoError(t, err)
	var keys []string
	for key := range lister.Keys() {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	assert.Equal(t, []string{testPackID + ".on-messages." + entity}, keys)
	assert.Equal(t, []actionRun{{"enter", entity}}, rig.script.recorded())
}

// Requirement: lifecycle-suite, with an enabled cron rule: each owner is a
// pack of one cron rule and no input, whose timer is started last and
// stopped first; a Stop that returns nil has joined it.
func TestRuleProcessorLifecycleSuiteWithCronRule(t *testing.T) {
	url := shared.Reset(t)
	client := natsfixture.Open(t, url, openClient)
	declareTestPredicates()
	raw := configJSON(t, map[string]any{"inline_rules": []any{rawRule(t,
		`{"id": "pulse", "type": "cron", "schedule": "@every 1h", "actions": [{"type": "publish", "subject": "alerts.raised"}]}`)}})
	factory := func() lifecycletest.Owner { return suiteOwner{onServer(t, client, Register, raw)} }
	mustFail := func() lifecycletest.Owner {
		doomed := natsfixture.Open(t, url, openClient)
		p := onServer(t, doomed, Register, raw)
		require.NoError(t, doomed.Close(t.Context()))
		return suiteOwner{p}
	}
	lifecycletest.Run(t, factory, mustFail, lifecycletest.Promise{})

	t.Run("StartedOwnerReportsItsTimer", func(t *testing.T) {
		p := onServer(t, client, Register, raw)
		require.NoError(t, p.Start(t.Context()))
		started := held(p)
		assert.Contains(t, started, "cron timer")
		assert.Len(t, started, 4, "an executor, the rule state, the message path and the cron timer")
		require.NoError(t, p.Stop(t.Context()))
		assert.Empty(t, held(p))
	})
}
