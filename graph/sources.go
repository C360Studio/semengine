package graph

// The reserved sources: the names graph-ingest, pkg/lifecycle and the rule
// processor write their own statements under. A stream message may not carry a
// statement under one of them (graph-entity-writes, "Statement metadata is
// required"), so no producer on the stream can replace their sets; the mutation
// lane accepts them, since pkg/lifecycle and the rule processor write there
// under their own.
const (
	// SourceIndexingProfile names the indexing-profile statement graph-ingest
	// stamps at an entity's birth (SemStreams ADR-054).
	SourceIndexingProfile = "graph-ingest-indexing-profile"
	// SourceHierarchy names the hierarchy statements graph-ingest derives, and
	// the statements of the containers it creates for them.
	SourceHierarchy = "graph-ingest-hierarchy"
	// SourceLifecycle names every statement pkg/lifecycle's manager writes.
	SourceLifecycle = "semengine-lifecycle"
	// SourceRule names every statement the rule processor writes. Its remove
	// and update actions change only statements under this source, so no other
	// writer may use it.
	SourceRule = "rule_engine"
)

// IsReservedSource reports whether source is one of the reserved sources,
// compared exactly.
func IsReservedSource(source string) bool {
	switch source {
	case SourceIndexingProfile, SourceHierarchy, SourceLifecycle, SourceRule:
		return true
	}
	return false
}
