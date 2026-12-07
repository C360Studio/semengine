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
		return invalidQueryRequest(err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return invalidQueryRequest(errors.New("data after the request object"))
	}
	return nil
}

func invalidQueryRequest(err error) error {
	return errs.ClassifiedCode(errs.ErrorInvalid, ErrorCodeInvalidRequest, fmt.Errorf("invalid request: %w", err))
}
