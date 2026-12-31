package rule

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	"github.com/c360studio/semengine/vocabulary"
)

// The reconcile tests' contract, and the predicates in and around it.
const (
	reconcileContract   = "test-projection"
	reconcileGroup      = "lifecycle"
	reconcilePredicate  = "test.status.phase"
	reconcileSibling    = "test.status.retired-at"
	displayPredicate    = "test.display.label"
	appendPredicate     = "test.status.note"
	birthPredicate      = "test.status.created-at"
	foreignPredicate    = "test.status.foreign"
	reconcileEntityPath = "c360.platform1.robotics.mav1.drone.*"
)

var reconcileEntityType = message.Type{Domain: "test", Category: "drone", Version: "v1"}

// reconcileTestContracts is a contract with a reconcile group of two
// predicates, a second reconcile group, an append group and a birth
// predicate.
func reconcileTestContracts() []projection.Contract {
	for _, predicate := range []string{
		reconcilePredicate, reconcileSibling, displayPredicate, appendPredicate, birthPredicate, foreignPredicate,
	} {
		vocabulary.Register(predicate)
	}
	return []projection.Contract{{
		Name:          reconcileContract,
		MessageType:   reconcileEntityType,
		EntityPattern: reconcileEntityPath,
		Groups: []projection.PredicateGroup{
			reconcileGroupOf(reconcileGroup, reconcilePredicate, reconcileSibling),
			reconcileGroupOf("display", displayPredicate),
			{Name: "notes", Mode: projection.ModeAppend, Predicates: []string{appendPredicate}},
		},
		BirthPredicates: []string{birthPredicate},
	}}
}

// reconcileHandlers is the rule processor's set built with contracts.
func reconcileHandlers(t *testing.T, contracts []projection.Contract) Handlers {
	t.Helper()
	h, err := newHandlers(nil, HandlerConfig{}, contracts)
	require.NoError(t, err)
	return h
}

// reconcileAction is a reconcile action of the test contract's group; object
// is left out when empty.
func reconcileAction(predicate, object string) string {
	body := `{"type": "reconcile_predicates", "projection_contract": "` + reconcileContract +
		`", "projection_group": "` + reconcileGroup + `", "predicate": "` + predicate + `"`
	if object != "" {
		body += `, "object": "` + object + `"`
	}
	return body + "}"
}

// loadOneAction loads rule r1, on entities, with action as its one on_enter
// action.
func loadOneAction(t *testing.T, h Handlers, action string) (*Rule, error) {
	t.Helper()
	declareTestPredicates()
	def, err := DecodeDefinition([]byte(`{"id": "r1", "type": "expression",
	  "entity": {"pattern": "`+reconcileEntityPath+`"},
	  "conditions": [{"field": "`+conditionPredicate+`", "operator": "eq", "value": "x"}],
	  "on_enter": [`+action+`]}`), decodeSource)
	require.NoError(t, err)
	return Load(def, decodeSource, h)
}

// Requirements: rule-definitions/"State built-ins refuse a body they cannot
// run" (a target outside the contracts), "The action handler set is built
// once" (the processor's contracts are its own copy) and "State and lifecycle
// built-ins refuse settings they do not read" (ttl).
func TestReconcileCheck(t *testing.T) {
	h := reconcileHandlers(t, reconcileTestContracts())

	t.Run("accepts a predicate of a reconcile group", func(t *testing.T) {
		for _, predicate := range []string{reconcilePredicate, reconcileSibling} {
			_, err := loadOneAction(t, h, reconcileAction(predicate, "ready"))
			assert.NoError(t, err, predicate)
		}
		_, err := loadOneAction(t, h, `{"type": "reconcile_predicates", "projection_contract": "`+reconcileContract+
			`", "projection_group": "display", "predicate": "`+displayPredicate+`"}`)
		assert.NoError(t, err)
	})

	target := func(contract, group, predicate string) string {
		body := `{"type": "reconcile_predicates", "object": "x"`
		for key, value := range map[string]string{
			"projection_contract": contract, "projection_group": group, "predicate": predicate,
		} {
			if value != "" {
				body += fmt.Sprintf(`, %q: %q`, key, value)
			}
		}
		return body + "}"
	}
	refusals := []struct {
		name, body, cause string
	}{
		{"no contract", target("", reconcileGroup, reconcilePredicate), "projection_contract"},
		{"no group", target(reconcileContract, "", reconcilePredicate), "projection_group"},
		{"no predicate", target(reconcileContract, reconcileGroup, ""), "predicate"},
		{"an unknown contract", target("unknown", reconcileGroup, reconcilePredicate), `"unknown"`},
		{"an unknown group", target(reconcileContract, "unnamed", reconcilePredicate), `"unnamed"`},
		{"a group in append mode", target(reconcileContract, "notes", appendPredicate), "append"},
		{"a predicate of another group", target(reconcileContract, reconcileGroup, displayPredicate), displayPredicate},
		{"a birth predicate", target(reconcileContract, reconcileGroup, birthPredicate), birthPredicate},
		{"a predicate outside the contract", target(reconcileContract, reconcileGroup, foreignPredicate), foreignPredicate},
		{"a templated predicate", target(reconcileContract, reconcileGroup, "$message.predicate"), "literal"},
		{"ttl, which nothing enforces", `{"type": "reconcile_predicates", "projection_contract": "` + reconcileContract +
			`", "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate + `", "ttl": "5m"}`,
			`"ttl"`},
		{"an object that is not a string", `{"type": "reconcile_predicates", "projection_contract": "` + reconcileContract +
			`", "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate + `", "object": 7}`,
			"object"},
	}
	for _, tc := range refusals {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			rule, err := loadOneAction(t, h, tc.body)
			requireInvalidNaming(t, err, `"r1"`, decodeSource, "on_enter[0]", tc.cause)
			assert.Nil(t, rule)
		})
	}

	t.Run("a set with no contracts refuses every reconcile action", func(t *testing.T) {
		none, err := NewHandlers(nil, HandlerConfig{TripleWrites: true})
		require.NoError(t, err)
		empty := reconcileHandlers(t, []projection.Contract{})
		for name, set := range map[string]Handlers{"NewHandlers": none, "an empty contract set": empty} {
			for _, predicate := range []string{reconcilePredicate, reconcileSibling} {
				rule, err := loadOneAction(t, set, reconcileAction(predicate, "ready"))
				requireInvalidNaming(t, err, `"r1"`, "on_enter[0]", "no projection contracts")
				assert.Nil(t, rule, name)
			}
		}
	})

	t.Run("the set keeps its own copy of the contracts", func(t *testing.T) {
		contracts := reconcileTestContracts()
		copied := reconcileHandlers(t, contracts)
		contracts[0].Groups[0].Predicates[0] = foreignPredicate
		_, err := loadOneAction(t, copied, reconcileAction(reconcilePredicate, "ready"))
		assert.NoError(t, err, "the original predicate still loads")
		_, err = loadOneAction(t, copied, reconcileAction(foreignPredicate, "ready"))
		requireInvalidNaming(t, err, foreignPredicate)
	})

	t.Run("the build refuses contracts that do not validate", func(t *testing.T) {
		duplicate := append(reconcileTestContracts(), reconcileTestContracts()[0])
		_, err := newHandlers(nil, HandlerConfig{}, duplicate)
		requireInvalidNaming(t, err, "duplicate contract")
	})
}

// standInReconciler records every request, calling onCall after each, and
// answers the nth (from 1) with answer(n), or success when answer is nil.
// Not safe for concurrent use.
type standInReconciler struct {
	requests []projection.ReconcileMutation
	answer   func(n int) error
	onCall   func()
}

func (r *standInReconciler) Reconcile(_ context.Context, request projection.ReconcileMutation) (projection.MutationReceipt, error) {
	r.requests = append(r.requests, request)
	if r.onCall != nil {
		r.onCall()
	}
	if r.answer == nil {
		return projection.MutationReceipt{KVRevision: uint64(len(r.requests))}, nil
	}
	return projection.MutationReceipt{}, r.answer(len(r.requests))
}

func revisionConflict() *projection.MutationError {
	return &projection.MutationError{
		Operation: projection.MutationOperationReconcile, Kind: projection.MutationRevisionConflict,
		Code: graph.ErrorCodeRevisionMismatch, Class: errs.ErrorInvalid, Commit: projection.CommitNotCommitted,
		Err: errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeRevisionMismatch, errors.New("entity changed")),
	}
}

// reconcileRun loads action in rule r1 over the test contracts and runs it
// once with ec through an executor over reconciler.
func reconcileRun(t *testing.T, reconciler *standInReconciler, action string, ec *ExecutionContext) error {
	t.Helper()
	h := reconcileHandlers(t, reconcileTestContracts())
	rule, err := loadOneAction(t, h, action)
	require.NoError(t, err)
	executor, err := newActionExecutor(h, executorDeps{
		publisher: &standInPublisher{}, kv: &standInKV{}, reconciler: reconciler,
	})
	require.NoError(t, err)
	return executor.run(t.Context(), "r1", rule.onEnter[0], ec)
}

// Requirements: rule-actions/"A reconcile replaces the rules' statements of
// one group", "A reconcile's request ID names its firing", "A graph write
// retries only what committed nothing" (a reconcile meets a concurrent
// change), and "An unfilled name stops the action".
func TestReconcileRun(t *testing.T) {
	id := droneID(t)
	atIteration := func(iteration int, message map[string]any) *ExecutionContext {
		return &ExecutionContext{EntityID: id, State: &MatchState{RuleID: "r1", Iteration: iteration}, MessageData: message}
	}

	t.Run("one request for the group, one rule statement", func(t *testing.T) {
		reconciler := &standInReconciler{}
		before := time.Now()
		body := `{"type": "reconcile_predicates", "id": "phase-cap", "projection_contract": "` + reconcileContract +
			`", "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate + `", "object": "retired"}`
		require.NoError(t, reconcileRun(t, reconciler, body, atIteration(2, nil)))
		after := time.Now()
		require.Len(t, reconciler.requests, 1)
		request := reconciler.requests[0]
		assert.Equal(t, reconcileContract, request.Contract)
		assert.Equal(t, reconcileGroup, request.Group)
		assert.Equal(t, id, request.EntityID)
		assert.Zero(t, request.ExpectedRevision, "the client fences at its own read")
		assert.Equal(t, "rule:r1:"+id+":2:phase-cap", request.Metadata.RequestID)
		assert.Equal(t, "r1", request.Metadata.TraceID)
		assert.Equal(t, "rule_engine", request.Metadata.Source)
		require.Len(t, request.Desired, 1)
		statement := request.Desired[0]
		assert.Equal(t, id, statement.Subject)
		assert.Equal(t, reconcilePredicate, statement.Predicate)
		assert.Equal(t, "retired", statement.Object)
		assert.Equal(t, "rule_engine", statement.Source)
		assert.Equal(t, 1.0, statement.Confidence)
		assert.True(t, statement.Timestamp.Equal(request.Metadata.Timestamp), "one write time")
		assert.False(t, statement.Timestamp.Before(before) || statement.Timestamp.After(after),
			"written at %s, between %s and %s", statement.Timestamp, before, after)
	})

	t.Run("the request ID ends in the loaded action's cap key", func(t *testing.T) {
		reconciler := &standInReconciler{}
		h := reconcileHandlers(t, reconcileTestContracts())
		rule, err := loadOneAction(t, h, reconcileAction(reconcilePredicate, "retired"))
		require.NoError(t, err)
		executor, err := newActionExecutor(h, executorDeps{publisher: &standInPublisher{}, kv: &standInKV{}, reconciler: reconciler})
		require.NoError(t, err)
		require.NoError(t, executor.run(t.Context(), "r1", rule.onEnter[0], atIteration(2, nil)))
		require.Len(t, reconciler.requests, 1)
		assert.Equal(t, "rule:r1:"+id+":2:"+rule.onEnter[0].key, reconciler.requests[0].Metadata.RequestID)
	})

	t.Run("an edited action changes its request ID unless it has an id", func(t *testing.T) {
		requestID := func(body string) string {
			reconciler := &standInReconciler{}
			require.NoError(t, reconcileRun(t, reconciler, body, atIteration(2, nil)))
			require.Len(t, reconciler.requests, 1)
			return reconciler.requests[0].Metadata.RequestID
		}
		assert.NotEqual(t, requestID(reconcileAction(reconcilePredicate, "retired")),
			requestID(reconcileAction(reconcilePredicate, "parked")), "a hashed cap key follows the body")
		withID := func(object string) string {
			return `{"type": "reconcile_predicates", "id": "phase-cap", "projection_contract": "` + reconcileContract +
				`", "projection_group": "` + reconcileGroup + `", "predicate": "` + reconcilePredicate +
				`", "object": "` + object + `"}`
		}
		first := requestID(withID("retired"))
		assert.Equal(t, first, requestID(withID("parked")), "an explicit id keeps the request ID")
		assert.Equal(t, "rule:r1:"+id+":2:phase-cap", first)
	})

	t.Run("no object, or an empty one as written, clears the group", func(t *testing.T) {
		for _, body := range []string{
			reconcileAction(reconcilePredicate, ""),
			`{"type": "reconcile_predicates", "projection_contract": "` + reconcileContract + `", "projection_group": "` +
				reconcileGroup + `", "predicate": "` + reconcilePredicate + `", "object": ""}`,
		} {
			reconciler := &standInReconciler{}
			require.NoError(t, reconcileRun(t, reconciler, body, atIteration(1, nil)))
			require.Len(t, reconciler.requests, 1, body)
			assert.Empty(t, reconciler.requests[0].Desired, body)
		}
	})

	t.Run("a token that fills to empty still sends its statement", func(t *testing.T) {
		reconciler := &standInReconciler{}
		require.NoError(t, reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "$message.value"),
			atIteration(1, map[string]any{"value": ""})))
		require.Len(t, reconciler.requests, 1)
		require.Len(t, reconciler.requests[0].Desired, 1)
		assert.Equal(t, "", reconciler.requests[0].Desired[0].Object)
	})

	t.Run("a whole token keeps its value's type", func(t *testing.T) {
		for _, value := range []any{7, 3.14, true, "ready", map[string]any{"nested": true}} {
			reconciler := &standInReconciler{}
			require.NoError(t, reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "$message.value"),
				atIteration(1, map[string]any{"value": value})))
			require.Len(t, reconciler.requests, 1)
			assert.Equal(t, value, reconciler.requests[0].Desired[0].Object, "%T", value)
		}
	})

	t.Run("an unfilled token fails with no request", func(t *testing.T) {
		reconciler := &standInReconciler{}
		err := reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "state: $message.missing"),
			atIteration(1, map[string]any{"value": "x"}))
		requireInvalidNaming(t, err, "object", "$message.missing")
		assert.Empty(t, reconciler.requests)

		err = reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "$message.missing"),
			atIteration(1, map[string]any{"value": "x"}))
		requireInvalidNaming(t, err, "object", "$message.missing")
		assert.Empty(t, reconciler.requests)
	})

	t.Run("a call graph-ingest did not take uses up no attempt", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			reconciler := &standInReconciler{answer: func(n int) error {
				switch {
				case n == 5:
					return nats.ErrNoResponders
				case n <= 6:
					return revisionConflict()
				}
				return nil
			}}
			out := &ruleOutputs{reconciler: reconciler, retry: &graphRetry{packID: testPackID, limit: time.Minute}}
			request := projection.ReconcileMutation{Contract: reconcileContract, Group: reconcileGroup, EntityID: id}
			require.ErrorIs(t, out.reconcile(t.Context(), request), errs.ErrRevisionMismatch)
			require.Len(t, reconciler.requests, 6, "five conflicts and the call that was not taken")
			for _, sent := range reconciler.requests {
				assert.Equal(t, request, sent)
			}
		})
	})

	t.Run("the reconciler's error reaches the caller", func(t *testing.T) {
		cause := errors.New("invalid reconcile")
		refused := &projection.MutationError{
			Operation: projection.MutationOperationReconcile, Kind: projection.MutationInvalid, Code: "invalid",
			Class: errs.ErrorInvalid, Commit: projection.CommitNotCommitted,
			Err: errs.Classified(errs.ErrorInvalid, cause),
		}
		reconciler := &standInReconciler{answer: func(int) error { return refused }}
		err := reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "retired"), atIteration(1, nil))
		var got *projection.MutationError
		require.True(t, errors.As(err, &got), "errors.As finds it: %v", err)
		assert.Same(t, refused, got)
		assert.ErrorIs(t, err, cause)
		assert.True(t, errs.IsInvalid(err))
		assert.ErrorContains(t, err, `"r1"`)
		assert.Len(t, reconciler.requests, 1, "a refusal is not retried")
	})

	t.Run("a revision conflict re-sends the first request", func(t *testing.T) {
		ec := atIteration(3, map[string]any{"value": "seen-at-evaluation"})
		reconciler := &standInReconciler{answer: func(n int) error {
			if n == 1 {
				return revisionConflict()
			}
			return nil
		}}
		// Were the action filled again, the retry would read this value.
		reconciler.onCall = func() { ec.MessageData["value"] = "changed-after-the-first-request" }
		require.NoError(t, reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "$message.value"), ec))
		require.Len(t, reconciler.requests, 2)
		assert.True(t, reflect.DeepEqual(reconciler.requests[0], reconciler.requests[1]),
			"the second request equals the first:\n%+v\n%+v", reconciler.requests[0], reconciler.requests[1])
		assert.Equal(t, "seen-at-evaluation", reconciler.requests[1].Desired[0].Object)
	})

	t.Run("five conflicts fail after exactly five requests", func(t *testing.T) {
		ec := atIteration(3, map[string]any{"value": "seen-at-evaluation"})
		reconciler := &standInReconciler{answer: func(int) error { return revisionConflict() }}
		reconciler.onCall = func() { ec.MessageData["value"] = "changed" }
		err := reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "$message.value"), ec)
		var got *projection.MutationError
		require.True(t, errors.As(err, &got), "the last conflict returns: %v", err)
		assert.Equal(t, projection.MutationRevisionConflict, got.Kind)
		require.Len(t, reconciler.requests, 5)
		for _, request := range reconciler.requests {
			assert.True(t, reflect.DeepEqual(reconciler.requests[0], request), "every request equals the first")
			assert.Equal(t, "seen-at-evaluation", request.Desired[0].Object)
		}
	})

	t.Run("a write whose commit is unknown is sent once", func(t *testing.T) {
		unknown := &projection.MutationError{
			Operation: projection.MutationOperationReconcile, Kind: projection.MutationCommitUnknown,
			Class: errs.ErrorFatal, Commit: projection.CommitUnknown,
			Err: errs.Classified(errs.ErrorFatal, errors.New("nats: timeout")),
		}
		reconciler := &standInReconciler{answer: func(int) error { return unknown }}
		err := reconcileRun(t, reconciler, reconcileAction(reconcilePredicate, "retired"), atIteration(1, nil))
		var got *projection.MutationError
		require.True(t, errors.As(err, &got), "%v", err)
		assert.Same(t, unknown, got)
		assert.Len(t, reconciler.requests, 1, "never retried")
	})
}
