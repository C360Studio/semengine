package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// Requirements: rule-firing/"An evaluation runs the list its transition
// selects", "A replayed revision changes nothing" and "A gated entry waits for
// a later evaluation", as the record step meets them, with "The gates run in
// one order" through fire.
//
// The law: over any history of evaluations of one rule for two keys, each
// matching or not, at a revision newer than, equal to or older than the saved
// one or at 0, live or at bootstrap, with a lifecycle lookup that may fail,
// the record step runs the list, and leaves the stored record, that a
// reference model written from those requirements does. The model holds, per
// key, the saved record: whether there is one, its match, last transition and
// its time, revision, last check, iteration, the previous value of the field a
// guard watches, and the firing state, which fire's model (modelRule.step)
// moves. Each step reads the stored record back as the store would.
//
// The generator draws entity rules with a cooldown or none,
// fire_every_n_events 0 to 3, rerun_on_recovery, and up to two actions on each
// of on_enter, while_true, on_recovery and on_exit, each with a guard that
// holds, does not hold, cannot be evaluated, holds only on the first entry
// ($state.iteration), holds only when the watched field changed to "b"
// ($prev.*), or is absent. Each named witness runs through the same check
// before the generated run.

// recordGuards are the guards of an entity model rule. "first entry" reads
// the record the actions get, "changed" the previous value it saved.
var recordGuards = map[string]string{
	"holds":         `[{"field": "$state.iteration", "operator": "gte", "value": 0}]`,
	"fails to hold": `[{"field": "$state.iteration", "operator": "lt", "value": 0}]`,
	// length_eq cannot read "abc" as a length, so the guard has no answer.
	"broken":      `[{"field": "test.status.level", "operator": "length_eq", "value": "abc"}]`,
	"first entry": `[{"field": "$state.iteration", "operator": "eq", "value": 1}]`,
	"changed":     `[{"field": "test.private.status", "operator": "transition", "value": "b"}]`,
}

// recordOp is one evaluation of a history.
type recordOp struct {
	entity      int    // 0 or 1
	matches     bool   // test.status.level 3, else 1
	status      string // test.private.status: "a" or "b"
	revision    string // "newer", "same", "older" or "zero", against the saved revision
	bootstrap   bool
	lookupFails bool // the lifecycle lookup fails, classified transient
	advance     time.Duration
}

// recordModelKey is the model's saved record for one key.
type recordModelKey struct {
	saved          bool
	matching       bool
	lastTransition string
	transitionAt   time.Time
	revision       uint64
	lastChecked    time.Time
	iteration      int
	// status is the saved previous value of test.private.status; "" when the
	// record holds none.
	status string
	fire   modelKey
}

// recordModelStep is what the model says one evaluation does.
type recordModelStep struct {
	failed bool     // the step returns an error
	saves  bool     // the stored record changes
	kind   fireKind // the list fired, 0 for none
	fire   modelStep
}

func (k recordModelKey) clone() recordModelKey {
	out := k
	out.fire.iterations = maps.Clone(k.fire.iterations)
	out.fire.reported = maps.Clone(k.fire.reported)
	return out
}

// revisionFor gives the revision op names against k's saved one.
func revisionFor(op recordOp, k recordModelKey) uint64 {
	switch op.revision {
	case "newer":
		return k.revision + 1
	case "same":
		return k.revision
	case "older":
		if k.revision > 0 {
			return k.revision - 1
		}
	}
	return 0
}

// watches reports whether any action of m guards on the watched field, so
// its previous value is saved.
func (m modelRule) watches() bool {
	for _, list := range m.lists {
		for _, a := range list {
			if a.guard == "changed" {
				return true
			}
		}
	}
	return false
}

// evaluate applies op at now to k, as the requirements say the record step
// does, and says what it does.
func (m modelRule) evaluate(k *recordModelKey, op recordOp, now time.Time) recordModelStep {
	rev := revisionFor(op, *k)
	optedIn := len(m.lists[fireRecovery]) > 0 || (m.rerunOnRecovery && len(m.lists[fireEntry]) > 0)
	recoverable := op.bootstrap && k.saved && k.matching && optedIn
	// A revision above 0 at or below a saved one above 0 changes nothing,
	// except an admitted bootstrap snapshot at the saved revision of a saved
	// match, for a rule that opted in, that still matches.
	replayed := rev > 0 && k.revision > 0 && rev <= k.revision
	if replayed && (rev < k.revision || !recoverable) {
		return recordModelStep{}
	}
	// A failure before any action changes nothing. Whether a recoverable
	// snapshot still matches is known only once its lookup answered.
	if op.lookupFails {
		return recordModelStep{failed: true}
	}
	if replayed && !op.matches {
		return recordModelStep{}
	}

	var kind fireKind
	switch {
	case !k.matching && op.matches:
		kind = fireEntry
	case k.matching && !op.matches:
		kind = fireExit
	case op.matches && recoverable:
		kind = fireRecovery
	case op.matches:
		kind = fireWhileTrue
	}

	next := k.clone()
	next.saved, next.matching, next.revision, next.lastChecked = true, op.matches, rev, now
	next.status = ""
	if m.watches() {
		next.status = op.status
	}
	switch kind {
	case fireEntry, fireRecovery:
		next.iteration++
		next.lastTransition, next.transitionAt = "entered", now
	case fireExit:
		next.lastTransition, next.transitionAt = "exited", now
	}
	if kind == 0 {
		*k = next
		return recordModelStep{saves: true}
	}

	holds := func(guard string) bool {
		switch guard {
		case "holds":
			return true
		case "first entry":
			return next.iteration == 1
		case "changed":
			return op.status == "b" && k.status != "" && k.status != "b"
		}
		return false
	}
	fire := m.step(&next.fire, kind, now, holds)
	switch {
	case fire.heldBy == gateCooldown:
		return recordModelStep{kind: kind, fire: fire}
	case fire.heldBy == gateEveryN && kind == fireEntry:
		k.saved, k.revision, k.lastChecked, k.fire = true, rev, now, next.fire
		return recordModelStep{saves: true, kind: kind, fire: fire}
	}
	*k = next
	return recordModelStep{saves: true, kind: kind, fire: fire}
}

// recordSeen records which model outcomes a history reached, so a witness can
// say it reached what it is named for.
type recordSeen struct {
	kinds      map[fireKind]bool
	unchanged  int // replays that changed nothing
	failed     int
	unrecorded int // entries every-N stopped
	held       int // calls cooldown held
	statuses   map[actionStatus]bool
	// recoveredAfterFailure counts recoveries of a key whose previous
	// evaluation failed.
	recoveredAfterFailure int
}

// checkRecordHistory runs ops against the record step and against the model
// and fails at the first step where they differ.
func checkRecordHistory(t failer, m modelRule, ops []recordOp) recordSeen {
	t.Helper()
	declareTestPredicates()
	steps := &stepHandler{}
	h, err := NewHandlers(map[string]ActionHandler{stepType: steps}, HandlerConfig{TripleWrites: true, LifecycleActions: true})
	if err != nil {
		t.Fatalf("handlers: %v", err)
	}
	manager := &failingLookup{fakeLifecycleManager: newFakeManager()}
	executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{},
		triples: &standInTriples{}, lifecycle: manager})
	if err != nil {
		t.Fatalf("executor: %v", err)
	}
	m.onEntities = true
	def, err := DecodeDefinition([]byte(m.ruleJSON()), decodeSource)
	if err != nil {
		t.Fatalf("decode %s: %v", m.ruleJSON(), err)
	}
	r, err := Load(def, decodeSource, h)
	if err != nil {
		t.Fatalf("load %s: %v", m.ruleJSON(), err)
	}

	entities := []string{modelEntity("a"), modelEntity("b")}
	stored := make([][]byte, len(entities))
	models := make([]recordModelKey, len(entities))
	for i := range models {
		models[i].fire = modelKey{iterations: map[string]int{}, reported: map[string]bool{}}
	}
	lastFailed := make([]bool, len(entities))
	seen := recordSeen{kinds: map[fireKind]bool{}, statuses: map[actionStatus]bool{}}
	now := fireAt
	transient := errs.Classified(errs.ErrorTransient, errors.New("lookup unavailable"))

	for i, op := range ops {
		now = now.Add(op.advance)
		key := &models[op.entity]
		rev := revisionFor(op, *key)
		before := key.clone()
		want := m.evaluate(key, op, now)

		var saved *MatchState
		if stored[op.entity] != nil {
			var rec MatchState
			if err := json.Unmarshal(stored[op.entity], &rec); err != nil {
				t.Fatalf("decode stored record: %v", err)
			}
			saved = &rec
		}
		manager.fail = nil
		if op.lookupFails {
			manager.fail = []error{transient}
		}
		id := entities[op.entity]
		level := 1
		if op.matches {
			level = 3
		}
		ev := evaluation{key: id, entity: entityWith(id,
			message.Triple{Predicate: conditionPredicate, Object: level},
			message.Triple{Predicate: structuralPredicate, Object: op.status}),
			revision: rev, bootstrap: op.bootstrap, now: now}
		got, err := executor.recordStep(context.Background(), r, saved, ev)

		where := fmt.Sprintf("step %d (%+v, revision %d) of %v on rule %s", i, op, rev, ops, m.ruleJSON())
		if err != nil && !errors.Is(err, transient) {
			t.Fatalf("%s: error %v does not hold the lookup's", where, err)
		}
		checkRecordStep(t, where, got, err != nil, steps.take(), want)
		if got.save != nil {
			data, err := json.Marshal(*got.save)
			if err != nil {
				t.Fatalf("%s: encode: %v", where, err)
			}
			stored[op.entity] = data
		}
		checkStoredRecord(t, where, stored[op.entity], id, *key)

		seen.kinds[want.kind] = true
		if !want.saves && !want.failed && want.kind == 0 {
			seen.unchanged++
		}
		if want.failed {
			seen.failed++
		}
		if want.fire.heldBy == gateEveryN && want.kind == fireEntry {
			seen.unrecorded++
		}
		if want.fire.heldBy == gateCooldown {
			seen.held++
		}
		for _, s := range want.fire.statuses {
			seen.statuses[s] = true
		}
		if want.kind == fireRecovery && lastFailed[op.entity] && before.saved {
			seen.recoveredAfterFailure++
		}
		lastFailed[op.entity] = want.failed
	}
	return seen
}

// checkRecordStep fails unless one step's result, whether it failed and the
// handlers it ran are what the model says.
func checkRecordStep(t failer, where string, got recorded, failed bool, ran []string, want recordModelStep) {
	t.Helper()
	switch gotStatuses := statuses(got.fired); {
	case failed != want.failed:
		t.Fatalf("%s: failed %v, model %v", where, failed, want.failed)
	case (got.save != nil) != want.saves:
		t.Fatalf("%s: saves %v, model %v", where, got.save != nil, want.saves)
	case got.kind != want.kind:
		t.Fatalf("%s: kind %d, model %d", where, got.kind, want.kind)
	case got.fired.heldBy != want.fire.heldBy:
		t.Fatalf("%s: held by %d, model %d", where, got.fired.heldBy, want.fire.heldBy)
	case !slices.Equal(gotStatuses, want.fire.statuses):
		t.Fatalf("%s: statuses %v, model %v", where, gotStatuses, want.fire.statuses)
	case !slices.Equal(ran, want.fire.ran):
		t.Fatalf("%s: handlers ran %v, model %v", where, ran, want.fire.ran)
	}
}

// checkStoredRecord fails unless the record stored for key says what the
// model's saved record does.
func checkStoredRecord(t failer, where string, data []byte, key string, k recordModelKey) {
	t.Helper()
	if !k.saved {
		if data != nil {
			t.Fatalf("%s: a record is stored, the model holds none", where)
		}
		return
	}
	if data == nil {
		t.Fatalf("%s: no record is stored, the model holds one", where)
	}
	var rec MatchState
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatalf("%s: decode: %v", where, err)
	}
	var wantFields map[string]string
	if k.status != "" {
		wantFields = map[string]string{structuralPredicate: k.status}
	}
	switch {
	case rec.RuleID != "model" || rec.EntityKey != key:
		t.Fatalf("%s: record for %s/%s", where, rec.RuleID, rec.EntityKey)
	case rec.IsMatching != k.matching:
		t.Fatalf("%s: IsMatching %v, model %v", where, rec.IsMatching, k.matching)
	case rec.LastTransition != k.lastTransition:
		t.Fatalf("%s: LastTransition %q, model %q", where, rec.LastTransition, k.lastTransition)
	case !rec.TransitionAt.Equal(k.transitionAt):
		t.Fatalf("%s: TransitionAt %v, model %v", where, rec.TransitionAt, k.transitionAt)
	case rec.SourceRevision != k.revision:
		t.Fatalf("%s: SourceRevision %d, model %d", where, rec.SourceRevision, k.revision)
	case !rec.LastChecked.Equal(k.lastChecked):
		t.Fatalf("%s: LastChecked %v, model %v", where, rec.LastChecked, k.lastChecked)
	case rec.Iteration != k.iteration:
		t.Fatalf("%s: Iteration %d, model %d", where, rec.Iteration, k.iteration)
	case !maps.Equal(rec.FieldValues, wantFields):
		t.Fatalf("%s: FieldValues %v, model %v", where, rec.FieldValues, wantFields)
	case !rec.FiredAt.Equal(k.fire.firedAt):
		t.Fatalf("%s: FiredAt %v, model %v", where, rec.FiredAt, k.fire.firedAt)
	case rec.MatchCount != k.fire.matchCount:
		t.Fatalf("%s: MatchCount %d, model %d", where, rec.MatchCount, k.fire.matchCount)
	case !maps.Equal(nonZero(rec.ActionIterations), nonZero(k.fire.iterations)):
		t.Fatalf("%s: ActionIterations %v, model %v", where, rec.ActionIterations, k.fire.iterations)
	case !slices.Equal(rec.ReportedCaps, slices.Sorted(maps.Keys(k.fire.reported))):
		t.Fatalf("%s: ReportedCaps %v, model %v", where, rec.ReportedCaps, k.fire.reported)
	}
}

func TestRecordModel(t *testing.T) {
	eval := func(matches bool, revision string) recordOp {
		return recordOp{matches: matches, status: "a", revision: revision}
	}
	boot := func(op recordOp) recordOp { op.bootstrap = true; return op }
	step := func(label, capKey, guard string) modelAction {
		return modelAction{label: label, capKey: capKey, result: "ok", guard: guard, limit: intRef(0)}
	}
	everyList := map[fireKind][]modelAction{
		fireEntry: {step("e", "k1", "")}, fireWhileTrue: {step("w", "k2", "")},
		fireRecovery: {step("r", "k3", "")}, fireExit: {step("x", "k4", "")},
	}

	t.Run("witnesses", func(t *testing.T) {
		witnesses := []struct {
			name  string
			rule  modelRule
			ops   []recordOp
			reach func(recordSeen) bool
		}{
			{
				name: "enter, while_true, exit and none, the transition kept",
				rule: modelRule{lists: everyList},
				ops: []recordOp{eval(true, "newer"), eval(true, "newer"), eval(false, "newer"),
					eval(false, "newer")},
				reach: func(s recordSeen) bool {
					return s.kinds[fireEntry] && s.kinds[fireWhileTrue] && s.kinds[fireExit] && s.kinds[0]
				},
			},
			{
				name: "the saved revision and an older one change nothing; revision 0 is not guarded",
				rule: modelRule{lists: everyList},
				ops: []recordOp{eval(true, "newer"), eval(true, "newer"), eval(true, "same"), eval(false, "older"),
					eval(true, "zero"), eval(false, "newer"), eval(true, "same")},
				reach: func(s recordSeen) bool { return s.unchanged >= 3 && s.kinds[fireExit] },
			},
			{
				name: "an admitted bootstrap at the saved revision recovers; a live one and an older one do not",
				rule: modelRule{lists: everyList},
				ops: []recordOp{eval(true, "newer"), eval(true, "newer"), eval(true, "same"),
					boot(eval(true, "older")), boot(eval(true, "same")), boot(eval(false, "same"))},
				reach: func(s recordSeen) bool { return s.kinds[fireRecovery] && s.unchanged >= 3 },
			},
			{
				name: "a rule that did not opt in recovers nothing",
				rule: modelRule{lists: map[fireKind][]modelAction{fireEntry: {step("e", "k1", "")},
					fireWhileTrue: {step("w", "k2", "")}}},
				ops:   []recordOp{eval(true, "newer"), boot(eval(true, "same")), boot(eval(true, "newer"))},
				reach: func(s recordSeen) bool { return !s.kinds[fireRecovery] && s.unchanged == 1 && s.kinds[fireWhileTrue] },
			},
			{
				name: "every-N stops an entry without recording it; a cooldown hold saves nothing",
				rule: modelRule{everyN: 2, cooldown: time.Minute, lists: everyList},
				ops: []recordOp{eval(true, "newer"), eval(true, "newer"), eval(false, "newer"), eval(true, "newer"),
					eval(true, "newer"), {matches: true, status: "a", revision: "newer", advance: time.Minute}},
				reach: func(s recordSeen) bool { return s.unrecorded >= 1 && s.held >= 1 && s.kinds[fireEntry] },
			},
			{
				name: "a failed lookup changes nothing, and the same snapshot then recovers",
				rule: modelRule{lists: everyList},
				ops: []recordOp{eval(true, "newer"), {matches: true, status: "a", revision: "same", bootstrap: true,
					lookupFails: true}, boot(eval(true, "same"))},
				reach: func(s recordSeen) bool { return s.failed == 1 && s.recoveredAfterFailure == 1 },
			},
			{
				name: "guards read the record the actions get and the value it saved",
				rule: modelRule{lists: map[fireKind][]modelAction{
					fireEntry:     {step("first", "k1", "first entry")},
					fireWhileTrue: {step("moved", "k2", "changed")},
					fireExit:      {step("x", "k3", "")},
				}},
				ops: []recordOp{eval(true, "newer"), eval(true, "newer"),
					{matches: true, status: "b", revision: "newer"}, {matches: true, status: "b", revision: "newer"},
					eval(false, "newer"), eval(true, "newer")},
				reach: func(s recordSeen) bool { return s.statuses[actionRan] && s.statuses[actionSkippedWhen] },
			},
			{
				name: "a guard that cannot be evaluated is a failure, and the record is saved",
				rule: modelRule{lists: map[fireKind][]modelAction{fireEntry: {step("broken", "k1", "broken"),
					step("next", "k2", "")}}},
				ops:   []recordOp{eval(true, "newer"), eval(true, "newer")},
				reach: func(s recordSeen) bool { return s.statuses[actionGuardFailed] && s.statuses[actionRan] },
			},
		}
		for _, w := range witnesses {
			seen := checkRecordHistory(t, w.rule, w.ops)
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
					guard: rapid.SampledFrom([]string{"", "", "holds", "fails to hold", "broken", "first entry",
						"changed"}).Draw(rt, label+" guard"),
					result: rapid.SampledFrom([]string{"ok", "ok", "fail", "deny"}).Draw(rt, label+" result"),
				}
				switch rapid.IntRange(0, 2).Draw(rt, label+" cap") {
				case 1:
					a.limit = intRef(0)
				case 2:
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
			for _, kind := range []fireKind{fireEntry, fireWhileTrue, fireRecovery, fireExit} {
				n := rapid.IntRange(0, 2).Draw(rt, modelListKeys[kind]+" length")
				for i := range n {
					m.lists[kind] = append(m.lists[kind], action(fmt.Sprintf("%s%d", modelListKeys[kind], i)).Draw(rt, "action"))
				}
			}
			m.rerunOnRecovery = len(m.lists[fireEntry]) > 0 && rapid.Bool().Draw(rt, "rerun on recovery")
			op := rapid.Custom(func(rt *rapid.T) recordOp {
				return recordOp{
					entity:      rapid.IntRange(0, 1).Draw(rt, "entity"),
					matches:     rapid.Bool().Draw(rt, "matches"),
					status:      rapid.SampledFrom([]string{"a", "b"}).Draw(rt, "status"),
					revision:    rapid.SampledFrom([]string{"newer", "newer", "newer", "same", "older", "zero"}).Draw(rt, "revision"),
					bootstrap:   rapid.IntRange(0, 3).Draw(rt, "bootstrap?") == 0,
					lookupFails: rapid.IntRange(0, 7).Draw(rt, "lookup fails?") == 0,
					advance: rapid.SampledFrom([]time.Duration{0, 10 * time.Second, 30 * time.Second, 59 * time.Second,
						time.Minute, 2 * time.Minute}).Draw(rt, "advance"),
				}
			})
			checkRecordHistory(rt, m, rapid.SliceOfN(op, 1, 25).Draw(rt, "history"))
		})
	})
}
