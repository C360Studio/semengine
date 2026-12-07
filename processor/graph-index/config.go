package graphindex

import (
	"fmt"
	"reflect"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/pkg/errs"
)

// maxWorkers is the most index lanes a configuration may ask for.
const maxWorkers = 16

// Config holds configuration for graph-index component. Decoding is strict: a key it
// does not define, batch_size among them, is refused.
type Config struct {
	Ports *component.PortConfig `json:"ports" schema:"type:ports,description:Port configuration,category:basic"`
	// Workers is the index lane count, 1 to 16; 0 means the default, 1 (semsource sends 0
	// to mean "use the default").
	Workers int `json:"workers" schema:"type:int,description:Index lane count (1-16; 0 = default 1),category:advanced"`

	// Dependency startup configuration
	StartupAttempts int `json:"startup_attempts,omitempty" schema:"type:int,description:Max attempts to wait for dependencies at startup,category:advanced"`
	StartupInterval int `json:"startup_interval_ms,omitempty" schema:"type:int,description:Interval between startup attempts in milliseconds,category:advanced"`
	CoalesceMs      int `json:"coalesce_ms,omitempty" schema:"type:int,description:Debounce window for entity updates in ms. 0=immediate processing,category:advanced"`
}

// Validate implements component.Validatable interface
func (c *Config) Validate() error {
	if c.Ports == nil {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "ports configuration required")
	}
	if len(c.Ports.Inputs) == 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "at least one input port required")
	}
	// graph-index declares every bucket it writes itself (ownedOutputs), whatever the
	// configuration says, so a configuration lists no outputs.
	if len(c.Ports.Outputs) > 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			"graph-index declares the buckets it writes itself; remove ports.outputs")
	}

	// graph-index reads one fixed source: the follower watches every key of ENTITY_STATES,
	// latest values only. An input declaring another kind, bucket, key filter or history
	// would advertise a feed nothing reads, so it is refused.
	for _, definition := range c.Ports.Inputs {
		input, err := definition.Resolve(component.DirectionInput)
		if err != nil {
			return errs.WrapInvalid(err, "Config", "Validate", "resolve input port")
		}
		watch, ok := input.Config.(component.KVWatchPort)
		if !ok || watch.Bucket != graph.BucketEntityStates || len(watch.Keys) > 0 || watch.History {
			return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
				fmt.Sprintf("input port %q must be a kv-watch of every %s key with no history, the one source graph-index reads",
					input.Name, graph.BucketEntityStates))
		}
	}

	if c.Workers < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "workers cannot be negative")
	}
	if c.Workers > maxWorkers {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			fmt.Sprintf("workers cannot exceed %d", maxWorkers))
	}
	return nil
}

// ApplyDefaults sets default values for configuration. Validate only checks.
func (c *Config) ApplyDefaults() {
	if c.Workers == 0 {
		c.Workers = 1
	}
	if c.StartupAttempts == 0 {
		c.StartupAttempts = 30 // ~15 seconds with 500ms interval
	}
	if c.StartupInterval == 0 {
		c.StartupInterval = 500 // 500ms
	}
	// A configuration with no ports takes DefaultConfig's; a ports block that is
	// present is used as written, never merged with the defaults.
	if c.Ports == nil {
		c.Ports = DefaultConfig().Ports
	}
}

// DefaultConfig returns a valid default configuration
func DefaultConfig() Config {
	return Config{
		Ports: &component.PortConfig{
			Inputs: []component.PortDefinition{
				{Name: "entity_watch", Config: component.KVWatchPort{Bucket: graph.BucketEntityStates}},
			},
		},
		Workers: 1,
	}
}

// schema defines the configuration schema for graph-index component
var schema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))
