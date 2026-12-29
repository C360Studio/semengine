//go:build integration

package graphembedding

import (
	"context"
	"strings"
	"testing"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/kvcatalog"
)

// steppedReader holds hop 1's reads of the keys it has gates for: each such Get reports its key on
// at, before it reads, and waits for the test to send on the key's gate, or for its context.
type steppedReader struct {
	kvcatalog.CatalogReader
	at    chan string
	gates map[string]chan struct{}
}

func (r *steppedReader) Get(ctx context.Context, key string) (jetstream.KeyValueEntry, error) {
	if gate := r.gates[key]; gate != nil {
		select {
		case r.at <- key:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return r.CatalogReader.Get(ctx, key)
}

// TestRecreatedEntityWaitsForItsEmbedding: an entity deleted and created again while its first
// record waits for the Worker is not reported indexed before its new text is embedded.
//
// Hop 1 reads the current value, so handling the update it already stores a record at the
// re-creation's revision; handling the delete it removes that record. The Worker then finds
// nothing at the announced revision, while the follower has observed the re-creation and hop 1
// has not written it again. A Worker that reported that record's revision done would complete the
// re-creation. Every step waits on the one before: hop 1's reads are held, the Worker's one lane
// is held on another entity's body, and the Worker's own log line says that it has the record.
func TestRecreatedEntityWaitsForItsEmbedding(t *testing.T) {
	store := newGatedStore()
	h := startEmbedding(t, fixtureClient(t), `{"workers":1}`, store.stores(t))
	blocker, entity, later := entityID(1), entityID(2), entityID(3)
	read := &steppedReader{CatalogReader: h.c.entities, at: make(chan string),
		gates: map[string]chan struct{}{entity: make(chan struct{}), later: make(chan struct{})}}
	h.c.entities = read // nothing is stored yet, so no reader runs
	next := func(want string) {
		t.Helper()
		if got := <-read.at; got != want {
			t.Fatalf("hop 1 reads %s, want %s", got, want)
		}
	}

	h.put(t, blocker, entityValue(t, blocker, bodyRef("blocker"), "doc.meta.title", "blocker"))
	if got := <-store.opened; got != "blocker" { // the lane is held
		t.Fatalf("the Worker opened %q, want the blocker's body", got)
	}

	h.put(t, entity, entityValue(t, entity, nil, "doc.meta.title", "first"))
	next(entity)
	laterRev := h.put(t, later, entityValue(t, later, nil, "doc.meta.title", "later"))
	if err := h.states.Delete(t.Context(), entity); err != nil {
		t.Fatal(err)
	}
	deleted := lastRevision(t, h.client, graph.BucketEntityStates)
	recreated := h.put(t, entity, entityValue(t, entity, bodyRef("recreated"), "doc.meta.title", "again"))
	read.gates[entity] <- struct{}{} // the read for the update finds the re-creation

	next(later) // hop 1 has stored that record; its delete waits until the Worker has it
	await(t, "the Worker has the record", func(context.Context) (string, error) { return h.logs.String(), nil },
		func(logs string) bool { return logged(logs, "Record waits for a lane", entity) })
	read.gates[later] <- struct{}{}
	next(entity) // the delete is applied and the re-creation observed; its read is held
	if rec, err := h.record(t.Context(), entity); err != nil || rec != nil {
		t.Fatalf("record after the delete = %+v, %v; want none", rec, err)
	}

	store.release("blocker")
	h.awaitGenerated(t, later, laterRev) // the lane has passed the entity's record
	if !logged(h.logs.String(), "Record removed before its turn", entity) {
		t.Fatal("the Worker did not come to the removed record")
	}
	h.awaitIndexed(t, "the delete", deleted)
	if got := h.f.Indexed(); got != deleted {
		t.Fatalf("indexed = %d before the re-creation at %d is written for the Worker, want the delete's %d", got, recreated, deleted)
	}

	read.gates[entity] <- struct{}{}
	if got := <-store.opened; got != "recreated" { // its embedding has begun and is held
		t.Fatalf("the Worker opened %q, want the re-creation's body", got)
	}
	if got := h.f.Indexed(); got != deleted {
		t.Fatalf("indexed = %d while the re-creation at %d is being embedded, want the delete's %d", got, recreated, deleted)
	}
	store.release("recreated")
	h.awaitGenerated(t, entity, recreated)
	h.awaitIndexed(t, "the re-creation", recreated)
}

// logged reports whether logs hold a line with message for the entity id.
func logged(logs, message, id string) bool {
	for line := range strings.Lines(logs) {
		if strings.Contains(line, message) && strings.Contains(line, id) {
			return true
		}
	}
	return false
}
