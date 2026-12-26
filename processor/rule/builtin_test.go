package rule

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/vocabulary"
)

// Predicates the tests in this package declare. Registering one again
// amends nothing, so every test may call declareTestPredicates.
const (
	declaredPredicate   = "test.alert.active"
	conditionPredicate  = "test.status.level"
	ruleOpaquePredicate = "test.private.note"
	// structuralPredicate shares ruleOpaquePredicate's domain and category
	// but is not rule-opaque, so a rule may match on it.
	structuralPredicate = "test.private.status"
	undeclaredPredicate = "test.status.undeclared"
	// hyphenPredicate has a hyphen in its last segment, which the grammar
	// allows; the same name with an underscore is refused.
	hyphenPredicate = "workflow.state.next-phase"
)

func declareTestPredicates() {
	vocabulary.Register(declaredPredicate)
	vocabulary.Register(conditionPredicate)
	vocabulary.Register(ruleOpaquePredicate, vocabulary.WithRuleOpaque(true))
	vocabulary.Register(structuralPredicate)
	vocabulary.Register(hyphenPredicate)
}

func TestBuiltinCheck(t *testing.T) {
	declareTestPredicates()
	// The rule processor's set, holding the reconcile tests' contracts.
	h, err := newHandlers(nil, HandlerConfig{TripleWrites: true, LifecycleActions: true}, reconcileTestContracts())
	require.NoError(t, err)

	// Each accepted body carries every key the type reads, written out from
	// the rule-definitions spec, plus the four core keys; each refused body
	// adds one key the type does not read.
	cases := []struct {
		actionType string
		accepted   string
		refused    string
		refusedKey string
	}{
		{
			ActionTypePublish,
			`{"type": "publish", "subject": "alerts.raised", "properties": {"level": 3},
			  "id": "p", "max_iterations": 2, "when": [{"field": "$state.iteration", "operator": "lt", "value": 3}]}`,
			`{"type": "publish", "subject": "alerts.raised", "predicate": "test.alert.active"}`,
			"predicate",
		},
		{
			ActionTypeAddTriple,
			`{"type": "add_triple", "subject": "$entity.id", "predicate": "test.alert.active", "object": "true"}`,
			`{"type": "add_triple", "predicat": "test.alert.active", "predicate": "test.alert.active", "object": "true"}`,
			"predicat",
		},
		{
			ActionTypeRemoveTriple,
			`{"type": "remove_triple", "subject": "$entity.id", "predicate": "test.alert.active"}`,
			`{"type": "remove_triple", "predicate": "test.alert.active", "ttl": "5m"}`,
			"ttl",
		},
		{
			ActionTypeUpdateTriple,
			`{"type": "update_triple", "subject": "$entity.id", "predicate": "test.alert.active", "object": "true"}`,
			`{"type": "update_triple", "predicate": "test.alert.active", "merge": true}`,
			"merge",
		},
		{
			ActionTypeReconcilePredicates,
			`{"type": "reconcile_predicates", "subject": "$entity.id", "predicate": "` + reconcilePredicate + `",
			  "object": "true", "projection_contract": "` + reconcileContract + `", "projection_group": "` + reconcileGroup + `"}`,
			`{"type": "reconcile_predicates", "predicate": "` + reconcilePredicate + `", "object": "true", "ttl": "5m",
			  "projection_contract": "` + reconcileContract + `", "projection_group": "` + reconcileGroup + `"}`,
			"ttl",
		},
		{
			ActionTypeUpdateKV,
			`{"type": "update_kv", "bucket": "ALERTS", "key": "$entity.id", "payload": {"n": 1}, "merge": true}`,
			`{"type": "update_kv", "bucket": "ALERTS", "key": "k", "value": {"n": 1}}`,
			"value",
		},
		{
			ActionTypeLifecycleTransition,
			`{"type": "lifecycle_transition", "workflow": "flock.boid", "phase": "culled", "reason": "r",
			  "set": {"test.alert.active": "true"}}`,
			`{"type": "lifecycle_transition", "workflow": "flock.boid", "phase": "culled", "to": "culled"}`,
			"to",
		},
		{
			ActionTypeLifecycleComplete,
			`{"type": "lifecycle_complete", "workflow": "flock.boid"}`,
			`{"type": "lifecycle_complete", "workflow": "flock.boid", "reason": "done"}`,
			"reason",
		},
		{
			ActionTypeLifecycleFail,
			`{"type": "lifecycle_fail", "workflow": "flock.boid", "reason": "lost"}`,
			`{"type": "lifecycle_fail", "workflow": "flock.boid", "phase": "failed"}`,
			"phase",
		},
	}
	require.Len(t, cases, 9, "one case per built-in type")
	for _, tc := range cases {
		t.Run(tc.actionType, func(t *testing.T) {
			handler := h.byType[tc.actionType]
			require.NotNil(t, handler)
			assert.NoError(t, handler.Check(decodeTestAction(t, tc.accepted)))

			err := handler.Check(decodeTestAction(t, tc.refused))
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"`+tc.refusedKey+`"`)
		})
	}

	loadChecks := []struct {
		name  string
		body  string
		cause string
	}{
		{"a reserved subject", `{"type": "publish", "subject": "user.response.x"}`, "user.response.>"},
		{"a deeper reserved subject", `{"type": "publish", "subject": "user.response.a.b"}`, "user.response.>"},
		{"a KV bucket's subject", `{"type": "publish", "subject": "$KV.ENTITY_STATES.$entity.id"}`, "update_kv"},
		{"a KV bucket's subject in a JetStream domain", `{"type": "publish", "subject": "$JS.edge.API.$KV.B.k"}`, "update_kv"},
		{"an object store's subject", `{"type": "publish", "subject": "$O.CONTENT.M.x"}`, "update_kv"},
		{"a misspelt token that starts the subject", `{"type": "publish", "subject": "$mesage.topic"}`, "$mesage.topic"},
		{"a graph change request", `{"type": "publish", "subject": "graph.mutation.entity.delete"}`, "graph.mutation.>"},
		{"a graph change request with a template", `{"type": "publish", "subject": "graph.mutation.$message.op"}`, "graph.mutation.>"},
		{"a deadline timer's subject", `{"type": "publish", "subject": "rule-deadline.p.arm.r.$entity.id"}`, "rule-deadline.>"},
		{"a fired deadline's subject", `{"type": "publish", "subject": "rule-deadline.p.due.r.e"}`, "rule-deadline.>"},
		{"a subject with an empty part", `{"type": "publish", "subject": "alerts..high"}`, "empty part"},
		{"a subject ending in a dot", `{"type": "publish", "subject": "alerts."}`, "empty part"},
		{"a template followed by an empty part", `{"type": "publish", "subject": "$message.zone..high"}`, "empty part"},
		{"an empty subject", `{"type": "publish", "subject": ""}`, "empty"},
		{"a missing subject", `{"type": "publish"}`, "empty"},
		{"a dynamic predicate", `{"type": "add_triple", "predicate": "$message.predicate", "object": "x"}`, "declared literal"},
		{"an undeclared predicate", `{"type": "update_triple", "predicate": "` + undeclaredPredicate + `"}`, "not declared"},
		{"a predicate that is not three parts", `{"type": "remove_triple", "predicate": "alert"}`, "alert"},
		{"an add with no predicate", `{"type": "add_triple", "object": "x"}`, "add_triple action predicate"},
		{"a remove with no predicate", `{"type": "remove_triple"}`, "remove_triple action predicate"},
		{"an update with no predicate", `{"type": "update_triple", "object": "x"}`, "update_triple action predicate"},
		{"a key of the wrong JSON type", `{"type": "update_kv", "bucket": "B", "merge": "yes"}`, "merge"},
		{"a key spelt with another case", `{"type": "publish", "Subject": "alerts.raised"}`, `"Subject"`},
	}
	for _, tc := range loadChecks {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			a := decodeTestAction(t, tc.body)
			err := h.byType[a.Type].Check(a)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.cause)
		})
	}

	// A literal bucket a framework component owns is refused at load; a
	// templated one is checked once it is filled, when the action runs.
	kvBuckets := []struct {
		bucket, owner string
	}{
		{"ENTITY_STATES", "graph-ingest"},
		{"GRAPH_INGEST_APPLIED_SEQ", "graph-ingest"},
		{"GRAPH_STATUS", "readiness producers"},
		{"semengine_config_acme_dep", "config.Manager"},
		{"RULE_STATE", "rule processor"},
	}
	for _, tc := range kvBuckets {
		for _, key := range []string{"plan-1", "platform_identity", "rules.forged"} {
			t.Run("update_kv refuses "+tc.bucket+"/"+key, func(t *testing.T) {
				err := h.byType[ActionTypeUpdateKV].Check(decodeTestAction(t,
					`{"type": "update_kv", "bucket": "`+tc.bucket+`", "key": "`+key+`", "payload": {"id": "forged"}}`))
				requireInvalidNaming(t, err, `"`+tc.bucket+`"`, tc.owner)
			})
		}
	}
	for _, bucket := range []string{"APP_PLAN_STATES", "RESEARCH_EVIDENCE", "semengine_config", "$message.bucket",
		"$entity.triple.workflow.plan.bucket"} {
		t.Run("update_kv accepts "+bucket, func(t *testing.T) {
			assert.NoError(t, h.byType[ActionTypeUpdateKV].Check(decodeTestAction(t,
				`{"type": "update_kv", "bucket": "`+bucket+`", "key": "plan-1", "payload": {"claim": "x"}}`)))
		})
	}
	kvRefusals := []struct {
		name, body, cause string
	}{
		{"an empty bucket", `{"type": "update_kv", "bucket": "", "key": "k"}`, "bucket"},
		{"no bucket", `{"type": "update_kv", "key": "k"}`, "bucket"},
		{"an empty key", `{"type": "update_kv", "bucket": "APP_PLAN_STATES", "key": ""}`, "key"},
		{"no key", `{"type": "update_kv", "bucket": "APP_PLAN_STATES"}`, "key"},
		{"a literal key no KV key can be", `{"type": "update_kv", "bucket": "APP_PLAN_STATES", "key": "a b"}`, "key"},
	}
	for _, tc := range kvRefusals {
		t.Run("update_kv refuses "+tc.name, func(t *testing.T) {
			err := h.byType[ActionTypeUpdateKV].Check(decodeTestAction(t, tc.body))
			requireInvalidNaming(t, err, "update_kv", tc.cause)
		})
	}
	t.Run("Load names the action and the owner of a framework bucket", func(t *testing.T) {
		def, err := DecodeDefinition([]byte(`{"id": "r1", "type": "expression",
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "publish", "subject": "a.b"},
		               {"type": "update_kv", "bucket": "GRAPH_STATUS", "key": "graph-ingest", "payload": {"ready": true}}]}`),
			loadSource)
		require.NoError(t, err)
		_, err = Load(def, loadSource, h)
		assertLoadRefusal(t, err, "r1", "on_enter[1]", `"GRAPH_STATUS"`)
		assert.ErrorContains(t, err, "readiness producers")
	})

	// Settings no code acts on are refused like a misspelt one.
	unread := []struct {
		body, key string
	}{
		{`{"type": "add_triple", "predicate": "test.alert.active", "object": "true", "ttl": "5m"}`, "ttl"},
		{`{"type": "update_triple", "predicate": "test.alert.active", "object": "true", "ttl": "5m"}`, "ttl"},
		{`{"type": "update_triple", "predicate": "test.alert.active", "object": "true", "properties": {"k": "v"}}`, "properties"},
		{`{"type": "remove_triple", "predicate": "test.alert.active", "object": "true"}`, "object"},
	}
	for _, tc := range unread {
		a := decodeTestAction(t, tc.body)
		t.Run("refuses "+tc.key+" on "+a.Type, func(t *testing.T) {
			err := h.byType[a.Type].Check(a)
			require.Error(t, err)
			assert.Contains(t, err.Error(), `"`+tc.key+`"`)
		})
	}

	// With triple writes off every triple type is refused, and with them on
	// the same body is accepted.
	noWrites, err := NewHandlers(nil, HandlerConfig{})
	require.NoError(t, err)
	for _, body := range []string{
		`{"type": "add_triple", "predicate": "test.alert.active", "object": "true"}`,
		`{"type": "remove_triple", "predicate": "test.alert.active"}`,
		`{"type": "update_triple", "predicate": "test.alert.active", "object": "true"}`,
	} {
		a := decodeTestAction(t, body)
		t.Run(a.Type+" with triple writes off", func(t *testing.T) {
			err := noWrites.byType[a.Type].Check(a)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "the rule processor writes no triples")
			assert.NoError(t, h.byType[a.Type].Check(a), "accepted with triple writes on")
		})
	}
	t.Run("Load names the action with triple writes off", func(t *testing.T) {
		def, err := DecodeDefinition([]byte(`{"id": "r1", "type": "expression",
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "publish", "subject": "a.b"},
		               {"type": "add_triple", "predicate": "test.alert.active", "object": "true"}]}`), loadSource)
		require.NoError(t, err)
		_, err = Load(def, loadSource, noWrites)
		assertLoadRefusal(t, err, "r1", "on_enter[1]", "the rule processor writes no triples")
	})

	// With lifecycle actions off every lifecycle type is refused, and with
	// them on the same body is accepted.
	for _, body := range []string{
		`{"type": "lifecycle_transition", "workflow": "flock.boid", "phase": "culled"}`,
		`{"type": "lifecycle_complete", "workflow": "flock.boid"}`,
		`{"type": "lifecycle_fail", "workflow": "flock.boid", "reason": "lost"}`,
	} {
		a := decodeTestAction(t, body)
		t.Run(a.Type+" with lifecycle actions off", func(t *testing.T) {
			err := noWrites.byType[a.Type].Check(a)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "the rule processor has no lifecycle manager")
			assert.NoError(t, h.byType[a.Type].Check(a), "accepted with lifecycle actions on")
		})
	}
	t.Run("Load names the action with lifecycle actions off", func(t *testing.T) {
		def, err := DecodeDefinition([]byte(`{"id": "r1", "type": "expression",
		  "conditions": [{"field": "test.status.level", "operator": "gte", "value": 2}],
		  "on_enter": [{"type": "publish", "subject": "a.b"},
		               {"type": "lifecycle_fail", "workflow": "flock.boid", "reason": "lost"}]}`), loadSource)
		require.NoError(t, err)
		_, err = Load(def, loadSource, noWrites)
		assertLoadRefusal(t, err, "r1", "on_enter[1]", "the rule processor has no lifecycle manager")
	})

	t.Run("accepts a subject next to a refused one, or that a template starts", func(t *testing.T) {
		for _, subject := range []string{
			"user.response", "user.responses.x", "users.response.x",
			"KV.x", "a.$KV.b", "graph.mutation", "graph.mutations.x", "_INBOX.x", "a.*.b", "a.>",
			"rule-deadline", "rule-deadlines.x", "a.rule-deadline.x",
			"flows.x", "health.x", "metrics.x", "logs.x", "governance.verdict.x",
			"$message.topic", "$entity.id", "$state.iteration.x", "$schedule.id", "$now", "graph.$message.op.x",
		} {
			assert.NoError(t, h.byType[ActionTypePublish].Check(
				decodeTestAction(t, `{"type": "publish", "subject": "`+subject+`"}`)), subject)
		}
	})
}
