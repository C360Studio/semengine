//go:build integration

package graphingest

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/natsclient"
)

// coherenceRequestTimeout bounds each request below: docs/testing.md asks a failure
// bound in a test against a broker for at least ten seconds.
const coherenceRequestTimeout = 10 * time.Second

// queryEntityViaPrefix reads a single entity back through the cached
// graph.ingest.query.prefix path (the read path the gated-DAG executor and other
// whole-set readers use). Returns nil if absent.
func queryEntityViaPrefix(t *testing.T, ctx context.Context, nc *natsclient.Client, id string) *graph.EntityState {
	t.Helper()
	reqData, err := json.Marshal(graph.PrefixQueryRequest{Prefix: id, Limit: 10})
	require.NoError(t, err)
	respData, err := nc.RequestClassified(ctx, "graph.ingest.query.prefix", reqData, coherenceRequestTimeout)
	require.NoError(t, err)
	var resp graph.PrefixQueryResponse
	require.NoError(t, json.Unmarshal(respData, &resp))
	for i := range resp.Entities {
		if resp.Entities[i].ID == id {
			return &resp.Entities[i]
		}
	}
	return nil
}

// TestIntegration_CacheCoherence_AppendVisibleAfterPrefixRead holds
// read-after-write coherence for the entity-query cache (30s TTL): the NATS
// mutation handlers invalidate it, so a query within the TTL after an append
// returns the written entity. A cache the handlers did not invalidate would
// return the pre-write entity, and a caller such as a gated-DAG executor would
// read a unit's claim marker as absent right after committing it and
// re-dispatch on every pass.
func TestIntegration_CacheCoherence_AppendVisibleAfterPrefixRead(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("coh", "ops"))
	defer owner.finish(ctx, t)

	const id = "coh.ops.dom.sys.type.entity1"
	seedPrefixEntity(t, ctx, c, id)

	// Prime the cache: read once via the prefix path.
	got := queryEntityViaPrefix(t, ctx, nc, id)
	require.NotNil(t, got)
	require.Nil(t, got.GetTriple("test.coherence.marker"), "marker not present yet")

	// Commit a new predicate via canonical append.
	updReq := graph.AppendTriplesRequest{Triples: withTestMetadata(message.Triple{Subject: id, Predicate: "test.coherence.marker", Object: "v1", Timestamp: time.Now(), Confidence: 1.0})}
	updData, err := json.Marshal(updReq)
	require.NoError(t, err)
	_, err = nc.RequestClassified(ctx, "graph.mutation.triple.append", updData, coherenceRequestTimeout)
	require.NoError(t, err)

	// The very next prefix read MUST reflect the new marker (no stale cache).
	got = queryEntityViaPrefix(t, ctx, nc, id)
	require.NotNil(t, got)
	require.NotNil(t, got.GetTriple("test.coherence.marker"), "append must be visible on the next prefix read (cache invalidated)")

	// Same contract for a second append.
	addReq := graph.AppendTriplesRequest{Triples: withTestMetadata(message.Triple{Subject: id, Predicate: "test.coherence.added", Object: "v2", Timestamp: time.Now(), Confidence: 1.0})}
	addData, err := json.Marshal(addReq)
	require.NoError(t, err)
	_, err = nc.RequestClassified(ctx, "graph.mutation.triple.append", addData, coherenceRequestTimeout)
	require.NoError(t, err)

	got = queryEntityViaPrefix(t, ctx, nc, id)
	require.NotNil(t, got)
	require.NotNil(t, got.GetTriple("test.coherence.added"), "append must be visible on the next prefix read (cache invalidated)")
}
