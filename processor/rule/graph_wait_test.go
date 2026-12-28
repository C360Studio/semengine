package rule

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// Requirement: rule-processor/"A pack that can write the graph waits for
// graph-ingest at Start". Only a reply other than a transient refusal is an
// answer; a request that got none is not, whatever its error's class.
func TestGraphIngestAnswered(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"the entity":                 {nil, true},
		"no such entity":             {errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, errors.New("not found")), true},
		"a fatal refusal":            {errs.ClassifiedCode(errs.ErrorFatal, graph.ErrorCodeInternal, errors.New("undecodable")), true},
		"not started":                {errs.WrapTransient(errs.ErrNotStarted, "Component", "request", "serve"), false},
		"no responder":               {nats.ErrNoResponders, false},
		"not connected":              {natsclient.ErrNotConnected, false},
		"no reply in time":           {context.DeadlineExceeded, false},
		"an error with no class":     {errors.New("marshal exact entity request"), false},
		"a wrapped refusal":          {fmt.Errorf("read: %w", errs.WrapInvalid(errors.New("refused"), "c", "m", "a")), true},
		"a wrapped transport error":  {fmt.Errorf("read: %w", nats.ErrNoResponders), false},
		"a wrapped transient reply":  {fmt.Errorf("read: %w", errs.WrapTransient(errors.New("busy"), "c", "m", "a")), false},
		"a closed connection's send": {nats.ErrConnectionClosed, false},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, graphIngestAnswered(tc.err)) })
	}

	// The reader refuses an invalid ID itself, without a request, and that
	// refusal would read as an answer.
	require.NoError(t, semtypes.ValidateEntityID(graphProbeEntity))
}

// Requirement: rule-processor/"The wait for graph-ingest is limited".
func TestGraphIngestWait(t *testing.T) {
	for _, tc := range []struct {
		attempts int
		interval time.Duration
		want     time.Duration
	}{
		{0, 0, 15 * time.Second},
		{30, 500 * time.Millisecond, 15 * time.Second},
		{2, 0, time.Second},
		{0, 100 * time.Millisecond, 3 * time.Second},
		{120, time.Second, 2 * time.Minute},
	} {
		assert.Equal(t, tc.want, graphIngestWait(tc.attempts, tc.interval), "%d attempts, %s apart", tc.attempts, tc.interval)
	}
	assert.Greater(t, graphIngestWait(math.MaxInt32, time.Duration(math.MaxInt32)*time.Millisecond), 24*365*time.Hour,
		"a product beyond a Duration is a long wait, not a negative one")
}

// Requirement: rule-processor/"Which rules can write the graph".
func TestCanWriteGraph(t *testing.T) {
	declareTestPredicates()
	_ = reconcileTestContracts() // declares the reconcile action's predicate
	const (
		publish  = `{"type": "publish", "subject": "alerts.raised"%s}`
		updateKV = `{"type": "update_kv", "bucket": "PLANS", "key": "k", "payload": {}%s}`
		product  = `{"type": "` + stepType + `", "label": "x", "max_iterations": 0}`
	)
	capped := func(action, limit string) string { return fmt.Sprintf(action, limit) }
	const uncapped = `, "max_iterations": 0`

	entityLists := []string{"on_enter", "on_exit", "while_true", "on_recovery", "on_deadline"}
	// ruleIn is an enabled rule whose list holds action: a cron rule for
	// "actions", else an entity rule, which publishes uncapped on entry when
	// the list is another, as a rule needs a list it can enter by.
	ruleIn := func(list, action string, enabled bool) string {
		if list == "actions" {
			return fmt.Sprintf(`{"id": "r", "type": "cron", "enabled": %t, "schedule": "@every 1h", "actions": [%s]}`,
				enabled, action)
		}
		extra := ""
		if list != "on_enter" {
			extra = `, "on_enter": [` + capped(publish, uncapped) + `]`
		}
		if list == "on_deadline" {
			extra += `, "deadline": "1h"`
		}
		return fmt.Sprintf(`{"id": "r", "type": "expression", "enabled": %t, "entity": {"pattern": %q},
		  "conditions": [{"field": %q, "operator": "eq", "value": "x"}], %q: [%s]%s}`,
			enabled, testEntityPattern, conditionPredicate, list, action, extra)
	}
	canWrite := func(t *testing.T, integration bool, rule string) bool {
		t.Helper()
		p, err := buildWith(t, func(r *component.Registry) error {
			return RegisterWith(r, Extensions{LifecycleManager: newFakeManager(),
				Handlers: map[string]ActionHandler{stepType: &stepHandler{}}})
		}, configJSON(t, map[string]any{"ports": inputs(entityPort("entities", nil)), "enable_graph_integration": integration,
			"inline_rules": []any{rawRule(t, rule), rawRule(t, ruleWithAction("watched", capped(publish, uncapped)))}}))
		require.NoError(t, err, "build with %s", rule)
		return p.set.Load().canWriteGraph(p.handlers.tripleWrites)
	}

	// Every action below is uncapped, so its type alone decides.
	triple := func(kind, rest string) string {
		return `{"type": "` + kind + `", "subject": "$entity.id", "predicate": "` + declaredPredicate + `"` + rest + uncapped + `}`
	}
	writers := []struct {
		name, action string
		// integration: the action loads, or writes, only with graph integration on.
		integration, cron bool
	}{
		{"add_triple", triple("add_triple", `, "object": "on"`), true, true},
		{"remove_triple", triple("remove_triple", ""), true, true},
		{"update_triple", triple("update_triple", `, "object": "on"`), true, true},
		{"reconcile_predicates", `{"type": "reconcile_predicates", "projection_contract": "` + reconcileContract +
			`", "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate + `"` + uncapped + `}`, false, false},
		{"lifecycle_transition", `{"type": "lifecycle_transition", "workflow": "mission", "phase": "flying"` + uncapped + `}`, false, false},
		{"lifecycle_complete", `{"type": "lifecycle_complete", "workflow": "mission"` + uncapped + `}`, false, false},
		{"lifecycle_fail", `{"type": "lifecycle_fail", "workflow": "mission", "reason": "lost"` + uncapped + `}`, false, false},
		{"a product's type", product, true, true},
	}
	for _, w := range writers {
		lists := entityLists
		if w.cron {
			lists = append(lists[:len(lists):len(lists)], "actions")
		}
		for _, list := range lists {
			t.Run(w.name+" in "+list, func(t *testing.T) {
				assert.True(t, canWrite(t, w.integration, ruleIn(list, w.action, true)))
				assert.False(t, canWrite(t, w.integration, ruleIn(list, w.action, false)), "disabled")
			})
		}
	}
	t.Run("a product's type with integration off", func(t *testing.T) {
		assert.False(t, canWrite(t, false, ruleIn("on_enter", product, true)))
	})

	for name, action := range map[string]string{"publish": publish, "update_kv": updateKV} {
		for _, list := range entityLists {
			t.Run(name+" in "+list, func(t *testing.T) {
				for _, limit := range []string{"", `, "max_iterations": 1`} {
					rule := ruleIn(list, capped(action, limit), true)
					assert.True(t, canWrite(t, true, rule), "its cap%s writes a statement", limit)
					assert.False(t, canWrite(t, false, rule), "integration off%s", limit)
				}
				assert.False(t, canWrite(t, true, ruleIn(list, capped(action, uncapped), true)), "no cap")
				assert.False(t, canWrite(t, true, ruleIn(list, capped(action, ""), false)), "disabled")
			})
		}
		t.Run(name+" in a cron rule", func(t *testing.T) {
			assert.False(t, canWrite(t, true, ruleIn("actions", capped(action, ""), true)), "no cap binds in a cron rule")
		})
	}
	t.Run("a message rule", func(t *testing.T) {
		p := mustBuild(t, configJSON(t, map[string]any{"ports": inputs(natsInput("events", "rule.events")),
			"enable_graph_integration": true, "inline_rules": []any{rawRule(t, messageRule("m", true))}}))
		assert.True(t, p.set.Load().canWriteGraph(p.handlers.tripleWrites))
	})
}
