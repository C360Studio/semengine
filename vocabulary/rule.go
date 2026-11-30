package vocabulary

// RuleActionCapped records that a rule's action reached its firing cap on the
// entity. Its object is `<rule ID>:<cap key>`. The rule processor adds it at
// the first skip, so another rule can match on it.
const RuleActionCapped = "rule.action.capped"

func init() {
	Register(RuleActionCapped, WithDescription("A rule action reached its firing cap on the entity"))
}
