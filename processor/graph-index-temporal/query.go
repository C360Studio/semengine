package graphindextemporal

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/c360studio/semengine/graph"
)

const (
	// defaultLimit is what a request's limit of 0 means.
	defaultLimit = 100
	// maxLimit is the largest limit a request may send; a larger or negative one is refused,
	// never clamped.
	//
	// shortcut: a reply holds at most maxLimit entities and offers no cursor, so a caller cannot
	// page past it, and more than maxLimit entities at one time can never all be returned. Add a
	// cursor on time and entity ID, which the reply's order supports, for the first caller that
	// pages.
	maxLimit = 1000
	// queryBound is how long one handler may run, counted from when it is called, before it
	// refuses: a handler never answers with results once its bound has passed.
	//
	// shortcut: a query holds deliveries back for up to this long. Lower it, or scan without
	// holding deliveries back, when a measured delivery wait during back-to-back full-range queries
	// delays readiness.
	queryBound = 5 * time.Second
)

// queryHandlers maps each verb graph-index-temporal answers, by its name in graph.QueryVerbs, to
// its handler.
func (c *Component) queryHandlers() map[string]func(context.Context, []byte) ([]byte, error) {
	return map[string]func(context.Context, []byte) ([]byte, error){
		"range": c.handleRange,
	}
}

// rangeQuery is a checked request: which timed entities it matches, at most how many, and the
// revision the caller needs reflected.
type rangeQuery struct {
	match       func(time.Time) bool
	limit       int
	minRevision uint64
}

// handleRange answers the timed entities whose time lies in a range. The request is checked first
// (parseRange). Then the follower's position (follower.QueryPosition: readiness, then
// min_revision against the floor), read before the index: every revision at or below it is in the
// index the search reads, so the reply's indexed_revision is a lower bound on what it reflects.
func (c *Component) handleRange(ctx context.Context, data []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, queryBound)
	defer cancel()
	q, err := parseRange(data)
	if err != nil {
		return nil, err
	}
	return c.answer(ctx, q)
}

// parseRange checks a range request: it decodes strictly, both times are present and not the zero
// time, the start is not after the end and the limit is in range. A time that is absent or null
// decodes to the zero time, so the zero time is refused as absent. No range is too wide: a query's
// cost follows the entities the index holds, not the range.
func parseRange(data []byte) (rangeQuery, error) {
	var req graph.TemporalRangeRequest
	if err := graph.DecodeQueryRequest(data, &req); err != nil {
		return rangeQuery{}, err
	}
	if req.StartTime.IsZero() {
		return rangeQuery{}, graph.InvalidQueryRequest(errors.New("start_time is required"))
	}
	if req.EndTime.IsZero() {
		return rangeQuery{}, graph.InvalidQueryRequest(errors.New("end_time is required"))
	}
	if req.StartTime.After(req.EndTime) {
		return rangeQuery{}, graph.InvalidQueryRequest(fmt.Errorf("start_time %s is after end_time %s",
			req.StartTime.Format(time.RFC3339Nano), req.EndTime.Format(time.RFC3339Nano)))
	}
	limit, err := queryLimit(req.Limit)
	if err != nil {
		return rangeQuery{}, err
	}
	return rangeQuery{match: rangeMatch(req.StartTime, req.EndTime), limit: limit, minRevision: req.MinRevision}, nil
}

// rangeMatch is the range rule: a time matches when start <= t <= end, both ends included, to the
// nanosecond, whatever zone either is written in.
func rangeMatch(start, end time.Time) func(time.Time) bool {
	return func(t time.Time) bool { return !t.Before(start) && !t.After(end) }
}

// answer takes the follower's position, then searches the index, then builds the reply at the
// position. ctx carries the handler's queryBound. A query whose ctx ends before answer returns is
// refused transient internal, with no results: the search stops early when it sees ctx has ended,
// and the check after the reply is built, the last step, refuses whatever ended ctx later. Taking
// the index's read lock, the sort and building the reply do not watch ctx, so a refused query can
// run past its bound by those and one stride of the scan.
func (c *Component) answer(ctx context.Context, q rangeQuery) ([]byte, error) {
	at, err := c.follower.Load().QueryPosition(ctx, q.minRevision, nil)
	if err != nil {
		return nil, err
	}
	result, err := c.idx.search(ctx, q.match, q.limit)
	if err != nil {
		return nil, outOfBound(err)
	}
	reply, err := at.Reply(graph.TemporalData{
		Results:       result.hits,
		Truncated:     result.truncated,
		UnusableTimes: result.unusable,
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, outOfBound(err)
	}
	return reply, nil
}

// outOfBound is the refusal of a query whose context ended, by its bound or its caller.
func outOfBound(err error) error {
	return graph.InternalQueryError(fmt.Errorf("the query did not finish within its %s bound: %w", queryBound, err))
}

// queryLimit returns the limit to use: 0 means defaultLimit, 1 to maxLimit is used as given, and
// any other value is refused.
func queryLimit(limit int) (int, error) {
	switch {
	case limit == 0:
		return defaultLimit, nil
	case limit < 0 || limit > maxLimit:
		return 0, graph.InvalidQueryRequest(fmt.Errorf("limit %d is outside 0 to %d", limit, maxLimit))
	}
	return limit, nil
}
