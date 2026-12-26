package graphclustering

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/pkg/errs"
)

// defaultDetectionInterval is the time between publications when detection_interval is
// unset.
const defaultDetectionInterval = "30s"

// removedKeys are configuration keys an operator may still write that graph-clustering does not
// define, each with what replaces it. A configuration carrying one is refused at construction
// with that guidance, where strict decoding alone would only say the key is unknown.
var removedKeys = map[string]string{
	"batch_size":          "it was never read; changed groups are published every detection_interval",
	"enable_llm":          "LLM community summaries are tier 2 and not ported (#485); records carry a statistical summary",
	"enhancement_workers": "LLM community summaries are tier 2 and not ported (#485)",
	"min_community_size": "communities are entity-ID prefix groups, not label propagation (ADR-099); " +
		"every group is kept whatever its size",
	"max_iterations": "communities are entity-ID prefix groups, not label propagation (ADR-099); nothing iterates",
	"entity_id_edges": "communities are entity-ID prefix groups (ADR-099); no edges are synthesized, " +
		"siblings share their prefix group",
	"semantic_edges":      "communities are entity-ID prefix groups (ADR-099); no semantic edges are synthesized",
	"allow_ungated_reads": "graph-clustering reads no other index, so there is no readiness gate to bypass (ADR-099)",
	"enable_anomaly_detection": "anomaly detection is not ported and will not be (owner ruling, " +
		"PR #582 comment 6768832111)",
	"anomaly_config": "anomaly detection is not ported and will not be (owner ruling, PR #582 comment 6768832111)",
}

// Config holds the graph-clustering configuration. Decoding is strict: a key it does not
// define is refused, and a removed key is refused with what replaces it.
type Config struct {
	Ports *component.PortConfig `json:"ports" schema:"type:ports,description:Port configuration,category:basic"`
	// DetectionInterval is the time between publications of the changed groups, a Go duration
	// such as 30s or 5m; empty means 30s.
	DetectionInterval string `json:"detection_interval,omitempty" schema:"type:string,description:Interval between publications of changed groups (e.g. 30s or 5m),category:basic"`
	// TextSuffixes are the predicate suffixes whose string values keywords are counted from: the
	// values entitytext.Rule.Values selects, as graph-embedding reads them; empty means
	// entitytext.DefaultSuffixes. Set it to graph-lexical's list so both select the same values;
	// graph-lexical also indexes label predicates and offloaded bodies, which keywords do not read.
	TextSuffixes []string `json:"text_suffixes,omitempty" schema:"type:array,description:Predicate suffixes whose string values keywords are counted from; set it to graph-lexical's text_suffixes. Defaults to common text predicates,category:advanced"`

	// StartupAttempts and StartupInterval bound the wait for ENTITY_STATES at Start; zero takes the
	// follower's default, 30 attempts 500 ms apart.
	StartupAttempts int `json:"startup_attempts,omitempty" schema:"type:int,description:Max attempts to wait for dependencies at startup,category:advanced"`
	StartupInterval int `json:"startup_interval_ms,omitempty" schema:"type:int,description:Interval between startup attempts in milliseconds,category:advanced"`
}

// Validate refuses a configuration the component cannot run, naming the setting.
func (c *Config) Validate() error {
	if c.Ports == nil {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "ports configuration required")
	}
	// graph-clustering declares every bucket it writes itself (ownedOutputs), whatever the
	// configuration says, so a configuration lists no outputs.
	if len(c.Ports.Outputs) > 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			"graph-clustering declares the buckets it writes itself; remove ports.outputs")
	}
	// The one input is the follower's watch of every ENTITY_STATES key with no history; any
	// other would advertise a feed nothing reads, so it is refused naming the port.
	if err := follower.CheckInputs(c.Ports.Inputs, nil); err != nil {
		return err
	}
	if _, err := c.interval(); err != nil {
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

// interval is the parsed detection_interval. A value that does not parse or is not above zero is
// refused, never replaced by the 30s default.
func (c *Config) interval() (time.Duration, error) {
	d, err := time.ParseDuration(c.DetectionInterval)
	if err != nil {
		return 0, errs.WrapInvalid(err, "Config", "Validate",
			fmt.Sprintf("detection_interval %q is not a duration such as 30s or 5m", c.DetectionInterval))
	}
	if d <= 0 {
		return 0, errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			fmt.Sprintf("detection_interval %q must be above zero", c.DetectionInterval))
	}
	return d, nil
}

// ApplyDefaults resolves each zero value to the value its reader uses. Validate only checks.
func (c *Config) ApplyDefaults() {
	if len(c.TextSuffixes) == 0 {
		c.TextSuffixes = entitytext.DefaultSuffixes()
	}
	if c.DetectionInterval == "" {
		c.DetectionInterval = defaultDetectionInterval
	}
	// A configuration with no ports takes DefaultConfig's; a ports block that is present is
	// used as written, never merged with the defaults.
	if c.Ports == nil {
		c.Ports = DefaultConfig().Ports
	}
}

// DefaultConfig returns a valid default configuration.
func DefaultConfig() Config {
	return Config{
		Ports: &component.PortConfig{
			Inputs: []component.PortDefinition{follower.InputPort()},
		},
		DetectionInterval: defaultDetectionInterval,
	}
}

// decodeConfig decodes rawConfig strictly: a removed key is refused naming it and what replaces
// it, then component.DecodeConfig refuses any other key Config does not define, a key in another
// letter case and data after the object. Empty rawConfig is DefaultConfig.
func decodeConfig(rawConfig json.RawMessage) (Config, error) {
	if len(rawConfig) == 0 {
		return DefaultConfig(), nil
	}
	// A value that is not one object is left to the strict decoder below, which names its fault.
	var fields map[string]json.RawMessage
	if json.Unmarshal(rawConfig, &fields) == nil {
		var refused []string
		for _, key := range slices.Sorted(maps.Keys(fields)) {
			if guidance, ok := removedKeys[key]; ok {
				refused = append(refused, fmt.Sprintf("%q was removed: %s", key, guidance))
			}
		}
		if len(refused) > 0 {
			return Config{}, errs.WrapInvalid(errors.New(strings.Join(refused, "; ")),
				"CreateGraphClustering", "factory", "config unmarshal")
		}
	}
	var config Config
	if err := component.DecodeConfig(rawConfig, &config); err != nil {
		return Config{}, errs.Wrap(err, "CreateGraphClustering", "factory", "config unmarshal")
	}
	return config, nil
}

// schema defines the configuration schema for the graph-clustering component.
var schema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))
