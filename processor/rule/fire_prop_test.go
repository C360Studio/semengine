package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/processor/rule/expression"
	"github.com/c360studio/semengine/vocabulary"
)

// Requirements: rule-firing/"The gates run in one order", "Cooldown holds back
// entries per rule and entity", "No action runs more than its cap", "A capped
// action is reported", "A failed action does not stop the list" and "A deny
// verdict stops the list", as fire meets them.
//
// The law: over any history of calls to fire, for two keys, across restarts
// that store and read back the firing state, fire does what a reference model
// written from the gate table does. The model holds, per key, the time of the
// last call that attempted an action, the every-N count, each cap key's count
// and the cap keys already written; for each call it says which gate held it,
// what became of each action, which handlers ran, which cap facts were
// written, and what the counters show.
//
// The generator draws rules with a cooldown or none, fire_every_n_events 0 to
// 3, each list of up to three actions with a cap of none, 0, 1 or 2 and a
// guard that holds, does not hold, cannot be evaluated or is absent, and
// results of ok, fail or deny; and histories of every kind of call, time
// steps that land inside, at the end of and after a one-minute window, and
// restarts. Every action has an explicit cap key from a pool of three, so keys
// are shared across actions and lists. Each gate, outcome and stamp rule is
// run as a named witness through the same check before the generated run.

// modelAction is one generated action.
type modelAction struct {
	label  string
	capKey string
	limit  *int   // nil: the default cap
	guard  string // "", "holds", "fails to hold", "broken"
	result string // "ok", "fail", "deny"
}

// modelRule is one generated rule.
type modelRule struct {
	cooldown        time.Duration
	everyN          int
	rerunOnRecovery bool
	lists           map[fireKind][]modelAction
	// onEntities makes it an entity rule matching while test.status.level is
	// 2 or more, whose guards are recordGuards'.
	onEntities bool
}

// modelOp is one step of a history: a call to fire, or a restart.
type modelOp struct {
	restart bool
	kind    fireKind
	entity  int           // 0 or 1
	advance time.Duration // added to the clock before the step
}

var modelGuards = map[string]string{
	"holds":         `[{"field": "$state.iteration", "operator": "gte", "value": 0}]`,
	"fails to hold": `[{"field": "$state.iteration", "operator": "gte", "value": 5}]`,
	// length_eq cannot read "abc" as a length, so the guard has no answer.
	"broken": `[{"field": "$message.name", "operator": "length_eq", "value": "abc"}]`,
}

// cronModelGuards are the guards of the model's cron actions. A cron guard may
// not read $state. or $message. fields, so these read a declared predicate,
// which the model's calls carry in their message at level 1.
var cronModelGuards = map[string]string{
	"holds":         `[{"field": "test.status.level", "operator": "gte", "value": 0}]`,
	"fails to hold": `[{"field": "test.status.level", "operator": "gte", "value": 5}]`,
	"broken":        `[{"field": "test.status.level", "operator": "length_eq", "value": "abc"}]`,
}

var modelListKeys = map[fireKind]string{
	fireEntry: "on_enter", fireWhileTrue: "while_true", fireRecovery: "on_recovery", fireExit: "on_exit",
	fireCron: "actions",
}

// ruleJSON writes m's expression rule, with every list but the cron one, as
// the rule pack would.
func (m modelRule) ruleJSON() string {
	var b strings.Builder
	fmt.Fprintf(&b, `{"id": "model", "type": "expression", "fire_every_n_events": %d,`, m.everyN)
	if m.cooldown > 0 {
		fmt.Fprintf(&b, ` "cooldown": %q,`, m.cooldown.String())
	}
	if m.rerunOnRecovery {
		b.WriteString(` "rerun_on_recovery": true,`)
	}
	guards := modelGuards
	if m.onEntities {
		guards = recordGuards
		b.WriteString(` "entity": {"pattern": "c360.*.*.*.*.*"},`)
		b.WriteString(` "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}]`)
	} else {
		b.WriteString(` "conditions": [{"field": "$message.x", "operator": "eq", "value": "y"}]`)
	}
	for _, kind := range []fireKind{fireEntry, fireWhileTrue, fireRecovery, fireExit} {
		if actions := m.lists[kind]; len(actions) > 0 {
			fmt.Fprintf(&b, `, %q: %s`, modelListKeys[kind], modelActionsJSON(actions, guards))
		}
	}
	b.WriteString("}")
	return b.String()
}

// cronRuleJSON writes m's cron rule, with the cron list and the same
// cooldown and every-N, or "" when m has no cron list: a cron rule with no
// action is refused at load.
func (m modelRule) cronRuleJSON() string {
	actions := m.lists[fireCron]
	if len(actions) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, `{"id": "model", "type": "cron", "schedule": "@hourly", "fire_every_n_events": %d,`, m.everyN)
	if m.cooldown > 0 {
		fmt.Fprintf(&b, ` "cooldown": %q,`, m.cooldown.String())
	}
	fmt.Fprintf(&b, ` "actions": %s}`, modelActionsJSON(actions, cronModelGuards))
	return b.String()
}

// modelActionsJSON writes one action list, each guard from guards.
func modelActionsJSON(actions []modelAction, guards map[string]string) string {
	bodies := make([]string, 0, len(actions))
	for _, a := range actions {
		body := fmt.Sprintf(`{"type": "test_step", "label": %q, "result": %q, "id": %q`, a.label, a.result, a.capKey)
		if a.limit != nil {
			body += fmt.Sprintf(`, "max_iterations": %d`, *a.limit)
		}
		if a.guard != "" {
			body += `, "when": ` + guards[a.guard]
		}
		bodies = append(bodies, body+"}")
	}
	return "[" + strings.Join(bodies, ", ") + "]"
}

// modelKey is the model's firing state for one key.
type modelKey struct {
	firedAt    time.Time
	matchCount int
	iterations map[string]int
	reported   map[string]bool
}

// modelStep is what the model says one call does.
type modelStep struct {
	heldBy   fireGate
	statuses []actionStatus
	ran      []string
	facts    []string // cap keys whose statement is written
	capped   int      // skips at the cap
	failures int      // failed actions and broken guards, all class fatal
}

// The gate table, written from the rule-firing gate requirements, not read
// from fire.
var modelTable = map[fireKind]struct{ cooldown, everyN, capped, stamps bool }{
	fireEntry:     {cooldown: true, everyN: true, capped: true, stamps: true},
	fireWhileTrue: {cooldown: true, everyN: true, capped: true, stamps: true},
	fireRecovery:  {capped: true, stamps: true},
	fireExit:      {capped: true},
	fireCron:      {cooldown: true, everyN: true, stamps: true},
}

// step applies one call of kind at now to k and says what it does. holds says
// whether a guard other than "broken" holds for the call.
func (m modelRule) step(k *modelKey, kind fireKind, now time.Time, holds func(guard string) bool) modelStep {
	row := modelTable[kind]
	if row.cooldown && m.cooldown > 0 && !k.firedAt.IsZero() && now.Sub(k.firedAt) < m.cooldown {
		return modelStep{heldBy: gateCooldown}
	}
	if row.everyN && m.everyN > 1 {
		k.matchCount++
		if k.matchCount%m.everyN != 0 {
			return modelStep{heldBy: gateEveryN}
		}
	}
	list := m.lists[kind]
	if kind == fireRecovery && len(list) == 0 && m.rerunOnRecovery {
		list = m.lists[fireEntry]
	}
	var out modelStep
	stopped, attempted := false, false
	for _, a := range list {
		switch {
		case stopped:
			out.statuses = append(out.statuses, actionNotReached)
			continue
		case a.guard == "broken":
			out.statuses = append(out.statuses, actionGuardFailed)
			out.failures++
			continue
		case a.guard != "" && !holds(a.guard):
			out.statuses = append(out.statuses, actionSkippedWhen)
			continue
		}
		if row.capped {
			limit := 3
			if a.limit != nil {
				limit = *a.limit
			}
			if limit > 0 && k.iterations[a.capKey] >= limit {
				out.statuses = append(out.statuses, actionSkippedCap)
				out.capped++
				if !k.reported[a.capKey] {
					k.reported[a.capKey] = true
					out.facts = append(out.facts, a.capKey)
				}
				continue
			}
			k.iterations[a.capKey]++
		}
		attempted = true
		out.ran = append(out.ran, a.label)
		switch a.result {
		case "ok":
			out.statuses = append(out.statuses, actionRan)
		case "fail":
			out.statuses = append(out.statuses, actionFailed)
			out.failures++
		case "deny":
			out.statuses = append(out.statuses, actionDenied)
			stopped = true
		}
	}
	if row.stamps && attempted {
		k.firedAt = now
	}
	return out
}

// modelSeen records which model outcomes a history reached, so a witness can
// say it reached what it is named for.
type modelSeen struct {
	gates    map[fireGate]bool
	statuses map[actionStatus]bool
	facts    int
	restarts int
	stamps   int
}

// checkFireHistory runs ops against fire and against the model and fails at
// the first step where they differ. A cron call fires m's cron rule, and
// every other call its expression rule; both read and write the same firing
// state, as the model's one state per key does.
func checkFireHistory(t failer, m modelRule, ops []modelOp) modelSeen {
	t.Helper()
	declareTestPredicates()
	steps := &stepHandler{}
	h, err := NewHandlers(map[string]ActionHandler{stepType: steps}, HandlerConfig{TripleWrites: true})
	if err != nil {
		t.Fatalf("handlers: %v", err)
	}
	registry := metric.NewMetricsRegistry()
	triples := &standInTriples{}
	executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{},
		triples: triples, registry: registry, packID: testPackID})
	if err != nil {
		t.Fatalf("executor: %v", err)
	}
	r, cronRule := loadModelRules(t, m, h)
	f := firing{testExecutor: testExecutor{actionExecutor: executor, triples: triples}, handlers: h, steps: steps,
		registry: registry}

	entities := []string{modelEntity("a"), modelEntity("b")}
	states := make([]FireState, len(entities))
	models := make([]modelKey, len(entities))
	for i := range models {
		models[i] = modelKey{iterations: map[string]int{}, reported: map[string]bool{}}
	}
	seen := modelSeen{gates: map[fireGate]bool{}, statuses: map[actionStatus]bool{}}
	now := fireAt
	var wantFacts []tripleCall
	wantCapped, wantFailures := 0, 0

	for i, op := range ops {
		now = now.Add(op.advance)
		if op.restart {
			for j := range states {
				states[j] = reloadFireState(t, states[j])
			}
			seen.restarts++
			continue
		}
		key := &models[op.entity]
		stampedBefore := key.firedAt
		want := m.step(key, op.kind, now, func(guard string) bool { return guard == "holds" })
		ec := &ExecutionContext{EntityID: entities[op.entity],
			MessageData:     map[string]any{"name": "text", "test": map[string]any{"status": map[string]any{"level": 1}}},
			conditionFields: expression.StateFields{"$state.iteration": 1}}
		fired := r
		if op.kind == fireCron {
			fired = cronRule
		}
		got := f.fire(context.Background(), fired, op.kind, &states[op.entity], ec, now)

		where := fmt.Sprintf("step %d (%+v) of %v on rules %s and %s", i, op, ops, m.ruleJSON(), m.cronRuleJSON())
		if got.heldBy != want.heldBy {
			t.Fatalf("%s: held by %d, model %d", where, got.heldBy, want.heldBy)
		}
		if gotStatuses := statuses(got); !slices.Equal(gotStatuses, want.statuses) {
			t.Fatalf("%s: statuses %v, model %v", where, gotStatuses, want.statuses)
		}
		if ran := steps.take(); !slices.Equal(ran, want.ran) {
			t.Fatalf("%s: handlers ran %v, model %v", where, ran, want.ran)
		}
		st := states[op.entity]
		if !st.FiredAt.Equal(key.firedAt) {
			t.Fatalf("%s: FiredAt %v, model %v", where, st.FiredAt, key.firedAt)
		}
		if st.MatchCount != key.matchCount {
			t.Fatalf("%s: MatchCount %d, model %d", where, st.MatchCount, key.matchCount)
		}
		if !maps.Equal(nonZero(st.ActionIterations), nonZero(key.iterations)) {
			t.Fatalf("%s: ActionIterations %v, model %v", where, st.ActionIterations, key.iterations)
		}
		wantReported := slices.Sorted(maps.Keys(key.reported))
		if !slices.Equal(st.ReportedCaps, wantReported) {
			t.Fatalf("%s: ReportedCaps %v, model %v", where, st.ReportedCaps, wantReported)
		}
		for _, capKey := range want.facts {
			wantFacts = append(wantFacts, tripleCall{verb: "add", ruleID: "model", subject: entities[op.entity],
				predicate: vocabulary.RuleActionCapped, object: "model:" + capKey})
		}
		if writes := triples.writes(); !slices.Equal(writes, wantFacts) {
			t.Fatalf("%s: cap facts written %v, model %v", where, writes, wantFacts)
		}
		wantCapped += want.capped
		wantFailures += want.failures
		if c := f.counter(t, cappedTotal, map[string]string{"rule_id": "model", "action_type": stepType}); c != float64(wantCapped) {
			t.Fatalf("%s: capped counter %v, model %d", where, c, wantCapped)
		}
		if c := f.counter(t, failuresTotal, map[string]string{"action_type": stepType, "class": "fatal"}); c != float64(wantFailures) {
			t.Fatalf("%s: failures counter %v, model %d", where, c, wantFailures)
		}

		seen.gates[want.heldBy] = true
		for _, s := range want.statuses {
			seen.statuses[s] = true
		}
		seen.facts += len(want.facts)
		if !key.firedAt.Equal(stampedBefore) {
			seen.stamps++
		}
	}
	return seen
}

// loadModelRules loads m's expression rule and its cron rule. With no cron
// list the cron rule is the expression rule, whose cron list is empty.
func loadModelRules(t failer, m modelRule, h Handlers) (expressionRule, cronRule *Rule) {
	t.Helper()
	load := func(rule string) *Rule {
		def, err := DecodeDefinition([]byte(rule), decodeSource)
		if err != nil {
			t.Fatalf("decode %s: %v", rule, err)
		}
		r, err := Load(def, decodeSource, h)
		if err != nil {
			t.Fatalf("load %s: %v", rule, err)
		}
		return r
	}
	expressionRule = load(m.ruleJSON())
	cronRule = expressionRule
	if cron := m.cronRuleJSON(); cron != "" {
		cronRule = load(cron)
	}
	return expressionRule, cronRule
}

func modelEntity(instance string) string {
	return "c360.platform1.robotics.mav1.drone." + instance
}

// nonZero drops zero counts, so an absent key and a zero count compare equal.
func nonZero(m map[string]int) map[string]int {
	out := map[string]int{}
	for k, v := range m {
		if v != 0 {
			out[k] = v
		}
	}
	return out
}

// reloadFireState stores st in a record and reads it back, as a restart does.
func reloadFireState(t failer, st FireState) FireState {
	t.Helper()
	data, err := json.Marshal(MatchState{RuleID: "model", EntityKey: "k", FireState: st})
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	var back MatchState
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return back.FireState
}

func intRef(n int) *int { return &n }

func TestFireModel(t *testing.T) {
	// The entity IDs the model uses must be valid, or no cap fact is written.
	if got := semantictest.EntityID(t, "c360", "platform1", "robotics", "mav1", "drone", "a"); got != modelEntity("a") {
		t.Fatalf("model entity %q is not the entity ID %q", modelEntity("a"), got)
	}
	call := func(kind fireKind, advance time.Duration) modelOp { return modelOp{kind: kind, advance: advance} }
	step := func(label, capKey, result string) modelAction {
		return modelAction{label: label, capKey: capKey, result: result, limit: intRef(0)}
	}

	t.Run("witnesses", func(t *testing.T) {
		witnesses := []struct {
			name  string
			rule  modelRule
			ops   []modelOp
			reach func(modelSeen) bool
		}{
			{
				name: "an entry and a while_true held by cooldown; an exit and a recovery not",
				rule: modelRule{cooldown: time.Minute, lists: map[fireKind][]modelAction{
					fireEntry: {step("e", "k1", "ok")}, fireWhileTrue: {step("w", "k1", "ok")},
					fireExit: {step("x", "k2", "ok")}, fireRecovery: {step("r", "k3", "ok")},
				}},
				ops: []modelOp{call(fireEntry, 0), call(fireWhileTrue, 10*time.Second), call(fireExit, 0),
					// The recovery at 10 s stamps, so the window runs to 70 s.
					call(fireRecovery, 0), call(fireEntry, 49*time.Second), call(fireEntry, 11*time.Second)},
				reach: func(s modelSeen) bool { return s.gates[gateCooldown] && s.stamps >= 3 },
			},
			{
				name: "every-N counts entries and while_true, not exits",
				rule: modelRule{everyN: 3, lists: map[fireKind][]modelAction{
					fireEntry: {step("e", "k1", "ok")}, fireExit: {step("x", "k2", "ok")},
				}},
				ops: []modelOp{call(fireEntry, 0), call(fireWhileTrue, 0), call(fireExit, 0), call(fireEntry, 0),
					call(fireWhileTrue, 0)},
				reach: func(s modelSeen) bool { return s.gates[gateEveryN] && s.statuses[actionRan] },
			},
			{
				name: "a cap skips, writes its fact once, and survives a restart",
				rule: modelRule{lists: map[fireKind][]modelAction{
					fireEntry: {{label: "e", capKey: "k1", result: "fail", limit: intRef(1)}},
				}},
				ops: []modelOp{call(fireEntry, 0), call(fireEntry, 0), {restart: true}, call(fireEntry, 0)},
				reach: func(s modelSeen) bool {
					return s.statuses[actionSkippedCap] && s.facts == 1 && s.restarts == 1 && s.statuses[actionFailed]
				},
			},
			{
				name: "the default cap is three",
				rule: modelRule{lists: map[fireKind][]modelAction{fireWhileTrue: {{label: "w", capKey: "k1", result: "ok"}}}},
				ops: []modelOp{call(fireWhileTrue, 0), call(fireWhileTrue, 0), call(fireWhileTrue, 0),
					call(fireWhileTrue, 0)},
				reach: func(s modelSeen) bool { return s.statuses[actionSkippedCap] },
			},
			{
				name: "guards: one that holds, one that does not, one that is broken; a deny stops the rest",
				rule: modelRule{lists: map[fireKind][]modelAction{fireEntry: {
					{label: "a", capKey: "k1", result: "ok", guard: "holds", limit: intRef(0)},
					{label: "b", capKey: "k2", result: "ok", guard: "fails to hold", limit: intRef(0)},
					{label: "c", capKey: "k2", result: "deny", guard: "broken", limit: intRef(0)},
					{label: "d", capKey: "k3", result: "deny", limit: intRef(0)},
				}, fireExit: {step("x1", "k1", "deny"), step("x2", "k2", "ok")}}},
				ops: []modelOp{call(fireEntry, 0), call(fireExit, 0)},
				reach: func(s modelSeen) bool {
					return s.statuses[actionSkippedWhen] && s.statuses[actionGuardFailed] && s.statuses[actionDenied] &&
						s.statuses[actionNotReached]
				},
			},
			{
				name: "a recovery falls back to on_enter under rerun_on_recovery; cron has no cap",
				rule: modelRule{rerunOnRecovery: true, lists: map[fireKind][]modelAction{
					fireEntry: {{label: "e", capKey: "k1", result: "ok", limit: intRef(1)}},
					fireCron:  {{label: "c", capKey: "k1", result: "ok", limit: intRef(1)}},
				}},
				ops:   []modelOp{call(fireRecovery, 0), call(fireCron, 0), call(fireCron, 0), call(fireRecovery, 0)},
				reach: func(s modelSeen) bool { return s.statuses[actionSkippedCap] && s.statuses[actionRan] },
			},
			{
				name: "cron guards: one that holds, one that does not, one that is broken",
				rule: modelRule{lists: map[fireKind][]modelAction{fireCron: {
					{label: "a", capKey: "k1", result: "ok", guard: "holds"},
					{label: "b", capKey: "k2", result: "ok", guard: "fails to hold"},
					{label: "c", capKey: "k3", result: "ok", guard: "broken"},
				}}},
				ops: []modelOp{call(fireCron, 0)},
				reach: func(s modelSeen) bool {
					return s.statuses[actionRan] && s.statuses[actionSkippedWhen] && s.statuses[actionGuardFailed]
				},
			},
			{
				name: "two keys keep their own state",
				rule: modelRule{cooldown: time.Minute, everyN: 2, lists: map[fireKind][]modelAction{
					fireEntry: {{label: "e", capKey: "k1", result: "ok", limit: intRef(1)}},
				}},
				ops: []modelOp{{kind: fireEntry}, {kind: fireEntry}, {kind: fireEntry, entity: 1},
					{kind: fireEntry, entity: 1}, {kind: fireEntry, advance: time.Minute}, {kind: fireEntry}},
				reach: func(s modelSeen) bool { return s.gates[gateEveryN] && s.statuses[actionSkippedCap] },
			},
		}
		for _, w := range witnesses {
			seen := checkFireHistory(t, w.rule, w.ops)
			if !w.reach(seen) {
				t.Fatalf("witness %q did not reach what it is named for: %+v", w.name, seen)
			}
		}
	})

	t.Run("generated", func(t *testing.T) {
		action := func(label string) *rapid.Generator[modelAction] {
			return rapid.Custom(func(rt *rapid.T) modelAction {
				a := modelAction{
					label:  label,
					capKey: rapid.SampledFrom([]string{"k1", "k2", "k3"}).Draw(rt, label+" cap key"),
					guard:  rapid.SampledFrom([]string{"", "", "holds", "fails to hold", "broken"}).Draw(rt, label+" guard"),
					result: rapid.SampledFrom([]string{"ok", "ok", "fail", "deny"}).Draw(rt, label+" result"),
				}
				switch rapid.IntRange(0, 3).Draw(rt, label+" cap") {
				case 1:
					a.limit = intRef(0)
				case 2:
					a.limit = intRef(1)
				case 3:
					a.limit = intRef(2)
				}
				return a
			})
		}
		rapid.Check(t, func(rt *rapid.T) {
			m := modelRule{
				cooldown: rapid.SampledFrom([]time.Duration{0, time.Minute}).Draw(rt, "cooldown"),
				everyN:   rapid.IntRange(0, 3).Draw(rt, "every N"),
				lists:    map[fireKind][]modelAction{},
			}
			for _, kind := range []fireKind{fireEntry, fireWhileTrue, fireRecovery, fireExit, fireCron} {
				n := rapid.IntRange(0, 3).Draw(rt, modelListKeys[kind]+" length")
				for i := range n {
					m.lists[kind] = append(m.lists[kind], action(fmt.Sprintf("%s%d", modelListKeys[kind], i)).Draw(rt, "action"))
				}
			}
			m.rerunOnRecovery = len(m.lists[fireEntry]) > 0 && rapid.Bool().Draw(rt, "rerun on recovery")
			op := rapid.Custom(func(rt *rapid.T) modelOp {
				if rapid.IntRange(0, 9).Draw(rt, "restart?") == 0 {
					return modelOp{restart: true}
				}
				return modelOp{
					kind:   rapid.SampledFrom([]fireKind{fireEntry, fireWhileTrue, fireRecovery, fireExit, fireCron}).Draw(rt, "kind"),
					entity: rapid.IntRange(0, 1).Draw(rt, "entity"),
					advance: rapid.SampledFrom([]time.Duration{0, 10 * time.Second, 30 * time.Second, 59 * time.Second,
						time.Minute, 2 * time.Minute}).Draw(rt, "advance"),
				}
			})
			checkFireHistory(rt, m, rapid.SliceOfN(op, 1, 25).Draw(rt, "history"))
		})
	})
}
