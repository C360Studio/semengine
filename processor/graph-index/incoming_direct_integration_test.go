//go:build integration

package graphindex

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
	"github.com/c360studio/semengine/internal/graphmutation"
	"github.com/c360studio/semengine/internal/harness/natsfixture"
	"github.com/c360studio/semengine/message"
)

// TestIntegration_IncomingListsOnlyLargeEntities: a listing walks the whole index, so incoming makes
// one only for an entity with more rows than the server answers directly. The rows are written into
// the bucket as graph-index lays them out.
func TestIntegration_IncomingListsOnlyLargeEntities(t *testing.T) {
	h := startIndex(t, fixtureClient(t), `{}`)
	h.awaitIndexed(t, h.put(t, entityID(1), entityValue(t, entityID(1)))) // queries are refused until the index is current
	bucket, err := kvcatalog.EnsureCatalogBucket(t.Context(), h.client, graph.BucketIncomingIndex)
	if err != nil {
		t.Fatal(err)
	}
	small, large := entityID(2), entityID(3)
	want := map[string][]graph.IncomingEntry{}
	for target, n := range map[string]int{small: 3, large: 1025} {
		for i := range n {
			source := fmt.Sprintf("acme.ops.test.system.source.%04d", i)
			if _, err := bucket.Put(t.Context(), target+"."+source+"."+hexOf(linkTo), []byte("{}")); err != nil {
				t.Fatal(err)
			}
			want[target] = append(want[target], graph.IncomingEntry{FromEntityID: source, Predicate: linkTo})
		}
	}

	conn := h.client.GetConnection()
	created, err := conn.SubscribeSync("$JS.EVENT.ADVISORY.CONSUMER.CREATED.KV_" + graph.BucketIncomingIndex + ".>")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = created.Unsubscribe() }()
	if err := conn.Flush(); err != nil {
		t.Fatal(err)
	}
	js, err := h.client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	// The server announces every consumer it creates, and a listing creates two: one to watch and one to
	// check. The test's own, made after each reply, ends the count.
	for _, tc := range []struct {
		target    string
		consumers int
	}{{small, 0}, {large, 2}} {
		in := answer[graph.IncomingRelationshipsData](t, h.client, "incoming", map[string]string{"entity_id": tc.target}, 0)
		if !slices.Equal(in.Relationships, want[tc.target]) {
			t.Errorf("incoming of %s holds %d edges, want its %d in order", tc.target, len(in.Relationships), len(want[tc.target]))
		}
		last := "after-" + tc.target[len(tc.target)-3:]
		if _, err := js.CreateConsumer(t.Context(), "KV_"+graph.BucketIncomingIndex, jetstream.ConsumerConfig{Name: last}); err != nil {
			t.Fatal(err)
		}
		consumers := 0
		for ; ; consumers++ {
			msg, err := created.NextMsgWithContext(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			var notice struct {
				Consumer string `json:"consumer"`
			}
			if err := json.Unmarshal(msg.Data, &notice); err != nil {
				t.Fatal(err)
			}
			if notice.Consumer == last {
				break
			}
		}
		if consumers != tc.consumers {
			t.Errorf("incoming of %s created %d consumers, want %d", tc.target, consumers, tc.consumers)
		}
	}
}

// TestIntegration_IncomingLeavesOutRemovedEdges: graph-index removes a row with a delete, which leaves
// a marker under the row's key, and incoming does not answer it as an edge.
func TestIntegration_IncomingLeavesOutRemovedEdges(t *testing.T) {
	client := fixtureClient(t)
	js, err := client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := natsfixture.CreateStream(t.Context(), js, jetstream.FileStorage, "ENTITY", "entity.>"); err != nil {
		t.Fatalf("create ENTITY stream: %v", err)
	}
	startGraphIngest(t, client)
	h := startIndex(t, client, `{}`)
	mutations, err := graphmutation.NewClient(client, requestTimeout)
	if err != nil {
		t.Fatal(err)
	}
	const target = "c360.test.removed.system.drone.000"
	source := func(n int) string { return fmt.Sprintf("c360.test.removed.system.drone.%03d", n) }
	revisions := map[string]uint64{}
	var last uint64
	for n := 1; n <= 3; n++ {
		now := time.Now()
		created, err := mutations.Create(t.Context(), graph.CreateEntityRequest{
			Entity: &graph.EntityState{ID: source(n), MessageType: revisionType, UpdatedAt: now},
			Triples: []message.Triple{{
				Subject: source(n), Predicate: linkTo, Object: target, Source: "test", Timestamp: now, Confidence: 1,
			}},
		})
		if err != nil {
			t.Fatalf("create %s: %v", source(n), err)
		}
		revisions[source(n)], last = created.KVRevision, created.KVRevision
	}
	h.awaitIndexed(t, last)
	edges := func() (from []string) {
		in := answer[graph.IncomingRelationshipsData](t, client, "incoming", map[string]string{"entity_id": target}, last)
		for _, e := range in.Relationships {
			from = append(from, e.FromEntityID)
		}
		return from
	}
	if got, want := edges(), []string{source(1), source(2), source(3)}; !slices.Equal(got, want) {
		t.Fatalf("incoming = %v, want %v", got, want)
	}

	removed, err := mutations.Reconcile(t.Context(), graph.ReconcilePredicatesRequest{
		EntityID: source(2), ExpectedRevision: revisions[source(2)], Source: "test", Predicates: []string{linkTo},
	})
	if err != nil {
		t.Fatalf("remove the edge of %s: %v", source(2), err)
	}
	last = removed.KVRevision
	h.awaitIndexed(t, last)
	if got, want := edges(), []string{source(1), source(3)}; !slices.Equal(got, want) {
		t.Errorf("incoming after one edge was removed = %v, want %v", got, want)
	}
}
