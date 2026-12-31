package rule

import (
	"context"
	"errors"
	"fmt"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

// Outputs is what an action handler changes the world through when its action
// runs. The rule processor hands every Run its own Outputs, bound to the rule
// the action belongs to, so a handler that publishes and writes through it
// gets the framework's checks and stamps instead of a connection of its own.
// The Outputs a Run is handed is valid only while that Run executes; a handler
// does not keep it for later.
//
// Products call Outputs and never implement it outside tests: a test of a
// product's handler passes a stand-in. Outputs gains a method when a product
// needs one, and every stand-in then adds it.
type Outputs interface {
	// Publish sends data to subject. It refuses, classified invalid and naming
	// the subject, before anything is sent: a subject that starts with "$",
	// which is how NATS names its storage buckets; one in graph.mutation.>, the
	// graph change requests; one in user.response.>, reserved for typed user
	// replies; one in rule-deadline.>, where the rules' pending deadlines are
	// kept; and one that is empty or has an empty part, such as "a..b".
	Publish(ctx context.Context, subject string, data []byte) error

	// AddTriple appends the statement subject, predicate, object to the
	// existing entity subject, through graph-ingest, the one writer of
	// domain entities. The statement carries source rule_engine, the time it
	// is written and confidence 1. subject must be a literal six-part entity
	// ID and predicate a declared predicate, or nothing is sent. An append
	// that adds nothing succeeds; an entity that does not exist fails with
	// code entity_not_found. While graph-ingest is away, as during its
	// restart, the call waits and sends the statement again, up to a limit
	// that an outage's calls share. With the handler set built with triple writes
	// off it fails, classified invalid, and sends nothing.
	AddTriple(ctx context.Context, subject, predicate string, object any) error
}

// publisher sends one message; the rule processor builds it over its NATS
// client.
type publisher interface {
	Publish(ctx context.Context, subject string, data []byte) error
}

// kvWriter writes JSON documents into buckets that already exist; natsKVWriter
// implements it over NATS KV. put replaces the document at key; merge sets
// fields' top-level keys in it, keeping the others, with a compare-and-set
// update.
type kvWriter interface {
	put(ctx context.Context, bucket, key string, doc map[string]any) error
	merge(ctx context.Context, bucket, key string, fields map[string]any) error
}

// graphWriter makes the graph writes of an action, each for the rule
// ruleID; tripleWriter implements them over graph-ingest.
type graphWriter interface {
	add(ctx context.Context, ruleID, subject, predicate string, object any) error
	remove(ctx context.Context, ruleID, subject, predicate string) error
	replace(ctx context.Context, ruleID, subject, predicate string, object any) error
}

// noTripleWritesText says why a triple write is refused with triple writes
// off, at load and at fire alike.
const noTripleWritesText = "the rule processor writes no triples"

// ruleOutputs are the framework's Outputs for one run of one rule's action.
// The built-ins also remove and replace triples, reconcile predicate groups
// and write KV documents through them.
type ruleOutputs struct {
	ruleID     string
	capKey     string // the firing-cap key of the action being run
	publisher  publisher
	kv         kvWriter
	triples    graphWriter                    // nil with triple writes off
	reconciler projection.PredicateReconciler // nil when the set holds no projection contracts
	lifecycle  LifecycleManager               // nil with lifecycle actions off
	retry      *graphRetry                    // sends again what graph-ingest did not take; nil sends once
}

func (o *ruleOutputs) Publish(ctx context.Context, subject string, data []byte) error {
	if err := checkPublishSubject(subject); err != nil {
		return errs.Classified(errs.ErrorInvalid, fmt.Errorf("publish to %q: the subject %w", subject, err))
	}
	if err := o.publisher.Publish(ctx, subject, data); err != nil {
		return fmt.Errorf("publish to %q: %w", subject, err)
	}
	return nil
}

func (o *ruleOutputs) AddTriple(ctx context.Context, subject, predicate string, object any) error {
	if o.triples == nil {
		return noTripleWrites()
	}
	return o.triples.add(ctx, o.ruleID, subject, predicate, object)
}

// removeTriple clears the rule statements of predicate on subject.
func (o *ruleOutputs) removeTriple(ctx context.Context, subject, predicate string) error {
	if o.triples == nil {
		return noTripleWrites()
	}
	return o.triples.remove(ctx, o.ruleID, subject, predicate)
}

// replaceTriple makes object the one rule statement of predicate on subject.
func (o *ruleOutputs) replaceTriple(ctx context.Context, subject, predicate string, object any) error {
	if o.triples == nil {
		return noTripleWrites()
	}
	return o.triples.replace(ctx, o.ruleID, subject, predicate, object)
}

func noTripleWrites() error {
	return errs.Classified(errs.ErrorInvalid,
		errors.New(noTripleWritesText+": the handler set was built with triple writes off"))
}

// reconcile sends request through the predicate reconciler. A revision
// conflict known to have committed nothing sends the same request again, up to
// replaceAttempts in all, and then returns the last conflict: the reconciler
// reads the entity again for each, and the request is never filled again. A call
// graph-ingest did not take is made again (graphRetry) and uses up none of these.
// Any other failure, a commit that may have landed included, returns at once.
func (o *ruleOutputs) reconcile(ctx context.Context, request projection.ReconcileMutation) error {
	if o.reconciler == nil {
		return errs.Classified(errs.ErrorInvalid, errors.New("the rule processor has no predicate reconciler"))
	}
	target := fmt.Sprintf("reconcile group %q of projection contract %q on %s",
		request.Group, request.Contract, request.EntityID)
	var conflict error
	for range replaceAttempts {
		err := o.retry.do(ctx, func() error {
			_, err := o.reconciler.Reconcile(ctx, request)
			return err
		})
		if err == nil {
			return nil
		}
		var mutation *projection.MutationError
		if !errors.As(err, &mutation) || mutation.Kind != projection.MutationRevisionConflict ||
			mutation.Commit != projection.CommitNotCommitted {
			return fmt.Errorf("%s: %w", target, err)
		}
		conflict = err
	}
	return fmt.Errorf("%s: entity changed under each of %d attempts: %w", target, replaceAttempts, conflict)
}
