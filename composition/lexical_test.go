package composition_test

import (
	"encoding/json"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	"github.com/c360studio/semengine/types"
)

// TestTwoLexicalInstancesRefused: graph-lexical adds the search request it answers to the inputs it
// declares, so the second-responder check sees a second instance whether or not the configuration
// spells out its ports: two instances give an error-severity request_subject_conflict finding on
// the second, which refuses boot, and one instance alone gives no error. Without the declared input
// the two would both answer and overwrite one readiness key.
func TestTwoLexicalInstancesRefused(t *testing.T) {
	registry := component.NewRegistry()
	if err := graphlexical.Register(registry); err != nil {
		t.Fatalf("register: %v", err)
	}
	// Each entry is a whole component entry as a configuration file holds it. The second is the
	// shape a product's configuration file uses: a ports block that lists only the watch.
	for name, entry := range map[string]string{
		"ports omitted": `{"type": "processor", "name": "graph-lexical", "enabled": true, "config": {}}`,
		"watch only": `{"type": "processor", "name": "graph-lexical", "enabled": true, "config": {"ports": {"inputs": [
			{"name": "entity_watch", "config": {"kind": "kv-watch", "bucket": "ENTITY_STATES"}}]}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			var lexical types.ComponentConfig
			if err := json.Unmarshal([]byte(entry), &lexical); err != nil {
				t.Fatalf("decode entry: %v", err)
			}

			one := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"lexical-a": lexical}))
			if len(one.Errors) != 0 {
				t.Errorf("one instance: errors = %+v; want none", one.Errors)
			}

			two := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{
				"lexical-a": lexical,
				"lexical-b": lexical,
			}))
			got := findingsOfType(two.Errors, composition.TypeRequestSubjectConflict)
			if len(got) != 1 || got[0].Component != "lexical-b" || got[0].Port != "lexical_queries" {
				t.Fatalf("two instances: request_subject_conflict errors = %+v; want one on lexical-b, port lexical_queries", got)
			}
			if two.Status != composition.StatusErrors {
				t.Errorf("two instances: status %q; want %q", two.Status, composition.StatusErrors)
			}
		})
	}
}
