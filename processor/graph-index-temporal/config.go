package graphindextemporal

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/pkg/errs"
)

// Config holds the graph-index-temporal configuration. Decoding is strict: a key it does not
// define is refused, naming it.
type Config struct {
	Ports *component.PortConfig `json:"ports" schema:"type:ports,description:Port configuration,category:basic"`

	// StartupAttempts and StartupInterval bound the wait for ENTITY_STATES at Start; zero takes the
	// follower's default, 30 attempts 500 ms apart.
	StartupAttempts int `json:"startup_attempts,omitempty" schema:"type:int,description:Max attempts to wait for dependencies at startup,category:advanced"`
	StartupInterval int `json:"startup_interval_ms,omitempty" schema:"type:int,description:Interval between startup attempts in milliseconds,category:advanced"`
}

// queriesPort is the input graph-index-temporal serves its range verb on. Declaring it lets the
// composition check see the verb's responder, so a second instance is refused at boot rather than
// left to answer the same subject and overwrite the same readiness key.
func queriesPort() component.PortDefinition {
	return component.PortDefinition{
		Name:     "temporal_queries",
		Required: true,
		Config: component.NATSRequestPort{
			Subject:   "graph.temporal.query.*",
			Interface: &component.InterfaceContract{Type: "graph.temporal", Version: "v1"},
		},
	}
}

// Validate refuses a configuration the component cannot run, naming the setting. It
// only checks; a Config that has not had its defaults applied has no ports and is refused.
func (c *Config) Validate() error {
	if c.Ports == nil {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "ports configuration required")
	}
	// The index is in memory and answered by the component itself, so a declared output would
	// advertise a write it never performs.
	if len(c.Ports.Outputs) > 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			"graph-index-temporal declares no output ports; remove ports.outputs")
	}
	if err := checkInputs(c.Ports.Inputs); err != nil {
		return err
	}
	if c.StartupAttempts < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "startup_attempts cannot be negative")
	}
	if c.StartupInterval < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "startup_interval_ms cannot be negative")
	}
	return nil
}

// checkInputs accepts the follower's one ENTITY_STATES watch and exactly one queries port as
// queriesPort declares it, in either order. Its name, being required and everything under config
// must match: a port that says anything else would advertise what nothing serves, or hide the
// responder from the composition check. Its description and external statement are the
// operator's.
func checkInputs(inputs []component.PortDefinition) error {
	want, err := queriesPort().Resolve(component.DirectionInput)
	if err != nil {
		return errs.WrapInvalid(err, "Config", "Validate", "resolve the queries port")
	}
	var queries []component.Port
	err = follower.CheckInputs(inputs, func(port component.Port) bool {
		if port.Name != want.Name {
			return false
		}
		queries = append(queries, port)
		return true
	})
	if err != nil {
		return err
	}
	if len(queries) != 1 || !queries[0].Required || !reflect.DeepEqual(queries[0].Config, want.Config) {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			fmt.Sprintf("exactly one input port %q is required: the required nats-request port on graph.temporal.query.*, graph.temporal v1, with no retries and no timeout but the default; got %d",
				want.Name, len(queries)))
	}
	return nil
}

// ApplyDefaults resolves each zero value to the value its reader uses. Validate only checks. A
// configuration with no ports takes DefaultConfig's; a ports block that is present is used as
// written, never merged with the defaults.
func (c *Config) ApplyDefaults() {
	if c.Ports == nil {
		c.Ports = DefaultConfig().Ports
	}
}

// DefaultConfig returns a valid default configuration: the ENTITY_STATES watch and the queries
// port.
func DefaultConfig() Config {
	return Config{
		Ports: &component.PortConfig{
			Inputs: []component.PortDefinition{follower.InputPort(), queriesPort()},
		},
	}
}

// decodeConfig decodes rawConfig strictly (component.DecodeConfig). Empty rawConfig is the zero
// Config, which ApplyDefaults resolves to DefaultConfig's values.
func decodeConfig(rawConfig json.RawMessage) (Config, error) {
	var config Config
	if err := component.DecodeConfig(rawConfig, &config); err != nil {
		return Config{}, errs.Wrap(err, "CreateGraphIndexTemporal", "factory", "config unmarshal")
	}
	return config, nil
}

// schema defines the configuration schema for the graph-index-temporal component.
var schema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))
