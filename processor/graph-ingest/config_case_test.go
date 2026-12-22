package graphingest

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/pkg/errs"
)

// TestConfigRefusesKeyInAnotherCase: a top-level key that matches one of graph-ingest's only in letter
// case is refused at construction and at port declaration, class invalid, naming both spellings.
func TestConfigRefusesKeyInAnotherCase(t *testing.T) {
	raw := `{"Ingest_Lanes": 2}`
	_, created := newUnstartedGraphIngest(t, nil, json.RawMessage(raw))
	_, declared := DeclarePorts(json.RawMessage(raw), "graph-ingest")
	for what, err := range map[string]error{"construction": created, "port declaration": declared} {
		if err == nil {
			t.Fatalf("%s accepted %s", what, raw)
		}
		if !errs.IsInvalid(err) {
			t.Fatalf("%s(%s) = %v; want an invalid-config error", what, raw, err)
		}
		for _, want := range []string{"Ingest_Lanes", "ingest_lanes"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("%s(%s) = %v; want it to name %q", what, raw, err, want)
			}
		}
	}
}
