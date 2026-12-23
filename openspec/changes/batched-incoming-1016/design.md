# Design: batched-incoming-1016

Read at `c9e50318`. Probe code and output: PR #1100, comment "Probe".

## Context

| Fact | Where |
| --- | --- |
| The impact walk calls `Neighbors` once per frontier entity, at most 200 affected | `pkg/fusion/engine_facets.go:38`, `:72` |
| Each call is one `relationships` request, then one `incoming` request, then one listing | `pkg/fusion/fusionnats/client.go:371`; `processor/graph-query/query.go:341`; `processor/graph-index/query.go:122` |
| A listing is one filtered watcher read to its complete marker; cut short, it is an error | `natsclient/kv.go:655`; `transport-client` spec |
| `Neighbors` is the only `RetrievalClient` method that returns edges | `pkg/fusion/retrieval.go:15` |
| SemSource wraps it to filter `Neighbors` twice: `linkVisibilityClient`, `signatureClient` | semsource `a10ac269` `processor/code-context/doclinks.go:45`, `signature_filter.go:53` |

Why a read costs more as the index grows: a KV bucket with history 1 starts a listing at the stream's first message
and walks its blocks for matches (nats-server v2.15.3, `server/consumer.go` `selectStartingSeqNo`, the `mmp == 1`
branch). One listing with many filters makes that walk once.

Measured on nats-server 2.15.3 and nats.go 1.56.0, file storage, rows interleaved across targets (p50):

| Rows | IDs | One listing per ID | One listing | Stream info per ID |
| --- | --- | --- | --- | --- |
| 30,000 | 200 | 628 ms | 18 ms | 49 ms |
| 288,000 | 64 | 1.55 s | 111 ms | 21 ms |
| 288,000 | 200 | 5.00 s | 219 ms | 52 ms |
| 900,000 | 64 | 4.76 s | 937 ms | 18 ms |
| 900,000 | 200 | 15.9 s | 1.96 s | 50 ms |

Filters one listing accepts, at the longest entity ID (256 bytes): 3,700 worked and 3,800 failed with `maximum payload
exceeded`, at the server's default 1 MiB. The bound is the size of the create request, not a count. Creating the
consumer slows faster than the count: 37 ms at 256, 111 ms at 512, 375 ms at 1,000, 4.8 s at 3,700. A repeated filter
is refused (`consumer subject filters cannot overlap`). Every listing returned exactly the expected keys.

## Goals / Non-Goals

One listing per level; today's impact answer on the same graph; no consumer's filter silently skipped.

## Decisions

### D1. One listing per level (recommended)

- **A (recommended).** One listing with a filter per entity. Exact by the server's own answer; no stored data changes.
  Time still grows with the store, 2 s for 200 entities at 900,000 rows against the handler's 5 s limit.
- **B.** Read the matching subjects from stream info, which the server answers from memory: flat at about 0.25 ms per
  entity, so no batch and no break is needed. But it lists deleted rows: after one KV delete, stream info returned 5
  rows and the listing 4. Rows would have to be removed with a stream purge (it left no trace, p50 176 us against 160
  us for a delete), and existing stores swept at start. A purge goes to the JetStream API rather than the row's
  subject, so one that timed out needs a fence against removing a later write of the same row. A leftover marker is a
  wrong answer, not a slow one. It can replace the listing inside graph-index later, with no consumer change.

The bound is 256 entities per request (`graph.MaxIncomingEntities`): above the walk's 200, so a level is one listing,
and far below the limit measured above.

### D2. `Neighbors` takes the list (recommended)

```go
Neighbors(ctx context.Context, ids []string, predicates []string, dir Direction) (Neighbors, error)
type Neighbors struct { Edges map[string][]Edge; DamagedEntities int } // Edges by requested ID
```

- **A (recommended).** Change the one method. There is one place edges are read, so a filter on it covers every read.
- **B.** Add a batch method. Go promotes it through an embedded interface, so a wrapper compiles and does not filter.
- **C.** An optional second interface the engine looks for. A wrapper hides it, so SemSource stays correct and slow,
  and each of its nested wrappers must forward it before anything gets faster. Nothing says so.

Tried on copies of SemSource `a10ac269` with SemEngine at its pin, alpha.18: with B, `go build ./...` exits 0 and both
filters are skipped (only its in-memory test graph fails, in `go vet`). With A the build fails at both wrappers, at
`dependents.go` and at the test graph.

### D3. The existing verbs take `entity_ids` (recommended)

- **A (recommended).** `relationships` (incoming only) and `incoming` take `entity_id` or `entity_ids`, exactly one.
  `graph.IncomingEntry` gains `to_entity_id`; a `relationships` row already has it. An older responder refuses the
  unknown key, so a version mismatch is an error, not a wrong answer.
- **B.** Two new verbs. Two more subjects to declare, serve and permit, for the same rows.
- `entity_ids` with `outgoing` is refused: nothing needs it, and an outgoing read is one key read. For several IDs
  `fusionnats` sends one outgoing request each, and any failure fails the call.

### D4. A failed level is read again in halves (recommended)

- **A (recommended).** On any error but an ended context or `index_not_ready`, the engine reads each half, down to one
  entity, whose failure is skipped and counted as today. So a reply over the payload limit, or a level too slow for
  the limit in D1, loses no more than today. Up to twice today's requests when every read fails.
- **B.** Skip the level. Simpler, but one entity with thousands of callers would drop up to 199 others that answer
  today.

`index_not_ready` refuses every entity alike, so the level is skipped once.

## What SemSource changes

It finds out from its compiler, `pkg/fusion/MIGRATION.md` and the upgrade notes. In its own repository:

1. `signatureClient.Neighbors`: take `ids`; for each ID's edges, apply the same rule with that ID as the source.
2. `linkVisibilityClient.Neighbors`: judge the ends of every ID's links. `judgeEnds` treats only its first ID as a
   seed whose absence is "unjudged"; with a list, every requested ID is one.
3. `listDependents`: pass a one-ID list and read `Edges[handle]`, or pass every seed at once and gain the speed there.
4. `fusiontest.MemGraph` and the test doubles that implement or override `Neighbors`.

A wrapper that does not override `Neighbors` needs no change. SemTeams only names `relationships` in text; SemMachina
sends `incoming` one `entity_id`, which still works.

## Who else could use it

Not changed here: path search (`processor/graph-query/pathsearch.go:102`); the graph and relations facets
(`pkg/fusion/engine_graph.go:198`, `engine_lens.go:466`).

## Risks / Trade-offs

- The probe ran on one quiet host; SemSource's own times are not re-measured.
- A level is read whole before the node cap applies, so a capped walk may read edges it does not use. Past some store
  size, not measured, a wide level exceeds 5 s and falls to D4.

## Migration Plan

One PR. No open PR changes these files yet; #1101 and #1102 are `natsclient` issues, so whichever lands second merges
`main`. #899 (beta.5) changes the same walk and follows this.

## Open Questions

None beyond the decisions in `proposal.md`.
