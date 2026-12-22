// Package projection provides a small contract-validating client for graph
// mutations. Contracts describe operation intent and expected graph shape;
// they do not grant ownership or prevent other components from writing.
//
// A reconcile replaces one source's statements of a predicate group, and every
// other source's statements stay (ADR-110). That is on purpose: a writer can
// correct what it said, never what another writer said. EntityState.GetTriple
// and GetPropertyValue return the statement with the latest timestamp, so a
// writer's newer value already wins there; a reader of every statement still
// sees the others.
//
// So a rule cannot remove a value another writer stored. To end one, the rule
// writes a newer value that means "cleared" for that predicate, or publishes to
// the writer that owns the statement, which reconciles its own. A
// PredicateReconciler handed to a rule processor's SetPredicateReconciler that
// removes other sources' statements gives up the guarantee that a rule action
// changes only the statements whose source is rule_engine.
package projection
