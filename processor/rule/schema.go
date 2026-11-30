package rule

import (
	"reflect"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/pkg/rulepack"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// schema is the rule processor's configuration schema, built once from
// config's tags with the bounds the tags cannot state.
var schema = buildSchema()

func buildSchema() component.ConfigSchema {
	s := component.GenerateConfigSchema(reflect.TypeOf(config{}))

	// pack_id's bounds and alphabet are rulepack.ValidateID's.
	minPackID, maxPackID := 1, rulepack.MaxPackIDBytes
	packID := s.Properties["pack_id"]
	packID.MinLength, packID.MaxLength = &minPackID, &maxPackID
	packID.Pattern = "^" + rulepack.PackIDCharset + "+$"
	s.Properties["pack_id"] = packID

	// An inline rule is raw JSON to the decoder, so its shape is stated here:
	// the entity a rule on entities names by a six-position pattern. A rule
	// with no entity, or an entity with no pattern, runs on messages.
	maxEntityID, closed := semtypes.MaxEntityIDBytes, false
	inlineRules := s.Properties["inline_rules"]
	inlineRules.Items = &component.PropertySchema{
		Type: "object",
		Properties: map[string]component.PropertySchema{
			"entity": {
				Type:        "object",
				Description: "The entities the rule runs on; leave it out for a rule on messages.",
				Properties: map[string]component.PropertySchema{
					"pattern": {
						Type:        "string",
						Description: "Exact six-position entity ID pattern; each position is a canonical literal segment or *.",
						MaxLength:   &maxEntityID,
						Pattern:     semtypes.EntityIDDeclarationPattern,
					},
				},
				AdditionalProperties: &closed,
			},
		},
	}
	s.Properties["inline_rules"] = inlineRules
	return s
}
