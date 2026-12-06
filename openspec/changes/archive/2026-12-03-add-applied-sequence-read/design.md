# Design: add-applied-sequence-read

Issue #863. Base `c32ffeb7`. Paths are `processor/graph-ingest/` unless named.

## Context

- **The record.** For each entity and stream name (key `entityID/stream`, `keyed_ingest.go:177-179`), sixteen bytes:
  the stream generation, then the sequence of the newest input applied in order (`keyed_ingest.go:51-78`). It is
  written by a plain Put, only on the in-order path, after the entity write and before the Ack (`:367-376`,
  `:529-536`). A late input stamps nothing (`:358-365`), and a late input whose entity is absent never creates it
  (`:323-329`). One lane per entity means one writer per key (`:525-528`). Nothing deletes a record (#835).
- **Generation.** The stream's creation time on the server, in nanoseconds, read in `Start` before the bind
  (`consume.go:80-92`, `:183-200`). Compared for equality, never order (`keyed_ingest.go:96-111`). It stays the same
  across a broker restart on a file stream (`guard_generation_integration_test.go:157`).
- **What a consumer holds.** `PublishToStreamWithAck` returns `*jetstream.PubAck` (`natsclient/stream.go:1048-1066`).
  At nats.go v1.55.0 it carries `Stream`, `Sequence`, `Duplicate`, `Domain` and `Value`, and no generation
  (`jetstream/publish.go:137-151`).
- **Verbs.** graph-ingest serves the verb table's rows whose responder is graph-ingest and fails `Start` on a row with
  no handler (`query.go:28-61`). `prefixIDs` is the newest: a bare typed reply that reads keys only
  (`graph/query_verbs.go:80-81`, `query.go:373-398`). Handlers refuse until `Start` completes
  (`component.go:492-500`). The bucket is opened (`component.go:648-652`) and every input stream is bound and
  recorded by name (`consume.go:163-169`, `readiness.go:27-41`) before the query handlers subscribe
  (`component.go:452-475`).
- **Consumer.** SemBoids `add-cull-fence` D2 (design `:51-67`) releases a delete when graph-ingest reports the boid's
  fence input F, or a newer input, applied in the current generation. Not-found and errors keep it pending. It polls
  every 250 ms per pending boid.
- **Soundness of the release.** One entity's inputs are applied in order on one lane, and the record moves only after
  the entity write commits. So a record at or past F means every earlier input of that entity on that stream was
  applied first, or will reach the lane later and take the late path, which never creates an absent entity (recovery
  spec, "An input older than the newest applied is applied late"). The record is per stream: an input of the entity
  on another stream is judged against that stream's record, so a caller publishing to several streams fences each.

## Goals / Non-Goals

Goals: one supported, generation-safe answer to "is my input applied for this entity", which never licenses a delete
by absence; no new stored state; no new natsclient mechanism. Non-goals: the producer-wide signal (#823), the
barrier (#18), reclamation (#835), a batch form, forwarding through graph-query.

## Decisions

**D1. The surface.** (a) **Recommended: a graph-ingest verb** `appliedSequence` on
`graph.ingest.query.appliedSequence`: a row in `graph.QueryVerbs()`, `graph.AppliedSequenceRequest{EntityID, Stream,
Sequence}` (`entity_id`, `stream`, `sequence`) and a bare `graph.AppliedSequenceResponse{Reached}` (`reached`). Mirrors
`prefixIDs`. Cost: a row, two types, a handler. Forecloses nothing. (b) Export a decoder or reader over the bucket:
the 16-byte layout becomes a cross-repo contract, the caller needs owner-only bucket access (`query-pattern`
step 6), and the generation is still unknown to it. Forecloses changing the layout. (c) (a) plus a typed adapter
in `graph` like `NewExactEntityReader` (`graph/exact_entity.go:27-104`): one more exported type with one caller who
already uses classified requests. Can be added later. Adopter seam: the caller sends a classified request on the row's
subject read from `graph.QueryVerbs()`, never a literal (`TestReservedSubjectsDeclaredOnce`).

**D2. The answer.** (a) **Recommended: a comparison.** `reached` is true only when the record exists, its generation
equals the current one (D3), and its sequence is at or above the request's. Otherwise false, a missing record
included. The nearest existing shape, `min_revision` with its `revision_not_reached` refusal
(`graph/mutation_responses.go:124-131`), is not reused: it compares an `ENTITY_STATES` revision, and this is a stream
sequence only graph-ingest can judge. Cost: the caller sees no numbers. Forecloses nothing: numbers can be added as
fields later. (b) The raw
record, `(found, generation, sequence)`: the caller must know its publish's generation, which `PubAck` lacks, and
must interpret "not found" itself, which is the hazard #863 names. (c) Both: more surface, no caller for the numbers.
Constraint on #835: since absence answers false, removing a record can only turn true into false, which never
licenses a delete. #835 still owns its own risk (a late input applied as first seen once its record is gone).
Adopter seam: false and any refusal both mean wait. Doing nothing therefore never deletes.

**D3. "Current generation".** (a) **Recommended: ask the server on each request** for the stream's creation time, by
the same read `waitForStream` makes (`consume.go:183-200`), and require the record's generation to equal it. True
then means: the entity's inputs on this stream, in its current generation, were applied up to a sequence at or above
the request's. A caller's input from an earlier generation went with that stream (restore excepted, below). After a
recreation the answer stays false until graph-ingest restarts: a running graph-ingest has lost its binding, or, when
the stream came back while it was disconnected, still stamps the old generation. That delays a delete and never
licenses one. Cost: one stream-info request per call. (b)
Compare with the generation graph-ingest bound at `Start`: no extra call, but after the stream is deleted and created
again while graph-ingest runs (a memory stream across a broker restart, #15's case) an old record answers true for a
fence in the new stream. The new stream's earlier inputs are then applied in order after the next restart and
recreate the boid. Forecloses soundness across recreation. (c) The caller reads stream info itself: it predicts a
value graph-ingest owns, which add-cull-fence's Q2 ruling rejects. A restored stream stays a declared limitation
(recovery spec, "A recreated or restored stream can be mistaken for a redelivery") under every option.

**D4. Where it is served.** (a) **Recommended: graph-ingest only**, as `query-pattern` step 4. Its one caller runs
graph-ingest in its own process (add-cull-fence `:95`). (b) Also a forward row on `graph.query.*`: a row,
forward-table tests (`processor/graph-query/query_integration_test.go:37-58`) and docs, with no caller. Can be added
later.

Refusals use existing codes: invalid `invalid_request` (malformed request or ID, zero sequence, a stream graph-ingest
did not bind in this `Start`); transient `internal` (a failed record or stream read, or a record that cannot be
decoded, the detail naming its key). `graph_state_reset_required` is not used: it means unreadable `ENTITY_STATES`
(`graph/state_contract.go:11-14`), and this repair is deleting one key. The handler reads the durable record and
decodes it with `decodeGuardRecord` only; it never calls the lane's judge or refusal helpers, which change lane
state and count refused inputs (`keyed_ingest.go:131-143,512-523`). The request field is `entity_id`, not
`graph.EntityRequest`'s `id`, because the request carries two other fields that need telling apart.

## Risks / Trade-offs

- One stream-info request per call. At SemBoids' 250 ms poll per pending boid this scales with the cull backlog. A
  batch form is the upgrade if it ever shows.
- That the server reports the same creation time on every read of one stream is relied on already (restart recovery)
  and is proven at the pinned versions by `guard_generation_integration_test.go:157` and the new reached test. It is
  not promised for clustered streams, and restore is not promised.
- A second graph-ingest on the same consumer breaks one lane per entity, and with it the release's soundness
  (SemBoids' risk, unchanged).

## Migration Plan

Additive. No stored-format change. SemBoids pins the `v0.1.0-alpha.11` tag and calls the verb.

## Open Questions

None blocking. The owner rules D1-D4 by approving.
