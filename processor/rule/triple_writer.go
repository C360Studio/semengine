package rule

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/internal/graphreply"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	semtypes "github.com/c360studio/semengine/pkg/types"
	"github.com/c360studio/semengine/vocabulary"
)

// replaceAttempts bounds the conditional replaces of one remove, update or
// reconcile. A revision mismatch commits nothing, so reading again and
// retrying is safe; the bound stops a busy entity from holding the action for
// ever.
const replaceAttempts = 5

// classifiedRequester is the request/reply call the writer sends through:
// natsclient's classified request.
type classifiedRequester interface {
	RequestClassified(context.Context, string, []byte, time.Duration) ([]byte, error)
}

// tripleWriter writes the rule processor's statements through graph-ingest's
// mutation operations, the only writer of domain entities. Each statement
// carries source rule_engine, the time it is written and confidence 1. Each
// call is handed the ID of the rule the write is for; the writer does not read
// it, and its errors leave naming the rule to the action runner, which wraps
// them. Safe for concurrent use.
type tripleWriter struct {
	mutations *graphmutation.Client
	reader    *graph.ExactEntityReader
	// retry sends again what graph-ingest did not take; nil sends once.
	retry *graphRetry
}

var _ graphWriter = (*tripleWriter)(nil)

func newTripleWriter(requester classifiedRequester) (*tripleWriter, error) {
	mutations, err := graphmutation.NewClient(requester, natsclient.DefaultRequestTimeout)
	if err != nil {
		return nil, fmt.Errorf("rule triple writer: %w", err)
	}
	reader, err := graph.NewExactEntityReader(requester, natsclient.DefaultRequestTimeout)
	if err != nil {
		return nil, fmt.Errorf("rule triple writer: %w", err)
	}
	return &tripleWriter{mutations: mutations, reader: reader}, nil
}

// add appends one rule statement to the existing entity subject, sending its
// request once unless graph-ingest did not take it (graphRetry): an append that
// failed in any other way may still have landed. An append that adds nothing
// succeeds.
func (w *tripleWriter) add(ctx context.Context, _, subject, predicate string, object any) error {
	if err := checkTripleTarget(subject, predicate); err != nil {
		return fmt.Errorf("add %s to %s: %w", predicate, subject, err)
	}
	request := graph.AppendTriplesRequest{Triples: []message.Triple{ruleStatement(subject, predicate, object)}}
	err := w.retry.do(ctx, func() error {
		response, err := w.mutations.Append(ctx, request)
		if err != nil {
			return err
		}
		// Append has checked that the reply holds exactly one result, for subject.
		return graphmutation.AppendResultError(subject, response.Results[0])
	})
	if err != nil {
		return fmt.Errorf("add %s to %s: %w", predicate, subject, err)
	}
	return nil
}

// remove clears the rule statements of predicate on subject and leaves every
// other source's. A predicate holding statements only from other sources is
// refused, classified invalid, naming them, with nothing written: the action
// asked to clear a value it cannot. A predicate holding nothing succeeds with
// nothing written.
func (w *tripleWriter) remove(ctx context.Context, _, subject, predicate string) error {
	return w.reconcile(ctx, "remove", subject, predicate, func(entity *graph.EntityState) ([]message.Triple, bool, error) {
		rules, others := statementsBySource(entity, predicate)
		if rules > 0 {
			return nil, true, nil
		}
		if len(others) > 0 {
			return nil, false, errs.Classified(errs.ErrorInvalid, fmt.Errorf(
				"predicate %s holds no rule statement, only statements from %s", predicate, strings.Join(others, ", ")))
		}
		return nil, false, nil
	})
}

// replace makes object the one rule statement of predicate on subject, in one
// write, and leaves every other source's.
func (w *tripleWriter) replace(ctx context.Context, _, subject, predicate string, object any) error {
	return w.reconcile(ctx, "update", subject, predicate, func(*graph.EntityState) ([]message.Triple, bool, error) {
		return []message.Triple{ruleStatement(subject, predicate, object)}, true, nil
	})
}

// reconcile reads subject exactly and sends a conditional replace of the rule
// statements of predicate with what desired returns for the entity read, or
// sends nothing when desired says so. A revision mismatch reads again and
// retries, up to replaceAttempts in all, and then returns the last mismatch.
// A read or a replace graph-ingest did not take repeats its attempt (graphRetry)
// and uses up none. Any other failure, a commit that may have landed included,
// returns at once.
func (w *tripleWriter) reconcile(
	ctx context.Context,
	verb, subject, predicate string,
	desired func(*graph.EntityState) (statements []message.Triple, send bool, err error),
) error {
	if err := checkTripleTarget(subject, predicate); err != nil {
		return fmt.Errorf("%s %s on %s: %w", verb, predicate, subject, err)
	}
	var mismatch error
	for range replaceAttempts {
		err := w.retry.do(ctx, func() error {
			exact, err := w.reader.ReadExactEntity(ctx, subject)
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			read := time.Now()
			statements, send, err := desired(exact.Entity)
			if err != nil || !send {
				return graphreply.Mark(err, read)
			}
			_, err = w.mutations.Reconcile(ctx, graph.ReconcilePredicatesRequest{
				EntityID: subject, ExpectedRevision: exact.KVRevision, Source: graph.SourceRule,
				Predicates: []string{predicate}, Desired: statements,
			})
			return graphreply.Mark(err, read)
		})
		if err == nil {
			return nil
		}
		if !errors.Is(err, errs.ErrRevisionMismatch) {
			return fmt.Errorf("%s %s on %s: %w", verb, predicate, subject, err)
		}
		mismatch = err
	}
	return fmt.Errorf("%s %s on %s: entity changed under each of %d attempts: %w",
		verb, predicate, subject, replaceAttempts, mismatch)
}

// checkTripleTarget refuses, classified invalid, a subject that is not a
// literal entity ID and a predicate the vocabulary does not declare, before
// anything is sent.
func checkTripleTarget(subject, predicate string) error {
	if err := semtypes.ValidateEntityID(subject); err != nil {
		return errs.Classified(errs.ErrorInvalid, fmt.Errorf("subject: %w", err))
	}
	if err := vocabulary.RequireDeclaredPredicate(predicate); err != nil {
		return errs.Classified(errs.ErrorInvalid, err)
	}
	return nil
}

func ruleStatement(subject, predicate string, object any) message.Triple {
	return message.Triple{
		Subject: subject, Predicate: predicate, Object: object,
		Source: graph.SourceRule, Timestamp: time.Now(), Confidence: 1,
	}
}

// statementsBySource counts entity's rule statements of predicate and lists,
// sorted, the other sources holding it.
func statementsBySource(entity *graph.EntityState, predicate string) (rules int, others []string) {
	for _, statement := range entity.Triples {
		if statement.Predicate != predicate {
			continue
		}
		if statement.Source == graph.SourceRule {
			rules++
		} else if !slices.Contains(others, statement.Source) {
			others = append(others, statement.Source)
		}
	}
	slices.Sort(others)
	return rules, others
}
