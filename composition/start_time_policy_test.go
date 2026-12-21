package composition_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"
)

// TestStartTimePolicyRefused: a JetStream input asking to start at a point in time, which no
// configuration can give, is an error of the offline check naming the value, for every component
// that reads a JetStream input. A delivery policy the engine can start with is not refused.
func TestStartTimePolicyRefused(t *testing.T) {
	registry := component.NewRegistry()
	for name, register := range map[string]func(*component.Registry) error{
		"graph-ingest": graphingest.Register, "objectstore": objectstore.Register, "rule": rule.Register,
	} {
		if err := register(registry); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	// Each entry is a whole component entry as a configuration file holds it; POLICY stands for the
	// deliver_policy field.
	for name, entry := range map[string]string{
		"graph-ingest": `{"type": "processor", "name": "graph-ingest", "enabled": true, "config": {"ports": {"inputs": [
			{"name": "mutations", "required": true, "config": {"kind": "nats-request", "subject": "graph.mutation.>",
				"interface": {"type": "semengine.graph.mutation", "version": "v1"}}},
			{"name": "work", "config": {"kind": "jetstream", POLICY "stream_name": "ENTITY", "subjects": ["entity.>"]}}]}}}`,
		"objectstore": `{"type": "storage", "name": "objectstore", "enabled": true, "config": {"ports": {"inputs": [
			{"name": "work", "config": {"kind": "jetstream", POLICY "stream_name": "ENTITY", "subjects": ["entity.>"]}}],
			"outputs": [{"name": "stored", "config": {"kind": "nats", "subject": "storage.objectstore.stored"}}]}}}`,
		"rule": `{"type": "processor", "name": "rule-processor", "enabled": true, "config": {"pack_id": "drones",
			"ports": {"inputs": [
			{"name": "work", "config": {"kind": "jetstream", POLICY "stream_name": "ENTITY", "subjects": ["entity.>"]}}]}}}`,
	} {
		for _, policy := range []string{"by_start_time", "new", ""} {
			t.Run(name+" "+policy, func(t *testing.T) {
				field := ""
				if policy != "" {
					field = `"deliver_policy": "` + policy + `",`
				}
				var config types.ComponentConfig
				if err := json.Unmarshal([]byte(strings.Replace(entry, "POLICY", field, 1)), &config); err != nil {
					t.Fatalf("decode entry: %v", err)
				}
				result := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"one": config}))
				got := findingsOfType(result.Errors, composition.TypePortDeclarationError)
				if policy == "by_start_time" {
					if len(got) != 1 || got[0].Component != "one" || !strings.Contains(got[0].Message, `"deliver_policy"`) ||
						!strings.Contains(got[0].Message, `"by_start_time"`) {
						t.Fatalf("port declaration errors = %+v; want one naming deliver_policy and by_start_time", got)
					}
					return
				}
				if len(got) != 0 {
					t.Fatalf("port declaration errors = %+v; want none", got)
				}
			})
		}
	}
}
