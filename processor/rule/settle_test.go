package rule

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"pgregory.net/rapid"

	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// Requirement: rule-processor/"A JetStream message is settled by its rules'
// outcomes", as decide meets it.
//
// The law: for any rules' outcomes, in any load order, and either answer to
// "is this the last allowed delivery", decide settles the message as a
// reference model written from the settlement table does. A rule that failed
// otherwise than transiently before any action terminates the message, the
// first such rule naming the reason (panic, then a revision conflict, then a
// failed save after its own action, else invalid); only when every failure is
// transient before any action is there a retry, and then only when no rule of
// the message attempted an action (else partial) and another delivery is
// allowed (else exhausted); with no failure the message is acknowledged. The
// kind of settlement does not depend on the rule order. The generator draws up
// to five outcomes of eight kinds; each table row and the order law are run as
// named witnesses through the same check before the generated run.

// outcomeKind is one generated rule outcome.
type outcomeKind string

const (
	kindOK          outcomeKind = "ok"            // evaluated, no action
	kindActed       outcomeKind = "acted"         // evaluated, an action ran
	kindTransient   outcomeKind = "transient"     // a transient failure before any action
	kindInvalid     outcomeKind = "invalid"       // an invalid failure before any action
	kindUnknown     outcomeKind = "unclassified"  // an unclassified failure before any action
	kindSave        outcomeKind = "save"          // a failure after the rule's own action
	kindConflict    outcomeKind = "conflict"      // a save refused for a changed record
	kindPanicked    outcomeKind = "panic"         // the evaluation panicked
	kindTransientAc outcomeKind = "transient+act" // a transient failure after the rule's own action
)

var allKinds = []outcomeKind{kindOK, kindActed, kindTransient, kindInvalid, kindUnknown, kindSave, kindConflict,
	kindPanicked, kindTransientAc}

// outcomeOf builds the outcome of rule id for kind.
func outcomeOf(id string, kind outcomeKind) ruleOutcome {
	o := ruleOutcome{rule: &Rule{def: Definition{ID: id}}}
	acted := recorded{fired: fireResult{actions: []actionOutcome{{status: actionRan}}}}
	switch kind {
	case kindOK:
	case kindActed:
		o.step = acted
	case kindTransient:
		o.err = errs.WrapTransient(errors.New("read timed out"), "test", "decide", "read")
	case kindInvalid:
		o.err = errs.WrapInvalid(errors.New("unfilled template"), "test", "decide", "match")
	case kindUnknown:
		o.err = errors.New("no responders")
	case kindSave:
		o.step, o.err = acted, errors.New("save: no stream response")
	case kindConflict:
		o.step, o.err = acted, fmt.Errorf("save: %w", errs.ErrRevisionMismatch)
	case kindPanicked:
		o.panicked, o.err = true, errors.New("panicked")
	case kindTransientAc:
		o.step, o.err = acted, errs.WrapTransient(errors.New("save timed out"), "test", "decide", "save")
	}
	return o
}

// modelVerdict is the reference model's settlement: the decision, the reason
// and the index of the rule it names (-1 for none).
type modelVerdict struct {
	decision natsclient.DeliveryDecision
	reason   string
	rule     int
}

// modelDecide is the settlement table, read row by row.
func modelDecide(kinds []outcomeKind, last bool) modelVerdict {
	terminal := map[outcomeKind]string{
		kindPanicked: reasonPanic, kindConflict: reasonConflict, kindSave: reasonSave, kindTransientAc: reasonSave,
		kindInvalid: reasonInvalid, kindUnknown: reasonInvalid,
	}
	for i, k := range kinds {
		if reason, ok := terminal[k]; ok {
			return modelVerdict{natsclient.DeliveryDecisionTerminate, reason, i}
		}
	}
	transient := slices.Index(kinds, kindTransient)
	if transient < 0 {
		return modelVerdict{natsclient.DeliveryDecisionAck, "", -1}
	}
	if slices.Contains(kinds, kindActed) {
		return modelVerdict{natsclient.DeliveryDecisionTerminate, reasonPartial, transient}
	}
	if last {
		return modelVerdict{natsclient.DeliveryDecisionTerminate, reasonExhausted, transient}
	}
	return modelVerdict{natsclient.DeliveryDecisionRetry, reasonTransient, transient}
}

// checkDecide runs decide over kinds, in order and reversed, and fails t when
// it disagrees with the model or the kind of settlement depends on the order.
// It returns the model's verdict.
func checkDecide(t interface {
	Helper()
	Fatalf(string, ...any)
}, kinds []outcomeKind, last bool,
) modelVerdict {
	t.Helper()
	outcomes := make([]ruleOutcome, len(kinds))
	for i, k := range kinds {
		outcomes[i] = outcomeOf(fmt.Sprintf("r%d", i), k)
	}
	want := modelDecide(kinds, last)
	got := decide(outcomes, last)
	wantRule := ""
	if want.rule >= 0 {
		wantRule = fmt.Sprintf("r%d", want.rule)
	}
	if got.decision != want.decision || got.reason != want.reason || got.rule != wantRule {
		t.Fatalf("decide(%v, last %v) = %d %q %q, want %d %q %q",
			kinds, last, got.decision, got.reason, got.rule, want.decision, want.reason, wantRule)
	}
	if (got.decision == natsclient.DeliveryDecisionAck) != (got.cause == nil) {
		t.Fatalf("decide(%v, last %v): decision %d with cause %v", kinds, last, got.decision, got.cause)
	}
	reversed := slices.Clone(outcomes)
	slices.Reverse(reversed)
	if other := decide(reversed, last); other.decision != got.decision {
		t.Fatalf("decide(%v) is %d in load order and %d reversed", kinds, got.decision, other.decision)
	}
	return want
}

func TestDecide(t *testing.T) {
	t.Run("witnesses", func(t *testing.T) {
		for _, w := range []struct {
			name  string
			kinds []outcomeKind
			last  bool
			want  string
		}{
			{"every rule evaluated", []outcomeKind{kindOK, kindActed}, false, ""},
			{"no rule could read the payload", nil, false, ""},
			{"transient before any action", []outcomeKind{kindOK, kindTransient}, false, reasonTransient},
			{"transient on the last delivery", []outcomeKind{kindTransient}, true, reasonExhausted},
			{"a revision conflict", []outcomeKind{kindConflict}, false, reasonConflict},
			{"invalid before any action", []outcomeKind{kindInvalid}, false, reasonInvalid},
			{"unclassified before any action", []outcomeKind{kindUnknown}, false, reasonInvalid},
			{"a save failed after the action", []outcomeKind{kindSave}, false, reasonSave},
			{"a transient save after the action", []outcomeKind{kindTransientAc}, false, reasonSave},
			{"a panic", []outcomeKind{kindPanicked, kindOK}, false, reasonPanic},
			{"transient with an action elsewhere", []outcomeKind{kindActed, kindTransient}, false, reasonPartial},
			{"precedence, transient first", []outcomeKind{kindTransient, kindInvalid}, false, reasonInvalid},
			{"precedence, invalid first", []outcomeKind{kindInvalid, kindTransient}, false, reasonInvalid},
			{"the first terminal rule names the reason", []outcomeKind{kindSave, kindPanicked}, false, reasonSave},
		} {
			if got := checkDecide(t, w.kinds, w.last); got.reason != w.want {
				t.Fatalf("witness %q reached %q, not %q", w.name, got.reason, w.want)
			}
		}
	})

	t.Run("generated", func(t *testing.T) {
		rapid.Check(t, func(rt *rapid.T) {
			kinds := rapid.SliceOfN(rapid.SampledFrom(allKinds), 0, 5).Draw(rt, "outcomes")
			checkDecide(rt, kinds, rapid.Bool().Draw(rt, "last delivery"))
		})
	})
}

// TestLiveDeliveryLimit: a given max_live_deliveries is the limit; omitted,
// it is twice the input's max_ack_pending, the server's 1000 when the port
// gives none.
func TestLiveDeliveryLimit(t *testing.T) {
	one, five := 1, 5
	for _, c := range []struct {
		setting       *int
		maxAckPending int
		want          int
	}{
		{&one, 10, 1},
		{&five, 0, 5},
		{nil, 10, 20},
		{nil, 0, 2000},
	} {
		if got := liveDeliveryLimit(c.setting, c.maxAckPending); got != c.want {
			t.Fatalf("liveDeliveryLimit(%v, %d) = %d, want %d", c.setting, c.maxAckPending, got, c.want)
		}
	}
}
