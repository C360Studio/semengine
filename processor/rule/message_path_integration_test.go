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

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
)

// Requirement: rule-processor/"A message's entity ID decides its stored
// state" and "A message is decoded and reaches every message rule".

// firingType is a product action type that records each run: its label and
// the key it ran for (the execution context's EntityID).
const firingType = "test_firing"

// actionRun is one run of a firingType action.
type actionRun struct{ label, key string }

// firingRecorder is the firingType handler. Safe for concurrent use.
type firingRecorder struct {
	mu   sync.Mutex
	runs []actionRun
}

func (f *firingRecorder) Check(Action) error { return nil }

func (f *firingRecorder) Run(_ context.Context, a Action, ec *ExecutionContext, _ Outputs) error {
	var body struct {
		Label string `json:"label"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs = append(f.runs, actionRun{label: body.Label, key: ec.EntityID})
	return nil
}

// take returns the runs since the last take.
func (f *firingRecorder) take() []actionRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	runs := f.runs
	f.runs = nil
	return runs
}

// fires is an action list of one firingType action labelled label.
func fires(label string) string {
	return fmt.Sprintf(`[{"type": %q, "id": %q, "label": %q, "max_iterations": 0}]`, firingType, label, label)
}

// levelRule is an enabled message rule matching while $message.level is
// above min, with on_enter firing its ID; extra adds top-level keys, each
// written with its trailing comma.
func levelRule(id string, min int, extra string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", %s
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": %d}],
	  "on_enter": %s}`, id, extra, min, fires(id))
}

// startedMessageProcessor builds the processor with the firingType action
// type, two nats inputs, rules inline and a metrics registry of its own, on a
// client of the package's shared server, and starts it. It returns the
// processor and the action recorder.
func startedMessageProcessor(t *testing.T, rules ...string) (*Processor, *firingRecorder) {
	t.Helper()
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	recorder := &firingRecorder{}
	return startedMessageProcessorOn(t, client, recorder, rules...), recorder
}

// startedMessageProcessorOn is startedMessageProcessor on client, with
// recorder as the firingType handler.
func startedMessageProcessorOn(t *testing.T, client *natsclient.Client, recorder *firingRecorder, rules ...string,
) *Processor {
	t.Helper()
	declareTestPredicates()
	register := func(registry *component.Registry) error {
		return RegisterWith(registry, Extensions{Handlers: map[string]ActionHandler{firingType: recorder}})
	}
	inline := make([]any, 0, len(rules))
	for _, rule := range rules {
		inline = append(inline, rawRule(t, rule))
	}
	p := onServerWithMetrics(t, client, metric.NewMetricsRegistry(), register, configJSON(t, map[string]any{
		"ports":        inputs(natsInput("zone_events", "boids.zone.events"), natsInput("wind_events", "boids.wind.events")),
		"inline_rules": inline,
	}))
	require.NoError(t, p.Start(t.Context()))
	return p
}

// receive hands payload, in its wire form, to the started processor's
// message path: read, then each message rule evaluated.
func receive(t *testing.T, p *Processor, payload message.Payload) []ruleOutcome {
	t.Helper()
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "test"))
	require.NoError(t, err)
	in, err := p.readMessage(data)
	require.NoError(t, err)
	p.mu.Lock()
	executor, states := p.executor, p.states
	p.mu.Unlock()
	return p.evaluateMessage(t.Context(), executor, states, in)
}

// outcomeIDs are the IDs of the rules outcomes come from, in order.
func outcomeIDs(outcomes []ruleOutcome) []string {
	ids := make([]string, 0, len(outcomes))
	for _, o := range outcomes {
		ids = append(ids, o.rule.def.ID)
	}
	return ids
}

// requireNoErrors fails on any rule's error.
func requireNoErrors(t *testing.T, outcomes []ruleOutcome) {
	t.Helper()
	for _, o := range outcomes {
		require.NoError(t, o.err, "rule %s", o.rule.def.ID)
	}
}

// ruleStateKeys lists every key RULE_STATE holds, read from nats.go's own
// handle on the processor's connection.
func ruleStateKeys(t *testing.T, p *Processor) []string {
	t.Helper()
	js, err := p.client.JetStream()
	require.NoError(t, err)
	bucket, err := js.KeyValue(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	lister, err := bucket.ListKeys(t.Context())
	require.NoError(t, err)
	var keys []string
	for key := range lister.Keys() {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

// unkeyedWarnings counts, per rule, the Warn lines naming a rule that log
// holds, and empties it.
func unkeyedWarnings(t *testing.T, log *warningLog) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for _, w := range log.take(t) {
		if w.RuleID != "" && w.Level == "WARN" && strings.Contains(w.Msg, "entity_id") {
			counts[w.RuleID]++
		}
	}
	return counts
}

// TestMessageKey: a core.json.v1 payload's entity_id keys the message, so a
// second message for that entity reads the record the first saved under it
// and is held by the cooldown it started; a typed payload is unkeyed even
// when its rule fields hold an entity_id, as is a core.json.v1 payload with
// none or with one that is not a string, each rule logging one Warn; and an
// entity_id the entity-ID validator refuses fails each rule's evaluation,
// classified invalid, before any action runs or any record is saved.
func TestMessageKey(t *testing.T) {
	t.Run("an entity_id keys the record", func(t *testing.T) {
		cooled := fmt.Sprintf(`{"id": "cooled", "type": "expression", "cooldown": "1h",
		  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
		  "on_enter": %s, "while_true": %s}`, fires("enter"), fires("while"))
		p, recorder := startedMessageProcessor(t, cooled)
		entity := droneID(t)
		levelFive := message.NewGenericJSON(map[string]any{"entity_id": entity, "level": 5})

		requireNoErrors(t, receive(t, p, levelFive))
		require.Equal(t, []actionRun{{"enter", entity}}, recorder.take())
		require.Equal(t, []string{testPackID + ".cooled." + entity}, ruleStateKeys(t, p))
		record, err := p.states.Get(t.Context(), "cooled", entity)
		require.NoError(t, err)
		assert.True(t, record.IsMatching)
		assert.Equal(t, entity, record.EntityKey)

		// The second message reads that record: a match that holds, inside
		// the cooldown the entry started, so while_true is held.
		requireNoErrors(t, receive(t, p, levelFive))
		require.Empty(t, recorder.take(), "the cooldown holds the second message's actions")
	})

	// cooledRule enters with "enter" and, while it holds, runs "while"; its
	// one-hour cooldown holds a second matching message's while_true, so a
	// message that reads the first one's record runs nothing.
	cooledRule := fmt.Sprintf(`{"id": "cooled", "type": "expression", "cooldown": "1h",
	  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
	  "on_enter": %s, "while_true": %s}`, fires("enter"), fires("while"))

	t.Run("a typed payload's RuleEntityID keys the record", func(t *testing.T) {
		p, recorder := startedMessageProcessor(t, cooledRule)
		entity := droneID(t)
		levelFive := &ruleKeyedPayload{Key: entity, Level: 5}

		requireNoErrors(t, receive(t, p, levelFive))
		require.Equal(t, []actionRun{{"enter", entity}}, recorder.take())
		require.Equal(t, []string{testPackID + ".cooled." + entity}, ruleStateKeys(t, p))

		// The second message reads that record: a match that holds, inside
		// the cooldown the entry started, so while_true is held.
		requireNoErrors(t, receive(t, p, levelFive))
		require.Empty(t, recorder.take(), "the cooldown holds the second message's actions")
	})

	t.Run("a typed and a generic message for one entity share a record", func(t *testing.T) {
		p, recorder := startedMessageProcessor(t, cooledRule)
		entity := droneID(t)

		requireNoErrors(t, receive(t, p, message.NewGenericJSON(map[string]any{"entity_id": entity, "level": 5})))
		require.Equal(t, []actionRun{{"enter", entity}}, recorder.take())

		// The typed message reads the record the generic one saved: a match
		// that holds, inside its cooldown, so while_true is held.
		requireNoErrors(t, receive(t, p, &ruleKeyedPayload{Key: entity, Level: 5}))
		require.Empty(t, recorder.take(), "the cooldown holds the typed message's actions")
		require.Equal(t, []string{testPackID + ".cooled." + entity}, ruleStateKeys(t, p))
	})

	// A refused offered key fails each rule and terminates the message as
	// invalid, whether or not the payload also declares rule fields: an
	// unreadable payload evaluates no rule only when it offers no key.
	for name, key := range map[string]string{
		"empty":       "",
		"three parts": "c360.platform1.robotics",
	} {
		for kind, payload := range map[string]message.Payload{
			"readable":   &ruleKeyedPayload{Key: key, Level: 5},
			"unreadable": &unreadableKeyedPayload{Key: key},
		} {
			t.Run("a RuleEntityID of "+name+" on a "+kind+" payload fails each rule before any action", func(t *testing.T) {
				p, recorder := startedMessageProcessor(t, levelRule("first", 3, ""), levelRule("second", 3, ""))
				outcomes := receive(t, p, payload)
				require.Equal(t, []string{"first", "second"}, outcomeIDs(outcomes))
				for _, o := range outcomes {
					require.Error(t, o.err, "rule %s", o.rule.def.ID)
					assert.True(t, errs.IsInvalid(o.err), "rule %s: not classified invalid: %v", o.rule.def.ID, o.err)
					assert.Contains(t, o.err.Error(), o.rule.def.ID)
					assert.Contains(t, o.err.Error(), "RuleEntityID")
					assert.False(t, o.step.fired.attempted(), "rule %s attempted an action", o.rule.def.ID)
				}
				v := decide(outcomes, false)
				assert.Equal(t, natsclient.DeliveryDecisionTerminate, v.decision)
				assert.Equal(t, reasonInvalid, v.reason)
				assert.Empty(t, recorder.take())
				assert.Empty(t, ruleStateKeys(t, p))
			})
		}
	}

	t.Run("anything else is unkeyed, with one Warn per rule", func(t *testing.T) {
		log := captureWarnings(t)
		p, recorder := startedMessageProcessor(t, levelRule("first", 3, ""), levelRule("second", 3, ""))

		// An entity_id that is a number is unkeyed, and the one Warn it
		// triggers names the value's type, not a missing field.
		outcomes := receive(t, p, message.NewGenericJSON(map[string]any{"entity_id": 42, "level": 5}))
		requireNoErrors(t, outcomes)
		require.Equal(t, []actionRun{{"first", ""}, {"second", ""}}, recorder.take())
		warned := map[string]int{}
		for _, w := range log.take(t) {
			require.Equal(t, "WARN", w.Level)
			assert.Contains(t, w.Msg, "entity_id is a JSON number, not a string", "rule %s", w.RuleID)
			assert.NotContains(t, w.Msg, "no entity_id", "rule %s", w.RuleID)
			assert.Contains(t, w.Remedy, "as a string", "rule %s", w.RuleID)
			warned[w.RuleID]++
		}
		require.Equal(t, map[string]int{"first": 1, "second": 1}, warned)

		for _, payload := range []message.Payload{
			&entityFieldPayload{EntityID: droneID(t), Level: 5},
			message.NewGenericJSON(map[string]any{"level": 5}),
		} {
			outcomes := receive(t, p, payload)
			requireNoErrors(t, outcomes)
			require.Equal(t, []actionRun{{"first", ""}, {"second", ""}}, recorder.take(), "%T", payload)
		}
		require.Empty(t, ruleStateKeys(t, p))
		require.Empty(t, unkeyedWarnings(t, log), "each rule warned once, for the first unkeyed message")
	})

	t.Run("a message with no entity_id is named as such", func(t *testing.T) {
		log := captureWarnings(t)
		p, _ := startedMessageProcessor(t, levelRule("first", 3, ""))
		requireNoErrors(t, receive(t, p, message.NewGenericJSON(map[string]any{"level": 5})))
		warnings := log.take(t)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0].Msg, "a message with no entity_id")
		// What TestUnkeyedStoresNothing shows a rule does with no record.
		assert.Contains(t, warnings[0].Msg, "on_enter runs every time and on_exit never")
		assert.Contains(t, warnings[0].Msg, "fire_every_n_events above 1 never fires")
	})

	for name, entityID := range map[string]string{
		"three parts":     "c360.platform1.robotics",
		"seven parts":     droneID(t) + ".extra",
		"empty":           "",
		"over 256 bytes":  "c360.platform1.robotics.mav1.drone." + strings.Repeat("x", 260),
		"a wildcard part": "c360.platform1.robotics.mav1.drone.*",
	} {
		t.Run("an entity_id of "+name+" fails each rule before any action", func(t *testing.T) {
			p, recorder := startedMessageProcessor(t, levelRule("first", 3, ""), levelRule("second", 3, ""))
			outcomes := receive(t, p, message.NewGenericJSON(map[string]any{"entity_id": entityID, "level": 5}))
			require.Equal(t, []string{"first", "second"}, outcomeIDs(outcomes))
			for _, o := range outcomes {
				require.Error(t, o.err, "rule %s", o.rule.def.ID)
				assert.True(t, errs.IsInvalid(o.err), "rule %s: not classified invalid: %v", o.rule.def.ID, o.err)
				assert.Contains(t, o.err.Error(), o.rule.def.ID)
				assert.Contains(t, o.err.Error(), "entity_id")
				assert.False(t, o.step.fired.attempted(), "rule %s attempted an action", o.rule.def.ID)
			}
			assert.Empty(t, recorder.take())
			assert.Empty(t, ruleStateKeys(t, p))
		})
	}
}

// TestUnkeyedStoresNothing: an unkeyed message is evaluated over a fresh
// record that is never read or saved, so each match is an entry: on_enter
// runs every time, past a cooldown and past the default firing cap of three;
// a rule firing every second match never fires; RULE_STATE holds no key; and
// each rule logs one Warn the first time it is evaluated unkeyed, naming
// message.RuleKeyed as a way to key it. A typed payload that names a graph
// entity through EntityID, and lets rules read it as entity_id, is unkeyed
// too: only RuleEntityID keys a typed payload.
func TestUnkeyedStoresNothing(t *testing.T) {
	log := captureWarnings(t)
	p, recorder := startedMessageProcessor(t,
		levelRule("cooled", 3, `"cooldown": "1h",`),
		levelRule("every-second", 3, `"fire_every_n_events": 2,`),
		`{"id": "capped", "type": "expression",
		  "conditions": [{"field": "$message.level", "operator": "gt", "value": 3}],
		  "on_enter": [{"type": "test_firing", "id": "capped", "label": "capped"}]}`)
	// Two payloads with no key, alternating; the graph entity is the same one
	// each time, so a key taken from it would let the cooldown hold.
	payloads := []message.Payload{&entityFieldPayload{Level: 5}, &graphEntityPayload{ID: droneID(t), Level: 5}}
	const messages = 4
	var runs []actionRun
	for i := range messages {
		requireNoErrors(t, receive(t, p, payloads[i%len(payloads)]))
		runs = append(runs, recorder.take()...)
	}
	count := map[string]int{}
	for _, run := range runs {
		require.Empty(t, run.key, "an unkeyed message has no key")
		count[run.label]++
	}
	assert.Equal(t, map[string]int{"cooled": messages, "capped": messages}, count,
		"no cooldown, every-N or cap binds without a record")
	assert.Empty(t, ruleStateKeys(t, p))
	warned := map[string]int{}
	for _, w := range log.take(t) {
		if w.RuleID == "" || w.Level != "WARN" || !strings.Contains(w.Msg, "entity_id") {
			continue
		}
		assert.Contains(t, w.Remedy, "message.RuleKeyed", "rule %s", w.RuleID)
		warned[w.RuleID]++
	}
	assert.Equal(t, map[string]int{"cooled": 1, "every-second": 1, "capped": 1}, warned)
}

// Requirement: rule-processor/"The message path is counted": firings count
// evaluations whose list attempted an action. A rule's evaluation that
// panics before any action's handler is called attempted none: its outcome
// is a panic, and announcing it counts no firing for either rule. No product
// code runs before a message rule's first action, so the panic stands for a
// defect in the processor's own evaluation: the record store is left out of
// the call, and reading a keyed message's record panics.
func TestPanicBeforeAnyActionIsNoFiring(t *testing.T) {
	p, recorder := startedMessageProcessor(t, levelRule("first", 3, ""), levelRule("second", 3, ""))
	in, err := p.readMessage(wireMessage(t, levelFor(droneID(t), 5)))
	require.NoError(t, err)
	p.mu.Lock()
	executor, run := p.executor, p.run
	p.mu.Unlock()

	outcomes := p.evaluateMessage(t.Context(), executor, nil, in)
	run.announceFirings(t.Context(), in.key, slog.String("message_id", in.msg.ID()), outcomes, p.metrics.failures)

	require.Equal(t, []string{"first", "second"}, outcomeIDs(outcomes))
	for _, o := range outcomes {
		assert.True(t, o.panicked, "rule %s", o.rule.def.ID)
		assert.Zero(t, testutil.ToFloat64(p.metrics.firings.WithLabelValues(p.packID, o.rule.def.ID)),
			"rule %s counted no firing", o.rule.def.ID)
	}
	assert.Empty(t, recorder.take())
}

// TestEveryRuleSeesEveryInput: every enabled message rule, and no disabled
// one, is evaluated for a message, in load order, whichever of the
// processor's two inputs it is read for; each matching rule fires once per
// message.
func TestEveryRuleSeesEveryInput(t *testing.T) {
	disabled := strings.Replace(levelRule("disabled", 3, ""), `"type": "expression",`,
		`"type": "expression", "enabled": false,`, 1)
	p, recorder := startedMessageProcessor(t,
		levelRule("first", 3, ""), disabled, levelRule("third", 3, ""), levelRule("unmatched", 100, ""))
	require.Len(t, p.InputPorts(), 2)
	for _, input := range p.InputPorts() {
		outcomes := receive(t, p, message.NewGenericJSON(map[string]any{"level": 5, "input": input.Name}))
		requireNoErrors(t, outcomes)
		require.Equal(t, []string{"first", "third", "unmatched"}, outcomeIDs(outcomes), input.Name)
		require.Equal(t, []actionRun{{"first", ""}, {"third", ""}}, recorder.take(), input.Name)
	}
}

// TestReadMessage: the wire form is decoded through the payload registry and
// validated, and the message's fields and key are read once; bytes that are
// not a message, a payload type the registry does not hold, and a message
// without a payload, which decodes and fails validation, are each refused,
// classified invalid.
func TestReadMessage(t *testing.T) {
	p, _ := startedMessageProcessor(t)
	entity := droneID(t)
	payload := message.NewGenericJSON(map[string]any{"entity_id": entity, "level": 5})
	data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "test"))
	require.NoError(t, err)
	in, err := p.readMessage(data)
	require.NoError(t, err)
	assert.Equal(t, entity, in.key)
	assert.True(t, in.readable)
	assert.Equal(t, map[string]any{"entity_id": entity, "level": json.Number("5")}, in.fields)

	unregistered, err := json.Marshal(message.NewBaseMessage(
		message.Type{Domain: "test", Category: "absent", Version: "v1"}, &entityFieldPayload{}, "test"))
	require.NoError(t, err)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(data, &wire))
	wire["payload"] = nil
	noPayload, err := json.Marshal(wire)
	require.NoError(t, err)
	for name, bad := range map[string][]byte{
		"not JSON":             []byte("not json"),
		"an unregistered type": unregistered,
		"no payload":           noPayload,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := p.readMessage(bad)
			require.Error(t, err)
			assert.True(t, errs.IsInvalid(err), "not classified invalid: %v", err)
		})
	}
}

// unreadableReports returns the unreadable reports logged since the last
// take, by rule ID and then payload type, counting each.
func unreadableReports(t *testing.T, log *warningLog) map[string]map[string]int {
	t.Helper()
	out := map[string]map[string]int{}
	for _, w := range log.take(t) {
		require.Equal(t, "WARN", w.Level, "%+v", w)
		require.NotEmpty(t, w.Remedy, "the report names its remedy: %+v", w)
		if out[w.RuleID] == nil {
			out[w.RuleID] = map[string]int{}
		}
		out[w.RuleID][w.PayloadType]++
	}
	return out
}

// Requirement: rule-matching/"An unreadable payload is reported once per rule
// and type". Messages of two payload types that declare no rule fields reach
// two loaded rules at once, through the message path the lanes run, with
// readable messages among them: no rule is evaluated for an unreadable one,
// each rule logs one Warn per payload type, and the counter on the
// component's registry rises once per message for each rule and type. A
// processor started later loads its rules again, and they report again.
func TestUnreadableCounted(t *testing.T) {
	log := captureWarnings(t)
	client := natsfixture.Open(t, shared.Reset(t), openClient)
	recorder := &firingRecorder{}
	rules := []string{levelRule("first", 3, ""), levelRule("second", 3, "")}
	p := startedMessageProcessorOn(t, client, recorder, rules...)
	p.mu.Lock()
	executor, states := p.executor, p.states
	p.mu.Unlock()

	wire := func(payload message.Payload) []byte {
		data, err := json.Marshal(message.NewBaseMessage(payload.Schema(), payload, "test"))
		require.NoError(t, err)
		return data
	}
	unreadable, other := wire(&unreadablePayload{Role: "architect"}), wire(&otherUnreadablePayload{})
	readable := wire(message.NewGenericJSON(map[string]any{"level": 5}))
	// Each rule warns once that it read an unkeyed message; that warning is
	// taken here, before the run.
	requireNoErrors(t, receive(t, p, message.NewGenericJSON(map[string]any{"level": 5})))
	require.Len(t, recorder.take(), 2)
	require.Len(t, log.take(t), 2)
	const goroutines, each = 8, 30
	type result struct {
		outcomes []ruleOutcome
		err      error
	}
	results := make([]result, goroutines*each)
	var wg sync.WaitGroup
	for g := range goroutines {
		wg.Go(func() {
			for i := range each {
				data := [][]byte{unreadable, other, readable}[i%3]
				in, err := p.readMessage(data)
				if err == nil {
					results[g*each+i] = result{outcomes: p.evaluateMessage(t.Context(), executor, states, in)}
					continue
				}
				results[g*each+i] = result{err: err}
			}
		})
	}
	// Wait orders the reads of results, the log and the counter after every
	// evaluation.
	wg.Wait()

	for i, res := range results {
		require.NoError(t, res.err, "message %d", i)
		if i%each%3 == 2 {
			assert.Equal(t, []string{"first", "second"}, outcomeIDs(res.outcomes), "message %d is evaluated", i)
			continue
		}
		assert.Empty(t, res.outcomes, "message %d: no rule is evaluated for an unreadable payload", i)
	}
	assert.Len(t, recorder.take(), 2*goroutines*each/3, "each readable message fires both rules")
	assert.Equal(t, map[string]map[string]int{
		"first":  {"test.unreadable.v1": 1, "test.unreadable-other.v1": 1},
		"second": {"test.unreadable.v1": 1, "test.unreadable-other.v1": 1},
	}, unreadableReports(t, log), "one report per loaded rule and payload type")
	perType := float64(goroutines * each / 3)
	for _, rule := range []string{"first", "second"} {
		for _, payloadType := range []string{"test.unreadable.v1", "test.unreadable-other.v1"} {
			assert.Equal(t, perType, testutil.ToFloat64(p.metrics.unreadable.WithLabelValues(testPackID, rule, payloadType)),
				"%s, %s", rule, payloadType)
		}
	}
	series, err := testutil.GatherAndCount(p.registry.PrometheusRegistry(), "semengine_rule_unreadable_payloads_total")
	require.NoError(t, err)
	assert.Equal(t, 4, series, "the counter is on the component's registry")

	t.Run("rules loaded again report again", func(t *testing.T) {
		again := startedMessageProcessorOn(t, client, recorder, rules...)
		for range each {
			require.Empty(t, receive(t, again, &unreadablePayload{}))
		}
		assert.Equal(t, map[string]map[string]int{
			"first": {"test.unreadable.v1": 1}, "second": {"test.unreadable.v1": 1},
		}, unreadableReports(t, log))
	})
}
