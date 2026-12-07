package composition_test

import (
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	graphindexspatial "github.com/c360studio/semengine/processor/graph-index-spatial"
	"github.com/c360studio/semengine/types"
)

// TestTwoSpatialInstancesRefused: graph-index-spatial declares its query verbs as a nats-request
// input, so the second-responder check sees a second instance: two instances give an error-severity
// request_subject_conflict finding on the second, which refuses boot, and one instance alone gives
// none. Without the declared input the two would both answer and overwrite one readiness key.
func TestTwoSpatialInstancesRefused(t *testing.T) {
	registry := component.NewRegistry()
	if err := graphindexspatial.Register(registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	spatial := instance("graph-index-spatial", types.ComponentTypeProcessor)

	one := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"spatial-a": spatial}))
	if got := findingsOfType(one.Errors, composition.TypeRequestSubjectConflict); len(got) != 0 {
		t.Errorf("one instance: request_subject_conflict findings = %+v; want none", got)
	}

	two := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{
		"spatial-a": spatial,
		"spatial-b": spatial,
	}))
	got := findingsOfType(two.Errors, composition.TypeRequestSubjectConflict)
	if len(got) != 1 || got[0].Component != "spatial-b" || got[0].Port != "spatial_queries" {
		t.Fatalf("two instances: request_subject_conflict errors = %+v; want one on spatial-b, port spatial_queries", got)
	}
	if two.Status != composition.StatusErrors {
		t.Errorf("two instances: status %q; want %q", two.Status, composition.StatusErrors)
	}
}
