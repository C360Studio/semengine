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
