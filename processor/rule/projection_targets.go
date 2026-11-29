package rule

import (
	"fmt"

	"github.com/c360studio/semengine/pkg/errs"
	"github.com/c360studio/semengine/pkg/projection"
)

// projectionTargetIndex holds, for each projection contract of the rule
// pack, its groups by name, so a reconcile action's contract, group and
// predicate are checked in one lookup. It is built once from its own copy of
// the contracts and never changes.
type projectionTargetIndex struct {
	contracts map[string]map[string]projectionTargetGroup
}

// projectionTargetGroup is one predicate group of a contract.
type projectionTargetGroup struct {
	mode       projection.WriteMode
	predicates map[string]struct{}
}

// buildProjectionTargetIndex builds the index of contracts, or returns nil
// when there are none. It validates its own copy of a non-empty set with
// projection.ValidateContracts, refusing it classified invalid.
func buildProjectionTargetIndex(contracts []projection.Contract) (*projectionTargetIndex, error) {
	if len(contracts) == 0 {
		return nil, nil
	}
	copies := make([]projection.Contract, len(contracts))
	for i, contract := range contracts {
		copies[i] = contract.Clone()
	}
	if err := projection.ValidateContracts(copies); err != nil {
		return nil, errs.Classified(errs.ErrorInvalid, fmt.Errorf("projection contracts: %w", err))
	}
	index := &projectionTargetIndex{contracts: make(map[string]map[string]projectionTargetGroup, len(copies))}
	for _, contract := range copies {
		groups := make(map[string]projectionTargetGroup, len(contract.Groups))
		for _, group := range contract.Groups {
			predicates := make(map[string]struct{}, len(group.Predicates))
			for _, predicate := range group.Predicates {
				predicates[predicate] = struct{}{}
			}
			groups[group.Name] = projectionTargetGroup{mode: group.Mode, predicates: predicates}
		}
		index.contracts[contract.Name] = groups
	}
	return index, nil
}

// resolve refuses a reconcile target that is not a reconcile-mode group of
// one of the index's contracts holding the predicate. A nil index holds no
// contracts and refuses every target.
func (index *projectionTargetIndex) resolve(target reconcileSettings) error {
	refuse := func(format string, args ...any) error {
		return errs.Classified(errs.ErrorInvalid, fmt.Errorf("reconcile_predicates action: "+format, args...))
	}
	if index == nil {
		return refuse("the handler set holds no projection contracts; only the rule processor's set, built with " +
			"its rule pack's contracts, runs reconcile actions")
	}
	groups, ok := index.contracts[target.Contract]
	if !ok {
		return refuse("unknown projection contract %q", target.Contract)
	}
	group, ok := groups[target.Group]
	if !ok {
		return refuse("projection contract %q has no group %q", target.Contract, target.Group)
	}
	if group.mode != projection.ModeReconcile {
		return refuse("group %q of projection contract %q is in %s mode, not %s",
			target.Group, target.Contract, group.mode, projection.ModeReconcile)
	}
	if _, ok := group.predicates[target.Predicate]; !ok {
		return refuse("predicate %q is outside group %q of projection contract %q",
			target.Predicate, target.Group, target.Contract)
	}
	return nil
}
