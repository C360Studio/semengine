package rule

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// reconcileObligation is what one reconcile action of a pack needs from the
// pack's projection contracts.
type reconcileObligation struct {
	at        actionPlace
	target    reconcileSettings
	pattern   string // the entity pattern the action writes within; "" when templated
	templated bool   // the subject is a template, or the firing entity of a rule with no pattern
}

// actionPlace is where an action sits in a pack: its rule, its list and its
// position in the list. Places sort by rule ID, then list in the order of
// actionListOrder, then position.
type actionPlace struct {
	rule     string
	list     int
	position int
}

// actionListOrder names a rule's action lists in the order places sort.
var actionListOrder = []string{"on_enter", "on_exit", "while_true", "on_recovery", "actions"}

func (p actionPlace) String() string {
	return fmt.Sprintf("rule %q %s[%d]", p.rule, actionListOrder[p.list], p.position)
}

func comparePlaces(a, b actionPlace) int {
	return cmp.Or(cmp.Compare(a.rule, b.rule), cmp.Compare(a.list, b.list), cmp.Compare(a.position, b.position))
}

// placedRefusal is a refusal of the action at a place.
type placedRefusal struct {
	at    actionPlace
	cause error
}

// projectionContracts works out a pack's projection contracts from every
// reconcile_predicates action of defs, enabled or not, reading each body
// through decodeReconcile.
//
// With declared nil, it derives one reconcile-mode contract per contract
// name, whose entity pattern is the action's literal subject or, with no
// subject or $entity.id, the rule's entity pattern; it refuses a templated
// subject, a rule with no entity pattern, and two patterns under one name,
// which it never widens to a pattern covering both. With declared non-nil, an
// empty set included, it returns a copy of declared, refused unless it covers
// every action's contract, group, reconcile mode, predicate and, where the
// action has one, entity pattern.
//
// Every action is checked, and of the refused ones the least by rule ID, list
// and position is named, so the result does not depend on the order of defs.
// Every refusal is classified invalid.
func projectionContracts(defs []Definition, declared []projection.Contract) ([]projection.Contract, error) {
	// Places are ordered by rule ID, so the named refusal is the same in any
	// rule order only while each ID is given once.
	if err := refuseRepeatedRuleIDs(defs); err != nil {
		return nil, err
	}
	obligations, refusals := reconcileObligations(defs)
	if declared != nil {
		effective := make([]projection.Contract, len(declared))
		for i, contract := range declared {
			effective[i] = contract.Clone()
		}
		if len(effective) > 0 {
			if err := projection.ValidateContracts(effective); err != nil {
				return nil, errs.Classified(errs.ErrorInvalid, fmt.Errorf("declared projection contracts: %w", err))
			}
		}
		refusals = append(refusals, uncovered(effective, obligations)...)
		if err := leastRefusal(refusals); err != nil {
			return nil, err
		}
		return effective, nil
	}
	contracts, conflicts := deriveContracts(obligations)
	if err := leastRefusal(append(refusals, conflicts...)); err != nil {
		return nil, err
	}
	if len(contracts) == 0 {
		return nil, nil
	}
	if err := projection.ValidateContracts(contracts); err != nil {
		return nil, errs.Classified(errs.ErrorInvalid, fmt.Errorf("derived projection contracts: %w", err))
	}
	return contracts, nil
}

// refuseRepeatedRuleIDs refuses a pack giving one rule ID twice, naming the
// least such ID.
func refuseRepeatedRuleIDs(defs []Definition) error {
	seen := make(map[string]bool, len(defs))
	var repeated []string
	for _, def := range defs {
		if seen[def.ID] {
			repeated = append(repeated, def.ID)
		}
		seen[def.ID] = true
	}
	if len(repeated) == 0 {
		return nil
	}
	return errs.Classified(errs.ErrorInvalid, fmt.Errorf("rule ID %q is given more than once", slices.Min(repeated)))
}

// reconcileObligations reads every reconcile action of defs, sorted by place,
// and the refusals of those it cannot read.
func reconcileObligations(defs []Definition) ([]reconcileObligation, []placedRefusal) {
	var obligations []reconcileObligation
	var refusals []placedRefusal
	for _, def := range defs {
		for list, actions := range [][]Action{def.OnEnter, def.OnExit, def.WhileTrue, def.OnRecovery, def.Actions} {
			for position, a := range actions {
				if a.Type != ActionTypeReconcilePredicates {
					continue
				}
				at := actionPlace{rule: def.ID, list: list, position: position}
				target, err := decodeReconcile(a.Body)
				if err != nil {
					refusals = append(refusals, placedRefusal{at, err})
					continue
				}
				obligation := reconcileObligation{at: at, target: target}
				switch {
				case target.Subject == "" || target.Subject == "$entity.id":
					obligation.pattern = def.Entity.Pattern
					obligation.templated = def.Entity.Pattern == ""
				case strings.Contains(target.Subject, "$"):
					obligation.templated = true
				default:
					if err := semtypes.ValidateEntityID(target.Subject); err != nil {
						refusals = append(refusals, placedRefusal{at, fmt.Errorf(
							"reconcile_predicates subject %q must be a literal entity ID or a template: %w", target.Subject, err)})
						continue
					}
					obligation.pattern = target.Subject
				}
				obligations = append(obligations, obligation)
			}
		}
	}
	slices.SortFunc(obligations, func(a, b reconcileObligation) int { return comparePlaces(a.at, b.at) })
	return obligations, refusals
}

// deriveContracts builds one contract per contract name from obligations,
// which are sorted by place, and the refusals of the actions it cannot cover:
// a templated subject, and a pattern other than the one the first action
// under its name gave.
func deriveContracts(obligations []reconcileObligation) ([]projection.Contract, []placedRefusal) {
	type derived struct {
		first  reconcileObligation
		groups map[string][]string
	}
	byName := make(map[string]*derived)
	var refusals []placedRefusal
	for _, o := range obligations {
		if o.templated {
			refusals = append(refusals, placedRefusal{o.at, errors.New(
				"the reconcile action's subject is a template, or the firing entity of a rule with no entity pattern, " +
					"so its entities are known only when it runs: it needs declared projection contracts covering it, " +
					"and is never widened to match every entity")})
			continue
		}
		contract := byName[o.target.Contract]
		if contract == nil {
			contract = &derived{first: o, groups: make(map[string][]string)}
			byName[o.target.Contract] = contract
		} else if contract.first.pattern != o.pattern {
			refusals = append(refusals, placedRefusal{o.at, fmt.Errorf(
				"projection contract %q has conflicting entity patterns %q at %s and %q here; declare projection "+
					"contracts covering both, or use two contract names",
				o.target.Contract, contract.first.pattern, contract.first.at, o.pattern)})
			continue
		}
		if !slices.Contains(contract.groups[o.target.Group], o.target.Predicate) {
			contract.groups[o.target.Group] = append(contract.groups[o.target.Group], o.target.Predicate)
		}
	}
	contracts := make([]projection.Contract, 0, len(byName))
	for name, d := range byName {
		contract := projection.Contract{Name: name, EntityPattern: d.first.pattern}
		for group, predicates := range d.groups {
			slices.Sort(predicates)
			contract.Groups = append(contract.Groups,
				projection.PredicateGroup{Name: group, Mode: projection.ModeReconcile, Predicates: predicates})
		}
		slices.SortFunc(contract.Groups, func(a, b projection.PredicateGroup) int { return cmp.Compare(a.Name, b.Name) })
		contracts = append(contracts, contract)
	}
	slices.SortFunc(contracts, func(a, b projection.Contract) int { return cmp.Compare(a.Name, b.Name) })
	return contracts, refusals
}

// uncovered returns the refusals of the obligations declared does not cover.
func uncovered(declared []projection.Contract, obligations []reconcileObligation) []placedRefusal {
	var refusals []placedRefusal
	refuse := func(o reconcileObligation, format string, args ...any) {
		refusals = append(refusals, placedRefusal{o.at, fmt.Errorf(format, args...)})
	}
	for _, o := range obligations {
		i := slices.IndexFunc(declared, func(c projection.Contract) bool { return c.Name == o.target.Contract })
		if i < 0 {
			refuse(o, "the declared projection contracts are missing contract %q", o.target.Contract)
			continue
		}
		contract := declared[i]
		j := slices.IndexFunc(contract.Groups, func(g projection.PredicateGroup) bool { return g.Name == o.target.Group })
		switch {
		case j < 0:
			refuse(o, "declared projection contract %q has no group %q", o.target.Contract, o.target.Group)
		case contract.Groups[j].Mode != projection.ModeReconcile:
			refuse(o, "group %q of declared projection contract %q is in %s mode, not %s",
				o.target.Group, o.target.Contract, contract.Groups[j].Mode, projection.ModeReconcile)
		case !slices.Contains(contract.Groups[j].Predicates, o.target.Predicate):
			refuse(o, "group %q of declared projection contract %q does not cover predicate %q",
				o.target.Group, o.target.Contract, o.target.Predicate)
		case !o.templated && !patternContains(contract.EntityPattern, o.pattern):
			refuse(o, "the entity pattern %q of declared projection contract %q does not contain %q",
				contract.EntityPattern, o.target.Contract, o.pattern)
		}
	}
	return refusals
}

// leastRefusal returns the refusal of the least place, classified invalid
// and naming it, or nil when there is none.
func leastRefusal(refusals []placedRefusal) error {
	if len(refusals) == 0 {
		return nil
	}
	least := slices.MinFunc(refusals, func(a, b placedRefusal) int { return comparePlaces(a.at, b.at) })
	return errs.Classified(errs.ErrorInvalid, fmt.Errorf("%s: %w", least.at, least.cause))
}

// patternContains reports whether every entity ID matching the six-position
// pattern derived also matches declared: each position of declared is a
// wildcard or the same literal. A pattern of another length contains nothing
// and is contained by nothing; Load refuses a rule whose pattern is malformed.
func patternContains(declared, derived string) bool {
	declaredParts := strings.Split(declared, ".")
	derivedParts := strings.Split(derived, ".")
	if len(declaredParts) != len(derivedParts) {
		return false
	}
	for i := range declaredParts {
		if declaredParts[i] != "*" && declaredParts[i] != derivedParts[i] {
			return false
		}
	}
	return true
}
