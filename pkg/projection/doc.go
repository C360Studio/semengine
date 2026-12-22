// Package projection provides a small contract-validating client for graph
// mutations. Contracts describe operation intent and expected graph shape;
// they do not grant ownership or prevent other components from writing.
//
// A reconcile replaces one source's statements of a predicate group, and every
// other source's statements stay (ADR-110). That is on purpose: a reconcile
// corrects what its own source said, never what another source said. The
// boundary is the source, not the caller: writers that use one source replace
// each other's statements, and every rule's triple and reconcile actions use
// the one source rule_engine.
//
// EntityState.GetTriple and GetPropertyValue return the statement with the
// latest timestamp, so a newer value from any source wins there; a reader of
// every statement still sees the others.
//
// So a rule's triple and reconcile actions cannot remove another source's
// value. To end one, the rule writes a newer value that means "cleared" for
// that predicate, or publishes to whatever writes under that source, which
// reconciles its own. A PredicateReconciler handed to a rule processor's
// SetPredicateReconciler that removes other sources' statements gives up the
// guarantee that a reconcile_predicates action changes only rule_engine's
// statements.
package projection
