//go:build integration

package graphquery

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/embedding"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/metric"
	"github.com/c360studio/semengine/natsclient"
	"github.com/c360studio/semengine/pkg/errs"
	graphembedding "github.com/c360studio/semengine/processor/graph-embedding"
	"github.com/c360studio/semengine/types"
)

// fixedEmbedder embeds every text as the same unit vector. These tests ask only whether
// graph-query forwards to graph-embedding and passes its answer back, not how well it ranks.
type fixedEmbedder struct{}

func (fixedEmbedder) Generate(_ context.Context, texts []string) ([][]float32, error) {
	vectors := make([][]float32, len(texts))
	for i := range texts {
		vectors[i] = []float32{1, 0, 0, 0}
	}
	return vectors, nil
}

func (e fixedEmbedder) GenerateQuery(ctx context.Context, texts []string) ([][]float32, error) {
	return e.Generate(ctx, texts)
}

func (fixedEmbedder) Dimensions() int { return 4 }
func (fixedEmbedder) Model() string   { return "fixed-v1" }
func (fixedEmbedder) Close() error    { return nil }

// startGraphEmbedding starts graph-embedding as a product composes it: registered with its own
// embedder through RegisterWithEmbedder and created through the registry.
func startGraphEmbedding(t *testing.T, client *natsclient.Client) {
	t.Helper()
	startGraphEmbeddingWith(t, client, "fixed", func() (embedding.Embedder, error) { return fixedEmbedder{}, nil })
}

// startGraphEmbeddingWith is startGraphEmbedding with the embedder newEmbedder builds, registered
// under name.
func startGraphEmbeddingWith(t *testing.T, client *natsclient.Client, name string, newEmbedder func() (embedding.Embedder, error)) {
	t.Helper()
	registry := component.NewRegistry()
	if err := graphembedding.RegisterWithEmbedder(registry, name, newEmbedder); err != nil {
		t.Fatalf("RegisterWithEmbedder: %v", err)
	}
	built, err := registry.CreateComponent("graph-embedding", types.ComponentConfig{
		Type: "processor", Name: "graph-embedding", Enabled: true, Config: json.RawMessage(`{}`),
	}, component.Dependencies{NATSClient: client, MetricsRegistry: metric.NewMetricsRegistry()}, nil)
	if err != nil {
		t.Fatalf("create graph-embedding: %v", err)
	}
	startLifecycle(t, "graph-embedding", built)
}

// TestSemanticForwardsMinRevision: graph-query's semantic verb forwards its request, min_revision
// included, unchanged to a real graph-embedding, and passes its answer and its refusal back. The
// embedding verbs claim no ENTITY_STATES revision, so a min_revision above 0 is refused class
// invalid, invalid_request, never answered, and 0 is answered with indexed_revision 0
// (graph-embedding spec, "The embedding verbs claim no revision"; graph-query spec, the
// derived-index reads receive min_revision unchanged).
func TestSemanticForwardsMinRevision(t *testing.T) {
	client := fixtureClient(t)
	if _, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates); err != nil {
		t.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	startGraphEmbedding(t, client)
	startComponent(t, client, tierOneConfig)
	semantic := verbRow(t, graph.ResponderGraphQuery, "semantic").Subject

	// Answered once graph-embedding's cache has applied its first snapshot; until then it refuses
	// index_not_ready, and the reply that ends the wait is the event this reads.
	type outcome struct {
		raw []byte
		err error
	}
	got, err := probe.Await(t.Context(), func(ctx context.Context) (outcome, error) {
		raw, err := client.RequestClassified(ctx, semantic, []byte(`{"query":"widget","min_revision":0}`), requestTimeout)
		return outcome{raw, err}, nil
	}, func(o outcome) bool {
		var refusal *errs.ClassifiedError
		return !(errors.As(o.err, &refusal) && refusal.Code == graph.ErrorCodeIndexNotReady)
	})
	if err != nil || got.err != nil {
		t.Fatalf("semantic with min_revision 0: %v, %v", err, got.err)
	}
	var reply graph.QueryResponse[graph.SemanticData]
	if err := json.Unmarshal(got.raw, &reply); err != nil {
		t.Fatalf("semantic reply %s: %v", got.raw, err)
	}
	if reply.Producer != graph.ResponderGraphEmbedding || reply.IndexedRevision != 0 {
		t.Errorf("semantic reply = %s, want producer graph-embedding and indexed_revision 0", got.raw)
	}

	for _, revision := range []string{"1", "7"} {
		raw, err := client.RequestClassified(t.Context(), semantic, []byte(`{"query":"widget","min_revision":`+revision+`}`), requestTimeout)
		if err == nil {
			t.Fatalf("semantic with min_revision %s answered %s; want a refusal", revision, raw)
		}
		if refusal := refusalOf(t, err); refusal.Class != errs.ErrorInvalid || refusal.Code != graph.ErrorCodeInvalidRequest {
			t.Errorf("semantic with min_revision %s: class %v code %q (%v), want invalid %s", revision, refusal.Class,
				refusal.Code, err, graph.ErrorCodeInvalidRequest)
		}
	}
}

// TestNotEnabledRefusesBeforeForwarding: with every enable key false, graph-query refuses semantic,
// similar, spatial and temporal invalid not_enabled, naming the verb and its key, while a real
// graph-embedding and stand-ins on the spatial and temporal subjects are serving, so a forward would
// have been answered. Each request is one input in DataFlow and no error in Health (graph-query spec,
// "Derived-index verbs can be turned off", "Refusals that are not errors"). The same stand-ins answer
// a forward when the keys are true: TestForwardPassesBytesBothWays.
func TestNotEnabledRefusesBeforeForwarding(t *testing.T) {
	client := fixtureClient(t)
	if _, err := kvcatalog.EnsureCatalogBucket(t.Context(), client, graph.BucketEntityStates); err != nil {
		t.Fatalf("ensure %s: %v", graph.BucketEntityStates, err)
	}
	startGraphEmbedding(t, client)

	// graph-embedding answers its own search once its cache has applied its first snapshot; until
	// then it refuses index_not_ready. That answer is the event that shows it is serving.
	search := verbRow(t, graph.ResponderGraphEmbedding, "search").Subject
	direct, err := probe.Await(t.Context(), func(ctx context.Context) (error, error) {
		_, err := client.RequestClassified(ctx, search, []byte(`{"query":"widget"}`), requestTimeout)
		return err, nil
	}, func(err error) bool {
		var refusal *errs.ClassifiedError
		return !(errors.As(err, &refusal) && refusal.Code == graph.ErrorCodeIndexNotReady)
	})
	if err != nil || direct != nil {
		t.Fatalf("graph-embedding search: %v, %v", err, direct)
	}

	// Stand-ins for the spatial and temporal indexes, answering every request.
	for _, row := range []graph.QueryVerb{
		verbRow(t, graph.ResponderGraphIndexSpatial, "bounds"),
		verbRow(t, graph.ResponderGraphIndexTemporal, "range"),
	} {
		serve(t, client, row.Subject, func(_ context.Context, data []byte) ([]byte, error) {
			return replyBytes(row.Subject, data), nil
		})
	}

	c := startComponent(t, client, `{"embedding_enabled": false, "spatial_enabled": false, "temporal_enabled": false}`)
	var messages, bytes int64
	// Requests graph-embedding would answer: a search, and a similar it would refuse
	// embedding_unavailable, an answer of its own; and requests the stand-ins would answer.
	for verb, request := range map[string][]byte{
		"semantic": []byte(`{"query":"widget"}`),
		"similar":  []byte(`{"entity_id":"c360.test.robotics.drone.unit.1"}`),
		"spatial":  []byte(`{"north":1,"south":0,"east":1,"west":0}`),
		"temporal": []byte(`{"start_time":"2026-01-01T00:00:00Z","end_time":"2026-01-02T00:00:00Z"}`),
	} {
		reply, err := client.RequestClassified(t.Context(), verbRow(t, graph.ResponderGraphQuery, verb).Subject, request, requestTimeout)
		if err == nil {
			t.Fatalf("%s with its enable key false answered %s", verb, reply)
		}
		refusal := refusalOf(t, err)
		if refusal.Class != errs.ErrorInvalid || refusal.Code != graph.ErrorCodeNotEnabled {
			t.Errorf("%s: class, code = %v, %q (%v), want invalid, %q", verb, refusal.Class, refusal.Code, err, graph.ErrorCodeNotEnabled)
		}
		key := map[string]string{"semantic": "embedding_enabled", "similar": "embedding_enabled",
			"spatial": "spatial_enabled", "temporal": "temporal_enabled"}[verb]
		if !strings.Contains(err.Error(), verb+" is not enabled") || !strings.Contains(err.Error(), key) {
			t.Errorf("%s: refusal %q does not name the verb and its key", verb, err)
		}
		messages++
		bytes += int64(len(request))
	}
	// Each handler counts before it returns, so before its reply: the replies above order these reads.
	if flow := c.DataFlow(); flow.Messages != messages || flow.Bytes != bytes {
		t.Errorf("DataFlow = %+v, want %d messages of %d bytes", flow, messages, bytes)
	}
	if health := c.Health(); health.ErrorCount != 0 || !health.Healthy {
		t.Errorf("Health = %+v, want healthy with no error: not_enabled is not graph-query's error", health)
	}
}
