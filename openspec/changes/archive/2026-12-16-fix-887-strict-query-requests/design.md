# Design: fix-887-strict-query-requests

Issue #887. Base `1ac93950`.

## Context

**Lenient decodes.** `json.Unmarshal(data, &req)` at `processor/graph-index/query.go:58` (outgoing and incoming), `194`
(alias), `240` (predicate), `405` (predicateStats), `436` (predicateCompound), `574` (byName);
`processor/graph-ingest/query.go:74` (entity), `118` (batch), `290` (prefix and prefixIDs);
`processor/graph-ingest/applied_sequence.go:29`. predicateList (`query.go:355-366`) refuses unknown keys with a decoder
of its own, skips it for an empty body, and ignores data after the object.

**The shared decoder.** `graph.DecodeQueryRequest` (`graph/query_request.go:16`): unknown key, malformed JSON, wrong
type or trailing data is class invalid, `invalid_request`, the class and code these handlers already give malformed
JSON. graph-lexical, graph-embedding, graph-index-spatial and graph-index-temporal use it.

**What graph-query sends.** Its forwards pass bytes unchanged (`processor/graph-query/query.go:149-154`), and the
`graph-query` spec requires that ("Authority and name replies are forwarded unchanged"). `relationships`
(`query.go:294-313`) reads `entity_id` and `direction` and passes the same bytes to `outgoing` or `incoming`, whose
request has no `direction` (`processor/graph-index/query.go:50-53`). `entityByAlias` (`:226-247`) passes its bytes to
`alias`. Every other request is marshalled from a typed struct: `pathsearch.go:104`, `globalsearch.go:151`,
`counts.go:33`, `summary.go:78`, `matches.go:102`, `query.go:283`.

**A promise strict decoding would break.** The `graph-query` spec ("Revision requests answer or refuse, never wrongly
succeed") says every verb accepts `min_revision` and a bare verb ignores it; `MIGRATION.md:219` and `README.md:42-44`
say so too. `entity`, `batch`, `prefix` and `prefixIDs` are forwarded bare, and graph-ingest's request types
(`graph/exact_entity.go:23`, `graph/query_batch_types.go`, `graph/query_prefix_types.go:37`) have no such field, so the
promise holds today only because the key is ignored. No test covers it.

### What callers send

Read at each repository's default branch on 2026-12-15 (`docs/inventory-scope.md`: symbol-level use). Every production
sender builds its request from a struct or literal whose keys the verb defines.

| Repository | Commit | Verbs and keys |
| --- | --- | --- |
| semsource | `db4e0205` | `prefix` `graph.PrefixQueryRequest`; `byName` `name`, `min_revision`; `predicate` `graph.PredicateRequest` |
| semteams | `6d329c7f` | `entity` `id`; `prefix` `graph.PrefixQueryRequest` |
| semboids | `b152b66d` | `appliedSequence` `graph.AppliedSequenceRequest` |
| semmachina | `4812ac1d` | `batch` `ids`; `prefix` `graph.PrefixQueryRequest`; `incoming` `entity_id`; `predicate` `predicate`, `value`, `limit` |
| semsparql | `e7f827c4` | `batch` `ids`; `prefix` `graph.PrefixQueryRequest`; `entity` by `graph.ExactEntityReader` |
| semconnect | `d0d06e00` (still on SemStreams) | `entity` `id`; `batch` `ids`; `predicate` `predicate`, `value`, `limit` |
| semvocab | `3faba58b` | none |

In this repository: `pkg/fusion/fusionnats/client.go:129,240,293,372,438`, `gateway/graph-gateway/resolve.go:110,139,173`
and `graph/exact_entity.go:75` send typed requests with defined keys. None of these senders, here or in a consumer,
sends `min_revision` to `entity`, `batch`, `prefix` or `prefixIDs`.

**Probe.** Two throwaway builds (`go test -overlay`, tree unedited) at `1ac93950`, with integration tests on.

1. Only the decoder swapped: graph-index, graph-ingest and graph-gateway pass; graph-query (five tests), fusionnats (one)
   and the smoke tests (six) fail, each on `unknown field "direction"` from `relationships`.
2. With D2 as well: fusionnats, smoke, composition, rule, lifecycle and scorecard pass. graph-query fails one test,
   `TestRelationshipsEnvelopeKeepsIndexRevision/stubbed_index`, which asserts that an unknown key reaches the index,
   the behaviour D2 changes.

## Goals / Non-Goals

Goals: a misspelled key in any query to graph-index or graph-ingest is refused by name; no documented request stops
working. Non-goals: graph-ingest's other inline refusals (#888); a public request type for the verbs that have none.

## Decisions

**D1. Unknown keys.** **(a, recommended)** Refuse, through the shared decoder, on all thirteen verbs. Cost: a caller
outside the repositories we may read that sends an extra key starts to fail, with the key named. (b) Answer and log the
key: the caller that misspelled it never sees the log. (c) Do nothing: the defect stays. Adopter seam: a caller using
the `graph` request types does nothing.

**D2. `relationships`.** **(a, recommended)** graph-query decodes `entity_id`, `direction` and `min_revision` strictly
and sends `{entity_id, min_revision}`, the request a `pathSearch` hop sends (`pathsearch.go:104-107`). An unknown key
is refused before the index is asked. (b) Let `outgoing` and `incoming` accept and ignore `direction`: two lines, but
a direct caller asking `outgoing` for `"direction":"incoming"` would get the wrong half of the links, the silent
mistake #887 is about. (c) graph-query removes `direction` and passes other keys on: needs a map decode, to keep a
pass-through whose only effect would be a refusal one hop later. Adopter seam: none; documented requests are answered
as before.

**D3. `min_revision` on graph-ingest's four forwarded verbs.** **(a, recommended)** Accept and ignore it, by embedding
`graph.MinRevisionField` beside the request type in graph-ingest's decode; the public request types do not change.
(b) Refuse it: one less rule and no caller found, but it reverses the `graph-query` spec and `MIGRATION.md`, and a
generic caller that sends `min_revision` on every verb would fail on these four. (c) Add the field to the three public
types: an offered Go field that does nothing. `appliedSequence` is not forwarded and refuses it like any other key.

**D4. `predicateList`.** **(a, recommended)** Use the shared decoder for a non-empty body, so data after the object is
refused; an empty body still lists every predicate. (b) Leave its own decoder: the one verb of thirteen that ignores
trailing data.

## Risks / Trade-offs

- **graph-query older than graph-index.** With this change in graph-index and not in graph-query, every
  `relationships` request is refused. A composition that runs both from one module version cannot meet this; one that
  runs them as separate processes upgrades graph-query first. `MIGRATION.md` says so.
- **Case.** `encoding/json` matches keys without regard to case, so `Min_Revision` is still read, as in the other
  responders. Not changed.
- **Generated checks:** not used. The decoder has its own test; what this change adds is which handlers call it, a
  fixed set, so each test walks the `graph.QueryVerbs()` rows and fails on a row with no case.

## Migration Plan

Merge order: independent of #1006 (`natsclient`), which shares no file. No stored state. Rollback is a revert.

## Open Questions

None beyond D1 to D4, each with its recommended option.
