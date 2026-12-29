//go:build integration

package graphembedding

import (
	"testing"

	"github.com/c360studio/semengine/component"
	"github.com/c360studio/semengine/graph"
)

// TestWatchCarriesKeysOnly starts graph-embedding as a deployment does and reads its ENTITY_STATES
// watch's consumer from the server: it is the only consumer on the bucket's stream, and it delivers
// headers only, so a replay or a large seed queues no stored values in this process. The entity's
// terminal outcome orders the read after the watch has started and delivered.
func TestWatchCarriesKeysOnly(t *testing.T) {
	h := startEmbedding(t, fixtureClient(t), `{}`, nil)
	id := entityID(1)
	h.awaitIndexed(t, "the entity embedded", h.put(t, id, entityValue(t, id, nil, "doc.meta.title", "one")))

	js, err := h.client.JetStream()
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(t.Context(), "KV_"+graph.BucketEntityStates)
	if err != nil {
		t.Fatal(err)
	}
	consumers := stream.ListConsumers(t.Context())
	var seen int
	for info := range consumers.Info() {
		seen++
		if !info.Config.HeadersOnly {
			t.Errorf("consumer %s on %s delivers values (HeadersOnly false); want headers only", info.Name, graph.BucketEntityStates)
		}
	}
	if err := consumers.Err(); err != nil {
		t.Fatalf("list consumers: %v", err)
	}
	if seen != 1 {
		t.Errorf("%d consumers on %s, want 1, the follower's watch", seen, graph.BucketEntityStates)
	}
}

// requireFlow fails unless c has counted exactly messages inputs of bytes in all.
func requireFlow(t *testing.T, c *Component, when string, messages, bytes int) {
	t.Helper()
	want := component.FlowMetrics{Messages: int64(messages), Bytes: int64(bytes)}
	if got := c.DataFlow(); got.Messages != want.Messages || got.Bytes != want.Bytes {
		t.Errorf("%s: DataFlow counts %d messages of %d bytes, want %d of %d",
			when, got.Messages, got.Bytes, want.Messages, want.Bytes)
	}
}

// TestDataFlowCountsEachEntityRead: one input is one entity graph-embedding reads, of the bytes it
// read. The coalescer's window never ends within the test, so the batch the test runs is the only
// read: two writes delivered before it count nothing by themselves and one input together, of the
// second write's length. A repeated read, as the repair lane makes, counts again. A delete reads
// nothing and counts none; its completed revision orders the last check after it.
func TestDataFlowCountsEachEntityRead(t *testing.T) {
	h := startEmbedding(t, fixtureClient(t), `{"coalesce_ms":3600000}`, nil)
	id := entityID(1)
	h.put(t, id, entityValue(t, id, nil, "doc.meta.title", "one"))
	second := entityValue(t, id, nil, "doc.meta.title", "one, and rather longer than before")
	h.awaitDelivered(t, h.put(t, id, second))
	// awaitDelivered orders these after deliver stored the revision; nothing has read the entity.
	requireFlow(t, h.c, "after two deliveries", 0, 0)

	h.c.reconcileBatch(t.Context(), []string{id})
	requireFlow(t, h.c, "after the batch", 1, len(second))
	h.c.reconcileBatch(t.Context(), []string{id})
	requireFlow(t, h.c, "after a repeated read", 2, 2*len(second))

	if err := h.states.Delete(t.Context(), id); err != nil {
		t.Fatalf("delete %s: %v", id, err)
	}
	h.awaitIndexed(t, "the delete", lastRevision(t, h.client, graph.BucketEntityStates))
	requireFlow(t, h.c, "after the delete", 2, 2*len(second))
}

// TestDataFlowCountsReplayedBytes stores entities before graph-embedding starts, one of them
// written twice, so the replay delivers each key once. The watch carries no values, so the bytes
// come from graph-embedding's own reads: hop 1 counts a read before the revision can complete, so
// once the last write is indexed DataFlow has counted one input for each stored entity and the
// summed lengths of the values stored last.
func TestDataFlowCountsReplayedBytes(t *testing.T) {
	client := fixtureClient(t)
	states := ensureEntityStates(t, client)
	stored := map[string]int{}
	var last uint64
	write := func(n int, text string) {
		id := entityID(n)
		value := entityValue(t, id, nil, "doc.meta.title", text)
		rev, err := states.Put(t.Context(), id, value)
		if err != nil {
			t.Fatalf("put %s: %v", id, err)
		}
		stored[id], last = len(value), rev
	}
	write(1, "first")
	write(2, "the second is longer")
	write(3, "third")
	write(1, "the first again, longer than it was")
	var bytes int
	for _, n := range stored {
		bytes += n
	}

	h := startEmbedding(t, client, `{}`, nil)
	h.awaitIndexed(t, "the replay", last)
	requireFlow(t, h.c, "after the replay", len(stored), bytes)
}
