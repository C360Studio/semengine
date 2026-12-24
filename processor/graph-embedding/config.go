package graphembedding

import (
	"fmt"
	"reflect"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph/embedding"
	"github.com/c360studio/semengine/graph/entitytext"
	"github.com/c360studio/semengine/graph/follower"
	"github.com/c360studio/semengine/pkg/errs"
)

// defaultWorkers matches embedding.NewWorker's own default, so an unset workers behaves as
// the Worker intends.
const defaultWorkers = 5

// defaultMaxTextLen is the text cap when max_text_len is unset. The component always passes
// a cap to the Worker, so the Worker's own default, 8,000, is never used.
const defaultMaxTextLen = 4000

// Config holds configuration for graph-embedding component. Decoding is strict: a key it
// does not define, batch_size and embedder_type among them, is refused. The embedder is not
// configured here: the product supplies it through RegisterWithEmbedder.
type Config struct {
	Ports *component.PortConfig `json:"ports" schema:"type:ports,description:Port configuration,category:basic"`

	// Workers is the number of concurrent embedding worker goroutines; 0 means 5.
	Workers int `json:"workers,omitempty" schema:"type:int,description:Number of concurrent embedding worker goroutines (0 = default 5),category:advanced"`

	// MaxTextLen is the source-text cap, in characters, applied before embedding; text past it
	// is truncated at a word boundary. It is part of the dedup key, so changing it re-embeds
	// the entities it affects. 0 means 4,000.
	MaxTextLen int `json:"max_text_len,omitempty" schema:"type:int,description:Max characters of source text embedded per entity; text beyond is truncated at a word boundary. 0 uses the default (4000),min:0,max:1000000,category:advanced"`

	// TextSuffixes are the predicate suffixes whose string values are embedded; empty means
	// entitytext.DefaultSuffixes.
	TextSuffixes []string `json:"text_suffixes,omitempty" schema:"type:array,description:Predicate suffixes to extract for embedding (e.g. .source_code .signature). Defaults to common text predicates,category:advanced"`

	// StartupAttempts and StartupInterval bound the wait for ENTITY_STATES at Start; zero takes the
	// follower's default, 30 attempts 500 ms apart, and construction refuses a negative value.
	StartupAttempts int `json:"startup_attempts,omitempty" schema:"type:int,description:Max attempts to wait for dependencies at startup,category:advanced"`
	StartupInterval int `json:"startup_interval_ms,omitempty" schema:"type:int,description:Interval between startup attempts in milliseconds,category:advanced"`
	CoalesceMs      int `json:"coalesce_ms,omitempty" schema:"type:int,description:Debounce window for entity updates in ms. 0=immediate processing,category:advanced"`
}

// Validate refuses a configuration the component cannot run, naming the setting.
func (c *Config) Validate() error {
	if c.Ports == nil {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "ports configuration required")
	}
	// graph-embedding declares every bucket it writes itself (ownedOutputs), whatever the
	// configuration says, so a configuration lists no outputs.
	if len(c.Ports.Outputs) > 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			"graph-embedding declares the buckets it writes itself; remove ports.outputs")
	}
	// The follower's one watch of ENTITY_STATES, plus store reads for offloaded bodies; any other
	// input would advertise a feed nothing reads.
	if err := follower.CheckInputs(c.Ports.Inputs, isStoreRead); err != nil {
		return err
	}

	if c.Workers < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "workers cannot be negative")
	}
	if c.MaxTextLen < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "max_text_len cannot be negative")
	}
	// An unbounded cap would overflow the offloaded lane's byte budget and permit a huge read.
	if c.MaxTextLen > embedding.MaxSourceTextLenCeiling {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate",
			fmt.Sprintf("max_text_len exceeds the maximum of %d characters", embedding.MaxSourceTextLenCeiling))
	}
	if c.StartupAttempts < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "startup_attempts cannot be negative")
	}
	if c.StartupInterval < 0 {
		return errs.WrapInvalid(errs.ErrInvalidConfig, "Config", "Validate", "startup_interval_ms cannot be negative")
	}
	return nil
}

// isStoreRead admits a store read, through which graph-embedding reads offloaded bodies.
func isStoreRead(port component.Port) bool {
	_, ok := port.Config.(component.StoreReadPort)
	return ok
}

// ApplyDefaults sets default values for configuration, resolving each zero value to the
// value its reader uses. Validate only checks.
func (c *Config) ApplyDefaults() {
	if c.Workers == 0 {
		c.Workers = defaultWorkers
	}
	if c.MaxTextLen == 0 {
		c.MaxTextLen = defaultMaxTextLen
	}
	if len(c.TextSuffixes) == 0 {
		c.TextSuffixes = entitytext.DefaultSuffixes()
	}
	// A configuration with no ports takes DefaultConfig's; a ports block that is present is
	// used as written, never merged with the defaults.
	if c.Ports == nil {
		c.Ports = DefaultConfig().Ports
	}
}

// DefaultConfig returns a valid default configuration
func DefaultConfig() Config {
	return Config{
		Ports: &component.PortConfig{
			Inputs: []component.PortDefinition{
				follower.InputPort(),
				{Name: "content_store", Config: component.StoreReadPort{Bucket: "MESSAGES"}},
			},
		},
		Workers: defaultWorkers,
	}
}

// schema defines the configuration schema for graph-embedding component
var schema = component.GenerateConfigSchema(reflect.TypeOf(Config{}))
