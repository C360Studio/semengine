package composition_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"
)

// TestUnsafeAckPolicyRefused: a graph-ingest or objectstore JetStream input with the ack policy all
// or none, under which a message can be lost before the component finished it, is an error of the
// offline check that names the port and the policy. The same configuration with explicit, or with
// no policy, is not refused.
func TestUnsafeAckPolicyRefused(t *testing.T) {
	registry := component.NewRegistry()
	if err := graphingest.Register(registry); err != nil {
		t.Fatalf("register graph-ingest: %v", err)
	}
	if err := objectstore.Register(registry); err != nil {
		t.Fatalf("register objectstore: %v", err)
	}
	// Each entry is a whole component entry as a configuration file holds it; POLICY stands for the
	// ack_policy field.
	for name, entry := range map[string]string{
		"graph-ingest": `{"type": "processor", "name": "graph-ingest", "enabled": true, "config": {"ports": {"inputs": [
			{"name": "mutations", "required": true, "config": {"kind": "nats-request", "subject": "graph.mutation.>",
				"interface": {"type": "semengine.graph.mutation", "version": "v1"}}},
			{"name": "work", "config": {"kind": "jetstream", POLICY "stream_name": "ENTITY", "subjects": ["entity.>"]}}]}}}`,
		"objectstore": `{"type": "storage", "name": "objectstore", "enabled": true, "config": {"ports": {"inputs": [
			{"name": "work", "config": {"kind": "jetstream", POLICY "stream_name": "ENTITY", "subjects": ["entity.>"]}}],
			"outputs": [{"name": "stored", "config": {"kind": "nats", "subject": "storage.objectstore.stored"}}]}}}`,
	} {
		for _, policy := range []string{"all", "none", "explicit", ""} {
			t.Run(name+" "+policy, func(t *testing.T) {
				field := ""
				if policy != "" {
					field = `"ack_policy": "` + policy + `",`
				}
				var config types.ComponentConfig
				if err := json.Unmarshal([]byte(strings.Replace(entry, "POLICY", field, 1)), &config); err != nil {
					t.Fatalf("decode entry: %v", err)
				}
				result := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"one": config}))
				got := findingsOfType(result.Errors, composition.TypePortDeclarationError)
				if policy == "all" || policy == "none" {
					if len(got) != 1 || got[0].Component != "one" || !strings.Contains(got[0].Message, `"work"`) ||
						!strings.Contains(got[0].Message, `ack policy "`+policy+`"`) {
						t.Fatalf("port declaration errors = %+v; want one naming work and %s", got, policy)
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
