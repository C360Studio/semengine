package rule

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	dto "github.com/prometheus/client_model/go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/processor/rule/expression"
)

// applyMessageRule is a message rule matching while $message.level is above
// level, publishing on entry.
func applyMessageRule(id string, enabled bool, level int) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "enabled": %t,
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": %d}],
	  "on_enter": [{"type": "publish", "subject": "alerts.raised"}]}`, id, enabled, level)
}

// applyCronRule is a cron rule on schedule, publishing on each tick.
func applyCronRule(id, schedule string, enabled bool) string {
	return fmt.Sprintf(`{"id": %q, "type": "cron", "enabled": %t, "schedule": %q,
	  "actions": [{"type": "publish", "subject": "alerts.raised"}]}`, id, enabled, schedule)
}

// unknownActionRule is a message rule whose one action has a type no handler
// runs.
func unknownActionRule(id string, enabled bool) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "enabled": %t,
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": [{"type": "no_such_action"}]}`, id, enabled)
}

// applyPack builds, unstarted, a processor of pack testPackID with one nats
// input and the given inline rules.
func applyPack(t *testing.T, rules ...string) *Processor {
	t.Helper()
	declareTestPredicates()
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	return mustBuild(t, configJSON(t, map[string]any{
		"ports": inputs(natsInput("in", "rule.in")), "inline_rules": inline,
	}))
}

// decoded decodes each rule.
func decoded(t *testing.T, rules ...string) []Definition {
	t.Helper()
	defs := make([]Definition, 0, len(rules))
	for i, rule := range rules {
		def, err := DecodeDefinition([]byte(rule), fmt.Sprintf("test[%d]", i))
		require.NoError(t, err)
		defs = append(defs, def)
	}
	return defs
}

// encoded is defs marshalled, for comparing definitions by what they say.
func encoded(t *testing.T, defs []Definition) string {
	t.Helper()
	data, err := json.Marshal(defs)
	require.NoError(t, err)
	return string(data)
}

// startedRun gives p a run state on a child of t's context and starts its
// rules with work as each admitted tick's work, as Start's last step does.
// The test ends it with p.cleanup.
func startedRun(t *testing.T, p *Processor, work func(context.Context, *Rule, time.Time)) {
	t.Helper()
	runCtx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	run, err := newRunState(runCtx, cancel, p, nil, nil, nil, nil)
	require.NoError(t, err)
	p.mu.Lock()
	p.run = run
	p.mu.Unlock()
	p.startRules(runCtx, run, work)
}

// nextTicks is each cron rule's next-tick series of p, by rule ID.
func nextTicks(t *testing.T, p *Processor) map[string]time.Time {
	t.Helper()
	ch := make(chan prometheus.Metric, 64)
	p.metrics.cronNextTick.Collect(ch)
	close(ch)
	got := map[string]time.Time{}
	for m := range ch {
		var out dto.Metric
		require.NoError(t, m.Write(&out))
		for _, l := range out.GetLabel() {
			if l.GetName() == "rule_id" {
				got[l.GetValue()] = time.Unix(int64(out.GetGauge().GetValue()), 0)
			}
		}
	}
	return got
}

// reloads is p's count of attempted activations with outcome.
func reloads(p *Processor, outcome string) float64 {
	return testutil.ToFloat64(p.metrics.reloads.WithLabelValues(testPackID, outcome))
}

// requireRefusedNaming requires err to be a refusal classified invalid whose
// text holds every one of want.
func requireRefusedNaming(t require.TestingT, err error, want ...string) {
	require.Error(t, err)
	require.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
	for _, w := range want {
		require.Contains(t, err.Error(), w)
	}
}

// requireNamesARule requires err to be a refusal classified invalid naming,
// quoted, the ID of one of set's rules.
func requireNamesARule(rt *rapid.T, err error, set []applyModelRule) {
	require.True(rt, errs.IsInvalid(err), "classified invalid: %v", err)
	for _, m := range set {
		if strings.Contains(err.Error(), strconv.Quote(m.id)) {
			return
		}
	}
	rt.Fatalf("the refusal names none of the set's rules: %v", err)
}

// applyModelRule is one rule of a generated set, as the reference model reads it.
type applyModelRule struct {
	id      string
	kind    string // message, cron, entity or unknown (an action type no handler runs)
	enabled bool
	variant int // the message rule's level, or which of two cron schedules
}

var applyModelSchedules = []string{"0 * * * *", "30 * * * *"}

func (m applyModelRule) text() string {
	switch m.kind {
	case "message":
		return applyMessageRule(m.id, m.enabled, m.variant)
	case "cron":
		return applyCronRule(m.id, applyModelSchedules[m.variant], m.enabled)
	case "entity":
		return entityRule(m.id, m.enabled)
	default:
		return unknownActionRule(m.id, m.enabled)
	}
}

// applyModelAccepts is the reference model's verdict on a set: a pack with a
// nats input and no entity input refuses an ID given twice, a rule Load
// refuses whether enabled or not, and an enabled rule on entities.
func applyModelAccepts(set []applyModelRule) bool {
	seen := map[string]bool{}
	for _, r := range set {
		if seen[r.id] || r.kind == "unknown" || (r.kind == "entity" && r.enabled) {
			return false
		}
		seen[r.id] = true
	}
	return true
}

// Requirements: rule-processor/"A rule set is applied whole or not at all" and
// "Projection bindings stay as at boot", and the switch of the timer's entries
// of "A hot-added cron rule starts ticking".
//
// The law: over any history of applies to a running pack, a set is accepted
// exactly when the reference model accepts it; an accepted set becomes the
// live set whole, its enabled cron rules exactly the timer's entries, each
// with its next-tick series on its own schedule; a refused set names a rule and
// changes nothing; and each apply counts one applied or refused activation.
// The model is written from the requirement, not from the code.
//
// The generator draws histories of up to six sets of up to four rules, each
// with an ID from a pool of four, so IDs repeat within a set and across sets
// (edits, removals and re-adds), a kind (message, cron, entity, or one with an
// unknown action type), an enabled flag and a variant (a message rule's level
// or one of two cron schedules). The named witnesses run first.
func TestApplyRules(t *testing.T) {
	t.Run("witnesses", func(t *testing.T) {
		t.Run("a refused set changes nothing", func(t *testing.T) {
			p := applyPack(t, applyMessageRule("boot", true, 3))
			before := encoded(t, p.Rules())
			err := p.ApplyRules(decoded(t, applyMessageRule("a", true, 3), unknownActionRule("b", true)))
			requireRefusedNaming(t, err, `rule "b"`, "no_such_action")
			assert.Equal(t, before, encoded(t, p.Rules()))
			assert.Equal(t, debugStatus{RulesLoaded: 1, RulesEnabled: 1}, p.DebugStatus())
		})
		t.Run("an entity rule with no entity input", func(t *testing.T) {
			p := applyPack(t, applyMessageRule("boot", true, 3))
			err := p.ApplyRules(decoded(t, entityRule("on-entities", true)))
			requireRefusedNaming(t, err, `rule "on-entities"`, "no entity input feeds it")
			assert.Equal(t, []string{"boot"}, liveIDs(p))
		})
		t.Run("an uncovered projection obligation", func(t *testing.T) {
			p := buildWithContracts(t)
			before := encoded(t, p.Rules())
			uncovered := `{"type": "reconcile_predicates", "projection_contract": "another-contract",
			  "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate + `", "object": "x"}`
			err := p.ApplyRules(decoded(t, ruleWithAction("reconciles", uncovered)))
			requireRefusedNaming(t, err, `rule "reconciles"`)
			assert.Equal(t, before, encoded(t, p.Rules()))
		})
		t.Run("a covered obligation, and its last use removed", func(t *testing.T) {
			p := buildWithContracts(t)
			_, boot := p.ProjectionBindings()
			require.NoError(t, p.ApplyRules(decoded(t, ruleWithAction("again", reconcileAction(reconcilePredicate, "x")))))
			require.NoError(t, p.ApplyRules(nil))
			_, after := p.ProjectionBindings()
			assert.Equal(t, boot, after, "the bindings stay as at boot")
		})
	})

	declareTestPredicates()
	rule := func(rt *rapid.T, label string) applyModelRule {
		m := applyModelRule{
			id:      rapid.SampledFrom([]string{"a", "b", "c", "d"}).Draw(rt, label+" id"),
			kind:    rapid.SampledFrom([]string{"message", "message", "cron", "cron", "entity", "unknown"}).Draw(rt, label+" kind"),
			enabled: rapid.Bool().Draw(rt, label+" enabled"),
		}
		switch m.kind {
		case "message":
			m.variant = rapid.IntRange(3, 4).Draw(rt, label+" level")
		case "cron":
			m.variant = rapid.IntRange(0, 1).Draw(rt, label+" schedule")
		}
		return m
	}
	t.Run("generated", func(t *testing.T) {
		checks := 0
		rapid.Check(t, func(rt *rapid.T) {
			p := applyPack(t, applyMessageRule("boot", true, 3))
			startedRun(t, p, func(context.Context, *Rule, time.Time) {})
			live := []applyModelRule{{id: "boot", kind: "message", enabled: true, variant: 3}}
			applied, refused := 0, 0
			steps := rapid.IntRange(1, 6).Draw(rt, "sets")
			for step := range steps {
				n := rapid.IntRange(0, 4).Draw(rt, fmt.Sprintf("set %d size", step))
				set := make([]applyModelRule, 0, n)
				texts := make([]string, 0, n)
				for i := range n {
					m := rule(rt, fmt.Sprintf("set %d rule %d", step, i))
					set, texts = append(set, m), append(texts, m.text())
				}
				err := p.ApplyRules(decoded(t, texts...))
				if applyModelAccepts(set) {
					if err != nil {
						rt.Fatalf("set %d: the model accepts %v and ApplyRules refused it: %v", step, set, err)
					}
					live = set
					applied++
				} else {
					if err == nil {
						rt.Fatalf("set %d: the model refuses %v and ApplyRules accepted it", step, set)
					}
					requireNamesARule(rt, err, set)
					refused++
				}
				checkApplyModel(rt, t, p, live, applied, refused)
				checks++
			}
			require.NoError(rt, p.cleanup(t.Context()))
			if got := nextTicks(t, p); len(got) != 0 {
				rt.Fatalf("Stop left next-tick series %v", got)
			}
		})
		t.Logf("generated: %d sets checked against the model", checks)
	})
}

// checkApplyModel checks p's live set, status, timer entries, next-tick
// series and reload counts against the model's.
func checkApplyModel(rt *rapid.T, t *testing.T, p *Processor, live []applyModelRule, applied, refused int) {
	var wantIDs []string
	wantEnabled := 0
	wantCron := map[string]int{}
	for _, m := range live {
		wantIDs = append(wantIDs, m.id)
		if m.enabled {
			wantEnabled++
			if m.kind == "cron" {
				wantCron[m.id] = []int{0, 30}[m.variant]
			}
		}
	}
	if got := liveIDs(p); !slices.Equal(got, wantIDs) {
		rt.Fatalf("live rules %v, want %v", got, wantIDs)
	}
	for i, def := range p.Rules() {
		if def.Enabled != live[i].enabled {
			rt.Fatalf("rule %q enabled %t, want %t", def.ID, def.Enabled, live[i].enabled)
		}
	}
	if got, want := p.DebugStatus(), (debugStatus{RulesLoaded: len(live), RulesEnabled: wantEnabled}); got != want {
		rt.Fatalf("status %+v, want %+v", got, want)
	}
	ticks := nextTicks(t, p)
	if len(ticks) != len(wantCron) {
		rt.Fatalf("next-tick series %v, want one for each of %v", ticks, wantCron)
	}
	for id, minute := range wantCron {
		next, ok := ticks[id]
		if !ok || next.In(time.Local).Minute() != minute {
			rt.Fatalf("rule %q: next tick %v (present %t), want one at minute %d", id, next, ok, minute)
		}
	}
	if got := timerEntries(p); got != len(wantCron) {
		rt.Fatalf("the timer holds %d entries, want %d", got, len(wantCron))
	}
	if got := reloads(p, "applied"); got != float64(applied) {
		rt.Fatalf("applied count %v, want %d", got, applied)
	}
	if got := reloads(p, "refused"); got != float64(refused) {
		rt.Fatalf("refused count %v, want %d", got, refused)
	}
}

// liveIDs is the IDs of p's live rules, in order.
func liveIDs(p *Processor) []string {
	var ids []string
	for _, def := range p.Rules() {
		ids = append(ids, def.ID)
	}
	return ids
}

// timerEntries is the number of entries on p's cron timer, 0 with no timer.
func timerEntries(p *Processor) int {
	p.mu.Lock()
	run := p.run
	p.mu.Unlock()
	run.mu.Lock()
	timer := run.timer
	run.mu.Unlock()
	if timer == nil {
		return 0
	}
	return len(timer.Entries())
}

// Requirement: rule-processor/"Rules is a copy, and apply follows the
// lifecycle", scenario "A changed copy". A caller changes an action body and a
// condition value in the definition it applied and in one Rules returned; the
// live rule, which the executor reads, and a later Rules are unchanged.
func TestApplyRulesCopies(t *testing.T) {
	p := applyPack(t, applyMessageRule("boot", true, 3))
	defs := decoded(t, applyMessageRule("a", true, 3))
	want := encoded(t, defs)
	require.NoError(t, p.ApplyRules(defs))

	// Each change keeps the body JSON, so a shared body would show as a
	// changed subject rather than an encoding error.
	rename := func(body []byte, to byte) { body[bytes.Index(body, []byte("lerts"))-1] = to }
	rename(defs[0].OnEnter[0].Body, 'X')
	defs[0].Conditions[0].Value = 99
	got := p.Rules()
	rename(got[0].OnEnter[0].Body, 'Y')
	got[0].Conditions[0].Value = 98

	assert.Equal(t, want, encoded(t, p.Rules()), "Rules after both changes")
	// What the executor runs: the loaded rule's condition and action.
	live := p.set.Load().rules[0]
	assert.Equal(t, defs[0].Conditions[0].Field, live.def.Conditions[0].Field)
	assert.EqualValues(t, 3, live.def.Conditions[0].Value, "the live rule's condition")
	assert.JSONEq(t, `{"type": "publish", "subject": "alerts.raised"}`, string(live.onEnter[0].Body), "the live rule's action")
}

// cronCall is one call of a test's tick work.
type cronCall struct {
	schedule string
	at       time.Time
}

// recordingWork is tick work recording each call's rule schedule and time;
// the first call waits for release when hold is set.
type recordingWork struct {
	mu      sync.Mutex
	calls   []cronCall
	hold    bool
	entered chan struct{}
	release chan struct{}
}

func newRecordingWork(hold bool) *recordingWork {
	return &recordingWork{hold: hold, entered: make(chan struct{}), release: make(chan struct{})}
}

func (w *recordingWork) work(_ context.Context, r *Rule, at time.Time) {
	w.mu.Lock()
	w.calls = append(w.calls, cronCall{schedule: r.def.Schedule, at: at})
	first := len(w.calls) == 1
	w.mu.Unlock()
	if first && w.hold {
		close(w.entered)
		<-w.release
	}
}

func (w *recordingWork) recorded() []cronCall {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.calls)
}

// Requirement: rule-processor/"A hot-added cron rule starts ticking", scenario
// "The first hot-added cron rule". On the bubble's fake clock, a running pack
// started with no cron rule is given a set adding `0 * * * *` rule a, which
// ticks on the hour through the timer's admission, with its next-tick series
// set; Stop leaves no series.
func TestApplyFirstCronRule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := applyPack(t, applyMessageRule("m", true, 3))
		w := newRecordingWork(false)
		startedRun(t, p, w.work)
		require.Equal(t, 0, timerEntries(p))

		require.NoError(t, p.ApplyRules(decoded(t, applyMessageRule("m", true, 3), applyCronRule("a", "0 * * * *", true))))
		require.Contains(t, nextTicks(t, p), "a")
		<-time.After(2*time.Hour + time.Minute) // the bubble's fake clock
		synctest.Wait()                         // every tick's work has returned

		calls := w.recorded()
		require.Len(t, calls, 2)
		for _, c := range calls {
			assert.Equal(t, "0 * * * *", c.schedule)
			assert.Zero(t, c.at.In(time.Local).Minute(), "a tick on the hour")
		}
		require.NoError(t, p.cleanup(t.Context()))
		assert.Empty(t, nextTicks(t, p), "Stop leaves no next-tick series")
	})
}

// Requirement: rule-processor/"Cron ticks across a switch", scenario
// "Replacement while an old tick is held". On the bubble's fake clock, rule
// a's `0 * * * *` tick is held while a's schedule changes to `30 * * * *`;
// the new entry's tick at half past comes while the old one is held and is
// skipped, counted inflight_skipped; the held tick finishes under the old a;
// the old entry ticks no more and later ticks follow the new schedule; a set
// without a leaves no next-tick series and no tick.
func TestApplyCronReplaceWhileHeld(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := applyPack(t, applyCronRule("a", "0 * * * *", true))
		w := newRecordingWork(true)
		startedRun(t, p, w.work)
		skipped := func() float64 {
			return testutil.ToFloat64(p.metrics.cronTicks.WithLabelValues(testPackID, "a", cronStatusInflightSkipped))
		}

		<-w.entered // the first tick, on the hour, is held
		require.NoError(t, p.ApplyRules(decoded(t, applyCronRule("a", "30 * * * *", true))))
		<-time.After(31 * time.Minute) // the bubble's fake clock: the new entry's first tick
		synctest.Wait()                // its callback has returned
		assert.Equal(t, 1.0, skipped(), "the tick that came while the old one was held")
		require.Len(t, w.recorded(), 1)

		close(w.release)
		<-time.After(time.Hour) // the bubble's fake clock: past the next hour and half past
		synctest.Wait()         // every tick's work has returned
		calls := w.recorded()
		require.Len(t, calls, 2, "the old entry ticks no more")
		assert.Equal(t, "0 * * * *", calls[0].schedule, "the held tick ran under the old rule")
		assert.Equal(t, "30 * * * *", calls[1].schedule)
		assert.Equal(t, 30, calls[1].at.In(time.Local).Minute())
		assert.Equal(t, 1.0, skipped())

		require.NoError(t, p.ApplyRules(nil))
		assert.Empty(t, nextTicks(t, p), "a removed rule leaves no next-tick series")
		<-time.After(2 * time.Hour) // the bubble's fake clock
		synctest.Wait()
		assert.Len(t, w.recorded(), 2, "a removed rule ticks no more")
		require.NoError(t, p.cleanup(t.Context()))
	})
}

// guardedActionRule is a message rule whose one action has every core field
// set: a type, a guard, a cap key and a cap.
func guardedActionRule(id string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": [{"type": "publish", "subject": "alerts.raised", "id": "k", "max_iterations": 2,
	    "when": [{"field": "$message.level", "operator": "gt", "value": 4}]}]}`, id)
}

// actionEdits are edits to an action's core fields that leave its body as it
// was, by the field's key, each made on the one action of rule(id).
var actionEdits = []struct {
	name string
	key  string
	rule func(id string) string
	edit func(*Action)
}{
	{"type", "type", guardedActionRule, func(a *Action) { a.Type = "no_such_action" }},
	{"when", "when", guardedActionRule, func(a *Action) { a.When[0].Value = 9 }},
	// An absent guard and an empty one are written null and [].
	{"empty when", "when", unguardedActionRule, func(a *Action) { a.When = make([]expression.ConditionExpression, 0) }},
	{"id", "id", guardedActionRule, func(a *Action) { a.ID = "other" }},
	{"max_iterations", "max_iterations", guardedActionRule, func(a *Action) { limit := 7; a.MaxIterations = &limit }},
}

// unguardedActionRule is a message rule whose one action has no guard.
func unguardedActionRule(id string) string { return applyMessageRule(id, true, 3) }

// Requirement: rule-processor/"A rule set is applied whole or not at all": a
// rule Load refuses is refused. An action whose type, guard (an absent one
// made empty included), cap key or cap was changed without its body says two
// things; ApplyRules refuses it, naming
// the rule and the key, counts one refused activation and changes nothing.
func TestApplyRulesRefusesAnEditedAction(t *testing.T) {
	for _, c := range actionEdits {
		t.Run(c.name, func(t *testing.T) {
			p := applyPack(t, c.rule("a"))
			before := encoded(t, p.Rules())
			defs := p.Rules()
			c.edit(&defs[0].OnEnter[0])
			requireRefusedNaming(t, p.ApplyRules(defs), `rule "a"`, c.key)
			assert.Equal(t, before, encoded(t, p.Rules()))
			assert.Equal(t, 1.0, reloads(p, reloadRefused))
			assert.Zero(t, reloads(p, reloadApplied))
		})
	}
}
