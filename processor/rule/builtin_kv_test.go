package rule

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// docJSON is a document a stand-in KV writer received, as the JSON a writer
// would store.
func docJSON(t *testing.T, doc map[string]any) string {
	t.Helper()
	data, err := json.Marshal(doc)
	require.NoError(t, err)
	return string(data)
}

// Requirements: rule-actions/"A KV write goes only into a bucket that exists"
// (the action's half), "A KV write never reaches a catalogued framework
// bucket" (the check after filling) and "An unfilled name stops the action"
// for a KV write.
func TestUpdateKVRun(t *testing.T) {
	entity := droneID(t)
	related := semantictest.EntityID(t, "c360", "platform1", "agentic", "loop", "run", "r7")
	slugPredicate := semantictest.Predicate(t, "workflow", "plan", "slug")

	run := func(t *testing.T, body string, ec *ExecutionContext) (testExecutor, error) {
		t.Helper()
		executor := newTestExecutor(t, writingHandlers(t, nil))
		err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1", body), ec)
		return executor, err
	}

	t.Run("merge sends the payload's top-level keys", func(t *testing.T) {
		executor, err := run(t, `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "my-plan",
		  "payload": {"status": "drafting", "updated_by": "rule_engine"}, "merge": true}`,
			&ExecutionContext{EntityID: entity})
		require.NoError(t, err)
		writes := executor.kv.writes()
		require.Len(t, writes, 1)
		assert.Equal(t, "merge", writes[0].verb)
		assert.Equal(t, "PLAN_STATES", writes[0].bucket)
		assert.Equal(t, "my-plan", writes[0].key)
		assert.JSONEq(t, `{"status": "drafting", "updated_by": "rule_engine"}`, docJSON(t, writes[0].doc))
	})

	t.Run("without merge the payload replaces the document", func(t *testing.T) {
		executor, err := run(t, `{"type": "update_kv", "bucket": "EXECUTION_STATES", "key": "exec-001",
		  "payload": {"stage": "running"}}`, &ExecutionContext{EntityID: entity})
		require.NoError(t, err)
		writes := executor.kv.writes()
		require.Len(t, writes, 1)
		assert.Equal(t, "put", writes[0].verb)
		assert.Equal(t, "EXECUTION_STATES", writes[0].bucket)
		assert.Equal(t, "exec-001", writes[0].key)
		assert.JSONEq(t, `{"stage": "running"}`, docJSON(t, writes[0].doc))
	})

	t.Run("no payload writes an empty document", func(t *testing.T) {
		executor, err := run(t, `{"type": "update_kv", "bucket": "EXECUTION_STATES", "key": "exec-001"}`,
			&ExecutionContext{EntityID: entity})
		require.NoError(t, err)
		writes := executor.kv.writes()
		require.Len(t, writes, 1)
		assert.JSONEq(t, `{}`, docJSON(t, writes[0].doc))
	})

	t.Run("bucket, key and every string of the payload are filled", func(t *testing.T) {
		before := time.Now().UTC().Truncate(time.Second)
		executor, err := run(t, `{"type": "update_kv", "bucket": "$message.bucket",
		  "key": "plans.$entity.triple.`+slugPredicate+`",
		  "payload": {"status": "drafting", "updated_at": "$now", "entity": "$entity.id", "related": "$message.related",
		              "count": 42, "big": 12345678901234567890, "none": null,
		              "nested": {"inner_entity": "$entity.id", "flag": true, "deeper": {"who": "$message.who"}},
		              "tags": ["$entity.id", "static", "$message.related"], "mixed": ["$entity.id", 42, true]}}`,
			&ExecutionContext{
				EntityID:    entity,
				Entity:      entityWith(entity, message.Triple{Predicate: slugPredicate, Object: "my-plan"}),
				MessageData: map[string]any{"bucket": "PLAN_STATES", "who": "alice", "related": related},
			})
		require.NoError(t, err)
		after := time.Now().UTC()
		writes := executor.kv.writes()
		require.Len(t, writes, 1)
		assert.Equal(t, "PLAN_STATES", writes[0].bucket)
		assert.Equal(t, "plans.my-plan", writes[0].key)

		doc := writes[0].doc
		updatedAt, ok := doc["updated_at"].(string)
		require.True(t, ok, "updated_at is filled as text: %#v", doc["updated_at"])
		stamp, err := time.Parse(time.RFC3339, updatedAt)
		require.NoError(t, err)
		assert.False(t, stamp.Before(before) || stamp.After(after), "%s is the time of the run", updatedAt)
		delete(doc, "updated_at")
		// A number goes out as written, the one past float64's exact range
		// included.
		assert.JSONEq(t, `{"status": "drafting", "entity": "`+entity+`", "related": "`+related+`",
		  "count": 42, "big": 12345678901234567890, "none": null,
		  "nested": {"inner_entity": "`+entity+`", "flag": true, "deeper": {"who": "alice"}},
		  "tags": ["`+entity+`", "static", "`+related+`"], "mixed": ["`+entity+`", 42, true]}`, docJSON(t, doc))
		assert.Contains(t, docJSON(t, doc), `"big":12345678901234567890`)
	})

	t.Run("a filled bucket a framework component owns is refused, nothing written", func(t *testing.T) {
		for _, tc := range []struct{ bucket, owner string }{
			{"ENTITY_STATES", "graph-ingest"},
			{"GRAPH_STATUS", "readiness producers"},
			{"semengine_config_acme_dep", "config.Manager"},
			{"RULE_STATE", "rule processor"},
		} {
			executor, err := run(t, `{"type": "update_kv", "bucket": "$message.bucket", "key": "platform_identity",
			  "payload": {"id": "forged"}}`,
				&ExecutionContext{EntityID: entity, MessageData: map[string]any{"bucket": tc.bucket}})
			requireInvalidNaming(t, err, `"`+tc.bucket+`"`, tc.owner)
			assert.Empty(t, executor.kv.writes(), "%s: nothing is written", tc.bucket)
		}
	})

	t.Run("an unfilled token fails naming field and token, nothing written or logged", func(t *testing.T) {
		logs := captureLogs(t)
		cases := []struct {
			name, body, field, token string
		}{
			{"in the bucket", `{"type": "update_kv", "bucket": "PLANS_$message.missing", "key": "k"}`,
				"bucket", "$message.missing"},
			{"in the key", `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "plan.$message.missing"}`,
				"key", "$message.missing"},
			{"in a top-level payload string", `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "k",
			  "payload": {"a": "ok", "owner": "$message.missing"}}`, "payload.owner", "$message.missing"},
			{"in a nested payload string", `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "k",
			  "payload": {"nested": {"deeper": {"who": "set by $message.missing"}}}}`,
				"payload.nested.deeper.who", "$message.missing"},
			{"in a payload list", `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "k",
			  "payload": {"tags": ["static", "$entity.triple.agent.loop.parent"]}}`,
				"payload.tags[1]", "$entity.triple.agent.loop.parent"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				executor, err := run(t, tc.body, &ExecutionContext{
					EntityID: entity, Entity: entityWith(entity), MessageData: map[string]any{"other": "x"},
				})
				requireInvalidNaming(t, err, tc.field, tc.token)
				assert.Empty(t, executor.kv.writes(), "nothing is written")
				assert.Empty(t, logs.String(), "nothing is logged")
			})
		}
	})

	t.Run("a filled key the KV key grammar refuses, nothing written", func(t *testing.T) {
		for _, key := range []string{"a b*>", "plans.>", "plans..x"} {
			executor, err := run(t, `{"type": "update_kv", "bucket": "PLAN_STATES", "key": "$message.key"}`,
				&ExecutionContext{EntityID: entity, MessageData: map[string]any{"key": key}})
			requireInvalidNaming(t, err, "key", key)
			assert.Empty(t, executor.kv.writes(), "%q: nothing is written", key)
		}
	})

	t.Run("a bucket that fills to nothing is refused, nothing written", func(t *testing.T) {
		executor, err := run(t, `{"type": "update_kv", "bucket": "$message.bucket", "key": "k"}`,
			&ExecutionContext{EntityID: entity, MessageData: map[string]any{"bucket": ""}})
		requireInvalidNaming(t, err, "bucket")
		assert.Empty(t, executor.kv.writes())
	})

	t.Run("a writer's failure returns, keeping its class", func(t *testing.T) {
		for _, merge := range []string{"true", "false"} {
			executor := newTestExecutor(t, writingHandlers(t, nil))
			failure := errs.Classified(errs.ErrorTransient, errors.New("NATS unavailable"))
			executor.kv.fail = failure
			err := executor.run(t.Context(), "r1", loadedTestAction(t, "r1",
				`{"type": "update_kv", "bucket": "PLAN_STATES", "key": "k", "merge": `+merge+`}`),
				&ExecutionContext{EntityID: entity})
			require.ErrorIs(t, err, failure)
			assert.True(t, errs.IsTransient(err), "still transient: %v", err)
			assert.ErrorContains(t, err, "update_kv")
		}
	})
}
