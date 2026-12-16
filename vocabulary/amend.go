package vocabulary

import (
	"fmt"
	"math"
	"slices"
)

// heldField is one detail of a registered predicate or entity type beside what
// a later registration makes of it.
type heldField struct {
	// key is the field's name in a pack file.
	key string
	// set says that the stored value is not empty, so it may not change.
	set     bool
	changed bool
	stored  any
	given   any
}

func heldText(key, stored, given string) heldField {
	return heldField{key: key, set: stored != "", changed: stored != given, stored: stored, given: given}
}

// refuseChange returns an error naming the first set field that a later
// registration would change, or nil when it only fills empty ones.
func refuseChange(fields ...heldField) error {
	for _, f := range fields {
		if f.set && f.changed {
			return fmt.Errorf("already registered with a different value: %s is %s, refused %s",
				f.key, showValue(f.stored), showValue(f.given))
		}
	}
	return nil
}

func showValue(v any) string {
	if text, ok := v.(string); ok {
		return fmt.Sprintf("%q", text)
	}
	return fmt.Sprintf("%+v", v)
}

// refusePredicateChange compares what is registered for a predicate (zero when
// nothing is) with the metadata a registration leads to. Callers run it before
// any check against other predicates, whose error would not name the change.
func refusePredicateChange(stored, next PredicateMetadata) error {
	// NaN differs from itself, and repeating a registration must not be refused.
	weightChanged := stored.Weight != next.Weight && !(math.IsNaN(stored.Weight) && math.IsNaN(next.Weight))
	storedSteps, nextSteps := projectionSteps(stored.Projection), projectionSteps(next.Projection)
	return refuseChange(
		heldText("description", stored.Description, next.Description),
		heldText("data_type", stored.DataType, next.DataType),
		heldText("units", stored.Units, next.Units),
		heldText("range", stored.Range, next.Range),
		heldText("iri", stored.StandardIRI, next.StandardIRI),
		heldText("alias_type", string(stored.AliasType), string(next.AliasType)),
		// Priority 0 is the highest, so an alias always has its priority set.
		heldField{"alias_priority", stored.IsAlias, stored.AliasPriority != next.AliasPriority, stored.AliasPriority, next.AliasPriority},
		heldText("inverse_of", stored.InverseOf, next.InverseOf),
		heldField{"symmetric", stored.IsSymmetric, !next.IsSymmetric, stored.IsSymmetric, next.IsSymmetric},
		heldField{"rule_opaque", stored.RuleOpaque, !next.RuleOpaque, stored.RuleOpaque, next.RuleOpaque},
		heldField{"weight", stored.Weight != 0, weightChanged, stored.Weight, next.Weight},
		heldField{"projection", stored.Projection != nil, !slices.Equal(storedSteps, nextSteps), storedSteps, nextSteps},
	)
}

func projectionSteps(spec *ProjectionSpec) []ProjectionStep {
	if spec == nil {
		return nil
	}
	return spec.Steps
}

// refuseEntityTypeChange is refusePredicateChange for an entity type. A type
// can have several superclasses, so another one changes nothing.
func refuseEntityTypeChange(stored, next EntityTypeMetadata) error {
	return refuseChange(
		heldText("description", stored.Description, next.Description),
		heldText("class_iri", stored.ClassIRI, next.ClassIRI),
	)
}
