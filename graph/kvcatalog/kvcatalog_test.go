package kvcatalog

import (
	"errors"
	"reflect"
	"sort"
	"testing"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCatalogReader_ExportedSurfaceIsReadOnly pins the complete exported
// capability. Adding a method is an API change and must re-enter the exported-
// surface gate; in particular, no mutation or raw-handle escape hatch belongs
// here.
func TestCatalogReader_ExportedSurfaceIsReadOnly(t *testing.T) {
	typeOfReader := reflect.TypeOf((*CatalogReader)(nil)).Elem()
	methods := make([]string, 0, typeOfReader.NumMethod())
	for i := 0; i < typeOfReader.NumMethod(); i++ {
		methods = append(methods, typeOfReader.Method(i).Name)
	}
	sort.Strings(methods)

	assert.Equal(t, []string{
		"Get",
		"Status",
		"Watch",
		"WatchAll",
		"WatchFiltered",
	}, methods)
}

// TestOpenCatalogReader_InvalidNamePreservesClassification proves catalog
// resolution fails before client access, for both seams, with the canonical
// invalid outcome shape naming this package.
func TestOpenCatalogReader_InvalidNamePreservesClassification(t *testing.T) {
	const name = "OUTGOING_INDEX_TYPO"
	const inner = `bucket "OUTGOING_INDEX_TYPO" is not in the framework KV catalog`
	for _, tc := range []struct {
		operation string
		resolve   func() error
	}{
		{"OpenCatalogReader", func() error {
			_, err := OpenCatalogReader(t.Context(), nil, name)
			return err
		}},
		{"EnsureCatalogBucket", func() error {
			_, err := EnsureCatalogBucket(t.Context(), nil, name)
			return err
		}},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			err := tc.resolve()
			require.Error(t, err)

			var classified *errs.ClassifiedError
			require.True(t, errors.As(err, &classified))
			assert.Equal(t, errs.ErrorInvalid, classified.Class)
			assert.Empty(t, classified.Code)
			assert.Nil(t, classified.Detail)
			assert.Equal(t, "kvcatalog", classified.Component)
			assert.Equal(t, tc.operation, classified.Operation)
			assert.Contains(t, err.Error(), "kvcatalog."+tc.operation+": ")
			assert.Contains(t, err.Error(), inner)
			wrapped := errors.Unwrap(classified)
			require.Error(t, wrapped)
			assert.EqualError(t, errors.Unwrap(wrapped), inner)
		})
	}
}

// TestKVCatalogReturnsACopy: KVCatalog is framework API (graph/README.md), and
// a product that edits the list it got back changes nothing the framework
// resolves, nor the next caller's list.
func TestKVCatalogReturnsACopy(t *testing.T) {
	got := KVCatalog()
	require.NotEmpty(t, got)
	for i := range got {
		got[i].Owner = "a product's edit"
		got[i].Write = natsclient.WriteOpen
	}

	spec, ok := SpecFor(graph.BucketEntityStates)
	require.True(t, ok)
	assert.Equal(t, "graph-ingest", spec.Owner)
	assert.Error(t, CheckGenericWrite(graph.BucketEntityStates))
	for _, s := range catalog {
		assert.NotEqual(t, "a product's edit", s.Owner, "%s: the next caller sees the edit", s.Name)
	}
}

// TestKVCatalog_EveryRowValidates: every shipped descriptor must pass the
// seam's fail-closed validation — a catalog row the seam would refuse is a
// boot-breaking typo caught here instead.
func TestKVCatalog_EveryRowValidates(t *testing.T) {
	seen := make(map[string]bool)
	for _, spec := range catalog {
		require.NoError(t, spec.Validate(), "catalog row %q must validate", spec.Name)
		assert.False(t, seen[spec.Name], "catalog row %q must be declared exactly once", spec.Name)
		seen[spec.Name] = true
	}
	assert.Len(t, seen, 19, "the catalog carries the 19 framework-guaranteed buckets")
}

// TestKVCatalog_DeclaredPolicies pins the per-bucket policy decisions (history
// depth, class, owner, retention, write rule) that enforcement derives from.
func TestKVCatalog_DeclaredPolicies(t *testing.T) {
	spec := func(name string) natsclient.BucketSpec {
		s, ok := SpecFor(name)
		require.True(t, ok, "catalog must declare %s", name)
		return s
	}

	// By owner decision, ENTITY_STATES History = 1.
	assert.Equal(t, uint8(1), spec(graph.BucketEntityStates).History)
	assert.Equal(t, natsclient.ClassAuthoritative, spec(graph.BucketEntityStates).Class)
	assert.Equal(t, "graph-ingest", spec(graph.BucketEntityStates).Owner)

	// graph-index's record of the rows it wrote is derived state graph-index owns, one version
	// per entity.
	records := spec(graph.BucketGraphIndexRecords)
	assert.Equal(t, natsclient.ClassDerived, records.Class)
	assert.Equal(t, "graph-index", records.Owner)
	assert.Equal(t, uint8(1), records.History)

	// GRAPH_STATUS keeps its readiness replay depth.
	assert.Equal(t, uint8(3), spec(graph.BucketGraphStatus).History)

	// The rule processor's state is operational state only it writes and the
	// rule processor creates; one version per record, since a record is read
	// and saved whole.
	ruleState := spec(graph.BucketRuleState)
	assert.Equal(t, "rule processor", ruleState.Owner)
	assert.Equal(t, natsclient.ClassOperational, ruleState.Class)
	assert.Equal(t, natsclient.PostureOwnerCreates, ruleState.Posture)
	assert.Equal(t, uint8(1), ruleState.History)

	// The shared runtime configuration bucket is catalogued for BOTH guarantees.
	// Owner-only by owner ruling: once identity correctness state shares a bucket,
	// letting a generic rule writer onto the rest of the configuration plane is
	// the wrong boundary, and the existing owner predicate closes the whole class
	// without a remembered-key list. Its retention is STRICT — verify and refuse,
	// never reconcile — because the platform identity it holds is create-once and
	// a silent TTL strip would conceal that the identity may already have expired
	// (ADR-104; ADR-102 decision 7).
	sharedConfig := spec(graph.BucketSemEngineConfig + "_acme_dep")
	assert.Equal(t, natsclient.RetentionNoLifecycleStrict, sharedConfig.Retention.Kind)
	assert.Equal(t, uint8(5), sharedConfig.History)
	assert.Equal(t, natsclient.ClassOperational, sharedConfig.Class)

	// EVERY catalog bucket is owner-only, this one included: a generic update_kv
	// into platform_identity would plain-Put over create-once state that the
	// next boot ADOPTS after checking only grammar and byte budget.
	for _, s := range catalog {
		assert.Equal(t, natsclient.WriteOwnerOnly, s.Write, "%s must be owner-only", s.Name)
	}

	// Retention: no-lifecycle everywhere, with the shared configuration bucket
	// the ONE strict row (verify and refuse rather than reconcile). The
	// exception is named, not widened — a second strict row still trips this.
	for _, s := range catalog {
		if s.Name == graph.BucketSemEngineConfig {
			continue
		}
		assert.Equal(t, natsclient.RetentionNoLifecycle, s.Retention.Kind,
			"%s must declare no lifecycle retention", s.Name)
	}
}

// Requirement: rule-actions/"A KV write never reaches a catalogued framework
// bucket". Each bucket is written out as a literal string, not read from the
// table, so the test fails when a row is renamed, dropped or added without a
// line here: the last check counts the table's rows against this list.
func TestCheckGenericWrite(t *testing.T) {
	const graphRemedy = "use the graph mutation APIs"
	refused := []struct {
		bucket, owner, remedy string
	}{
		{"ENTITY_STATES", "graph-ingest", graphRemedy},
		{"GRAPH_INGEST_APPLIED_SEQ", "graph-ingest", "its writes belong to graph-ingest"},
		{"OUTGOING_INDEX", "graph-index", graphRemedy},
		{"INCOMING_INDEX", "graph-index", graphRemedy},
		{"ALIAS_INDEX", "graph-index", graphRemedy},
		{"PREDICATE_INDEX", "graph-index", graphRemedy},
		{"NAME_INDEX", "graph-index", graphRemedy},
		{"GRAPH_INDEX_RECORDS", "graph-index", graphRemedy},
		{"SPATIAL_INDEX", "graph-index-spatial", graphRemedy},
		{"TEMPORAL_INDEX", "graph-index-temporal", graphRemedy},
		{"TEMPORAL_INDEX_REVERSE", "graph-index-temporal", graphRemedy},
		{"EMBEDDING_INDEX", "graph-embedding", graphRemedy},
		{"EMBEDDING_DEDUP", "graph-embedding", graphRemedy},
		{"COMMUNITY_INDEX", "graph-clustering", graphRemedy},
		{"COMMUNITY_SUMMARIES", "graph-clustering", graphRemedy},
		// A forged readiness envelope or storage report row would mislead
		// every reader of the operational plane.
		{"GRAPH_STATUS", "readiness producers", "its writes belong to graph-ingest/graph-index/graph-embedding/graph-clustering/graph-lexical/rule"},
		{"STORAGE_REPORT", "storage inventory collector", "its writes belong to storage inventory collector"},
		// A rule that rewrote this bucket could reset its own cap or cooldown.
		{"RULE_STATE", "rule processor", "its writes belong to rule processor"},
		// A member of the configuration family holds the create-once platform
		// identity record: a generic write could forge the authority the next
		// boot adopts. It is no graph state, so no graph remedy is offered.
		{"semengine_config_acme_dep", "config.Manager", "its writes belong to config.Manager"},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.bucket, func(t *testing.T) {
			err := CheckGenericWrite(tc.bucket)
			require.Error(t, err)
			assert.True(t, errs.IsInvalid(err), "classified invalid: %v", err)
			assert.ErrorContains(t, err, `framework-owned bucket "`+tc.bucket+`"`)
			assert.ErrorContains(t, err, tc.owner)
			assert.ErrorContains(t, err, tc.remedy)
			if tc.remedy != graphRemedy {
				assert.NotContains(t, err.Error(), "graph mutation", "no graph remedy for operational state")
			}
		})
	}

	for _, member := range []string{"semengine_config_c360_semengine-e2e-structural", "semengine_config_a_b_c", "semengine_config_x"} {
		err := CheckGenericWrite(member)
		assert.True(t, errs.IsInvalid(err), "every member of the configuration family is refused: %s: %v", member, err)
	}

	for _, outside := range []string{
		// The bare prefix and its near misses name no member.
		"semengine_config", "semengine_config_", "semengine_configx", "semengine_configuration",
		// Product buckets are outside the catalog by rule.
		"APP_PLAN_STATES", "AGENT_LOOPS",
		// Buckets no SemEngine code writes are not guarded.
		"CONTEXT_INDEX", "STRUCTURAL_INDEX", "ANOMALY_INDEX", "EMBEDDINGS_CACHE", "ENTITY_SUFFIX_INDEX",
	} {
		assert.NoError(t, CheckGenericWrite(outside), "%q is not a framework bucket", outside)
	}

	// Every row of the table is in the list above, the configuration family by
	// its member.
	listed := make(map[string]bool, len(refused))
	for _, tc := range refused {
		listed[tc.bucket] = true
	}
	for _, spec := range KVCatalog() {
		name := spec.Name
		if name == "semengine_config" {
			name = "semengine_config_acme_dep"
		}
		assert.True(t, listed[name], "catalog row %s has no line in this test", spec.Name)
	}
	assert.Len(t, KVCatalog(), len(refused))
}

// TestSpecFor_UnknownNameResolvesFalse is the resolution contract: a name
// outside the catalog resolves to nothing, which callers turn into a boot
// failure naming the subject.
func TestSpecFor_UnknownNameResolvesFalse(t *testing.T) {
	_, ok := SpecFor("OUTGOING_INDEX_TYPO")
	assert.False(t, ok)
	assert.Empty(t, OwnerOf("OUTGOING_INDEX_TYPO"))

	spec, ok := SpecFor(graph.BucketOutgoingIndex)
	require.True(t, ok)
	assert.Equal(t, "graph-index", spec.Owner)
	assert.Equal(t, spec.Owner, OwnerOf(graph.BucketOutgoingIndex))
}

// TestConfigBucketFamilyResolvesEveryMember pins the catalog's one name
// family: every per-deployment configuration bucket resolves to the strict,
// owner-only descriptor under its OWN name — so acquisition creates that member
// and every update_kv guard refuses it — while the bare prefix is not framework
// state.
func TestConfigBucketFamilyResolvesEveryMember(t *testing.T) {
	for _, member := range []string{
		graph.BucketSemEngineConfig + "_acme_dep",
		graph.BucketSemEngineConfig + "_c360_semengine-e2e-structural",
		graph.BucketSemEngineConfig + "_a_b_c",
		graph.BucketSemEngineConfig + "_x",
	} {
		got, ok := SpecFor(member)
		require.True(t, ok, "%s must resolve to the configuration family", member)
		assert.Equal(t, member, got.Name, "the descriptor must carry the member's concrete name")
		assert.Equal(t, natsclient.RetentionNoLifecycleStrict, got.Retention.Kind)
		assert.Equal(t, uint8(5), got.History)
		assert.Error(t, CheckGenericWrite(member), "%s must stay owner-only", member)
		assert.Contains(t, OwnerOf(member), "config.Manager")
	}
	for _, outside := range []string{
		graph.BucketSemEngineConfig,
		graph.BucketSemEngineConfig + "_",
		graph.BucketSemEngineConfig + "x",
		"semengine_configuration",
	} {
		_, ok := SpecFor(outside)
		assert.False(t, ok, "%q must not resolve to the configuration family", outside)
		assert.NoError(t, CheckGenericWrite(outside), "%q must not be framework-owned", outside)
	}
}

// TestEntityStatesKeepsOneRevision: the entity bucket keeps one revision per
// key, so SemEngine offers no point-in-time read of an entity's state; an
// entity's history is its input stream.
//
// Requirement: graph-entity-writes/One stored revision per entity
func TestEntityStatesKeepsOneRevision(t *testing.T) {
	spec, ok := SpecFor(graph.BucketEntityStates)
	require.True(t, ok, "the catalog must declare %s", graph.BucketEntityStates)
	if spec.History != 1 {
		t.Fatalf("%s declares History %d; one stored revision per entity requires 1", graph.BucketEntityStates, spec.History)
	}
}
