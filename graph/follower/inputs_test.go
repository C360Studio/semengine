package follower

import (
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// TestCheckInputs: CheckInputs accepts exactly one full watch of ENTITY_STATES, under any name, plus the inputs the
// caller's admit function accepts, and refuses anything else as invalid configuration naming the port, or naming
// ENTITY_STATES when the watch is missing.
func TestCheckInputs(t *testing.T) {
	watch := InputPort()
	renamed := component.PortDefinition{Name: "entities", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}}
	storeRead := component.PortDefinition{Name: "bodies", Config: component.StoreReadPort{Bucket: "MESSAGES"}}
	admitStoreRead := func(port component.Port) bool {
		_, ok := port.Config.(component.StoreReadPort)
		return ok
	}

	t.Run("the default input port is the full watch", func(t *testing.T) {
		port, err := watch.Resolve(component.DirectionInput)
		if err != nil {
			t.Fatalf("resolve InputPort: %v", err)
		}
		kv, ok := port.Config.(component.KVWatchPort)
		if watch.Name != "entity_watch" || !ok || kv.Bucket != graph.BucketEntityStates || len(kv.Keys) > 0 || kv.History {
			t.Fatalf("InputPort = %+v, want entity_watch, a kv-watch of every %s key with no history",
				watch, graph.BucketEntityStates)
		}
	})

	accepted := []struct {
		name   string
		inputs []component.PortDefinition
		admit  func(component.Port) bool
	}{
		{"the default input", []component.PortDefinition{watch}, nil},
		{"the watch under another name", []component.PortDefinition{renamed}, nil},
		{"an admitted store read beside the watch", []component.PortDefinition{storeRead, watch}, admitStoreRead},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckInputs(tc.inputs, tc.admit); err != nil {
				t.Fatalf("CheckInputs = %v, want nil", err)
			}
		})
	}

	refused := []struct {
		name   string
		inputs []component.PortDefinition
		admit  func(component.Port) bool
		names  string
	}{
		{"no input", nil, nil, graph.BucketEntityStates},
		{"only an admitted store read", []component.PortDefinition{storeRead}, admitStoreRead, graph.BucketEntityStates},
		{"a second full watch", []component.PortDefinition{watch, renamed}, nil, `"entities"`},
		{"a key filter", []component.PortDefinition{{Name: "some", Config: component.KVWatchPort{
			Bucket: graph.BucketEntityStates, Keys: []string{"a.>"}}}}, nil, `"some"`},
		{"history", []component.PortDefinition{{Name: "all", Config: component.KVWatchPort{
			Bucket: graph.BucketEntityStates, History: true}}}, nil, `"all"`},
		{"another bucket", []component.PortDefinition{watch, {Name: "other", Config: component.KVWatchPort{
			Bucket: graph.BucketCommunityIndex}}}, nil, `"other"`},
		{"a store read with no admit function", []component.PortDefinition{watch, storeRead}, nil, `"bodies"`},
		{"an input that does not resolve", []component.PortDefinition{watch, {Name: "broken"}}, nil, "broken"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckInputs(tc.inputs, tc.admit)
			if !errs.IsInvalid(err) {
				t.Fatalf("CheckInputs = %v, want an invalid-configuration refusal", err)
			}
			if !strings.Contains(err.Error(), tc.names) {
				t.Fatalf("CheckInputs error %q does not name %s", err, tc.names)
			}
		})
	}
}
