package graph

// MaxPrefixQueryLimit is the maximum number of entities returned per page. A
// limit of zero or less, or over 1000, means 1000. The active NATS max_payload
// ceiling is the binding byte constraint: graph-ingest fits the complete encoded
// response, including continuation, against the observed connection limit.
const MaxPrefixQueryLimit = 1000

// PrefixQueryRequest is the typed request envelope for graph.query.prefix and
// graph.query.prefixIDs, and for the graph.ingest.query verbs of the same names.
//
// Cursor contract (OPAQUE):
//   - First page: leave Cursor empty.
//   - Subsequent pages: pass back the NextCursor value VERBATIM from the
//     previous reply of the same verb (a PrefixQueryResponse for prefix, a
//     PrefixIDsResponse for prefixIDs); a cursor is promised only on the verb
//     that gave it. Consumers MUST NOT parse, construct, or modify cursor
//     values — the encoding may change between server versions.
//   - Empty NextCursor in the response means the result set is exhausted.
//
// Limit semantics:
//   - <=0, or above MaxPrefixQueryLimit, means MaxPrefixQueryLimit.
//   - Even within the limit, the server may return fewer entities (or IDs) when the
//     complete encoded response reaches the active NATS max_payload ceiling.
//     In that case NextCursor is set so the caller can fetch the remainder.
//
// V1 pagination caveat (keyset semantics):
//   - The server sorts matching keys lexicographically and uses the last
//     returned key as the page boundary. Entities whose IDs sort before the
//     cursor position and that are inserted between page fetches will not
//     appear on later pages — standard keyset behaviour. One that sorts after it
//     can be missing too, until the next first page.
//
// Backend note (informational, subject to change):
//   - NATS KV has no ranged scan, so a first page lists ALL keys matching the
//     prefix. The server keeps that listing for up to a minute, and cuts the
//     later pages from it. Once it is no longer kept, because it grew too old,
//     did not fit the memory set aside for listings, or the server restarted, a
//     later page lists the keys again and goes on from the same cursor.
//   - A first page always lists the keys, so it shows what was written before it.
//     To see what is new, ask for a first page; do not send the last cursor again.
type PrefixQueryRequest struct {
	// Prefix is a dot-delimited entity-ID prefix (e.g. "acme.ops.robotics").
	// Empty string matches all entities when Pattern is also empty. Do NOT
	// include a trailing dot — the server appends it automatically when
	// filtering. Mutually exclusive with Pattern.
	Prefix string `json:"prefix"`

	// Pattern is an optional exact six-position entity-ID pattern in ADR-102
	// canonical order where any position may be "*". Mutually exclusive with
	// Prefix. Example: "acme.ops.*.intel.platform.*".
	Pattern string `json:"pattern,omitempty"`

	// Limit is the maximum number of entities to return on this page.
	// <=0, or above MaxPrefixQueryLimit, means MaxPrefixQueryLimit.
	Limit int `json:"limit,omitempty"`

	// Cursor is the opaque page-continuation token from a previous response.
	// Leave empty to request the first page.
	Cursor string `json:"cursor,omitempty"`
}

// PrefixQueryResponse is the typed response envelope for graph.query.prefix.
//
// Entities contains the full EntityState values for this page, triples
// included. SemOps depends on full values being present so that downstream
// consumers do not need additional N+1 fetches.
//
// Total is the number of distinct keys in the request's key listing, before the
// cursor and before any limit, so a later or byte-trimmed page names the same
// group size as the first. A key the listing repeats is counted and served once.
// It is true as listed, not a snapshot. Following the cursor from the first page to
// the last serves each entity that exists all that time on exactly one page. An
// entity created or deleted in between can be on one page or on none, and Total can
// differ from page to page. Each entity on a page is as stored when that page was
// read. A page whose entities were all deleted since is empty and still has a
// NextCursor when more keys follow, so only an empty NextCursor means the end.
//
// NextCursor is the opaque token to pass as PrefixQueryRequest.Cursor on the
// next call. An empty NextCursor means the result set is exhausted, and the
// field is omitted from the JSON output.
type PrefixQueryResponse struct {
	// Entities is the full EntityState slice for this page.
	Entities []EntityState `json:"entities"`

	// Total is the length of the key listing; always present, 0 for an empty group.
	Total int `json:"total"`

	// NextCursor is the opaque continuation token; empty = exhausted.
	NextCursor string `json:"next_cursor,omitempty"`
}

// PrefixIDsResponse is the reply of the prefixIDs verb: the IDs a PrefixQueryRequest selects,
// paged as the prefix verb pages, with no stored value read. A damaged entity is listed like
// any other, so a caller can find it and read the rest around it.
//
// IDs is the page's keys in lexicographic order, never null: an empty page is []. On a page
// after the first, an ID can name an entity deleted since the first page was asked for. Total is
// counted as PrefixQueryResponse.Total is. NextCursor continues the listing on the next
// prefixIDs request and is omitted when no key follows the page; a cursor is promised only
// on the verb that gave it.
type PrefixIDsResponse struct {
	IDs        []string `json:"ids"`
	Total      int      `json:"total"`
	NextCursor string   `json:"next_cursor,omitempty"`
}
