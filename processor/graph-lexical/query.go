package graphlexical

import (
	"context"
	"fmt"
	"strings"

	"github.com/c360studio/semengine/graph"
	"github.com/c360studio/semengine/graph/lexical"
	semtypes "github.com/c360studio/semengine/pkg/types"
)

// queryHandlers maps each verb graph-lexical answers, by its name in graph.QueryVerbs, to its
// handler.
func (c *Component) queryHandlers() map[string]func(context.Context, []byte) ([]byte, error) {
	return map[string]func(context.Context, []byte) ([]byte, error){
		"search": c.handleSearch,
	}
}

// handleSearch answers the entities whose words best match a query. The request is checked
// first: it decodes strictly, the limit is in range, each scope prefix is well formed and the
// query parses. Then the follower's position (follower.QueryPosition: readiness, then min_revision
// against the floor), read before the search: every revision at or below it is in the index the
// search reads, so the reply's indexed_revision is a lower bound on what it reflects.
func (c *Component) handleSearch(ctx context.Context, data []byte) ([]byte, error) {
	var req graph.LexicalSearchRequest
	if err := graph.DecodeQueryRequest(data, &req); err != nil {
		return nil, err
	}
	limit, err := searchLimit(req.Limit)
	if err != nil {
		return nil, err
	}
	// "" is an explicit match-all (graph.MatchesAnyIDPrefix); any other element is a prefix.
	for i, prefix := range req.Scope {
		if prefix == "" {
			continue
		}
		if err := semtypes.ValidateEntityIDPrefix(prefix); err != nil {
			return nil, graph.InvalidQueryRequest(fmt.Errorf("scope[%d]: %w", i, err))
		}
	}
	query, err := lexical.ParseQuery(req.Query)
	if err != nil {
		return nil, graph.InvalidQueryRequest(err)
	}

	var inScope func(id string) bool
	if len(req.Scope) > 0 {
		inScope = func(id string) bool { return graph.MatchesAnyIDPrefix(id, req.Scope) }
	}
	// The position is read before the search; its damaged count, and the reply's, keep only entities in scope.
	at, err := c.follower.Load().QueryPosition(ctx, req.MinRevision, inScope)
	if err != nil {
		return nil, err
	}
	result, err := c.apply.index.Search(query, lexical.Options{Scope: req.Scope, Limit: limit})
	if err != nil {
		return nil, graph.InternalQueryError(err)
	}
	hits := make([]graph.LexicalHit, 0, len(result.Hits))
	for _, hit := range result.Hits {
		hits = append(hits, graph.LexicalHit{EntityID: hit.EntityID, Score: hit.Score})
	}
	var excluded []string
	for _, words := range query.Excluded() {
		excluded = append(excluded, strings.Join(words, " "))
	}
	return at.Reply(graph.LexicalSearchData{
		Results:          hits,
		Matched:          result.Matched,
		Excluded:         excluded,
		BodiesNotIndexed: c.apply.notIndexed(),
	})
}

// searchLimit returns the limit to use: 0 means graph.DefaultSimilarityLimit, 1 to
// graph.MaxSimilarityLimit is used as given, and any other value is refused.
func searchLimit(limit int) (int, error) {
	switch {
	case limit == 0:
		return graph.DefaultSimilarityLimit, nil
	case limit < 0 || limit > graph.MaxSimilarityLimit:
		return 0, graph.InvalidQueryRequest(fmt.Errorf("limit %d is outside 0 to %d", limit, graph.MaxSimilarityLimit))
	}
	return limit, nil
}
