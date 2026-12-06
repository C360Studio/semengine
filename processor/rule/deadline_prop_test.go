package rule

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/message"
)

// Requirements: rule-firing/"A deadline runs once while the entry still
// holds" and rule-processor/"A firing waits for the entity path", as the
// record step and the firing decision meet them.
//
// The law: over any history of one deadline rule for one entity, made of
// writes the entity path evaluates at once, writes it has not evaluated yet,
// catch-ups that evaluate them, recoveries at bootstrap, and deliveries of any
// firing armed so far or of the last one again, each delivery comes to the
// outcome a reference model written from those requirements says: stale for
// a missing or nonmatching record or a pending-pair mismatch; waiting for an
// otherwise current firing while the entity's revision is ahead of the
// record's; and fired, running on_deadline once, for a caught-up current
// firing. Each write runs the list, and leaves the pending deadline, the
// model says. The model keeps stale, waiting and fired apart.

// The kinds of a deadline history's operations.
const (
	opWrite     = "write"     // a write the entity path evaluates at once
	opHold      = "hold"      // a write the entity path has not evaluated yet
	opCatchUp   = "catch up"  // the entity path evaluates the held write
	opRecover   = "recover"   // a bootstrap snapshot of the evaluated revision
	opDeliver   = "deliver"   // a delivery of an armed firing
	opRedeliver = "redeliver" // the last delivered firing, again
)

// deadlineOp is one operation of a deadline history.
type deadlineOp struct {
	kind    string
	matches bool          // for a write or a hold
	advance time.Duration // the clock moves first
	pick    int           // for a delivery: which armed firing, modulo how many
}

// deadlineModel is the reference model: the entity as written and as the
// entity path last evaluated it, and the rule's record.
type deadlineModel struct {
	written   uint64 // the entity's current revision
	evaluated uint64 // the revision the entity path last evaluated; 0 for none
	held      *bool  // the held write's match, nil when none is held
	level     int    // the evaluated revision's level, for the actions' entity
	record    bool   // whether a record exists
	matching  bool
	source    uint64 // the record's revision
	pending   *PendingDeadline
}

// deadlineSeen is what a history reached.
type deadlineSeen struct {
	outcomes map[deadlineOutcome]int
	// sameDueStale counts deliveries of an earlier entry's firing, stale, while
	// a later entry with the same due time was pending and stayed pending.
	sameDueStale int
}

const deadlineHistoryRule = `{"id": "linger", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "deadline": "10m",
  "on_enter": [{"type": "test_step", "id": "enter", "label": "enter", "max_iterations": 0}],
  "while_true": [{"type": "test_step", "id": "while", "label": "while", "max_iterations": 0}],
  "on_exit": [{"type": "test_step", "id": "exit", "label": "exit", "max_iterations": 0}],
  "on_recovery": [{"type": "test_step", "id": "recover", "label": "recover", "max_iterations": 0}],
  "on_deadline": [{"type": "test_step", "id": "late", "label": "late", "max_iterations": 0}]}`

// deadlineHistory is one run of a history: the harness, the model, and what
// the run has armed, delivered and reached so far.
type deadlineHistory struct {
	t     *testing.T
	f     failer
	h     *evalHarness
	armer *fakeArmer
	r     *Rule
	id    string
	now   time.Time
	m     deadlineModel
	armed []PendingDeadline
	last  *PendingDeadline
	seen  deadlineSeen
}

// deadlineHistoryLength is the history rule's deadline.
const deadlineHistoryLength = 10 * time.Minute

// checkDeadlineHistory runs ops through the record step and the firing
// decision, over records stored as the state tracker stores them, and fails
// on the first operation whose outcome, actions or pending deadline differ
// from the model's.
func checkDeadlineHistory(t *testing.T, rt *rapid.T, ops []deadlineOp) deadlineSeen {
	var f failer = t
	if rt != nil {
		f = rt
	}
	f.Helper()
	h, armer := newDeadlineHarness(t)
	run := &deadlineHistory{t: t, f: f, h: h, armer: armer, r: h.load(t, deadlineHistoryRule), id: droneID(t),
		now: fireAt, seen: deadlineSeen{outcomes: map[deadlineOutcome]int{}}}
	for i, op := range ops {
		run.step(fmt.Sprintf("op %d (%s)", i, op.kind), op)
	}
	return run.seen
}

// levelOf is the level a write that matches or not stores.
func levelOf(matches bool) int {
	if matches {
		return 3
	}
	return 1
}

// step runs one operation and checks the stored record against the model.
func (d *deadlineHistory) step(where string, op deadlineOp) {
	d.f.Helper()
	m := &d.m
	d.now = d.now.Add(op.advance)
	switch op.kind {
	case opWrite:
		m.written++
		m.held = nil
		d.evaluate(where, m.written, levelOf(op.matches), false)
	case opHold:
		m.written++
		matches := op.matches
		m.held = &matches
	case opCatchUp:
		if m.held == nil {
			return
		}
		matches := *m.held
		m.held = nil
		d.evaluate(where, m.written, levelOf(matches), false)
	case opRecover:
		if m.held != nil || !m.record || !m.matching {
			return
		}
		d.evaluate(where, m.evaluated, m.level, true)
	case opDeliver, opRedeliver:
		d.deliver(where, op)
	}
	if len(d.armer.take()) > 0 && op.kind != opWrite && op.kind != opCatchUp {
		d.f.Fatalf("%s: armed a timer without an entry", where)
	}
	rec, ok := d.h.record(d.t, d.r, d.id)
	if ok != m.record {
		d.f.Fatalf("%s: record stored %t, want %t", where, ok, m.record)
	}
	switch {
	case m.pending == nil && rec.PendingDeadline != nil:
		d.f.Fatalf("%s: pending %+v, want none", where, *rec.PendingDeadline)
	case m.pending != nil && (rec.PendingDeadline == nil ||
		rec.PendingDeadline.EntityRevision != m.pending.EntityRevision || !rec.PendingDeadline.Due.Equal(m.pending.Due)):
		d.f.Fatalf("%s: pending %+v, want %+v", where, rec.PendingDeadline, *m.pending)
	}
}

// evaluate runs the entity path's evaluation of revision rev at level and
// checks the list it ran against the model's.
func (d *deadlineHistory) evaluate(where string, rev uint64, level int, bootstrap bool) {
	d.f.Helper()
	m := &d.m
	ev := evaluation{key: d.id, entity: entityWith(d.id, message.Triple{Predicate: conditionPredicate, Object: level}),
		revision: rev, now: d.now, bootstrap: bootstrap}
	if _, err := d.h.evaluate(d.t, d.r, ev); err != nil {
		d.f.Fatalf("%s: evaluate: %v", where, err)
	}
	var want []string
	matches := level >= 2
	switch {
	case bootstrap:
		want = []string{"recover"}
	case (!m.record || !m.matching) && matches:
		want = []string{"enter"}
		m.pending = &PendingDeadline{EntityRevision: rev, Due: d.now.Add(deadlineHistoryLength)}
		d.armed = append(d.armed, *m.pending)
	case m.record && m.matching && matches:
		want = []string{"while"}
	case m.record && m.matching && !matches:
		want = []string{"exit"}
		m.pending = nil
	}
	m.record, m.matching, m.source, m.evaluated, m.level = true, matches, rev, rev, level
	if got := d.h.steps.take(); !slices.Equal(got, want) {
		d.f.Fatalf("%s: ran %v, want %v", where, got, want)
	}
}

// deliver decides a delivery of an armed firing, or of the last one again,
// runs on_deadline when it fires, and checks both against the model.
func (d *deadlineHistory) deliver(where string, op deadlineOp) {
	d.f.Helper()
	m := &d.m
	var firing PendingDeadline
	switch {
	case op.kind == opDeliver && len(d.armed) > 0:
		firing = d.armed[op.pick%len(d.armed)]
	case op.kind == opRedeliver && d.last != nil:
		firing = *d.last
	default:
		return
	}
	d.last = &firing
	want := outcomeFire
	switch {
	case !m.record || !m.matching || m.pending == nil || m.pending.EntityRevision != firing.EntityRevision ||
		!m.pending.Due.Equal(firing.Due):
		want = outcomeStale
	case m.written > m.source:
		want = outcomeWaiting
	}
	sameDue := want == outcomeStale && m.pending != nil && m.pending.Due.Equal(firing.Due) &&
		m.pending.EntityRevision != firing.EntityRevision

	var saved *MatchState
	if rec, ok := d.h.record(d.t, d.r, d.id); ok {
		saved = &rec
	}
	fired := deadlineFiring{RuleID: "linger", EntityID: d.id, EntityRevision: firing.EntityRevision, Due: firing.Due}
	got := deadlineVerdict(d.r, saved, fired, m.written)
	if got != want {
		d.f.Fatalf("%s: firing %+v came to %d, want %d (model %+v)", where, firing, got, want, *m)
	}
	var wantRan []string
	if got == outcomeFire {
		entity := entityWith(d.id, message.Triple{Predicate: conditionPredicate, Object: m.level})
		var attempted bool
		next, _, err := d.h.executor.runDeadline(d.t.Context(), d.r, *saved, entity, d.now, &attempted)
		if err != nil {
			d.f.Fatalf("%s: run on_deadline: %v", where, err)
		}
		d.h.put(d.t, next)
		m.pending = nil
		wantRan = []string{"late"}
	}
	if ran := d.h.steps.take(); !slices.Equal(ran, wantRan) {
		d.f.Fatalf("%s: ran %v, want %v", where, ran, wantRan)
	}
	d.seen.outcomes[got]++
	if sameDue {
		d.seen.sameDueStale++
	}
}

func TestDeadlineHistories(t *testing.T) {
	write := func(matches bool) deadlineOp {
		return deadlineOp{kind: opWrite, matches: matches, advance: time.Second}
	}
	t.Run("named witnesses", func(t *testing.T) {
		witnesses := []struct {
			name  string
			ops   []deadlineOp
			reach func(deadlineSeen) bool
		}{
			{
				name: "re-entry with the same due time: the prior firing, delivered first, leaves the new entry pending",
				ops: []deadlineOp{write(true), {kind: opWrite, matches: false}, {kind: opWrite, matches: true},
					{kind: opDeliver, pick: 0}, {kind: opDeliver, pick: 1}},
				reach: func(s deadlineSeen) bool { return s.sameDueStale == 1 && s.outcomes[outcomeFire] == 1 },
			},
			{
				name: "catch-up with a still-matching write: wait, then fire once",
				ops: []deadlineOp{write(true), {kind: opHold, matches: true}, {kind: opDeliver},
					{kind: opCatchUp}, {kind: opRedeliver}, {kind: opRedeliver}},
				reach: func(s deadlineSeen) bool {
					return s.outcomes[outcomeWaiting] == 1 && s.outcomes[outcomeFire] == 1 && s.outcomes[outcomeStale] == 1
				},
			},
			{
				name: "catch-up with an exit: wait, then stale",
				ops: []deadlineOp{write(true), {kind: opHold, matches: false}, {kind: opDeliver},
					{kind: opCatchUp}, {kind: opRedeliver}},
				reach: func(s deadlineSeen) bool {
					return s.outcomes[outcomeWaiting] == 1 && s.outcomes[outcomeStale] == 1 && s.outcomes[outcomeFire] == 0
				},
			},
			{
				name:  "recovery keeps the pending deadline, and a duplicate is stale",
				ops:   []deadlineOp{write(true), {kind: opRecover}, {kind: opDeliver}, {kind: opRedeliver}},
				reach: func(s deadlineSeen) bool { return s.outcomes[outcomeFire] == 1 && s.outcomes[outcomeStale] == 1 },
			},
		}
		for _, w := range witnesses {
			seen := checkDeadlineHistory(t, nil, w.ops)
			if !w.reach(seen) {
				t.Fatalf("witness %q did not reach what it is named for: %+v", w.name, seen)
			}
		}
	})

	t.Run("generated", func(t *testing.T) {
		op := rapid.Custom(func(rt *rapid.T) deadlineOp {
			return deadlineOp{
				kind: rapid.SampledFrom([]string{opWrite, opWrite, opHold, opCatchUp, opRecover, opDeliver, opDeliver,
					opRedeliver}).Draw(rt, "kind"),
				matches: rapid.Bool().Draw(rt, "matches"),
				advance: rapid.SampledFrom([]time.Duration{0, 0, time.Second, 10 * time.Minute}).Draw(rt, "advance"),
				pick:    rapid.IntRange(0, 7).Draw(rt, "pick"),
			}
		})
		rapid.Check(t, func(rt *rapid.T) {
			checkDeadlineHistory(t, rt, rapid.SliceOfN(op, 1, 30).Draw(rt, "history"))
		})
	})
}
