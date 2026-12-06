# Proposal: add-applied-sequence-read

Approved-by: Coby Leuschke (2026-12-03) sha256:fca6c73c5f16

Track: `design`. Changes `graph-transport-boundary`. Closes #863. Milestone `v0.1.0-alpha.11`.

## Why

SemBoids deletes a culled boid with the revision-fenced delete. A snapshot of the boid published before the cull and
still queued can be applied after the delete and recreate it. SemBoids' fence (its `add-cull-fence` change, D2)
publishes one fence input for the boid, keeps that input's stream sequence, and deletes only once graph-ingest has
applied that input, or a newer one of the same entity, in the stream's current generation. graph-ingest already
keeps that fact: its applied-sequence record per entity and stream. No supported read of it exists. Its stored
layout already changed once, and a consumer cannot learn the stream generation its publish landed in, because the
publish acknowledgement carries only the stream name and sequence. SemBoids' hold 1 stays open until this read ships.

## What changes

graph-ingest answers one more request verb, `appliedSequence`, declared in the verb table beside `entity`, `batch`,
`prefix` and `prefixIDs`. The request names an entity, a stream and a stream sequence, all three from the caller's own
publish. The reply is one boolean, `reached`. It is true only when the entity's stored record is in the generation
the server reports for that stream at the time of the request and holds that sequence or a later one. Every other
case answers false, a missing record included, so the answer never licenses a delete by saying "nothing recorded".
The answer speaks only for that entity's inputs on that stream. Malformed requests, a stream graph-ingest does not
consume, an unreadable record and failed reads are refused with the existing codes. Nothing new is stored.
graph-query does not forward the verb.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A consumer asks graph-ingest over its usual request channel, the same way it reads an entity, instead of reading
  graph-ingest's private storage or calling a new Go helper (D1).
- The answer is a yes or no to "has my input, or a newer one of this entity, been applied in the current
  generation?", not the raw stored numbers. A missing record always answers no. Any later work that removes old
  records may only ever turn a yes into a no (D2).
- To decide "current generation", graph-ingest asks the server for the stream's creation time on every request. A
  stream that was deleted and created again answers no until graph-ingest restarts and applies new input from it.
  This costs one extra server call per request (D3).
- Only graph-ingest answers it. The query front door does not forward it, because its only caller runs beside
  graph-ingest (D4).

## Impact

`graph` (one verb row, two small types), `processor/graph-ingest` (one handler, tests), graph-ingest's README,
`graph/README.md` and the `query-pattern` skill. About 90 production lines and 300 test lines. No stored format
change, no `go.mod` change. SemBoids #37 calls the verb.

Not in scope: the producer-wide applied-through signal (#823), the completion barrier (#18), reclaiming records after
a delete (#835), a batch form, and forwarding through graph-query. Merge order: independent of #865 and the
Dependabot PRs. If #761 (nats.go 1.56.0) lands first, merge `origin/main` and re-run this change's integration tests.
