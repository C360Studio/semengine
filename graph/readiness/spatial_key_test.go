package readiness

import (
	"testing"

	"github.com/c360studio/semengine/graph"
)

// TestSpatialKeyIsTheResponder: the spatial index publishes its readiness under the name its query
// verbs declare as their responder, so a caller that finds a verb's responder in graph.QueryVerbs
// reads that responder's GRAPH_STATUS key with no second spelling.
func TestSpatialKeyIsTheResponder(t *testing.T) {
	if KeyGraphIndexSpatial != "graph-index-spatial" {
		t.Errorf("KeyGraphIndexSpatial = %q; want graph-index-spatial", KeyGraphIndexSpatial)
	}
	if KeyGraphIndexSpatial != graph.ResponderGraphIndexSpatial {
		t.Errorf("KeyGraphIndexSpatial = %q; want graph.ResponderGraphIndexSpatial, %q",
			KeyGraphIndexSpatial, graph.ResponderGraphIndexSpatial)
	}
}
