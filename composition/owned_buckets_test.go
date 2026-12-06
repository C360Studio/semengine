package composition_test

import (
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/graph"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	"github.com/c360studio/semengine/types"
)

// TestOwnedBucketWriters: each owner declares the catalog buckets it alone writes, so the
// composition check refuses a second writer of one, two instances of one component included,
// and a stack with one of each owner and graph-lexical has no error-severity finding.
func TestOwnedBucketWriters(t *testing.T) {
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
