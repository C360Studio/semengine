package graphmutation

import (
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/graphreply"
	semerrs "github.com/c360studio/semengine/pkg/errs"
)

// The expected class and code of each case come from the outcome table in
// graph.AppendSubjectResult's contract: applied and unchanged are success, a
// missing entity is invalid entity_not_found, and a failed subject keeps the
// reply's class and code, an unknown class read as fatal.
func TestAppendResultError(t *testing.T) {
	for _, outcome := range []graph.MutationOutcome{graph.MutationApplied, graph.MutationUnchanged} {
		result := graph.AppendSubjectResult{EntityID: clientTestEntity, Outcome: outcome, KVRevision: 3}
		if err := AppendResultError(clientTestEntity, result); err != nil {
			t.Fatalf("%s: AppendResultError = %v, want nil", outcome, err)
		}
	}

	cases := []struct {
		name      string
		result    graph.AppendSubjectResult
		wantClass semerrs.ErrorClass
		wantCode  string
		wantText  string
	}{
		{
			name:      "entity not found",
			result:    graph.AppendSubjectResult{EntityID: clientTestEntity, Outcome: graph.MutationEntityNotFound},
			wantClass: semerrs.ErrorInvalid, wantCode: graph.ErrorCodeEntityNotFound, wantText: clientTestEntity,
		},
		{
			name: "failed invalid",
			result: graph.AppendSubjectResult{EntityID: clientTestEntity, Outcome: graph.MutationFailed,
				Error: &graph.MutationFailure{Class: semerrs.ErrorInvalid.String(), Code: "structural_invalid"}},
			wantClass: semerrs.ErrorInvalid, wantCode: "structural_invalid", wantText: "structural_invalid",
		},
		{
			name: "failed transient",
			result: graph.AppendSubjectResult{EntityID: clientTestEntity, Outcome: graph.MutationFailed,
				Error: &graph.MutationFailure{Class: semerrs.ErrorTransient.String(), Code: "internal"}},
			wantClass: semerrs.ErrorTransient, wantCode: "internal", wantText: "internal",
		},
		{
			name: "failed with a class nobody declares",
			result: graph.AppendSubjectResult{EntityID: clientTestEntity, Outcome: graph.MutationFailed,
				Error: &graph.MutationFailure{Class: "novel", Code: "odd"}},
			wantClass: semerrs.ErrorFatal, wantCode: "odd", wantText: "odd",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := AppendResultError(clientTestEntity, tc.result)
			var classified *semerrs.ClassifiedError
			if _, replied := graphreply.At(err); !replied {
				t.Errorf("%v does not carry that graph-ingest replied", err)
			}
			if !errors.As(err, &classified) {
				t.Fatalf("AppendResultError = %v (%T), want a classified error", err, err)
			}
			if classified.Class != tc.wantClass || classified.Code != tc.wantCode {
				t.Fatalf("class/code = %s/%s, want %s/%s", classified.Class, classified.Code, tc.wantClass, tc.wantCode)
			}
			if !strings.Contains(err.Error(), tc.wantText) {
				t.Fatalf("error %q does not name %q", err, tc.wantText)
			}
		})
	}
}

// A result the wire client would have refused is never read as success: an
// outcome nobody declares, or a failure with no error, is commit unknown.
func TestAppendResultErrorRefusesAnUnreadableResult(t *testing.T) {
	for name, result := range map[string]graph.AppendSubjectResult{
		"unknown outcome":         {EntityID: clientTestEntity, Outcome: "maybe"},
		"failed without an error": {EntityID: clientTestEntity, Outcome: graph.MutationFailed},
	} {
		t.Run(name, func(t *testing.T) {
			err := AppendResultError(clientTestEntity, result)
			var transport *TransportError
			if !errors.As(err, &transport) || transport.Outcome != TransportCommitUnknown {
				t.Fatalf("AppendResultError = %v, want commit unknown", err)
			}
		})
	}
}
