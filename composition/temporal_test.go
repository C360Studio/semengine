package composition_test

import (
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	graphindextemporal "github.com/c360studio/semengine/processor/graph-index-temporal"
	"github.com/c360studio/semengine/types"
)

// TestTwoTemporalInstancesRefused: graph-index-temporal declares its range verb as a nats-request
// input, so the second-responder check sees a second instance: two instances give an error-severity
// request_subject_conflict finding on the second, which refuses boot, and one instance alone gives
// none. Without the declared input the two would both answer and overwrite one readiness key.
func TestTwoTemporalInstancesRefused(t *testing.T) {
	registry := component.NewRegistry()
	if err := graphindextemporal.Register(registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	temporal := instance("graph-index-temporal", types.ComponentTypeProcessor)

	one := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"temporal-a": temporal}))
	if got := findingsOfType(one.Errors, composition.TypeRequestSubjectConflict); len(got) != 0 {
		t.Errorf("one instance: request_subject_conflict findings = %+v; want none", got)
	}

	two := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{
		"temporal-a": temporal,
		"temporal-b": temporal,
	}))
	got := findingsOfType(two.Errors, composition.TypeRequestSubjectConflict)
	if len(got) != 1 || got[0].Component != "temporal-b" || got[0].Port != "temporal_queries" {
		t.Fatalf("two instances: request_subject_conflict errors = %+v; want one on temporal-b, port temporal_queries", got)
	}
	if two.Status != composition.StatusErrors {
		t.Errorf("two instances: status %q; want %q", two.Status, composition.StatusErrors)
	}
}
