package rule

import (
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/rulepack"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// stringAccepted reports whether property, a string schema, accepts value
// under JSON Schema's rules: its length in characters within MinLength and
// MaxLength, and its Pattern matching.
func stringAccepted(t *testing.T, property component.PropertySchema, value string) bool {
	t.Helper()
	length := utf8.RuneCountInString(value)
	if property.MinLength != nil && length < *property.MinLength {
		return false
	}
	if property.MaxLength != nil && length > *property.MaxLength {
		return false
	}
	return property.Pattern == "" || regexp.MustCompile(property.Pattern).MatchString(value)
}

// TestRuleProcessorSchema: the schema Register registers describes the keys
// the processor takes, and no other: each of its properties, set to a value of
// its kind, is accepted by the port declarer (an entity input's key beside an
// entity input), and the keys the processor refuses are absent. The entity
// keys' lower bound is the processor's. pack_id is the one required key, and
// the schema accepts
// a pack_id exactly when the processor does. An inline rule's entity pattern
// is a six-position entity ID pattern and the entity takes no other key.
func TestRuleProcessorSchema(t *testing.T) {
	registry := component.NewRegistry()
	require.NoError(t, Register(registry))
	registration, ok := registry.ListFactories()[processorName]
	require.True(t, ok)
	s := registration.Schema

	// The keys of the configuration the rule-processor spec describes.
	want := []string{"debounce_delay_ms", "enable_graph_integration", "inline_rules", "max_live_deliveries", "pack_id",
		"ports", "projection_contracts", "rules_files", "startup_attempts", "startup_interval_ms"}
	require.Equal(t, want, slices.Sorted(maps.Keys(s.Properties)))
	require.Equal(t, []string{"pack_id"}, s.Required)
	values := map[string]any{
		"debounce_delay_ms":        0,
		"startup_attempts":         30,
		"startup_interval_ms":      500,
		"enable_graph_integration": true,
		"inline_rules":             []any{},
		"max_live_deliveries":      1,
		"pack_id":                  "schema-pack",
		"ports":                    map[string]any{"outputs": []any{}},
		"projection_contracts":     []any{},
		"rules_files":              []any{},
	}
	for _, key := range want {
		config := map[string]any{"pack_id": "schema-pack", key: values[key]}
		if slices.Contains(entityInputKeys, key) {
			config["ports"] = inputs(entityPort("entities", nil))
		}
		raw, err := json.Marshal(config)
		require.NoError(t, err)
		_, err = DeclarePorts(raw, processorName)
		require.NoError(t, err, "the schema offers %s and the processor refuses it", key)
	}
	require.Equal(t, false, s.Properties["enable_graph_integration"].Default)
	maxLive := s.Properties["max_live_deliveries"]
	require.Equal(t, "int", maxLive.Type)
	require.NotNil(t, maxLive.Minimum)
	require.Equal(t, 1, *maxLive.Minimum, "the schema's bound is the processor's: below 1 is refused")
	for _, key := range entityInputKeys {
		property := s.Properties[key]
		require.Equal(t, "int", property.Type, key)
		require.NotNil(t, property.Minimum, key)
		require.Equal(t, 0, *property.Minimum, "%s: the schema's bound is the processor's: below 0 is refused", key)
	}

	packID := s.Properties["pack_id"]
	require.Equal(t, "string", packID.Type)
	for value, accepted := range map[string]bool{
		"non-graph-pack":         true,
		"p":                      true,
		strings.Repeat("p", 246): true,
		"":                       false,
		strings.Repeat("p", 247): false,
		"bad:pack":               false,
		"two.tokens":             false,
		strings.Repeat("é", 246): false,
		"with space":             false,
		"A_z-0=9":                true,
		strings.Repeat("p", rulepack.MaxPackIDBytes): true,
	} {
		require.Equal(t, accepted, stringAccepted(t, packID, value), "schema on pack_id %q", value)
		require.Equal(t, accepted, rulepack.ValidateID(value) == nil, "rulepack.ValidateID on %q", value)
	}

	items := s.Properties["inline_rules"].Items
	require.NotNil(t, items)
	entity := items.Properties["entity"]
	require.Equal(t, "object", entity.Type)
	require.NotNil(t, entity.AdditionalProperties)
	require.False(t, *entity.AdditionalProperties)
	require.Equal(t, []string{"pattern"}, slices.Sorted(maps.Keys(entity.Properties)))
	pattern := entity.Properties["pattern"]
	for value, accepted := range map[string]bool{
		"acme.*.robotics.gcs.drone.*":         true,
		testEntityPattern:                     true,
		">":                                   false,
		"loop.agentic.task.*":                 false,
		"acme.ops.robotics.gcs.drone.*.extra": false,
		"acme.ops.robotics.gcs.drone." + strings.Repeat("x", 300): false,
	} {
		require.Equal(t, accepted, stringAccepted(t, pattern, value), "schema on entity pattern %q", value)
		require.Equal(t, accepted, semtypes.ValidateEntityIDPattern(value) == nil,
			"ValidateEntityIDPattern on %q", value)
	}
}
