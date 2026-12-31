//go:build integration

package rule

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/payloadregistry"
)

// droneInput is what a producer sends graph-ingest: an entity and its
// statements.
type droneInput struct {
	ID         string           `json:"entity_id"`
	Statements []message.Triple `json:"statements"`
}

func (d *droneInput) EntityID() string          { return d.ID }
func (d *droneInput) Triples() []message.Triple { return d.Statements }
func (d *droneInput) Validate() error           { return nil }
func (d *droneInput) Schema() message.Type {
	return message.Type{Domain: "test", Category: "drone_input", Version: "v1"}
}

func (d *droneInput) MarshalJSON() ([]byte, error) {
	type fields droneInput
	return json.Marshal((*fields)(d))
}

func (d *droneInput) UnmarshalJSON(data []byte) error {
	type fields droneInput
	return json.Unmarshal(data, (*fields)(d))
}

func registerDroneInput(registry *payloadregistry.Registry) error {
	return registry.Register(&payloadregistry.Registration{
		Domain: "test", Category: "drone_input", Version: "v1", Description: "a drone as its producer sends it",
		Factory: func() any { return &droneInput{} },
	})
}

// flagSubject is where flagRule's first action publishes.
const flagSubject = "rule.out.flag"

// flagRule is a rule on the drones of condition value "seeded" whose on_enter
// publishes to flagSubject and then runs action.
func flagRule(action string) string {
	return fmt.Sprintf(`{"id": "flag", "type": "expression", "entity": {"pattern": %q},
	  "conditions": [{"field": %q, "operator": "eq", "value": "seeded"}],
	  "on_enter": [{"type": "publish", "subject": %q}, %s]}`, testEntityPattern, conditionPredicate, flagSubject, action)
}

// flagsSent counts, by entity, the messages the processor, which publishes on
// client, has sent to sub so far.
func flagsSent(t *testing.T, client *natsclient.Client, sub *nats.Subscription) map[string]int {
	t.Helper()
	require.NoError(t, client.GetConnection().Flush())
	pending, _, err := sub.Pending()
	require.NoError(t, err)
	counts := map[string]int{}
	for range pending {
		msg, err := sub.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		var envelope struct {
			EntityID string `json:"entity_id"`
		}
		require.NoError(t, json.Unmarshal(msg.Data, &envelope))
		counts[envelope.EntityID]++
	}
	return counts
}

// awaitListRun waits until rule's record for key says it matches: the record is
// saved once the rule's list has run.
func awaitListRun(t *testing.T, client *natsclient.Client, rule, key string) {
	t.Helper()
	bucket, err := client.GetKeyValueBucket(t.Context(), graph.BucketRuleState)
	require.NoError(t, err)
	states := NewStateTracker(client.NewKVStore(bucket), testPackID)
	_, err = probe.Await(t.Context(), func(ctx context.Context) (MatchState, error) { return states.Get(ctx, rule, key) },
		func(record MatchState) bool { return record.IsMatching })
	require.NoError(t, err)
}

// Requirement: rule-processor/"A graph request graph-ingest did not take is
// sent again", scenario "graph-ingest restarts alone". The rules run
// throughout; 20 entities wait for graph-ingest when it starts again. Each gets
// the rule's statement, and the publish before it in the list ran once for each.
func TestGraphIngestRestartedAloneLosesNoWrite(t *testing.T) {
	declareTestPredicates()
	for _, action := range []string{"add_triple", "update_triple"} {
		t.Run(action, func(t *testing.T) {
			s := startGraphStack(t, registerDroneInput)
			sent, err := s.client.GetConnection().SubscribeSync(flagSubject)
			require.NoError(t, err)
			defer func() { _ = sent.Unsubscribe() }()
			p := startEntityProcessor(t, s.client, Extensions{}, graphWrites,
				flagRule(fmt.Sprintf(`{"type": %q, "predicate": %q, "object": "raised"}`, action, declaredPredicate)))

			s.stopIngest()
			js, err := s.client.JetStream()
			require.NoError(t, err)
			ids := make([]string, 0, 20)
			for i := range 20 {
				id := drone(fmt.Sprintf("%03d", i))
				ids = append(ids, id)
				_, err := js.Publish(t.Context(), "entity."+id, wireMessage(t, &droneInput{ID: id, Statements: []message.Triple{{
					Subject: id, Predicate: conditionPredicate, Object: "seeded", Source: otherSource, Timestamp: time.Now(), Confidence: 1,
				}}}))
				require.NoError(t, err)
			}
			startGraphIngest(t, s.client, registerDroneInput)

			for _, id := range ids {
				awaitListRun(t, s.client, "flag", id)
			}
			require.NoError(t, p.Stop(t.Context()))
			var missing []string
			once := map[string]int{}
			for _, id := range ids {
				once[id] = 1
				if len(s.statementsOf(t, id, declaredPredicate)) != 1 {
					missing = append(missing, id)
				}
			}
			assert.Empty(t, missing, "%d of %d entities never got the rule's statement", len(missing), len(ids))
			assert.Equal(t, once, flagsSent(t, s.client, sent), "the publish runs once for each entity")
		})
	}
}

// messagePorts are the entity input and a stream input for the messages of
// flagMessageRule.
func messagePorts() map[string]any {
	return map[string]any{"ports": inputs(entityPort("entities", nil),
		streamPort("events", "rule.input.events", map[string]any{"deliver_policy": "all"})), "enable_graph_integration": true}
}

// flagMessageRule is a rule on messages of level 2 and above whose on_enter
// publishes to flagSubject and then runs action.
func flagMessageRule(id, action string) string {
	return fmt.Sprintf(`{"id": %q, "type": "expression", "conditions": [{"field": "$message.level", "operator": "gte", "value": 2}],
	  "on_enter": [{"type": "publish", "subject": %q, "max_iterations": 0}, %s]}`, id, flagSubject, action)
}

// Requirement: rule-processor/"A graph request graph-ingest did not take is
// sent again", scenario "A first graph-writing rule applied live". Start waited
// for nothing, as no rule could write the graph; the first one that can is
// applied and fires while graph-ingest is down.
func TestFirstGraphWriterAppliedLiveKeepsItsWrite(t *testing.T) {
	declareTestPredicates()
	s := startGraphStack(t)
	js, err := s.client.JetStream()
	require.NoError(t, err)
	createInputStream(t, js)
	sent := subscribeEvents(t, s.client, flagSubject)
	id := drone("001")
	s.create(t, id)
	s.stopIngest()
	idle := `{"type": "publish", "subject": "rule.out.idle", "max_iterations": 0}`
	p := startEntityProcessor(t, s.client, Extensions{}, messagePorts(),
		fmt.Sprintf(`{"id": "idle", "type": "expression", "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "never"}], "on_enter": [%s]}`, testEntityPattern, conditionPredicate, idle),
		flagMessageRule("flag", idle))
	require.NoError(t, p.ApplyRules(append(p.Rules()[:1:1], decoded(t,
		flagMessageRule("flag", fmt.Sprintf(`{"type": "add_triple", "predicate": %q, "object": "raised"}`, declaredPredicate)))...)))
	_, err = js.Publish(t.Context(), "rule.input.events", wireMessage(t, levelFor(id, 5)))
	require.NoError(t, err)
	<-sent // the list has begun, and nothing answers its second action

	startGraphIngest(t, s.client)
	awaitListRun(t, s.client, "flag", id)
	require.NoError(t, p.Stop(t.Context()))
	assert.Len(t, s.statementsOf(t, id, declaredPredicate), 1)
	require.NoError(t, s.client.GetConnection().Flush())
	assert.Empty(t, sent, "the publish ran again")
}
