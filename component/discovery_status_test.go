package component_test

import (
	"encoding/json"
	"testing"

	"github.com/c360studio/semengine/component"
)

// The three status words are the wire contract operators and dashboards read, so each constant
// must encode as its literal word under "status" and decode back to the same constant.
//
// spec: component-lifecycle / A health report's status is one of three words
func TestHealthStatesOnTheWire(t *testing.T) {
	for _, row := range []struct {
		state component.HealthState
		wire  string
	}{
		{component.HealthRunning, `"status":"running"`},
		{component.HealthDegraded, `"status":"degraded"`},
		{component.HealthStopped, `"status":"stopped"`},
	} {
		t.Run(row.wire, func(t *testing.T) {
			encoded, err := json.Marshal(component.HealthStatus{Status: row.state})
			if err != nil {
				t.Fatalf("Marshal = %v", err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatalf("Unmarshal into fields = %v", err)
			}
			if got := `"status":` + string(fields["status"]); got != row.wire {
				t.Errorf("encoded %s, want %s", got, row.wire)
			}
			var decoded component.HealthStatus
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatalf("Unmarshal = %v", err)
			}
			if decoded.Status != row.state {
				t.Errorf("decoded Status = %q, want %q", decoded.Status, row.state)
			}
		})
	}
}
