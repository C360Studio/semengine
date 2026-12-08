package readiness

import (
	"testing"

	"github.com/c360studio/semengine/graph"
)

// TestTemporalKeyIsTheResponder: the temporal index publishes its readiness under the name its
// range verb declares as its responder, so a caller that finds the verb's responder in
// graph.QueryVerbs reads that responder's GRAPH_STATUS key with no second spelling.
func TestTemporalKeyIsTheResponder(t *testing.T) {
	if KeyGraphIndexTemporal != "graph-index-temporal" {
		t.Errorf("KeyGraphIndexTemporal = %q; want graph-index-temporal", KeyGraphIndexTemporal)
	}
	if KeyGraphIndexTemporal != graph.ResponderGraphIndexTemporal {
		t.Errorf("KeyGraphIndexTemporal = %q; want graph.ResponderGraphIndexTemporal, %q",
			KeyGraphIndexTemporal, graph.ResponderGraphIndexTemporal)
	}
}
