package composition_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/processor/rule"
	"github.com/c360studio/semengine/storage/objectstore"
	"github.com/c360studio/semengine/types"
)

// TestSystemOutputSubjectRefused: a configured output port on a storage bucket's subject is an
// error of the offline check for each component that publishes on a configured subject. The
// document itself is invalid too, which is what stops a start before any stream is created.
func TestSystemOutputSubjectRefused(t *testing.T) {
	registry := component.NewRegistry()
	for name, register := range map[string]func(*component.Registry) error{
		"rule": rule.Register, "objectstore": objectstore.Register,
	} {
		if err := register(registry); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	// Each entry is a whole component entry as a configuration file holds it; SUBJECT stands for
	// the output port's subject.
	for name, entry := range map[string]string{
		"rule": `{"type": "processor", "name": "rule-processor", "enabled": true, "config": {"pack_id": "drones", "ports": {
			"inputs": [{"name": "work", "config": {"kind": "nats", "subject": "entity.>"}}],
			"outputs": [{"name": "rule_events", "config": {"kind": "nats", "subject": "SUBJECT"}}]}}}`,
		"objectstore": `{"type": "storage", "name": "objectstore", "enabled": true, "config": {"ports": {
			"inputs": [{"name": "work", "config": {"kind": "nats", "subject": "entity.>"}}],
			"outputs": [{"name": "stored", "config": {"kind": "nats", "subject": "SUBJECT"}}]}}}`,
	} {
		for _, tc := range []struct {
			subject string
			want    int
		}{{"$KV.ENTITY_STATES.a", 1}, {"events.a", 0}} {
			t.Run(name+" "+tc.subject, func(t *testing.T) {
				var config types.ComponentConfig
				if err := json.Unmarshal([]byte(strings.Replace(entry, "SUBJECT", tc.subject, 1)), &config); err != nil {
					t.Fatalf("decode entry: %v", err)
				}
				result := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{"one": config}))
				for finding, owner := range map[string]string{
					composition.TypePortDeclarationError: "one", composition.TypeConfigInvalid: "config",
				} {
					got := findingsOfType(result.Errors, finding)
					if len(got) != tc.want {
						t.Fatalf("%s errors = %+v; want %d", finding, got, tc.want)
					}
					if tc.want == 1 && (got[0].Component != owner || !strings.Contains(got[0].Message, `"`+tc.subject+`"`)) {
						t.Fatalf("%s error = %+v; want one on %q naming %s", finding, got[0], owner, tc.subject)
					}
				}
			})
		}
	}
}
