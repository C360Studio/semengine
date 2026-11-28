package graphmutation

import (
	"errors"
	"fmt"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// AppendResultError reads one subject's append result: nil when the append
// applied or changed nothing; for an entity that does not exist, an invalid
// error with code entity_not_found naming entityID; for a failed subject, the
// reply's class and code, a class it does not recognise read as fatal (the
// answer errs.Classify gives an unclassified error). A result Append would
// have refused is commit unknown, never success.
func AppendResultError(entityID string, result graph.AppendSubjectResult) error {
	switch result.Outcome {
	case graph.MutationApplied, graph.MutationUnchanged:
		return nil
	case graph.MutationEntityNotFound:
		return errs.ClassifiedCode(errs.ErrorInvalid, graph.ErrorCodeEntityNotFound,
			fmt.Errorf("entity not found: %s", entityID))
	case graph.MutationFailed:
		if result.Error == nil {
			return unknownReply(AppendTriples, fmt.Errorf("append failure for subject %q has no error", entityID))
		}
		return classifiedAppendFailure(result.Error)
	}
	return unknownReply(AppendTriples, errors.New("invalid append outcome "+string(result.Outcome)))
}

func classifiedAppendFailure(failure *graph.MutationFailure) error {
	class := errs.ErrorFatal
	switch failure.Class {
	case errs.ErrorInvalid.String():
		class = errs.ErrorInvalid
	case errs.ErrorTransient.String():
		class = errs.ErrorTransient
	}
	return errs.ClassifiedCode(class, failure.Code, fmt.Errorf("append failed: %s", failure.Code))
}
