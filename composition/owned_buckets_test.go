package composition_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/composition"
	"github.com/c360studio/semengine/config"
	"github.com/c360studio/semengine/graph"
	graphclustering "github.com/c360studio/semengine/processor/graph-clustering"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	graphindex "github.com/c360studio/semengine/processor/graph-index"
	graphindexspatial "github.com/c360studio/semengine/processor/graph-index-spatial"
	graphindextemporal "github.com/c360studio/semengine/processor/graph-index-temporal"
	graphingest "github.com/c360studio/semengine/processor/graph-ingest"
	graphlexical "github.com/c360studio/semengine/processor/graph-lexical"
	"github.com/c360studio/semengine/types"
)

// TestOwnedBucketWriters: each owner declares the catalog buckets it alone writes, so the
// composition check refuses a second writer of one, two instances of one component included,
// and a stack with one of each owner and the other indexes has no error-severity finding and
// no finding on a bucket output, which a query reads without declaring it.
func TestOwnedBucketWriters(t *testing.T) {
	registry := component.NewRegistry()
	for name, register := range map[string]func(*component.Registry) error{
		"graph-ingest":         graphingest.Register,
		"graph-index":          graphindex.Register,
		"graph-clustering":     graphclustering.Register,
		"graph-embedding":      graphembedding.Register,
		"graph-lexical":        graphlexical.Register,
		"graph-index-spatial":  graphindexspatial.Register,
		"graph-index-temporal": graphindextemporal.Register,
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
			"spatial":     processor("graph-index-spatial"),
			"temporal":    processor("graph-index-temporal"),
		}))
		for _, finding := range result.Errors {
			t.Errorf("error finding: %s on %s (port %q): %s", finding.Type, finding.Component, finding.Port, finding.Message)
		}
		if len(result.Graph.Nodes) != 7 {
			t.Fatalf("graph has %d nodes, want the seven components", len(result.Graph.Nodes))
		}
		// Every bucket is declared and none but ENTITY_STATES has a declared reader, so the
		// five unconnected inputs are the only warnings left.
		want := []string{"ingest/entity_stream", "ingest/mutations", "lexical/lexical_queries",
			"spatial/spatial_queries", "temporal/temporal_queries"}
		if got := orphanedPorts(result.Warnings); !slices.Equal(got, want) || len(result.Warnings) != len(want) {
			t.Fatalf("warnings = %+v, want one orphaned_port for each of %v and nothing else", result.Warnings, want)
		}
	})
}

// orphanedPorts lists the instance and port of each orphaned_port finding, sorted.
func orphanedPorts(findings []composition.Finding) []string {
	var ports []string
	for _, finding := range findingsOfType(findings, composition.TypeOrphanedPort) {
		ports = append(ports, finding.Component+"/"+finding.Port)
	}
	slices.Sort(ports)
	return ports
}

// TestUnreadBucketOutput: a bucket output nothing watches or reads gives no finding of its own.
// A component with no other port is still disconnected, and an input on a bucket nothing writes
// is still an orphaned_port warning, which is where a misspelled bucket name shows.
func TestUnreadBucketOutput(t *testing.T) {
	registry := fakeRegistry(t,
		fakeSpec{name: "writer", typ: "processor", outputs: []component.PortDefinition{
			{Name: "records", Config: component.KVWritePort{Bucket: "RECORDS"}},
		}},
		fakeSpec{name: "watcher", typ: "processor", inputs: []component.PortDefinition{
			{Name: "watched", Config: component.KVWatchPort{Bucket: "RECORD"}},
		}},
		fakeSpec{name: "reader", typ: "processor", inputs: []component.PortDefinition{
			{Name: "read", Config: component.KVReadPort{Bucket: "RECORD"}},
		}},
	)
	result := validateRoundTrip(t, registry, compositionOf(config.ComponentConfigs{
		"r": instance("reader", types.ComponentTypeProcessor),
		"v": instance("watcher", types.ComponentTypeProcessor),
		"w": instance("writer", types.ComponentTypeProcessor),
	}))
	if len(result.Errors) != 0 {
		t.Fatalf("errors = %+v, want none", result.Errors)
	}
	if got, want := orphanedPorts(result.Warnings), []string{"r/read", "v/watched"}; !slices.Equal(got, want) {
		t.Errorf("orphaned_port warnings on %v, want %v", got, want)
	}
	if got := findingsOfType(result.Warnings, composition.TypeDisconnectedNode); len(got) != 3 {
		t.Errorf("disconnected_node warnings = %+v, want one for each of the three components", got)
	}
}
