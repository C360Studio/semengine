package composition_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	"github.com/c360studio/semengine/types"
)

// ownerRegistry registers every component that owns a catalog bucket, and graph-lexical, which
// owns none. TestCatalogOwnersDeclareTheirBuckets fails when an owner is missing here.
func ownerRegistry(t *testing.T) *component.Registry {
	t.Helper()
	registry := component.NewRegistry()
	for name, register := range map[string]func(*component.Registry) error{
		"graph-ingest":     graphingest.Register,
		"graph-index":      graphindex.Register,
		"graph-clustering": graphclustering.Register,
		"graph-embedding":  graphembedding.Register,
		"graph-lexical":    graphlexical.Register,
	} {
		if err := register(registry); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	return registry
}

// TestOwnedBucketWriters: each owner declares the catalog buckets it alone writes, so the
// composition check refuses a second writer of one, two instances of one component included,
// and a stack with one of each owner and graph-lexical has no error-severity finding.
func TestOwnedBucketWriters(t *testing.T) {
	registry := ownerRegistry(t)
	processor := func(factory string) types.ComponentConfig {
		return instance(factory, types.ComponentTypeProcessor)
	}

	t.Run("two graph-clustering instances", func(t *testing.T) {
		result := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{
			"communities-a": processor("graph-clustering"),
			"communities-b": processor("graph-clustering"),
		}))
		found := false
		for _, finding := range result.Errors {
			if finding.Type == composition.TypeConnectionPatternError &&
				strings.Contains(finding.Message, "multiple writers to KV bucket kv:"+graph.BucketCommunityIndex) {
				found = true
			}
		}
		if !found || result.Status != composition.StatusErrors {
			t.Fatalf("errors = %+v (status %q), want a %s finding naming %s",
				result.Errors, result.Status, composition.TypeConnectionPatternError, graph.BucketCommunityIndex)
		}
	})

	t.Run("one of each", func(t *testing.T) {
		result := validateRoundTrip(t, registry, compositionOf(map[string]types.ComponentConfig{
			"ingest":      processor("graph-ingest"),
			"index":       processor("graph-index"),
			"communities": processor("graph-clustering"),
			"embeddings":  processor("graph-embedding"),
			"lexical":     processor("graph-lexical"),
		}))
		for _, finding := range result.Errors {
			t.Errorf("error finding: %s on %s (port %q): %s", finding.Type, finding.Component, finding.Port, finding.Message)
		}
		if len(result.Graph.Nodes) != 5 {
			t.Fatalf("graph has %d nodes, want the five components", len(result.Graph.Nodes))
		}
	})
}

// undeclaredBuckets are the catalog rows no component declares as an output, each with its reason.
var undeclaredBuckets = map[string]string{
	graph.BucketGraphStatus:     "several components write it by design",
	graph.BucketRuleState:       "every rule processor writes it by design",
	graph.BucketStorageReport:   "the storage inventory collector, not a component, writes it",
	graph.BucketSemEngineConfig: "config.Manager, not a component, writes it",
	// The change that adds the LLM community summary writer must remove this entry: while it
	// stands, a writer that forgets its declaration passes.
	graph.BucketCommunitySummaries: "nothing writes it yet",
}

// TestCatalogOwnersDeclareTheirBuckets: each catalog row's owner is a registered component whose
// default declaration has a kv-write output on that bucket, unless undeclaredBuckets names the
// row. The rows come from the catalog, so a new owner fails here until it is registered above and
// declares its bucket; a component that declares an undeclared bucket fails until its entry goes.
func TestCatalogOwnersDeclareTheirBuckets(t *testing.T) {
	writers := map[string][]string{}
	for name, registration := range ownerRegistry(t).ListFactories() {
		declared, err := registration.Ports(json.RawMessage(`{}`), name)
		if err != nil {
			t.Fatalf("declare %s: %v", name, err)
		}
		for _, output := range declared.Outputs {
			if write, ok := output.Config.(component.KVWritePort); ok {
				writers[write.Bucket] = append(writers[write.Bucket], name)
			}
		}
	}

	for _, spec := range kvcatalog.KVCatalog() {
		want := []string{spec.Owner}
		if _, ok := undeclaredBuckets[spec.Name]; ok {
			want = nil
		}
		if got := writers[spec.Name]; !slices.Equal(got, want) {
			t.Errorf("components declaring a kv-write output on %s = %v, want %v (catalog owner %q)",
				spec.Name, got, want, spec.Owner)
		}
	}
}
