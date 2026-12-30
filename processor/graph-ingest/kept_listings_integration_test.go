//go:build integration

package graphingest

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/nats-io/nats.go"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/internal/harness/probe"
	"github.com/c360studio/semengine/natsclient"
)

// listingCount counts the key listings of ENTITY_STATES at the server: each one creates a consumer
// that delivers to a subject. The check at a listing's end creates another, which delivers nowhere.
type listingCount struct {
	client  *natsclient.Client
	created *nats.Subscription
}

// countListings counts from here on. Call it once Start has returned: its sweep watches the bucket too.
func countListings(t *testing.T, client *natsclient.Client) listingCount {
	t.Helper()
	created, err := client.GetConnection().SubscribeSync("$JS.API.CONSUMER.CREATE.KV_" + graph.BucketEntityStates + ".>")
	require.NoError(t, err)
	// The client's Close drains its subscriptions, and would wait for what this one was sent and nobody read.
	t.Cleanup(func() { _ = created.Unsubscribe() })
	return listingCount{client: client, created: created}
}

// taken returns the number of listings since the last call. The flush orders it after every listing
// that a reply already received was cut from: the server has then sent their requests to created. It
// needs a context with a deadline, which probe.WithoutDefaultTimeout gives.
func (l listingCount) taken(ctx context.Context, t *testing.T) int {
	t.Helper()
	require.NoError(t, l.client.GetConnection().FlushWithContext(ctx))
	pending, _, err := l.created.Pending()
	require.NoError(t, err)
	listings := 0
	for range pending {
		msg, err := l.created.NextMsgWithContext(t.Context())
		require.NoError(t, err)
		var request struct {
			Config struct {
				DeliverSubject string `json:"deliver_subject"`
			} `json:"config"`
		}
		require.NoError(t, json.Unmarshal(msg.Data, &request))
		if request.Config.DeliverSubject != "" {
			listings++
		}
	}
	return listings
}

// askPrefixVerb sends req to verb over the broker, and returns the reply with its raw bytes.
func askPrefixVerb(ctx context.Context, client *natsclient.Client, verb string, req graph.PrefixQueryRequest) (prefixPage, []byte, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return prefixPage{}, nil, err
	}
	reply, err := client.RequestClassified(ctx, "graph.ingest.query."+verb, data, wireRequestTimeout)
	if err != nil {
		return prefixPage{}, nil, err
	}
	page, err := decodePrefixPage(reply)
	return page, reply, err
}

// walkPrefixVerb follows the cursor from req's page to the end, and returns the IDs in the order served.
func walkPrefixVerb(ctx context.Context, client *natsclient.Client, verb string, req graph.PrefixQueryRequest) ([]string, error) {
	var served []string
	for {
		page, _, err := askPrefixVerb(ctx, client, verb, req)
		if err != nil {
			return nil, err
		}
		served = append(served, page.ids...)
		if req.Cursor = page.cursor; req.Cursor == "" {
			return served, nil
		}
	}
}

// seedWalk writes n entities under acme.ops and returns their IDs in order.
func seedWalk(ctx context.Context, t *testing.T, c *Component, n int) []string {
	t.Helper()
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprintf("acme.ops.dom.sys.type.entity-%03d", i)
		seedPrefixEntity(t, ctx, c, ids[i])
	}
	return ids
}

// spec: graph-transport-boundary / A continued prefix page is cut from the kept listing
func TestIntegration_ContinuedPagesListOnce(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("acme", "ops"))
	defer owner.finish(ctx, t)
	ids := seedWalk(ctx, t, c, 9)
	listings := countListings(t, nc)

	byPrefix := graph.PrefixQueryRequest{Prefix: "acme", Limit: 2}
	byPattern := graph.PrefixQueryRequest{Pattern: "acme.*.dom.sys.type.*", Limit: 2}
	type walk struct {
		verb string
		req  graph.PrefixQueryRequest
	}
	for _, tc := range []struct {
		name  string
		walks []walk // at once; each lists the keys once
	}{
		{"prefix", []walk{{"prefix", byPrefix}}},
		{"prefixIDs", []walk{{"prefixIDs", byPrefix}}},
		{"prefix by pattern", []walk{{"prefix", byPattern}}},
		{"prefixIDs by pattern", []walk{{"prefixIDs", byPattern}}},
		{"two walks of prefix", []walk{{"prefix", byPrefix}, {"prefix", byPrefix}}},
		{"two walks of prefixIDs", []walk{{"prefixIDs", byPrefix}, {"prefixIDs", byPrefix}}},
		{"both verbs", []walk{{"prefix", byPrefix}, {"prefixIDs", byPrefix}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			served := make([][]string, len(tc.walks))
			var walking errgroup.Group
			for i, w := range tc.walks {
				walking.Go(func() (err error) {
					served[i], err = walkPrefixVerb(ctx, nc, w.verb, w.req)
					return err
				})
			}
			require.NoError(t, walking.Wait())
			for i := range served {
				require.Equal(t, ids, served[i], "walk %d", i)
			}
			require.Equal(t, len(tc.walks), listings.taken(ctx, t), "listings")
		})
	}
}

// spec: graph-transport-boundary / A continued prefix page is cut from the kept listing
//
// TestIntegration_WalkGoesOnAfterRestart: graph-ingest restarts after the first page of a walk of
// each verb, and with it the kept listings are gone. The cursors still work.
func TestIntegration_WalkGoesOnAfterRestart(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("acme", "ops"))
	defer owner.finish(ctx, t)
	ids := seedWalk(ctx, t, c, 7)

	verbs := []string{"prefix", "prefixIDs"}
	first := map[string]prefixPage{}
	for _, verb := range verbs {
		page, _, err := askPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2})
		require.NoError(t, err)
		first[verb] = page
	}

	require.NoError(t, owner.stop(ctx))
	_, second := startPrefixTestComponentOn(ctx, t, nc, withAuthority("acme", "ops"))
	defer second.finish(ctx, t)
	listings := countListings(t, nc)

	for _, verb := range verbs {
		rest, err := walkPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2, Cursor: first[verb].cursor})
		require.NoError(t, err)
		require.Equal(t, ids, slices.Concat(first[verb].ids, rest), verb)
		require.Equal(t, 1, listings.taken(ctx, t), "listings of %s after the restart", verb)
	}
}

// spec: graph-transport-boundary / Continued pages may miss changes made after the first page
//
// TestIntegration_PageAfterDeletes: every entity of the second page is deleted once the first page
// is served. prefix answers an empty page that still has a cursor; prefixIDs, which reads no entity,
// returns the deleted IDs. Both reach the end.
func TestIntegration_PageAfterDeletes(t *testing.T) {
	ctx, cancelOperation := probe.WithoutDefaultTimeout(t.Context())
	defer cancelOperation()
	c, nc, owner := startPrefixTestComponent(ctx, t, withAuthority("acme", "ops"))
	defer owner.finish(ctx, t)
	ids := seedWalk(ctx, t, c, 6)

	verbs := []string{"prefix", "prefixIDs"}
	cursors := map[string]string{}
	for _, verb := range verbs {
		page, _, err := askPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2})
		require.NoError(t, err)
		require.Equal(t, ids[:2], page.ids)
		cursors[verb] = page.cursor
	}
	for _, id := range ids[2:4] {
		entry, err := c.entityBucket.Get(ctx, id)
		require.NoError(t, err)
		require.NoError(t, c.deleteAt(ctx, t, id, entry.Revision))
	}

	next := cursorOf(ids[3])
	for verb, want := range map[string]string{
		"prefix":    `{"entities":[],"total":6,"next_cursor":"` + next + `"}`,
		"prefixIDs": `{"ids":["` + ids[2] + `","` + ids[3] + `"],"total":6,"next_cursor":"` + next + `"}`,
	} {
		_, reply, err := askPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2, Cursor: cursors[verb]})
		require.NoError(t, err)
		require.Equal(t, want, string(reply), "the second page of %s", verb)
		rest, err := walkPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme", Limit: 2, Cursor: next})
		require.NoError(t, err)
		require.Equal(t, ids[4:], rest, "after the second page of %s", verb)
	}

	// The next first page shows the deletions.
	for _, verb := range verbs {
		page, _, err := askPrefixVerb(ctx, nc, verb, graph.PrefixQueryRequest{Prefix: "acme"})
		require.NoError(t, err)
		require.Equal(t, prefixPage{ids: slices.Concat(ids[:2], ids[4:]), total: 4}, page, "a first page of %s", verb)
	}
}
