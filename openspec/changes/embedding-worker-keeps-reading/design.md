# Design: embedding-worker-keeps-reading

Premises are at base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). Paths into nats.go are relative
to its module root. When a watch's queue grows, and every reader at boot: #750's `inventory.md` (PR #1217), not
repeated.

## Context

- `Worker.follow` reads the watch and hands each entry to a pool of lanes with `SubmitBlocking`
  (`graph/embedding/worker.go:347-372`). The pool holds 256 entries (`:50`, `:302`). When it is full the read waits, the
  watch's channel of 256 fills (`jetstream/kv.go`, `WatchFiltered`), and nats.go queues the rest.
- A lane acts on the delivered value: status, source revision, text, and the bucket revision for the removal of a record
  with no text (`worker.go:401-460`).
- `EMBEDDING_INDEX` holds one record for each entity: a pending one, then the generated one the Worker writes over it.
  Both come through the watch, and the Worker skips the generated one (`:417-420`).
- The vector cache reads the same watch, decodes every record and never waits. In #750's seeds it queued 0.03 MB.
- The bucket keeps only the last write of a key, on one replica (`graph/kvcatalog/kvcatalog.go:70`). So a record written
  over before the server sent it is never delivered: the Worker already gets the newest one only, by chance of timing.
- Completing a revision completes every lower one of that entity (`internal/revlag`, `Watermark.Complete`;
  `processor/graph-embedding/hop1.go:60-65`), and hop 1 writes records under one lock from the value it reads then
  (`hop1.go:66-82`), so an entity's later record never has a lower source revision.
- `handleError` logs a subscription's subject, which for a watch is its inbox (`natsclient/client.go:1910-1951`).
  nats.go keeps the stream and consumer names private; `Subscription.ConsumerInfo` asks the server for them
  (`js.go:2995-3016`), for at most the JetStream request wait (`js.go:3672-3676`).
- Open issues on this code: #771 (D2), #806 (opening watches; in `later`, unchanged), #1062 (a count of work left;
  unchanged).

## Goals / Non-Goals

**Goals:** a slow embedder never backs up the Worker's watch; a slow-consumer line says which stream.
**Non-Goals:** graph-embedding's watch of the entities (#750); other readers; a limit on how much work can wait.

## Decisions

**D1. The Worker reads its watch without waiting, and keeps only the key and revisions of what waits.**

- *Recommended: read, decode, remember `{key, bucket revision, source revision}`, and read the record again when a lane
  is free.* One extra read for each text embedded, small beside an embedder call. Memory is one small entry for each
  waiting entity, in place of up to 64 MiB queued in nats.go. No new exported surface.
- *A keys-only watch, as #750 does.* A key does not say whether the record is pending. The Worker would read every
  record, its own generated ones included: two reads for each entity in a seed, and one for each stored record on every
  restart. It would also not know the source revision of a record that is gone, which readiness needs. It needs a new
  option on `natsclient.KVStore.Watch` (`natsclient/kv.go:732`).
- *Keep the delivered texts in memory.* No second read and no rules for change, but memory grows with the store's text.
- *A reader with its own byte limit.* Refused on #740: it re-implements nats.go's bucket watch.

`internal/revcoalesce` is the nearest helper. It keeps a key's greatest revision, but hands over once per time window
and carries no source revision, so the Worker keeps its own small set.

**D2. A lane acts on what the bucket holds when it is free.**

| The read finds | The lane | Why |
| --- | --- | --- |
| the announced revision | embeds it, as today | |
| a later pending record | does nothing | that record has its own turn, and its outcome completes this one |
| a later failed record | embeds it | this entry was a new try, as today |
| a later generated record | does nothing | the work that stored the vector reports it |
| no record | does nothing | hop 1 completes a removal, at the source revision the removal covers |
| an error | marks the record failed, `internal`, and reports that only if it was stored | the repair lane retries it |

**The rule: a lane reports only an outcome it stored, or of work it began.** An outcome completes its source revision,
and a removal need not cover that revision. Take an update at 10, a delete at 11 and a re-creation at 12. Hop 1 handles
10 but reads 12, and stores pending(12). It handles 11: the record goes, and 11 completes. The follower then observes
12. A lane that finds no record and reports "deleted at 12" completes 12 before hop 1 has written it again. A probe on
a real server shows it, five runs of five; with this table the floor stays at the delete until the vector is stored
(<https://github.com/C360Studio/semengine/pull/1218#issuecomment-8193293472>). `evidence.md` checks every row against
that order.

A newer record that arrives before the older one reaches a lane takes its place, and only the newer one reports. A
record that still cannot be decoded at its announced revision is handled as today. When the context has ended, a lane
starts nothing more: those records stay pending. That removes most of #771; the few calls in flight at the stop are
left, so #771 stays open.

- *Recommended: the table.* The embedder sees the newest text once. No new state and no extra read of the entity.
- *Report a removed record, after reading the entity to learn if it was re-created.* One more read, and still a race.
- *Embed whatever is found, whichever entry asked.* Simpler, but one record can be embedded twice after a failure.

**D3. `handleError` asks `ConsumerInfo` for the names, on a slow-consumer error only.**

- *Recommended: ask, then log.* Attributes `stream` and `consumer`; `consumer_available=false` when the server does not
  answer. This matches `dropped_available`. A subscription that is not JetStream's costs no request: nats.go refuses it
  locally. nats.go calls the handler once for each run of dropped messages, not for each message (`nats.go:4249-4274`).
- *Ask on a separate goroutine.* The callback never waits, but `Close` then has one more thing to join.
- *Leave the line.* No reader is then known to cause it, but the next one is as hard to find.

The level stays error: the client cannot know whether the owner's messages are fetched again.

**Adopter seam.** A product that runs `embedding.Worker` itself gets one outcome for the newest record of an entity, and
none for a record removed before its turn: whoever removes it completes it, as hop 1 does. One that does nothing and
counts on "deleted" for its own removals would wait for ever; `TerminalCallback`'s comment and the README say so.

## Measured

In a seed of 20,000 entities the Worker's watch goes from 67.1 MB queued and 17,604 messages dropped to 0.03 MB and none
(`evidence.md`). On a restart it queued 30.8 MB against 24.4, a full window as the vector cache's, and dropped none.

## Risks / Trade-offs

- The line waits for the server's answer on nats.go's one callback goroutine, which also reports a reconnect. The client
  asks only while connected, so a connection that drops in between can delay that report by up to 5 s.
- A user who may not publish to `$JS.API.CONSUMER.INFO.>` waits those 5 s for each such line, and gets a
  `permissions violation` line with it. The line itself is still written.
- A record an operator deletes from `EMBEDDING_INDEX` by hand while it waits holds readiness until the entity is written
  again or the process restarts. Today it completes. The bucket is graph-embedding's own.
- Waiting entities have no limit but the number of entities. The follower already keeps an entry for each of them.
- One run of each on a fast machine that others were using.

## Generated checks

The order of writes, deliveries, removals and embedder answers matters, so a generated history is checked against a
model after every step (`TestWaitingRecordsHistoryMatchesModel`), beside one named example for each row of D2. The
order above is a named example through hop 1, the follower and the Worker (`TestRecreatedEntityWaitsForItsEmbedding`).

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old behaviour.

## Open Questions

None beyond the decisions in `proposal.md`.
