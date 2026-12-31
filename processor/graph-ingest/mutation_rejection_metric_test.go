package graphingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/vocabulary"
)

// meteredCanonicalMutation wraps every graph-mutation request handler and meters rejections
// by subject + reason. Under ADR-060, a hard rejection surfaces as (nil body,
// *errs.ClassifiedError) on the error channel — there is no in-body Success/ErrorCode path
// for single-entity mutations. Partial-batch success is still a (body, nil) reply whose
// Results carry each failed subject's outcome and error. Each case uses a UNIQUE subject, so its label series is its own.

func TestMeteredCanonicalMutation_MetersRejectionByErrorCode(t *testing.T) {
	comp := createTestComponentWithMockKV(t)
	const subj = "test.mutation.metric.errorcode"

	// ADR-060: a hard rejection is (nil, *ClassifiedError); the handler returns the typed
	// error, not an in-body Success=false.
	wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
		operation: graphmutation.AppendTriples, subject: subj,
		handler: func(_ context.Context, _ []byte) ([]byte, error) {
			return nil, errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound, errors.New("entity does not exist"))
		},
	})

	counter := comp.mutationRejections.WithLabelValues(subj, graph.ErrorCodeEntityNotFound)
	before := testutil.ToFloat64(counter)

	_, err := wrapped(context.Background(), nil)
	// The handler error passes through unchanged — metering does not suppress it.
	require.Error(t, err, "a hard rejection must surface as a non-nil error")
	var ce *errs.ClassifiedError
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, graph.ErrorCodeEntityNotFound, ce.Code)

	assert.InDelta(t, before+1, testutil.ToFloat64(counter), 0.0001,
		"a rejection must increment {subject, error_code} exactly once")
}

func TestMeteredCanonicalMutation_SuccessDoesNotMeter(t *testing.T) {
	comp := createTestComponentWithMockKV(t)
	const subj = "test.mutation.metric.success"

	wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
		operation: graphmutation.AppendTriples, subject: subj,
		handler: func(_ context.Context, _ []byte) ([]byte, error) {
			// ADR-060: any (body, nil) reply is a success body.
			data, _ := json.Marshal(graph.AppendTriplesResponse{Results: []graph.AppendSubjectResult{{
				EntityID: "a.b.c.d.e.f", Outcome: graph.MutationApplied, KVRevision: 1,
			}}})
			return data, nil
		},
	})

	// A successful response must not increment ANY reason for this subject.
	before := testutil.ToFloat64(comp.mutationRejections.WithLabelValues(subj, "partial_batch")) +
		testutil.ToFloat64(comp.mutationRejections.WithLabelValues(subj, graph.ErrorCodeInternal))
	_, err := wrapped(context.Background(), nil)
	require.NoError(t, err)
	after := testutil.ToFloat64(comp.mutationRejections.WithLabelValues(subj, "partial_batch")) +
		testutil.ToFloat64(comp.mutationRejections.WithLabelValues(subj, graph.ErrorCodeInternal))
	assert.InDelta(t, before, after, 0.0001, "a success must not be metered as a rejection")
}

// TestMeteredMutation_EmptyCodeIsInternal verifies that a non-nil handler error with an
// empty ClassifiedError.Code (or a plain error) falls through to the "internal" label.
func TestMeteredCanonicalMutation_EmptyCodeIsInternal(t *testing.T) {
	comp := createTestComponentWithMockKV(t)
	const subj = "test.mutation.metric.emptycode"

	// A ClassifiedError with empty Code (edge case: caller omitted the code).
	wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
		operation: graphmutation.AppendTriples, subject: subj,
		handler: func(_ context.Context, _ []byte) ([]byte, error) {
			return nil, errs.ClassifiedCode(errs.ErrorInvalid, "", errors.New("some error without code"))
		},
	})

	counter := comp.mutationRejections.WithLabelValues(subj, graph.ErrorCodeInternal)
	before := testutil.ToFloat64(counter)
	_, err := wrapped(context.Background(), nil)
	require.Error(t, err)
	assert.InDelta(t, before+1, testutil.ToFloat64(counter), 0.0001,
		"a rejection with empty Code must fall through to reason='internal'")
}

func TestMeteredCanonicalMutation_HandlerErrorMeteredAsInternal(t *testing.T) {
	comp := createTestComponentWithMockKV(t)
	const subj = "test.mutation.metric.internal"

	sentinel := errors.New("handler blew up")
	wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
		operation: graphmutation.AppendTriples, subject: subj,
		handler: func(_ context.Context, _ []byte) ([]byte, error) {
			return nil, sentinel
		},
	})

	counter := comp.mutationRejections.WithLabelValues(subj, graph.ErrorCodeInternal)
	before := testutil.ToFloat64(counter)
	_, err := wrapped(context.Background(), nil)
	require.ErrorIs(t, err, sentinel, "the handler error must pass through unchanged")
	assert.InDelta(t, before+1, testutil.ToFloat64(counter), 0.0001,
		"a non-nil handler error must be metered as reason=internal")
}

func TestMeteredCanonicalMutation_PredicateReasonsCountOncePerCandidate(t *testing.T) {
	comp := createTestComponentWithMockKV(t)
	const lane = "test.mutation.metric.predicate-contract"
	contractErr := &graph.EntityPredicateContractError{Violations: []graph.InvalidEntityPredicate{
		{Predicate: "legacy.one", Reason: vocabulary.PredicateReasonArity},                // predicate-audit:invalid {"kind":"stored-predicate","value":"legacy.one","reason":"arity"}
		{Predicate: "legacy.two", Reason: vocabulary.PredicateReasonArity},                // predicate-audit:invalid {"kind":"stored-predicate","value":"legacy.two","reason":"arity"}
		{Predicate: "Legacy.valid.shape", Reason: vocabulary.PredicateReasonSegmentStart}, // predicate-audit:invalid {"kind":"stored-predicate","value":"Legacy.valid.shape","reason":"segment_start"}
	}}
	wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
		operation: graphmutation.AppendTriples, subject: lane,
		handler: func(_ context.Context, _ []byte) ([]byte, error) {
			return nil, errs.WrapInvalid(contractErr, "test", "predicateMetric", "reject candidate")
		},
	})
	ary := comp.predicateContractRejections.WithLabelValues(lane, string(vocabulary.PredicateReasonArity))
	start := comp.predicateContractRejections.WithLabelValues(lane, string(vocabulary.PredicateReasonSegmentStart))
	beforeArity := testutil.ToFloat64(ary)
	beforeStart := testutil.ToFloat64(start)

	_, err := wrapped(context.Background(), nil)
	require.Error(t, err)
	assert.InDelta(t, beforeArity+1, testutil.ToFloat64(ary), 0.0001,
		"two predicates with one reason count as one rejected reason")
	assert.InDelta(t, beforeStart+1, testutil.ToFloat64(start), 0.0001)
}

// A transient refusal with no code tells the caller that graph-ingest has not started and did
// nothing, so it may send the write again. A handler's transient error can follow a write, so the
// one wrapper every mutation passes gives it a code. Errors of the other classes, and codes a
// handler gave, stay as they are.
func TestTransientMutationRefusalAlwaysCarriesACode(t *testing.T) {
	detail := map[string]any{"entity_id": "one"}
	for _, tt := range []struct {
		name  string
		err   error
		class errs.ErrorClass
		code  string
	}{
		{"an ended context", context.Canceled, errs.ErrorTransient, "internal"},
		{"wrapped, no code", errs.WrapTransient(errors.New("lost"), "test", "write", "store"), errs.ErrorTransient, "internal"},
		{"no code, with detail", errs.ClassifiedCodeDetail(errs.ErrorTransient, "", detail, errors.New("lost")),
			errs.ErrorTransient, "internal"},
		{"its own code", errs.ClassifiedCode(errs.ErrorTransient, "busy", errors.New("lost")), errs.ErrorTransient, "busy"},
		{"invalid, no code", errs.ClassifiedCode(errs.ErrorInvalid, "", errors.New("bad")), errs.ErrorInvalid, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			comp := createTestComponentWithMockKV(t)
			var logs bytes.Buffer
			comp.logger = slog.New(slog.NewTextHandler(&logs, nil))
			const subject = "test.mutation.metric.transient"
			wrapped := comp.meteredCanonicalMutation(canonicalMutationRoute{
				operation: graphmutation.AppendTriples, subject: subject,
				handler: func(context.Context, []byte) ([]byte, error) { return nil, tt.err },
			})
			_, err := wrapped(t.Context(), nil)

			require.ErrorIs(t, err, tt.err)
			assert.Equal(t, tt.class, errs.Classify(err))
			var refusal *errs.ClassifiedError
			require.ErrorAs(t, err, &refusal)
			assert.Equal(t, tt.code, refusal.Code)
			if tt.name == "no code, with detail" {
				assert.Equal(t, detail, refusal.Detail)
			}
			reason := tt.code
			if reason == "" {
				reason = "internal"
			}
			assert.InDelta(t, 1, testutil.ToFloat64(comp.mutationRejections.WithLabelValues(subject, reason)), 0.0001)
			assert.Equal(t, 1, strings.Count(logs.String(), "level=WARN"), logs.String())
			assert.Contains(t, logs.String(), "reason="+reason)
		})
	}
}
