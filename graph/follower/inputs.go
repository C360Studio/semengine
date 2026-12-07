package follower

import (
	"fmt"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// InputPort returns the input a follower-style component declares by default: entity_watch, a kv-watch of every
// ENTITY_STATES key with no history, the feed Open follows.
func InputPort() component.PortDefinition {
	return component.PortDefinition{Name: "entity_watch", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}}
}

// CheckInputs checks a follower-style component's configured inputs. It accepts exactly one kv-watch of every
// ENTITY_STATES key with no history, under any name, and any other input admit accepts; a nil admit accepts none.
// Any other input, a second full watch among them, advertises a feed nothing reads, so it is refused as invalid
// configuration naming the port; a list with no full watch is refused naming ENTITY_STATES.
func CheckInputs(definitions []component.PortDefinition, admit func(component.Port) bool) error {
	watched := false
	for _, definition := range definitions {
		input, err := definition.Resolve(component.DirectionInput)
		if err != nil {
			return errs.WrapInvalid(err, "follower", "CheckInputs", fmt.Sprintf("resolve input port %q", definition.Name))
		}
		if port, ok := input.Config.(component.KVWatchPort); ok &&
			port.Bucket == graph.BucketEntityStates && len(port.Keys) == 0 && !port.History {
			if watched {
				return errs.WrapInvalid(errs.ErrInvalidConfig, "follower", "CheckInputs",
					fmt.Sprintf("input port %q is a second watch of every %s key; the follower reads one",
						input.Name, graph.BucketEntityStates))
			}
			watched = true
			continue
		}
		if admit != nil && admit(input) {
			continue
		}
		return errs.WrapInvalid(errs.ErrInvalidConfig, "follower", "CheckInputs",
			fmt.Sprintf("input port %q is not an input this component reads; the follower reads one kv-watch of every %s key with no history",
				input.Name, graph.BucketEntityStates))
	}
	if !watched {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "follower", "CheckInputs",
			fmt.Sprintf("an input port watching every %s key with no history is required", graph.BucketEntityStates))
	}
	return nil
}
