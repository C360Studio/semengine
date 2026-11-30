package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/lifecycle"
)

// memoryBucket is an in-memory RULE_STATE bucket behind a real
// natsclient.KVStore, for the state tracker's Get and Put. Any other method
// panics through the nil embedded interface, which fails the test: the
// evaluation must call nothing else. Safe for concurrent use.
type memoryBucket struct {
	jetstream.KeyValue

	mu       sync.Mutex
	values   map[string][]byte
	revision uint64
}

type memoryEntry struct {
	jetstream.KeyValueEntry
	value    []byte
	revision uint64
}

func (e memoryEntry) Value() []byte    { return e.value }
func (e memoryEntry) Revision() uint64 { return e.revision }

func (b *memoryBucket) Get(_ context.Context, key string) (jetstream.KeyValueEntry, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	value, ok := b.values[key]
	if !ok {
		return nil, jetstream.ErrKeyNotFound
	}
	return memoryEntry{value: slices.Clone(value), revision: b.revision}, nil
}

func (b *memoryBucket) Put(_ context.Context, key string, value []byte) (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.revision++
	b.values[key] = slices.Clone(value)
	return b.revision, nil
}

// newMemoryStates returns a StateTracker over a new memoryBucket.
// natsclient.NewClient does not dial.
func newMemoryStates(t *testing.T) *StateTracker {
	t.Helper()
	client, err := natsclient.NewClient("")
	require.NoError(t, err)
	return NewStateTracker(client.NewKVStore(&memoryBucket{values: map[string][]byte{}}))
}

// semboidsMessage is the message fields semboids' zone sensor sends for a
// boid and a zone.
func semboidsMessage(boid, zoneType, zoneID, event string) map[string]any {
	return map[string]any{"boid_id": boid, "zone_id": zoneID, "zone_type": zoneType, "event": event}
}

// Requirement: rule-firing/"A pack of built-in actions fires with no product
// handler". Each message below is evaluated against every rule of the pack,
// as a rule processor does, so each must fire its own rule and no other.
func TestSemboidsPackFires(t *testing.T) {
	h, err := NewHandlers(nil, HandlerConfig{LifecycleActions: true})
	require.NoError(t, err)
	te := newTestExecutor(t, h)
	states := newMemoryStates(t)

	paths, err := filepath.Glob(filepath.Join("testdata", "semboids-zone-steering", "*.json"))
	require.NoError(t, err)
	require.Len(t, paths, 3)
	var rules []*Rule
	for _, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var elements []json.RawMessage
		require.NoError(t, json.Unmarshal(data, &elements))
		for _, element := range elements {
			def, err := DecodeDefinition(element, path)
			require.NoError(t, err)
			r, err := Load(def, path, h)
			require.NoError(t, err)
			rules = append(rules, r)
		}
	}
	require.Len(t, rules, 7)

	boid := semanticDrone(t, "boid-7")
	te.lifecycle.seed("flock.boid", &fakeParticipant{entityID: boid, phase: "flying"})

	// The properties each publish rule sends, read from the files by hand:
	// boid_id and zone_id filled from the message, kind and ttl_ticks as
	// written.
	publishes := []struct {
		message    map[string]any
		properties map[string]any
	}{
		{semboidsMessage(boid, "food", "zone-food", "entered"),
			map[string]any{"boid_id": boid, "zone_id": "zone-food", "kind": "attract", "ttl_ticks": 90.0}},
		{semboidsMessage(boid, "food", "zone-food", "exited"),
			map[string]any{"boid_id": boid, "zone_id": "zone-food", "kind": "cancel"}},
		{semboidsMessage(boid, "predator", "zone-predator", "entered"),
			map[string]any{"boid_id": boid, "zone_id": "zone-predator", "kind": "flee", "ttl_ticks": 60.0}},
		{semboidsMessage(boid, "predator", "zone-predator", "exited"),
			map[string]any{"boid_id": boid, "zone_id": "zone-predator", "kind": "cancel"}},
		{semboidsMessage(boid, "wind", "zone-wind", "entered"),
			map[string]any{"boid_id": boid, "zone_id": "zone-wind", "kind": "wind", "ttl_ticks": 90.0}},
		{semboidsMessage(boid, "wind", "zone-wind", "exited"),
			map[string]any{"boid_id": boid, "zone_id": "zone-wind", "kind": "cancel"}},
	}
	evaluateAll := func(t *testing.T, msg map[string]any, at time.Time) {
		t.Helper()
		for _, r := range rules {
			_, err := te.evaluate(t.Context(), states, r, evaluation{key: boid, message: msg, now: at})
			require.NoError(t, err, "rule %s", r.def.ID)
		}
	}

	for i, p := range publishes {
		evaluateAll(t, p.message, fireAt.Add(time.Duration(i)*time.Second))
		sent := te.publisher.messages()
		require.Len(t, sent, i+1, "message %d publishes once", i)
		last := sent[i]
		assert.Equal(t, "boids.steering", last.subject)
		var envelope struct {
			EntityID   string         `json:"entity_id"`
			Subject    string         `json:"subject"`
			Source     string         `json:"source"`
			Properties map[string]any `json:"properties"`
		}
		require.NoError(t, json.Unmarshal(last.data, &envelope))
		assert.Equal(t, boid, envelope.EntityID)
		assert.Equal(t, "boids.steering", envelope.Subject)
		assert.Equal(t, graph.SourceRule, envelope.Source)
		assert.Equal(t, p.properties, envelope.Properties, "message %d", i)
	}
	assert.Empty(t, te.lifecycle.transitions, "no publish message culls")

	evaluateAll(t, semboidsMessage(boid, "predator", "zone-predator", "lingered"), fireAt.Add(time.Minute))
	assert.Len(t, te.publisher.messages(), len(publishes), "the cull publishes nothing")
	assert.Equal(t, []transitionCall{{workflow: "flock.boid", entityID: boid, phase: "culled",
		source: lifecycle.TransitionSourceRule, note: "lingered in predator zone"}}, te.lifecycle.transitions)
	assert.Equal(t, "culled", te.lifecycle.participants[boid].phase)
}

// concurrentRule matches while test.status.level is 2 or more. Its lists
// record the key they ran for; the first on_enter action has a cap of 1, so a
// second entry skips it and moves the shared capped counter.
const concurrentRule = `{"id": "concurrent", "type": "expression", "entity": {"pattern": "c360.*.*.*.*.*"},
  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
  "on_enter": [{"type": "test_probe", "id": "once", "label": "enter-once", "max_iterations": 1},
    {"type": "test_probe", "id": "enter", "label": "enter", "max_iterations": 0}],
  "while_true": [{"type": "test_probe", "id": "while", "label": "while", "max_iterations": 0}],
  "on_exit": [{"type": "test_probe", "id": "exit", "label": "exit", "max_iterations": 0}]}`

// Requirement: rule-firing/"The record is saved after the actions", for
// evaluations of different keys at once: one executor and one state tracker
// serve every key, and each key's runs and record are its own. Run with
// -race.
func TestEvaluatorConcurrentKeys(t *testing.T) {
	declareTestPredicates()
	probes := &probeHandler{}
	handlers, err := NewHandlers(map[string]ActionHandler{probeType: probes}, HandlerConfig{})
	require.NoError(t, err)
	registry := metric.NewMetricsRegistry()
	f := firing{testExecutor: newTestExecutorWith(t, handlers, registry), handlers: handlers, registry: registry}
	r := f.load(t, concurrentRule)
	states := newMemoryStates(t)

	// Each key enters, stays, exits and enters again.
	levels := []int{3, 3, 1, 3}
	keys := make([]string, 16)
	for i := range keys {
		keys[i] = semanticDrone(t, fmt.Sprintf("c%02d", i))
	}
	failures := make([]error, len(keys))
	var wg sync.WaitGroup
	for i, key := range keys {
		wg.Go(func() {
			for step, level := range levels {
				rev := uint64(step + 1)
				ev := evaluation{key: key, revision: rev, now: at(time.Duration(rev) * time.Second),
					entity: entityWith(key, message.Triple{Predicate: conditionPredicate, Object: level})}
				if _, err := f.evaluate(t.Context(), states, r, ev); err != nil {
					failures[i] = err
					return
				}
			}
		})
	}
	// Every evaluation has returned, and with it its save, once Wait does.
	wg.Wait()

	runs := map[string][]string{}
	for _, run := range probes.take() {
		runs[run.state.EntityKey] = append(runs[run.state.EntityKey], run.label)
	}
	for i, key := range keys {
		require.NoError(t, failures[i], "key %s", key)
		assert.Equal(t, []string{"enter-once", "enter", "while", "exit", "enter"}, runs[key], "key %s", key)
		got, err := states.Get(t.Context(), "concurrent", key)
		require.NoError(t, err)
		assert.True(t, got.IsMatching, "key %s", key)
		assert.Equal(t, 2, got.Iteration, "key %s", key)
		assert.Equal(t, uint64(4), got.SourceRevision, "key %s", key)
		assert.Equal(t, map[string]int{"once": 1, "enter": 2, "while": 1, "exit": 1}, got.ActionIterations, "key %s", key)
	}
	capped := f.counter(t, cappedTotal, map[string]string{"rule_id": "concurrent", "action_type": probeType})
	assert.InDelta(t, len(keys), capped, 0, "each key's second entry skipped once at the cap")
}
