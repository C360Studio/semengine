//go:build integration

package graphingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/message"
	"github.com/c360studio/semengine/pkg/errs"
)

// startPrefixTestComponent and seedPrefixEntity are in
// fixture_integration_test.go.

// TestIntegration_PrefixQuery_PaginationCoverage drives the registered
// graph.ingest.query.prefix handler end-to-end via NATS request/reply and
// asserts:
//   - Multiple pages with a cursor return sorted, disjoint results.
//   - The union of all pages covers the full seeded set.
//   - A single no-cursor page has the "entities" key.
//   - No "next_cursor" key appears on the final page.
func TestIntegration_PrefixQuery_PaginationCoverage(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("pagtest", "ops"))
	defer owner.finish(ctx, t)

	// Seed 5 entities with a sortable ID suffix.
	const count = 5
	const prefix = "pagtest.ops.dom.sys.type"
	for i := 1; i <= count; i++ {
		seedPrefixEntity(t, ctx, c, fmt.Sprintf("%s.entity-%03d", prefix, i))
	}

	// Collect pages with limit=2 until exhausted.
	var allEntities []graph.EntityState
	var cursor string
	var pageCount int
	var lastPageHasCursor bool

	for {
		req := graph.PrefixQueryRequest{
			Prefix: "pagtest",
			Limit:  2,
			Cursor: cursor,
		}
		reqData, err := json.Marshal(req)
		require.NoError(t, err)

		respData, err := nc.RequestClassified(ctx, "graph.ingest.query.prefix", reqData, wireRequestTimeout)
		require.NoError(t, err, "transport must succeed")

		var resp graph.PrefixQueryResponse
		require.NoError(t, json.Unmarshal(respData, &resp))
		require.NotEmpty(t, resp.Entities, "each page must return at least one entity")

		allEntities = append(allEntities, resp.Entities...)
		pageCount++
		cursor = resp.NextCursor
		lastPageHasCursor = cursor != ""

		if cursor == "" {
			break
		}
		if pageCount > count {
			t.Fatal("pagination loop did not terminate after expected pages")
		}
	}

	assert.False(t, lastPageHasCursor, "last page must have empty next_cursor")
	assert.Equal(t, count, len(allEntities), "union of pages must cover all seeded entities")

	// Verify sorted order across all pages.
	for i := 1; i < len(allEntities); i++ {
		assert.LessOrEqual(t, allEntities[i-1].ID, allEntities[i].ID,
			"entities must be in lexicographic order across pages")
	}

	// Verify disjointness.
	seen := map[string]bool{}
	for _, e := range allEntities {
		assert.False(t, seen[e.ID], "duplicate entity across pages: %s", e.ID)
		seen[e.ID] = true
	}
}

// spec: graph-transport-boundary / Prefix pages hold every entity that exists throughout
func TestIntegration_PrefixPagesHoldEveryEntityThroughout(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("pagtest", "ops"))
	defer owner.finish(ctx, t)
	var ids []string
	done := make(chan struct{})
	writers, writing := errgroup.WithContext(ctx)
	for i := range 5 {
		id := fmt.Sprintf("pagtest.ops.dom.sys.type.entity-%03d", i)
		seedPrefixEntity(t, ctx, c, id)
		entry, err := c.entityBucket.Get(ctx, id)
		require.NoError(t, err)
		ids = append(ids, id)
		writers.Go(func() error {
			for {
				select {
				case <-done:
					return nil
				default:
				}
				if _, err := c.entityBucket.Put(writing, id, entry.Value); err != nil {
					return err
				}
			}
		})
	}

	// walk returns every ID on the pages of one verb, two to a page, in the order served.
	walk := func(verb string) (served []string, err error) {
		cursor := ""
		for {
			request, err := json.Marshal(graph.PrefixQueryRequest{Prefix: "pagtest", Limit: 2, Cursor: cursor})
			if err != nil {
				return nil, err
			}
			reply, err := nc.RequestClassified(ctx, "graph.ingest.query."+verb, request, wireRequestTimeout)
			if err != nil {
				return nil, err
			}
			var page struct {
				Entities   []struct{ ID string } `json:"entities"`
				IDs        []string              `json:"ids"`
				NextCursor string                `json:"next_cursor"`
			}
			if err := json.Unmarshal(reply, &page); err != nil {
				return nil, err
			}
			for _, entity := range page.Entities {
				served = append(served, entity.ID)
			}
			served = append(served, page.IDs...)
			if cursor = page.NextCursor; cursor == "" {
				return served, nil
			}
		}
	}
	// Relying on the watcher alone, about one listing in five misses an entity, and a walk makes three.
	wrong := map[string]int{}
	var walkErr error
	for range 100 {
		for _, verb := range []string{"prefix", "prefixIDs"} {
			served, err := walk(verb)
			walkErr = errors.Join(walkErr, err)
			if !slices.Equal(ids, served) {
				wrong[verb]++
			}
		}
	}
	close(done)
	require.NoError(t, writers.Wait())
	require.NoError(t, walkErr)
	require.Empty(t, wrong, "walks of 100 whose pages do not hold each entity once")
}

// TestIntegration_PrefixQuery_ErrorClassification verifies that an invalid
// cursor produces a classified error via RequestClassified, not a silent empty
// response. This closes the "errors travel as body payloads" failure class for
// the prefix handler.
func TestIntegration_PrefixQuery_ErrorClassification(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	_, nc, owner := startPrefixTestComponent(ctx, t)
	defer owner.finish(ctx, t)

	req := graph.PrefixQueryRequest{
		Prefix: "acme",
		Limit:  10,
		Cursor: "!!!this-is-not-valid-base64!!!",
	}
	reqData, err := json.Marshal(req)
	require.NoError(t, err)

	_, classifiedErr := nc.RequestClassified(ctx, "graph.ingest.query.prefix", reqData, wireRequestTimeout)
	require.Error(t, classifiedErr, "invalid cursor must produce a classified error")
	assert.True(t, errs.IsInvalid(classifiedErr),
		"invalid cursor must be classified as invalid, not transient; got: %v", classifiedErr)
}

// TestIntegration_PrefixQuery_IndivisibleEntityTooLarge drives the production
// request subscription and classified wire contract. The entity authority is
// an in-memory KV seam so it can hold a value larger than the broker carrier;
// the responder itself uses the real connected NATS MaxPayload observation.
func TestIntegration_PrefixQuery_IndivisibleEntityTooLarge(t *testing.T) {
	ctx := t.Context()
	client := newFixtureClient(t)
	comp := createTestComponentWithMockKV(t, withAuthority("oversize", "ops"))
	comp.natsClient = client

	maxPayload, err := client.MaxPayload()
	require.NoError(t, err)
	const id = "oversize.ops.dom.sys.type.entity-001"
	entity := &graph.EntityState{
		ID:          id,
		MessageType: testEntityType(),
		Triples: withTestMetadata(message.Triple{
			Subject:   id,
			Predicate: "test.entity.attribute",
			Object:    strings.Repeat("x", int(maxPayload)),
			Timestamp: time.Now(),
		}),
		UpdatedAt: time.Now(),
	}
	require.NoError(t, comp.birth(ctx, entity))
	// The test stands in for a Start that completed, so the handlers serve.
	comp.startCompleted.Store(true)
	require.NoError(t, comp.setupQueryHandlers(ctx))
	require.NoError(t, client.GetConnection().Flush())

	request, err := json.Marshal(graph.PrefixQueryRequest{Prefix: "oversize", Limit: 1})
	require.NoError(t, err)
	response, requestErr := client.RequestClassified(
		ctx,
		"graph.ingest.query.prefix",
		request,
		wireRequestTimeout,
	)
	require.Error(t, requestErr)
	assert.Nil(t, response)
	assert.True(t, errs.IsInvalid(requestErr))
	var classified *errs.ClassifiedError
	require.ErrorAs(t, requestErr, &classified)
	assert.Equal(t, "response_too_large", classified.Code)
	responseBytes, ok := classified.Detail["response_bytes"].(float64)
	require.True(t, ok, "response_bytes detail must survive the JSON wire contract as a number")
	assert.Greater(t, responseBytes, float64(maxPayload))
	assert.Equal(t, float64(maxPayload), classified.Detail["max_payload"])
}

// TestIntegration_PrefixQuery_ExhaustedPageOmitsCursor verifies that an
// exhausted single-page response has "entities" and no continuation token.
func TestIntegration_PrefixQuery_ExhaustedPageOmitsCursor(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("singlepage", "ops"))
	defer owner.finish(ctx, t)

	const id = "singlepage.ops.dom.sys.type.entity-001"
	seedPrefixEntity(t, ctx, c, id)

	reqData, err := json.Marshal(graph.PrefixQueryRequest{Prefix: "singlepage", Limit: 100})
	require.NoError(t, err)

	respData, err := nc.RequestClassified(ctx, "graph.ingest.query.prefix", reqData, wireRequestTimeout)
	require.NoError(t, err)

	// 1. Must decode the typed page's entities.
	var pageResp struct {
		Entities []map[string]any `json:"entities"`
	}
	require.NoError(t, json.Unmarshal(respData, &pageResp), "must parse the entity page")
	require.Len(t, pageResp.Entities, 1, "must return the seeded entity")

	// 2. Must NOT include "next_cursor" on the last/only page.
	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(respData, &raw))
	_, hasCursor := raw["next_cursor"]
	assert.False(t, hasCursor, "next_cursor must be absent on an exhausted page")

	// 3. Must decode into typed PrefixQueryResponse.
	var typedResp graph.PrefixQueryResponse
	require.NoError(t, json.Unmarshal(respData, &typedResp))
	require.Len(t, typedResp.Entities, 1)
	assert.Equal(t, id, typedResp.Entities[0].ID)
}

// TestIntegration_PrefixQuery_PatternAcrossSystems drives the registered
// graph.ingest.query.prefix handler over real NATS KV with a 6-position
// wildcard pattern, verifying server-side KeysByFilter matching across systems,
// cursor pagination, and classified rejection when Prefix and Pattern are both
// set.
func TestIntegration_PrefixQuery_PatternAcrossSystems(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("pattest", "ops"))
	defer owner.finish(ctx, t)

	for _, id := range []string{
		"pattest.ops.sys2.intel.platform.uav-02",
		"pattest.ops.sys1.intel.platform.uav-01",
		"pattest.ops.sys1.intel.sensor.radar-01",
		"pattest.ops.sys3.intel.platform.uav-03",
	} {
		seedPrefixEntity(t, ctx, c, id)
	}

	var gotIDs []string
	var cursor string
	for {
		reqData, err := json.Marshal(graph.PrefixQueryRequest{
			Pattern: "pattest.ops.*.intel.platform.*",
			Limit:   2,
			Cursor:  cursor,
		})
		require.NoError(t, err)

		respData, err := nc.RequestClassified(ctx, "graph.ingest.query.prefix", reqData, wireRequestTimeout)
		require.NoError(t, err)

		var resp graph.PrefixQueryResponse
		require.NoError(t, json.Unmarshal(respData, &resp))
		require.NotEmpty(t, resp.Entities)
		for _, e := range resp.Entities {
			gotIDs = append(gotIDs, e.ID)
		}
		cursor = resp.NextCursor
		if cursor == "" {
			break
		}
	}

	assert.Equal(t, []string{
		"pattest.ops.sys1.intel.platform.uav-01",
		"pattest.ops.sys2.intel.platform.uav-02",
		"pattest.ops.sys3.intel.platform.uav-03",
	}, gotIDs)

	// Both Prefix and Pattern set must fail as classified invalid over NATS wire.
	bothReq, err := json.Marshal(graph.PrefixQueryRequest{
		Prefix:  "pattest.ops",
		Pattern: "pattest.ops.*.intel.platform.*",
	})
	require.NoError(t, err)
	_, bothErr := nc.RequestClassified(ctx, "graph.ingest.query.prefix", bothReq, wireRequestTimeout)
	require.Error(t, bothErr)
	assert.True(t, errs.IsInvalid(bothErr))
}

// TestPrefixPageNamesItsTotal: a prefix reply's total is the length of the request's key listing,
// before the cursor and any limit, on each path of a real graph-ingest: prefix, pattern and the
// exact-ID fallback, a first page, a later page, a page the byte fit trimmed, and an empty group.
// The oracle is the literal count of the entities this test seeds.
func TestPrefixPageNamesItsTotal(t *testing.T) {
	ctx := t.Context()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("acme", "ops"))
	t.Cleanup(func() {
		stopCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		owner.finish(stopCtx, t)
	})
	const small1, small2, small3 = "acme.ops.dom.sys.type.a", "acme.ops.dom.sys.type.b", "acme.ops.dom.sys.type.c"
	for _, id := range []string{small1, small2, small3} {
		seedPrefixEntity(t, ctx, c, id)
	}
	// Two of these fit max_payload and three do not, so a request with no limit is trimmed by bytes.
	maxPayload, err := nc.MaxPayload()
	require.NoError(t, err)
	const big1, big2, big3 = "acme.ops.big.sys.type.a", "acme.ops.big.sys.type.b", "acme.ops.big.sys.type.c"
	for _, id := range []string{big1, big2, big3} {
		require.NoError(t, c.birth(ctx, &graph.EntityState{
			ID:          id,
			MessageType: testEntityType(),
			Triples: withTestMetadata(message.Triple{
				Subject:   id,
				Predicate: "test.entity.attribute",
				Object:    strings.Repeat("x", int(maxPayload)*2/5),
				Timestamp: time.Now(),
			}),
			UpdatedAt: time.Now(),
		}))
	}

	request := func(t *testing.T, req graph.PrefixQueryRequest) []byte {
		t.Helper()
		data, err := json.Marshal(req)
		require.NoError(t, err)
		raw, err := nc.RequestClassified(ctx, "graph.ingest.query.prefix", data, wireRequestTimeout)
		require.NoError(t, err)
		return raw
	}
	// page reads one reply with its entities cut to their IDs and its cursor to true, since the
	// entities carry timestamps and the cursor is opaque, and holds the rest to the literal.
	page := func(t *testing.T, req graph.PrefixQueryRequest, want string) string {
		t.Helper()
		raw := request(t, req)
		var keys map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &keys))
		var reply graph.PrefixQueryResponse
		require.NoError(t, json.Unmarshal(raw, &reply))
		ids := make([]string, 0, len(reply.Entities))
		for _, entity := range reply.Entities {
			ids = append(ids, entity.ID)
		}
		encodedIDs, err := json.Marshal(ids)
		require.NoError(t, err)
		keys["entities"] = encodedIDs
		if _, ok := keys["next_cursor"]; ok {
			keys["next_cursor"] = json.RawMessage(`true`)
		}
		got, err := json.Marshal(keys)
		require.NoError(t, err)
		assert.JSONEq(t, want, string(got))
		return reply.NextCursor
	}

	t.Run("prefix, first page then later page", func(t *testing.T) {
		cursor := page(t, graph.PrefixQueryRequest{Prefix: "acme.ops.dom", Limit: 2},
			fmt.Sprintf(`{"entities":[%q,%q],"total":3,"next_cursor":true}`, small1, small2))
		page(t, graph.PrefixQueryRequest{Prefix: "acme.ops.dom", Limit: 2, Cursor: cursor},
			fmt.Sprintf(`{"entities":[%q],"total":3}`, small3))
	})
	t.Run("pattern, first page then later page", func(t *testing.T) {
		const pattern = "acme.ops.*.sys.type.a"
		cursor := page(t, graph.PrefixQueryRequest{Pattern: pattern, Limit: 1},
			fmt.Sprintf(`{"entities":[%q],"total":2,"next_cursor":true}`, big1))
		page(t, graph.PrefixQueryRequest{Pattern: pattern, Limit: 1, Cursor: cursor},
			fmt.Sprintf(`{"entities":[%q],"total":2}`, small1))
	})
	t.Run("exact-ID fallback", func(t *testing.T) {
		page(t, graph.PrefixQueryRequest{Prefix: small1},
			fmt.Sprintf(`{"entities":[%q],"total":1}`, small1))
	})
	t.Run("byte-trimmed page then the page after it", func(t *testing.T) {
		cursor := page(t, graph.PrefixQueryRequest{Prefix: "acme.ops.big"},
			fmt.Sprintf(`{"entities":[%q,%q],"total":3,"next_cursor":true}`, big1, big2))
		page(t, graph.PrefixQueryRequest{Prefix: "acme.ops.big", Cursor: cursor},
			fmt.Sprintf(`{"entities":[%q],"total":3}`, big3))
	})
	// An empty group's whole reply is literal, null included: graph-query's count verbs read it.
	for _, tt := range []struct {
		name string
		req  graph.PrefixQueryRequest
	}{
		{"empty group by prefix", graph.PrefixQueryRequest{Prefix: "acme.ops.none"}},
		{"empty group by pattern", graph.PrefixQueryRequest{Pattern: "acme.ops.none.*.*.*"}},
		{"absent exact ID", graph.PrefixQueryRequest{Prefix: "acme.ops.dom.sys.type.absent"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, `{"entities":null,"total":0}`, string(request(t, tt.req)))
		})
	}
}
