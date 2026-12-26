package rule

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/internal/harness/semantictest"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
)

// published is one message a stand-in publisher received.
type published struct {
	subject string
	data    []byte
}

// standInPublisher records every publish, or fails each with fail when it is
// set. Safe for concurrent use.
type standInPublisher struct {
	mu   sync.Mutex
	sent []published
	fail error
}

func (p *standInPublisher) Publish(_ context.Context, subject string, data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail != nil {
		return p.fail
	}
	p.sent = append(p.sent, published{subject: subject, data: append([]byte(nil), data...)})
	return nil
}

func (p *standInPublisher) messages() []published {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]published(nil), p.sent...)
}

// tripleCall is one write a stand-in triple writer received, with the rule ID
// it was made for.
type tripleCall struct {
	verb, ruleID, subject, predicate string
	object                           any
}

// standInTriples records every triple write, or fails each with fail when it
// is set. Safe for concurrent use.
type standInTriples struct {
	mu    sync.Mutex
	calls []tripleCall
	fail  error
}

func (s *standInTriples) record(call tripleCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.calls = append(s.calls, call)
	return nil
}

func (s *standInTriples) add(_ context.Context, ruleID, subject, predicate string, object any) error {
	return s.record(tripleCall{verb: "add", ruleID: ruleID, subject: subject, predicate: predicate, object: object})
}

func (s *standInTriples) remove(_ context.Context, ruleID, subject, predicate string) error {
	return s.record(tripleCall{verb: "remove", ruleID: ruleID, subject: subject, predicate: predicate})
}

func (s *standInTriples) replace(_ context.Context, ruleID, subject, predicate string, object any) error {
	return s.record(tripleCall{verb: "replace", ruleID: ruleID, subject: subject, predicate: predicate, object: object})
}

func (s *standInTriples) writes() []tripleCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]tripleCall(nil), s.calls...)
}

// kvCall is one write a stand-in KV writer received.
type kvCall struct {
	verb, bucket, key string
	doc               map[string]any
}

// standInKV records every KV write, or fails each with fail when it is set.
// Safe for concurrent use.
type standInKV struct {
	mu    sync.Mutex
	calls []kvCall
	fail  error
}

func (s *standInKV) record(call kvCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail != nil {
		return s.fail
	}
	s.calls = append(s.calls, call)
	return nil
}

func (s *standInKV) put(_ context.Context, bucket, key string, doc map[string]any) error {
	return s.record(kvCall{verb: "put", bucket: bucket, key: key, doc: doc})
}

func (s *standInKV) merge(_ context.Context, bucket, key string, fields map[string]any) error {
	return s.record(kvCall{verb: "merge", bucket: bucket, key: key, doc: fields})
}

func (s *standInKV) writes() []kvCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]kvCall(nil), s.calls...)
}

// testExecutor is an executor over stand-ins, with what they received.
type testExecutor struct {
	*actionExecutor
	publisher *standInPublisher
	kv        *standInKV
	triples   *standInTriples       // nil when the set writes no triples
	lifecycle *fakeLifecycleManager // nil with lifecycle actions off
}

// newTestExecutor builds the executor for h through its one constructor, with
// a stand-in triple writer exactly when h writes triples and a fake lifecycle
// manager exactly when h has lifecycle actions on.
func newTestExecutor(t *testing.T, h Handlers) testExecutor {
	t.Helper()
	return newTestExecutorWith(t, h, nil)
}

// newTestExecutorWith is newTestExecutor with the counters registered on
// registry, none when it is nil.
func newTestExecutorWith(t *testing.T, h Handlers, registry *metric.MetricsRegistry) testExecutor {
	t.Helper()
	te := testExecutor{publisher: &standInPublisher{}, kv: &standInKV{}}
	deps := executorDeps{publisher: te.publisher, kv: te.kv, registry: registry, packID: testPackID}
	if h.tripleWrites {
		te.triples = &standInTriples{}
		deps.triples = te.triples
	}
	if h.lifecycleActions {
		te.lifecycle = newFakeManager()
		deps.lifecycle = te.lifecycle
	}
	executor, err := newActionExecutor(h, deps)
	require.NoError(t, err)
	te.actionExecutor = executor
	return te
}

// writingHandlers is the handler set with triple writes on and the given
// product handlers.
func writingHandlers(t *testing.T, product map[string]ActionHandler) Handlers {
	t.Helper()
	h, err := NewHandlers(product, HandlerConfig{TripleWrites: true})
	require.NoError(t, err)
	return h
}

// handlerRun is one call of a recording handler's Run.
type handlerRun struct {
	action Action
	ec     *ExecutionContext
}

// recordingHandler is a product's handler that records what it is handed and
// returns result. When publish is set, Run publishes it through its outputs
// first. Not safe for concurrent use.
type recordingHandler struct {
	checked []Action
	runs    []handlerRun
	publish string
	result  error
}

func (h *recordingHandler) Check(a Action) error {
	h.checked = append(h.checked, a)
	return nil
}

func (h *recordingHandler) Run(ctx context.Context, a Action, ec *ExecutionContext, out Outputs) error {
	h.runs = append(h.runs, handlerRun{action: a, ec: ec})
	if h.publish != "" {
		if err := out.Publish(ctx, h.publish, []byte(`{"from":"product"}`)); err != nil {
			return err
		}
	}
	return h.result
}

// standInOutputs is an Outputs the action runner did not build, as a test of
// a product's handler would pass. It counts every call.
type standInOutputs struct{ calls int }

func (o *standInOutputs) Publish(context.Context, string, []byte) error {
	o.calls++
	return nil
}

func (o *standInOutputs) AddTriple(context.Context, string, string, any) error {
	o.calls++
	return nil
}

func requireInvalidNaming(t *testing.T, err error, names ...string) {
	t.Helper()
	require.Error(t, err)
	assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
	for _, name := range names {
		assert.ErrorContains(t, err, name)
	}
}

// Requirements: rule-actions/"An action runs through its type's handler", "A
// handler's error reaches the caller intact", and "A handler changes the world
// through its outputs" (the guard on a built-in handed other outputs).
func TestRunDispatch(t *testing.T) {
	declareTestPredicates()
	// The action as the rule file holds it: Body must be these bytes.
	const action = `{"type": "test_family", "agent": {"role": "planner"},   "note": "a & b"}`
	const ruleJSON = `{"id": "r1", "type": "expression",
	  "conditions": [{"field": "$message.name", "operator": "eq", "value": "x"}],
	  "on_enter": [` + action + `]}`

	load := func(t *testing.T, product *recordingHandler) (testExecutor, loadedAction) {
		t.Helper()
		h := writingHandlers(t, map[string]ActionHandler{"test_family": product})
		def, err := DecodeDefinition([]byte(ruleJSON), decodeSource)
		require.NoError(t, err)
		loaded, err := Load(def, decodeSource, h)
		require.NoError(t, err)
		require.Len(t, loaded.onEnter, 1)
		return newTestExecutor(t, h), loaded.onEnter[0]
	}

	t.Run("a product's handler checks at load and runs at fire", func(t *testing.T) {
		product := &recordingHandler{publish: "alerts.raised"}
		executor, loaded := load(t, product)
		require.Len(t, product.checked, 1, "Check ran at load")
		assert.Equal(t, action, string(product.checked[0].Body))

		ec := &ExecutionContext{EntityID: droneID(t)}
		require.NoError(t, executor.run(t.Context(), "r1", loaded, ec))
		require.Len(t, product.runs, 1)
		assert.Equal(t, action, string(product.runs[0].action.Body), "Body is the rule file's bytes")
		assert.Same(t, ec, product.runs[0].ec)
		// The outputs Run was handed are the framework's: what the handler
		// publishes reaches the executor's publisher.
		sent := executor.publisher.messages()
		require.Len(t, sent, 1)
		assert.Equal(t, "alerts.raised", sent[0].subject)
		assert.JSONEq(t, `{"from":"product"}`, string(sent[0].data))
	})

	var nilCtx context.Context
	refusals := []struct {
		name   string
		run    func(t *testing.T, e testExecutor, loaded loadedAction, ec *ExecutionContext) error
		typeIs string
	}{
		{"a type the set does not hold", func(t *testing.T, e testExecutor, _ loadedAction, ec *ExecutionContext) error {
			return e.run(t.Context(), "r1", loadedTestAction(t, "r1", `{"type": "absent_family"}`), ec)
		}, "absent_family"},
		{"a nil context", func(_ *testing.T, e testExecutor, loaded loadedAction, ec *ExecutionContext) error {
			return e.run(nilCtx, "r1", loaded, ec)
		}, "test_family"},
		{"a nil execution context", func(t *testing.T, e testExecutor, loaded loadedAction, _ *ExecutionContext) error {
			return e.run(t.Context(), "r1", loaded, nil)
		}, "test_family"},
	}
	for _, tc := range refusals {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			product := &recordingHandler{}
			executor, loaded := load(t, product)
			err := tc.run(t, executor, loaded, &ExecutionContext{EntityID: droneID(t)})
			requireInvalidNaming(t, err, `"r1"`, tc.typeIs)
			assert.Empty(t, product.runs, "no handler is called")
		})
	}

	t.Run("a deny verdict passes through", func(t *testing.T) {
		product := &recordingHandler{result: &DenyVerdict{RuleID: "r1", Reason: "over budget"}}
		executor, loaded := load(t, product)
		err := executor.run(t.Context(), "r1", loaded, &ExecutionContext{EntityID: droneID(t)})
		var verdict *DenyVerdict
		require.True(t, errors.As(err, &verdict), "errors.As finds the verdict: %v", err)
		assert.Equal(t, "over budget", verdict.Reason)
		assert.True(t, errors.Is(err, ErrDenyVerdict))
		assert.ErrorContains(t, err, `"r1"`)
		assert.ErrorContains(t, err, "test_family")
	})

	t.Run("a transient error keeps its class", func(t *testing.T) {
		product := &recordingHandler{result: errs.Classified(errs.ErrorTransient, errors.New("agent queue full"))}
		executor, loaded := load(t, product)
		err := executor.run(t.Context(), "r1", loaded, &ExecutionContext{EntityID: droneID(t)})
		require.Error(t, err)
		assert.True(t, errs.IsTransient(err), "still transient: %v", err)
		assert.ErrorContains(t, err, `"r1"`)
		assert.ErrorContains(t, err, "test_family")
	})

	// Handlers has no exported lookup, so no product reaches a built-in to
	// hand it outputs of its own; the guard keeps a built-in from running over
	// outputs that would skip the framework's checks.
	t.Run("a built-in refuses outputs the runner did not build", func(t *testing.T) {
		h := writingHandlers(t, nil)
		bodies := map[string]string{
			ActionTypePublish:             `{"type": "publish", "subject": "alerts.raised"}`,
			ActionTypeAddTriple:           `{"type": "add_triple", "predicate": "` + declaredPredicate + `", "object": "on"}`,
			ActionTypeRemoveTriple:        `{"type": "remove_triple", "predicate": "` + declaredPredicate + `"}`,
			ActionTypeUpdateTriple:        `{"type": "update_triple", "predicate": "` + declaredPredicate + `", "object": "on"}`,
			ActionTypeReconcilePredicates: `{"type": "reconcile_predicates"}`,
			ActionTypeUpdateKV:            `{"type": "update_kv"}`,
			ActionTypeLifecycleTransition: `{"type": "lifecycle_transition"}`,
			ActionTypeLifecycleComplete:   `{"type": "lifecycle_complete"}`,
			ActionTypeLifecycleFail:       `{"type": "lifecycle_fail"}`,
		}
		require.Len(t, bodies, len(builtinActionTypes))
		for actionType, body := range bodies {
			out := &standInOutputs{}
			err := h.byType[actionType].Run(t.Context(), decodeTestAction(t, body),
				&ExecutionContext{EntityID: droneID(t)}, out)
			requireInvalidNaming(t, err, "outputs")
			assert.Zero(t, out.calls, "%s: nothing is sent", actionType)
		}
	})
}

// Requirement: rule-actions/"The executor is built once with its dependencies".
func TestNewActionExecutorRefuses(t *testing.T) {
	writes := writingHandlers(t, nil)
	noWrites, err := NewHandlers(nil, HandlerConfig{})
	require.NoError(t, err)
	publisher := &standInPublisher{}
	kv := &standInKV{}
	writer := &standInTriples{}
	withContracts := reconcileHandlers(t, reconcileTestContracts())
	reconciler := &standInReconciler{}
	lifecycleOn, err := NewHandlers(nil, HandlerConfig{LifecycleActions: true})
	require.NoError(t, err)
	manager := newFakeManager()

	cases := []struct {
		name     string
		handlers Handlers
		deps     executorDeps
		cause    string
	}{
		{"a zero handler set", Handlers{}, executorDeps{publisher: publisher, kv: kv}, "NewHandlers"},
		{"no publisher", noWrites, executorDeps{kv: kv}, "publisher"},
		{"no KV writer", noWrites, executorDeps{publisher: publisher}, "KV writer"},
		{"triple writes on and no writer", writes, executorDeps{publisher: publisher, kv: kv}, "triple"},
		{"a writer with triple writes off", noWrites, executorDeps{publisher: publisher, kv: kv, triples: writer}, "triple"},
		{"contracts with no reconciler", withContracts, executorDeps{publisher: publisher, kv: kv}, "reconciler"},
		{"a reconciler with no contracts", noWrites, executorDeps{publisher: publisher, kv: kv, reconciler: reconciler},
			"projection contracts"},
		{"lifecycle actions on and no manager", lifecycleOn, executorDeps{publisher: publisher, kv: kv},
			"lifecycle manager"},
		{"a manager with lifecycle actions off", noWrites, executorDeps{publisher: publisher, kv: kv, lifecycle: manager},
			"lifecycle actions off"},
	}
	for _, tc := range cases {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			executor, err := newActionExecutor(tc.handlers, tc.deps)
			requireInvalidNaming(t, err, tc.cause)
			assert.Nil(t, executor)
		})
	}

	t.Run("accepts a set and a writer that agree", func(t *testing.T) {
		executor, err := newActionExecutor(noWrites, executorDeps{publisher: publisher, kv: kv})
		require.NoError(t, err)
		assert.NotNil(t, executor)
		executor, err = newActionExecutor(writes, executorDeps{publisher: publisher, kv: kv, triples: writer})
		require.NoError(t, err)
		assert.NotNil(t, executor)
		executor, err = newActionExecutor(withContracts, executorDeps{publisher: publisher, kv: kv, reconciler: reconciler})
		require.NoError(t, err)
		assert.NotNil(t, executor)
		executor, err = newActionExecutor(lifecycleOn, executorDeps{publisher: publisher, kv: kv, lifecycle: manager})
		require.NoError(t, err)
		assert.NotNil(t, executor)
	})

	// Another component already owns the failures counter's key with other
	// labels, so the executor's failures would be counted nowhere.
	t.Run("refuses a registry whose failures counter has other labels", func(t *testing.T) {
		registry := metric.NewMetricsRegistry()
		other := prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "semengine", Subsystem: "rule",
			Name: "action_failures_total", Help: "another component's failures"}, []string{"action_type"})
		_, err := metric.RegisterOrGet(registry, "rule", "action_failures_total", other)
		require.NoError(t, err)

		executor, err := newActionExecutor(noWrites, executorDeps{publisher: publisher, kv: kv, registry: registry})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "rule.action_failures_total")
		assert.Nil(t, executor)
	})
}

// addingHandler is a product's handler that adds the triple its body names
// through its outputs. Safe for concurrent use: it keeps no state.
type addingHandler struct{}

func (addingHandler) Check(Action) error { return nil }

func (addingHandler) Run(ctx context.Context, a Action, ec *ExecutionContext, out Outputs) error {
	var body struct {
		Object string `json:"object"`
	}
	if err := json.Unmarshal(a.Body, &body); err != nil {
		return err
	}
	return out.AddTriple(ctx, ec.EntityID, declaredPredicate, body.Object)
}

// Requirement: rule-actions/"The executor is built once with its
// dependencies" (safe for concurrent runs). Run it under -race.
func TestRunConcurrent(t *testing.T) {
	declareTestPredicates()
	executor := newTestExecutor(t, writingHandlers(t, map[string]ActionHandler{"test_family": addingHandler{}}))

	// Each rule's action writes, as a different type in turn, its own object
	// to its own entity; the publish actions publish to their own subject.
	kinds := []struct{ body, verb string }{
		{`{"type": "add_triple", "predicate": "` + declaredPredicate + `", "object": "%s"}`, "add"},
		{`{"type": "remove_triple", "predicate": "` + declaredPredicate + `"}`, "remove"},
		{`{"type": "update_triple", "predicate": "` + declaredPredicate + `", "object": "%s"}`, "replace"},
		{`{"type": "test_family", "object": "%s"}`, "add"},
		{`{"type": "publish", "subject": "alerts.%s"}`, ""},
	}
	const rules = 40
	type want struct {
		ruleID, entity, verb, object string
	}
	wants := make([]want, rules)
	actions := make([]loadedAction, rules)
	for i := range rules {
		kind := kinds[i%len(kinds)]
		object := fmt.Sprintf("obj-%d", i)
		body := kind.body
		if kind.verb != "remove" {
			body = fmt.Sprintf(kind.body, object)
		}
		actions[i] = loadedTestAction(t, fmt.Sprintf("rule-%d", i), body)
		wants[i] = want{
			ruleID: fmt.Sprintf("rule-%d", i),
			entity: semantictest.EntityID(t, "c360", "platform1", "robotics", "mav1", "drone", fmt.Sprintf("%03d", i)),
			verb:   kind.verb, object: object,
		}
	}

	var wg sync.WaitGroup
	runErrs := make([]error, rules)
	for i := range rules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// An execution context is one evaluation's, never shared.
			runErrs[i] = executor.run(t.Context(), wants[i].ruleID, actions[i], &ExecutionContext{EntityID: wants[i].entity})
		}()
	}
	// Every run has returned, so every write and publish it made is recorded.
	wg.Wait()
	for i, err := range runErrs {
		require.NoError(t, err, "run %d", i)
	}

	byRule := map[string]tripleCall{}
	for _, call := range executor.triples.writes() {
		_, repeated := byRule[call.ruleID]
		require.False(t, repeated, "one write for %s", call.ruleID)
		byRule[call.ruleID] = call
	}
	subjects := map[string]bool{}
	for _, message := range executor.publisher.messages() {
		subjects[message.subject] = true
	}
	for _, w := range wants {
		if w.verb == "" {
			assert.True(t, subjects["alerts."+w.object], "%s published", w.ruleID)
			assert.NotContains(t, byRule, w.ruleID)
			continue
		}
		call, ok := byRule[w.ruleID]
		require.True(t, ok, "%s wrote", w.ruleID)
		assert.Equal(t, w.verb, call.verb, w.ruleID)
		assert.Equal(t, w.entity, call.subject, w.ruleID)
		assert.Equal(t, declaredPredicate, call.predicate, w.ruleID)
		if w.verb != "remove" {
			assert.Equal(t, w.object, call.object, w.ruleID)
		}
	}
	assert.Len(t, byRule, rules-rules/len(kinds))
	assert.Len(t, subjects, rules/len(kinds))
}
