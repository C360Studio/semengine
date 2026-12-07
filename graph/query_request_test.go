package graph

import (
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
)

// TestDecodeQueryRequest proves the strict request decode: each refusal is class invalid with code invalid_request
// and names what it refused, and a request the type defines decodes.
func TestDecodeQueryRequest(t *testing.T) {
	refusals := []struct {
		name    string
		request string
		names   string
	}{
		{name: "an unknown key", request: `{"query":"x","min_revison":3}`, names: `"min_revison"`},
		{name: "malformed JSON", request: `{"query":`, names: "invalid request"},
		{name: "data after the object", request: `{"query":"x"} {"query":"y"}`, names: "data after the request object"},
		{name: "a value of the wrong type", request: `{"query":7}`, names: "query"},
	}
	for _, tc := range refusals {
		t.Run(tc.name, func(t *testing.T) {
			var req LexicalSearchRequest
			err := DecodeQueryRequest([]byte(tc.request), &req)
			var classified *errs.ClassifiedError
			if !errors.As(err, &classified) || classified.Class != errs.ErrorInvalid ||
				classified.Code != ErrorCodeInvalidRequest {
				t.Fatalf("DecodeQueryRequest(%s) = %v, want class invalid, code %s", tc.request, err, ErrorCodeInvalidRequest)
			}
			if !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("error %q does not name %q", err, tc.names)
			}
		})
	}

	t.Run("a defined request decodes", func(t *testing.T) {
		var req LexicalSearchRequest
		if err := DecodeQueryRequest([]byte(`{"query":"x","limit":3}`), &req); err != nil {
			t.Fatalf("DecodeQueryRequest = %v, want nil", err)
		}
		if req.Query != "x" || req.Limit != 3 {
			t.Fatalf("request = %+v, want query x and limit 3", req)
		}
	})
}

// TestQueryRefusals proves the two shared refusals: each has its class, code and message prefix and keeps the
// error it was given in the chain.
func TestQueryRefusals(t *testing.T) {
	cause := errors.New("the cause")
	for _, tc := range []struct {
		name   string
		err    error
		class  errs.ErrorClass
		code   string
		prefix string
	}{
		{name: "a bad request", err: InvalidQueryRequest(cause), class: errs.ErrorInvalid, code: ErrorCodeInvalidRequest,
			prefix: "invalid request: the cause"},
		{name: "an internal failure", err: InternalQueryError(cause), class: errs.ErrorTransient, code: ErrorCodeInternal,
			prefix: "internal error: the cause"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var classified *errs.ClassifiedError
			if !errors.As(tc.err, &classified) || classified.Class != tc.class || classified.Code != tc.code {
				t.Fatalf("%v: want class %v, code %s", tc.err, tc.class, tc.code)
			}
			if !strings.Contains(tc.err.Error(), tc.prefix) {
				t.Errorf("message %q does not contain %q", tc.err, tc.prefix)
			}
			if !errors.Is(tc.err, cause) {
				t.Errorf("%v does not keep its cause in the chain", tc.err)
			}
		})
	}
}
