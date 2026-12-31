package rule

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

// executorDeps are what the executor's outputs send through: the publisher,
// the KV writer, the triple writer exactly when the handler set writes
// triples, the predicate reconciler exactly when the set holds projection
// contracts, and the lifecycle manager exactly when the set has lifecycle
// actions on; and the registry its counters register on, nil for none, with
// the ID of the pack they count for.
type executorDeps struct {
	publisher  publisher
	kv         kvWriter
	triples    graphWriter
	reconciler projection.PredicateReconciler
	lifecycle  LifecycleManager
	registry   *metric.MetricsRegistry
	packID     string
	// retry sends again the reconciles and lifecycle calls graph-ingest did
	// not take; the triple writer holds it too. nil sends once.
	retry *graphRetry
	// deadlines publishes the timer of each entry of a rule with a
	// deadline; nil for a processor with no entity input, whose rules have
	// no entries to time.
	deadlines deadlineArmer
}

// deadlineArmer publishes the timer of one rule's pending deadline for one
// entity, which falls due no earlier than pending.Due and, unless it is zero,
// notBefore. A second timer for the same rule and entity replaces the first.
type deadlineArmer interface {
	arm(ctx context.Context, ruleID, entityID string, pending PendingDeadline, notBefore time.Time) error
}

// actionExecutor runs one action of one rule through the handler its type has
// in the set, and fires a rule's action lists. It is built once and changes
// nothing after; runs and firings may be concurrent.
type actionExecutor struct {
	handlers Handlers
	deps     executorDeps
	metrics  fireMetrics
}

// newActionExecutor builds the executor. It refuses, classified invalid, a set
// NewHandlers did not build, no publisher, no KV writer, and a set and its
// writers that disagree: triple writes on with no triple writer, or a triple
// writer with them off; projection contracts with no predicate reconciler, or
// a reconciler with none; lifecycle actions on with no lifecycle manager, or
// a manager with them off. The KV writer is required so that an update_kv
// action never succeeds having written nothing; a composition that holds
// contracts and never hands over the reconciler fails here, before any rule
// fires. Given a registry, it registers the firing counters on it and refuses
// a registration the registry refuses; given none, it registers nothing.
func newActionExecutor(h Handlers, deps executorDeps) (*actionExecutor, error) {
	refuse := func(cause string) (*actionExecutor, error) {
		return nil, errs.Classified(errs.ErrorInvalid, errors.New("rule action executor: "+cause))
	}
	switch {
	case h.byType == nil:
		return refuse("the handler set was not built by NewHandlers")
	case deps.publisher == nil:
		return refuse("no publisher")
	case deps.kv == nil:
		return refuse("no KV writer")
	case h.tripleWrites && deps.triples == nil:
		return refuse("the handler set writes triples and no triple writer is given")
	case !h.tripleWrites && deps.triples != nil:
		return refuse("a triple writer is given and the handler set writes no triples")
	case h.targets != nil && deps.reconciler == nil:
		return refuse("the handler set holds projection contracts and no predicate reconciler is given")
	case h.targets == nil && deps.reconciler != nil:
		return refuse("a predicate reconciler is given and the handler set holds no projection contracts")
	case h.lifecycleActions && deps.lifecycle == nil:
		return refuse("the handler set has lifecycle actions on and no lifecycle manager is given")
	case !h.lifecycleActions && deps.lifecycle != nil:
		return refuse("a lifecycle manager is given and the handler set was built with lifecycle actions off")
	}
	metrics, err := newFireMetrics(deps.registry)
	if err != nil {
		return nil, fmt.Errorf("rule action executor: %w", err)
	}
	return &actionExecutor{handlers: h, deps: deps, metrics: metrics}, nil
}

// run runs a, a loaded action of the rule ruleID, with ec: it calls Run on
// the handler for a's type with outputs bound to ruleID and a's firing-cap
// key. A nil ctx, a nil ec and a type the set does not hold are refused,
// classified invalid, with no handler called. A handler's error returns
// wrapped, naming the rule and the type.
func (e *actionExecutor) run(ctx context.Context, ruleID string, a loadedAction, ec *ExecutionContext) error {
	refuse := func(cause string) error {
		return errs.Classified(errs.ErrorInvalid, fmt.Errorf("rule %q: %s action: %s", ruleID, a.Type, cause))
	}
	if ctx == nil {
		return refuse("nil context")
	}
	if ec == nil {
		return refuse("nil execution context")
	}
	handler, ok := e.handlers.byType[a.Type]
	if !ok {
		return refuse("the type is not in the handler set")
	}
	out := &ruleOutputs{
		ruleID: ruleID, capKey: a.key,
		publisher: e.deps.publisher, kv: e.deps.kv, triples: e.deps.triples, reconciler: e.deps.reconciler,
		retry: e.deps.retry,
	}
	if e.deps.lifecycle != nil {
		out.lifecycle = retryingLifecycle{e.deps.lifecycle, e.deps.retry}
	}
	if err := handler.Run(ctx, a.Action, ec, out); err != nil {
		return fmt.Errorf("rule %q: %s action: %w", ruleID, a.Type, err)
	}
	return nil
}
