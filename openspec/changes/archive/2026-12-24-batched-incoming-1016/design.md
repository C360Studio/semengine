# Design: batched-incoming-1016

Read at `f14811fd`. Probe code and output: PR #1100, comment "Probe 2". It replaces the design at `a9599184`.

## Context

| Fact | Where |
| --- | --- |
| The impact walk reads incoming edges once per entity, at most 200 affected | `pkg/fusion/engine_facets.go:38`, `:72` |
| Each read is one listing of `INCOMING_INDEX` under the entity's prefix | `processor/graph-index/query.go:122` |
| A listing walks the stream from its first message, so it slows as the bucket grows | PR #1100, "Probe" |
| It also walks the markers that deleted rows leave, which nothing removes | #1110 |
| The bucket has one replica, and its row's key holds all that `incoming` answers | `graph/kvcatalog/kvcatalog.go:159` |

The NATS server can also answer "the last message of every subject under this prefix" from its subject index, in one
request: a *batched direct get* (`multi_last` on `$JS.API.DIRECT.GET.<stream>`). nats.go 1.56.0 has no call for it.

Measured on nats-server 2.15.3 and nats.go 1.56.0, file storage, a host busy with other work (compare within a row):

| 290,000 live rows | Today | Batched direct get |
| --- | --- | --- |
| One entity, no deleted rows | 36 ms | 0.2 ms |
| One entity, 288,000 deleted rows between the live ones | 69 ms | 0.3 ms |
| One entity, 576,000 deleted rows | 109 ms | 0.3 ms |
| One entity with 2,000 rows, refused and then listed | not measured apart | 60 ms |
| Impact question over 200 nodes, through fusionnats and graph-query | 5.6 s, 6.3 s | 0.73 s, 0.69 s |
| The same with 288,000 deleted rows | 3.2 s | 0.43 s |

The last two rows ran the whole composed stack against NATS in Docker, today's code and a prototype of this design.

What it returns, also run:

- **Exactly the live rows.** 4,320 reads during 12,000 random puts, deletes, purges and re-puts all equalled a model;
  67,645 markers were left out by their `KV-Operation` header.
- **At most 1,024 rows, markers counted.** 1,024 are answered; 1,025, or 25 live and 1,000 deleted, get
  `413 Too Many Results`.
- **A row that is being rewritten.** Missed 0 times in 4,000 reads; the listing missed it 333 times in 4,000 (#821).

## Goals / Non-Goals

One small read for the entities it fits, today's listing for the rest, the same answer from both. Not a general reader.

## Decisions

### D1. `incoming` reads through a batched direct get (recommended)

```go
func (m *Client) KeysByPrefixDirect(ctx context.Context, bucket, prefix string) ([]string, error)
```

- **A (recommended).** `handleQueryIncoming` calls it in place of `KeysByPrefix`, one line; the fallback of D3 is inside
  it. The sort, the malformed-row rule and the reply stay. It takes a bucket name, not a store: a `KVStore` may wrap a
  bucket opened on another client (`natsclient/kv.go:55`). The client's one JetStream handle gives the direct request
  its connection and, only on a decline, opens the bucket to list, so both read one bucket. One 5 s limit covers both reads.
- **B.** One listing per level, changing `fusion.RetrievalClient.Neighbors` to take a list. It still slows as the store
  grows, helps only the impact walk, and SemSource must change four places before it builds. If a list is wanted later,
  an optional interface can add it without a break, and a wrapper that hides it stays correct.

### D2. Our own request code, not orbit.go (A, decided by the owner, 2026-12-24)

`jetstreamext.GetLastMsgsFor` v0.4.0 (2026-11-17, Apache-2.0, before 1.0, so its API may change) builds with our pins
and Go version. It adds two modules, itself and `natsext` v0.1.3, and moves no other. Both readers given the same replies:

| Reply | Own code | orbit.go |
| --- | --- | --- |
| Cut off after 1 of 2 rows, or never sent, until the deadline | error | success, 1 row or none |
| The account forbids the request | error | success, no rows |
| The end marker says a row was not sent, or a row was lost | error | success, short |
| `404 Message Not Found`: a row could not be loaded | refused | success, no rows |
| `413 Too Many Results` | refused | "not supported by server" |

- **A (decided).** About 65 lines. To be right it must: end only at the server's end marker; check that every row
  names the row sent before it and that none is left unsent; tell `404 No Results` (empty) from `404 Message Not Found`;
  leave out markers. That is the awkward part, and it is all in one function. It is replaced when nats.go gains the call.
- **B.** orbit.go with our checks around it: the deadline, the row before, the rows left. It cannot tell the two 404s
  apart, so a row that fails to load still reads as "nothing points here".

### D3. A decline falls back, silence fails (recommended)

| The server | Then | Seen |
| --- | --- | --- |
| Declines: `413`, any other error status, or no responder | today's listing, logged at debug and counted by reason | 413; 408 on nats-server 2.10.29; no responder with direct get off |
| Answers part of the rows, or nothing before the deadline | error, no keys | a forbidden subject; a dropped connection |

- **A (recommended).** One rule for every decline, since the listing is right in each case or fails with its own error.
  nats-server 2.11.17, 2.14.10 and 2.15.3 answered the request.
- **B.** Fall back on `413` alone. Servers before 2.11 would then answer no `incoming` query.

A forbidden subject is not a decline: the server tells the client only through an asynchronous error, which `natsclient`
logs with the subject and counts, and no time is left to list. An account that lists its permitted subjects must add
`$JS.API.DIRECT.GET.KV_INCOMING_INDEX`. SemSource, SemConnect and SemTeams ship NATS files that restrict no user, and
SemBoids and SemMachina ship none (read on GitHub, 2026-12-24).

## Who else could use it

Gain with no work: path search, the relations and graph facets, SemSource's `listDependents`, SemMachina's `incoming`.
Not moved here:

- `alias` (`processor/graph-index/query.go:208`): a handful of rows per alias, the best next fit.
- `byName` (`:586`): fits when a name prefix has few holders; it also reads each row's value.
- `listOwnedRows` (`owner_reconcile.go:392`): one entity's rows by source, when it has no record.
- Not a fit: the predicate verbs (usually over 1,024 rows); `graph.query.prefix` (each reply would carry the entity).

## Risks / Trade-offs

- The 1,024 limit is a constant in nats-server, not a promise. Lower means more listings, not wrong answers.
- Reads hold off writes to the bucket for their length: put p50 0.13 ms alone, 0.40 ms beside four readers that never
  pause.
- An entity over the limit costs what it costs today plus the refusal, and its deleted rows count toward it (#1110).
- SemSource's own times are not re-measured. An expected 7 s to about 1 s is an inference from the table.

## Migration Plan

One PR. #1104 and #1102 also change `natsclient` and the `transport-client` spec, in other files or requirements, and
the graph-index README changes in #1105; whichever lands second merges `main`. #899 (beta.5) changes the same walk and
is not affected.

## Open Questions

None beyond the decisions in `proposal.md`.
