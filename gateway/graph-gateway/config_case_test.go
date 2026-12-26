package graphgateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
)

// TestConfigRefusesKeyInAnotherCase: a top-level key that matches one of graph-gateway's only in letter
// case is refused at construction and at port declaration, class invalid, naming both spellings.
func TestConfigRefusesKeyInAnotherCase(t *testing.T) {
	raw := `{"Query_Timeout_Ms": 1000}`
	_, created := createFromJSON(t, raw)
	_, declared := DeclarePorts(json.RawMessage(raw), "graph-gateway")
	for what, err := range map[string]error{"construction": created, "port declaration": declared} {
		if err == nil {
			t.Fatalf("%s accepted %s", what, raw)
		}
		if !errs.IsInvalid(err) {
			t.Fatalf("%s(%s) = %v; want an invalid-config error", what, raw, err)
		}
		for _, want := range []string{"Query_Timeout_Ms", "query_timeout_ms"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s(%s) = %v; want it to name %q", what, raw, err, want)
			}
		}
	}
}
