# Design: follower-query-reply

Issue #891; owner placement 2026-12-07 (milestone `v0.1.0-alpha.14`, fourth of six), with a Fable read of this design
before implementation (#891 comment 7482392508). Base `16a633e1`.

## Context

- **graph-index.** `processor/graph-index/query.go:50-56` (`position`: follower, revision, first count), `:58-74`
  (`queryRevision`: `QueryReady`, `Indexed`, `min_revision` refusal transient `revision_not_reached` with
  `indexed_revision` detail, `DamagedCount(nil)`), `:76-89` (`reply`: `graph.NewQueryResponse(ResponderGraphIndex,
  revision, data)`, `max(first, DamagedCount(nil))`; the order rule is stated only in these two doc comments). Eight
  handlers call `queryRevision` after their request checks and before their first bucket read (`:130,168,254,295,
  422,463,499,633`); `handleQueryOutgoing` reads `at.follower.DamagedRefusal` (`:137,149`), so the refusal comes from
  the same follower the position read, though `c.follower` is an atomic pointer `Start` replaces.
- **graph-lexical.** `processor/graph-lexical/query.go:51-60` repeats `QueryReady`, `Indexed` and the refusal inline;
  `:62-69` builds a scope filter and takes the first count after them, before `Search`; `:82-91` builds the envelope
  (`ResponderGraphLexical`) and takes `max(first, DamagedCount(inScope))`. Same order as graph-index.
- **graph-embedding.** `processor/graph-embedding/query.go:135-137` (`damagedSince`), `:139-155` (`queryReady`:
  `QueryReady` plus a lost vector-cache check), `:207-216` (`reply` at revision 0, which claims nothing; `min_revision`
  above 0 is refused as invalid, `:194-198`). It differs for real.
- **Refusals.** `invalidRequest` / `internalError` are the same two functions at graph-index `query.go:91-97`,
  graph-lexical `:107-113`, graph-embedding `:219-225` and graph-query
  `processor/graph-query/query.go:431-437`; graph-ingest writes them inline
  (`processor/graph-ingest/query.go:77-78,101-102`).
  `graph/query_request.go:28-30` has the first, unexported, for `DecodeQueryRequest`. graph-index's
  `invalidPredicateQuery` (`query.go:607-610`) says "invalid predicate query" and stays. ADR-109 Decision 4 orders
  `index_not_ready` before `revision_not_reached` (`openspec/specs/graph-index/spec.md:262-272`).
- **Follower.** `QueryReady` (`graph/follower/follower.go:481`), `Indexed` (`:434`), `DamagedCount(keep)` and
  `DamagedRefusal` (`graph/follower/damaged.go:44-56`). Unit tests build a follower without NATS (`damagedFollower`,
  `builtFollower`, `progressFollower` in `damaged_test.go`, `follower_test.go`). `graph/follower` already imports
  `graph` and `pkg/errs`. `graph.NewQueryResponse` refuses only an empty producer (`graph/query_response.go:48-58`).
  Both adopters return `json.Marshal`'s error unclassified (graph-index `query.go:88`, graph-lexical `:92`).
  `Config.Key` is "the producer's GRAPH_STATUS key" (`graph/follower/follower.go:83-85`), refused empty by `Open`
  (`:174-175`); each adopter passes a `readiness` constant equal to its responder name
  (`graph/readiness/watcher.go:47-59`, `graph/query_verbs.go:27,34`; graph-index `component.go:27`, graph-lexical `:24`,
  graph-embedding `:28`).
- **The ports this is for.** `graph.SpatialBoundsRequest` and `graph.TemporalRangeRequest` carry `min_revision`
  (`graph/query_search_types.go:100-120`), and both verbs answer in the envelope (`graph/query_verbs.go:106-109`), so
  `QueryPosition` and `Reply` fit #869 and #870 as they fit graph-index.
- **Existing proofs that must pass unchanged.** graph-index `TestMinRevisionBoundary`,
  `TestQueryDuringStartupReplayIsIndexNotReady`, `TestQueryResponseCarriesIndexedRevisionAndProducer`
  (`query_integration_test.go:182,348,389`), `TestDamagedEntityLeftOutAndNamed` (`damaged_integration_test.go:142`);
  graph-lexical `TestSearchMinRevisionBoundary` (`query_integration_test.go:170`), `TestSearchPastDamagedEntity`
  (`damaged_integration_test.go:57`).
- **Fable read** (owner's PM session, PR #898 comment 7483097625, at `07e2246e`): sound; producer and `DamagedRefusal`
  settled in D1, marshal failure and zero position in Risks, fit in Context, both open questions agreed.
- **Overlap.** #897 (#890, change `fix-890-follower-serve-open`) changes `ServeQueries` and `Open` in
  `graph/follower`, MODIFIES two `entity-state-follower` requirements (this change only adds), and graph-index's and
  graph-embedding's config; it touches no `query.go` handler body
  named here. #895 and #896 touch none of these files.

## Goals / Non-Goals

Goals: steps 1 to 5 of #891 in one piece, adopted by graph-index and graph-lexical with every reply and refusal
unchanged; the order rule stated once with a failing-able test. Non-goals: graph-embedding's readiness and reply;
request decoding (#887); graph-query and the other components (#888).

## Decisions

**D1. Position and reply.** **(position from the follower, producer from its key, recommended)**
`(*Follower).QueryPosition(ctx, minRevision uint64, keep func(id string) bool) (Position, error)`: `QueryReady`, then
`Indexed`, then the `min_revision` refusal, then the first `DamagedCount(keep)`. `Position.Reply(data any) ([]byte,
error)`: `graph.NewQueryResponse(key, revision, data)` with the follower's `Config.Key` as producer, `DamagedEntities` =
the larger of the first count and `DamagedCount(keep)` now, marshalled. `Position` has that one method. The filter is
given once, so both counts use it (the issue put it on the reply; it must be known at the first count). The producer is
given once, at `Open`: a port that copies graph-index's handlers cannot answer as `graph-index`, and no component wraps
`Reply` again to avoid repeating a constant. The cost is that the status key becomes what the wire's `producer` carries;
the spec change says so and `TestQueryPositionOrder` holds it. graph-index's `outgoing` keeps the follower it called
`QueryPosition` on in a local and asks it `DamagedRefusal`, the method that exists; a second spelling on `Position`
(Fable: drop) would add nothing, since a handler holding `f` cannot re-load it by accident. `data any` marshals as a
typed `T` does. About 40 lines in `graph/follower`, about 60 out of the adopters. **(producer as a parameter,
`Reply(producer, data)`)** keeps the status key and the producer two vocabularies that today agree; every reply site
repeats a constant, and a missed one compiles, boots and answers under another name. **(free generic
`follower.Reply[T](at, data T)`)** the same, with `data` typed; a method cannot take a type parameter and the JSON is
the same, so the only gain is static typing of a value marshalled at once. **(one wrapping call taking the read as a
closure)** the order cannot be got wrong, but each of graph-index's eight handlers becomes a closure, and refusals
mid-read (`alias_ambiguous`, `resource_exhausted`, a damaged refusal) pass through `(any, error)`. **(nothing)** #869
and #870 write the whole order from a comment. What D1 enforces: one filter for both counts, the revision fixed when the
position is taken, readiness before the `min_revision` check, and one producer. What it cannot: that the handler asks
before its first read. The doc comment states it, and review checks where the call sits; no ordinary test catches a late
call, since the floor rarely moves during one read. Seam: open the follower with `Config.Key` equal to the responder
name (#869's and #870's status keys are their responder names); after the request checks and before the first read, `at,
err := c.follower.Load().QueryPosition(ctx, req.MinRevision, keep)`; answer `at.Reply(data)`. Doing nothing: a new
responder that reads the revision after its read claims more than it read, and one that counts damage once misses an
entity damaged or repaired during the read; neither shows in an ordinary test.

**D2. Refusals.** **(in `graph`, recommended)** `graph.InvalidQueryRequest(err)` (class invalid, `invalid_request`,
"invalid request: ...") and `graph.InternalQueryError(err)` (class transient, `internal`, "internal error: ..."), in
`graph/query_request.go`; `DecodeQueryRequest` uses the first. The codes live in `graph`, and graph-query and
graph-ingest, which follow no follower, can use them. **(in `graph/follower`)** only followers could use them.
**(nothing)** four copies, five and six with #869 and #870. Seam: call them where the local pair was.

**D3. Adopters.** **(the issue's three, recommended)** graph-index and graph-lexical take D1 and D2; graph-embedding
takes D2 only. Its reply claims revision 0 and refuses any `min_revision`, so `QueryPosition`, which claims the
indexed revision, does not fit. graph-query's identical pair is added to #888's list by comment. **(also graph-query
now)** two functions, one file, no behaviour change, but outside the issue. **(also a no-revision option for
graph-embedding)** a flag on the shared piece for one caller.

## Risks / Trade-offs

- graph-index's `outgoing` loads `c.follower` once into a local, calls `QueryPosition` and `DamagedRefusal` on it, so
  the refusal comes from the follower the position read, as today. A handler that loads `c.follower` again after
  `Start` replaced it would read another follower; the doc comment says to keep the one it loaded.
- `Position` holds a follower pointer; a handler that keeps a position past its reply reads stale counts. It is a
  value meant to live for one request, said in its doc comment.
- A zero `Position` (not from `QueryPosition`) has no follower: `Reply` refuses it with `graph.InternalQueryError`
  rather than dereference nil. No adopter can make one; the check fails closed for a port that does.
- A marshal failure is returned bare, unclassified, as both adopters return it today (unchanged); no reply type the
  adopters use can fail to marshal. Classifying it would be a caller-visible change this one does not make.

## Migration Plan

None. No stored state, wire shape or configuration changes.

## Open Questions

1. Name: `QueryPosition` / `Position`, or `QueryAt` / `At`? Recommended: `QueryPosition` / `Position`, the word
   graph-index's comments already use. Fable agrees.
2. Should `Position` expose its revision (`Revision() uint64`)? Recommended: no; no adopter reads it outside the reply.
   Fable agrees.
