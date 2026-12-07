package graph

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/c360studio/semengine/pkg/errs"
)

// DecodeQueryRequest decodes a query verb's request into req strictly, for the responder that serves the verb. A key
// req's type does not define (the error names it), malformed JSON, a value of the wrong type and data after the JSON
// object are refused with class invalid and code ErrorCodeInvalidRequest, so no caller retries them.
func DecodeQueryRequest(data []byte, req any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(req); err != nil {
		return InvalidQueryRequest(err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return InvalidQueryRequest(errors.New("data after the request object"))
	}
	return nil
}

// InvalidQueryRequest is a query responder's refusal of a request it cannot answer as sent: class invalid, so no
// caller retries it, code ErrorCodeInvalidRequest, and err kept in the chain.
func InvalidQueryRequest(err error) error {
	return errs.ClassifiedCode(errs.ErrorInvalid, ErrorCodeInvalidRequest, fmt.Errorf("invalid request: %w", err))
}

// InternalQueryError is a query responder's refusal when its own read or encoding failed: class transient, so a
// caller may retry, code ErrorCodeInternal, and err kept in the chain.
func InternalQueryError(err error) error {
	return errs.ClassifiedCode(errs.ErrorTransient, ErrorCodeInternal, fmt.Errorf("internal error: %w", err))
}
