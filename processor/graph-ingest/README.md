# graph-ingest

Entity and triple ingestion component for the graph subsystem.

## Overview

The `graph-ingest` component is the entry point for entity data flowing into the graph. It consumes entity messages
from JetStream, serves the typed graph-mutation operations over NATS request/reply, and stores every entity in the
`ENTITY_STATES` KV bucket, which it owns. It also answers the authoritative entity reads declared for it in the verb
table in `graph` (`graph.QueryVerbs`).

## Architecture

```text
entity.>  (JetStream) ──┐
                        │  ┌──────────────┐
graph.mutation.> ───────┼─►│ graph-ingest ├──► ENTITY_STATES (KV)
  (request/reply)       │  └──────┬───────┘
                        │         └── answers graph.ingest.query.{entity,batch,prefix,prefixIDs,appliedSequence}
```

## Features

- **Entity writes:** create, merge, reconcile and delete entities.
- **Triple mutations:** append triples to an entity, and replace one source's triples of named predicates (reconcile).
- **Hierarchy inference:** optionally creates container entities from the 6-part entity ID structure.
- **At-least-once delivery:** JetStream consumption with explicit acknowledgment. For each entity and stream, the
  applied-sequence record in `GRAPH_INGEST_APPLIED_SEQ` keeps the stream's generation and the sequence of the newest
  input applied from it, as sixteen bytes, written after the entity write and before the acknowledgment. The
  generation is the stream's creation time on the server, which `Start` reads before it binds the stream's consumer;
  every input that consumer delivers carries it. An input from another generation is applied in order, whatever its
  sequence. An input from the stored generation is judged by its sequence: above the record's, it is applied in order
  and moves the record; equal to it, it is the newest applied input delivered again, and is acknowledged without
  reading the entity and counted in `redeliveries_dropped_total`; below it, it is applied late (next section). In some
  cases an input from a stream that was deleted and created again, or restored, still carries the stored generation,
  and is then judged by its sequence; the
  [`graph-ingest-recovery` spec](../../openspec/specs/graph-ingest-recovery/spec.md) lists those cases under "A
  recreated or restored stream can be mistaken for a redelivery". A stored value of any other length, including the
  eight-byte sequence SemStreams wrote, cannot be decoded, so the input is neither applied nor acknowledged: it is
  delivered again, each refusal is counted, and the key is logged once. Deleting the key repairs it, and the next
  delivery is applied as first seen. A caller that must know its own input was applied, for example before it
  deletes the entity, asks the `appliedSequence` verb, which reads this record (Request/reply verbs).

### Inputs applied late

An input below its entity's record arrives after a newer input of the same entity applied. Two things cause it. A
process that stops while holding an input unacknowledged: the broker delivers that input again only after the ack
wait, while an input published after the stop comes at once, so the newer one applies first
(`TestIntegration_Settlement_NewerInputAppliedFirstAfterRestart` shows this on the pinned server; the server does not
promise an order). And an input that failed and was sent back while a newer one of its entity applied.

Such an input is not dropped, so the statements it carries that no newer input replaced are not lost. It is counted in
`late_inputs_total` and applied this way:

- Each (predicate, source) set it carries replaces the stored set of the same predicate and source only when its
  latest statement time is strictly newer. A set at the same time as the stored one leaves the stored set and is not
  counted; an older one is left out and counted in `stale_sets_total`, as for any input.
- It never changes the entity's message type or storage reference; those belong to the newest input applied.
- It never creates the entity or a hierarchy container. If the entity is absent, deleted after the newer input
  applied, the input is dropped and counted in `redeliveries_dropped_total`.
- It moves neither the record nor the readiness view's time, so the newest input's redelivery is still dropped.

**For producers: after a restart, statement time decides, not arrival.** In order, an update at the same statement
time as the stored set replaces it; applied late, it does not. Give each update of a predicate from a source a newer
statement time than the one before.

Where applying late differs from applying in order, the difference is declared, not fixed:

- **Equal times:** two inputs that set a predicate from a source at the same statement time can end with the older
  one's statements, if it applied first and the newer one came back late.
- **A mutation with an older time:** a late input replaces statements a mutation wrote under the same predicate and
  source when the mutation's statements are older than the input's.
- **A fact returns:** a statement deleted with its entity, when a newer input created the entity again, or cleared
  by a reconcile, is stored again when an older input carrying it is applied late.
- **A storage reference:** when the newer input carried none, the entity keeps its earlier reference, not the late
  input's.
- **Birth stamps:** the indexing profile and the hierarchy statements' time come from the first input applied, which
  may be the newer one; the message type is the newest input's that had no older set.
- **An unprofiled entity:** a late input none of whose sets applies still stamps the indexing profile, as any message
  does.

### A reconcile changes one source's statements

A reconcile replaces one source's statements of the predicates it names, and every other source's statements of them
stay. That is on purpose (ADR-110): a reconcile corrects what its own source said, never what another source said. The boundary
is the source, not the caller: writers that use one source replace each other's statements, and every rule's triple and
reconcile actions use the one source `rule_engine`.

- **A newer value already wins where one value is read.** `EntityState.GetTriple` and `GetPropertyValue` return the
  statement with the latest timestamp, whatever its source. A reader of every statement still sees the others.
- **A rule's triple and reconcile actions cannot remove another source's value.** To end one, the rule writes a newer
  value that means "cleared" for that predicate, or publishes to whatever writes under that source, which reconciles
  its own.
- **A custom reconciler can give this up.** One handed to the rule processor's `SetPredicateReconciler` that removes
  other sources' statements ends the guarantee that a `reconcile_predicates` action changes only `rule_engine`'s
  statements.

## Configuration

```json
{
  "type": "processor",
  "name": "graph-ingest",
  "enabled": true,
  "config": {
    "ports": {
      "inputs": [
        {
          "name": "graph_mutations",
          "required": true,
          "config": {
            "kind": "nats-request",
            "subject": "graph.mutation.>",
            "interface": {"type": "semengine.graph.mutation", "version": "v1"}
          }
        },
        {
          "name": "entity_stream",
          "config": {"kind": "jetstream", "stream_name": "ENTITY", "subjects": ["entity.>"]}
        }
      ]
    },
    "enable_hierarchy": true
  }
}
```

### Configuration options

| Option | Type | Default | Description |
| --- | --- | --- | --- |
| `ports` | object | the default inputs | Input ports only. Without the key, the component takes the default inputs: `entity_stream` (JetStream `ENTITY`, `entity.>`) and `mutations` (the request port below). A `ports` block that is present is the whole input set, used as written and never merged with the defaults. Exactly one input must be the required `nats-request` port on `graph.mutation.>` with the `semengine.graph.mutation` v1 interface; any other input with that interface type, or with a NATS subject starting with `graph.mutation.` (a `nats` or `jetstream` port included), is refused. A block that lists `outputs` is refused when the component is built, saying to remove them: graph-ingest declares the buckets it writes itself (Outputs below). Configurations once had to list `entity_states` there, so no spelling of a `ports` block boots on both this version and earlier ones; a configuration with no `ports` key takes the defaults on both. |
| `enable_hierarchy` | bool | `false` | Create hierarchy container entities and edges (below). |
| `ingest_lanes` | int | `8` | Number of ingest lanes. Messages for one entity ID always use the same lane, so they apply in arrival order; different entities apply in parallel. `1` is fully serial. `0` counts as unset and takes the default of `8`; a negative value is clamped to `1`. |

A configuration key not in this table is refused when the component is built, with an error naming the key.

A JetStream input whose `ack_policy` is `all` or `none` is refused, naming the port and the policy. graph-ingest
finishes each input on its own, and lanes finish in any order: under `all`, acknowledging one input would also finish
earlier ones still being written, and under `none` an input is finished as soon as it is delivered. Give `explicit` or
leave `ack_policy` out, which means the same. The offline composition check reports the same refusal.

The component is also refused when its dependencies carry no NATS client, no payload registry, or no deployment
authority (`platform.org` and `platform.id`). The registry is the type authority every create is checked against, so
graph-ingest is never built without one, and no write path checks for a missing registry (O-15).

### Upgrading from `ack_policy` `all` or `none`

Earlier versions accepted both values on a JetStream input. For a deployment that set one, in this order:

1. Remove `ack_policy` from the port, or set `explicit`.
2. Check the port's `deliver_policy`, which decides where the replacement consumer starts reading. Left out, or `all`,
   it reads everything the stream still holds, from the beginning. For each entity, graph-ingest skips only the
   input it applied last from that stream. Older inputs can be applied late and bring back facts that were removed
   since ([Inputs applied late](#inputs-applied-late)). With `new` it skips everything already in the stream, unread
   messages included.
3. On the server, check the stream's retention, how many messages the old consumer has not finished (unread or waiting
   for an acknowledgement), and whether publishers are stopped. With `limits`, the default, messages stay in the stream
   when a consumer is deleted.
4. **With `interest` retention, stop here first.** Deleting the old consumer also deletes the messages it has not
   finished, unless another consumer still needs them. Messages published before the replacement exists can be lost
   too, although their publishers get a success. To keep both, create a second durable consumer on the same stream and
   subject, with ack policy `explicit` and deliver policy `all`, and read nothing from it. This needs a replacement
   that reads from the beginning (step 2). Go on without it only if you accept the loss.
5. Delete the input's old durable consumer, once, and start the component, which creates the replacement. NATS does not
   let a consumer change its ack policy, so until the old one is gone Start fails: with
   `ack policy can not be updated` if only the ack policy changed, or with `deliver policy can not be updated` if
   `deliver_policy` changed too. If you made the second consumer, delete it once the replacement has no message unread
   or waiting for an acknowledgement.

### When an input cannot be applied

An input whose application fails for a reason that can pass, such as storage that does not answer or a stored entity
that needs repair, is sent back to the server and delivered again after a wait:

| Failed delivery | Next delivery comes after |
| --- | --- |
| the first, if another is allowed | 5 seconds |
| any later one that is not the last | 30 seconds |
| the last one `max_deliver` allows | none; the server gives the input up |

`max_deliver` on the input port sets how many deliveries an input gets; the default is 3. An input that keeps failing
is therefore given up about 35 seconds after its first failure, plus the time the attempts themselves take. Each
delivery above three adds 30 seconds: `"max_deliver": 20` keeps an input for about nine minutes. The waits themselves
are fixed. An input the server gave up is *parked*: the server does not deliver that message to graph-ingest again. Its
effects may already be visible, because an attempt can store the entity and fail afterwards. If it still has to be
applied, publish it again once the cause is gone.

A parked input may also never have been tried. The server counts deliveries, not attempts, and two things can use up a
delivery of an input graph-ingest has not started to apply:

- **A stop that runs out of time.** When the context given to `Stop` ends before the queued inputs are applied, each
  input still queued is sent back untried.
- **A crash.** Every input the server had delivered and graph-ingest had not acknowledged, tried or not, has used up
  that delivery. If it has another, the server delivers it again after the acknowledgement wait.

With the default, three of these in a row with the same input still waiting park it without one attempt. A delivery
used up this way leaves fewer attempts, so the estimate of 35 seconds above may no longer apply. Give `Stop` enough time
to apply what is queued, and raise `max_deliver` if restarts can come close together.
[The delivery contract](../../docs/contract.md#delivery-and-parked-input) says how a parked input is reported.

While an input waits:

- It counts as backlog, so the readiness envelope's `ready` is false.
- It holds one of the consumer's places for unfinished inputs. When all are taken, the port gets no other input until
  one is free. `max_ack_pending` on the port sets the number; without it the server decides, and graph-ingest logs the
  number in effect at start (`effective_max_ack_pending`). The server's own settings can cap it. With 1,000 places and
  the default deliveries, about 29 inputs a second that can never be applied, for example for entities whose stored
  value is damaged, are enough to stall the port. Repair or delete those entities, or raise `max_ack_pending`.
- A newer input of the same entity can be applied first; the waiting one is then
  [applied late](#inputs-applied-late).

An input sent back untried because graph-ingest is stopping carries no wait. An application the stop cuts short, if it
fails, waits as in the table above.

## Ports

### Inputs

| Name | Kind | Subject | Description |
| --- | --- | --- | --- |
| `mutations` | nats-request | `graph.mutation.>` | The typed mutation operations (create, reconcile, append, delete) |
| `entity_stream` | jetstream | `entity.>` | Entity messages to merge into `ENTITY_STATES` |

### Outputs

| Name | Kind | Bucket | Description |
| --- | --- | --- | --- |
| `entity_states` | kv-write | `ENTITY_STATES` | Entity state storage |
| `graph_ingest_applied_seq` | kv-write | `GRAPH_INGEST_APPLIED_SEQ` | The redelivery guard: each entity's last applied sequence per input stream |

graph-ingest declares these outputs itself, one for each bucket it alone writes, whatever the configuration says, so the
composition check refuses a second writer of either, a second graph-ingest included.

## Request/reply verbs

graph-ingest subscribes to exactly the verbs `graph.QueryVerbs` declares with responder `graph-ingest`, and to no
other query subject. Replies are bare JSON, not wrapped in an envelope.

| Verb | Subject | Reply |
| --- | --- | --- |
| entity | `graph.ingest.query.entity` | `graph.ExactEntity` |
| batch | `graph.ingest.query.batch` | `graph.EntityBatchResponse` |
| prefix | `graph.ingest.query.prefix` | `graph.PrefixQueryResponse` |
| prefixIDs | `graph.ingest.query.prefixIDs` | `graph.PrefixIDsResponse` |
| appliedSequence | `graph.ingest.query.appliedSequence` | `graph.AppliedSequenceResponse` |

A request that holds a key its verb does not define, or data after the JSON object, is refused class invalid, code
`invalid_request`, naming it. `entity`, `batch`, `prefix` and `prefixIDs` also accept `min_revision` and ignore it: they
read the stored entities, not an index that can be behind. `appliedSequence` refuses it.

`graph.ingest.query.prefix` accepts `graph.PrefixQueryRequest`, which filters keys either by a 1–6 part literal
`prefix` (`Prefix`) or by an exact 6-position `*` wildcard `pattern` (`Pattern`, validated by
`pkg/types.ValidateEntityIDPattern` and evaluated via `KVStore.KeysByFilter`). `prefix` and `pattern` are mutually
exclusive; omitting both matches all entities. Its reply's `total` is the length of the key listing, before the cursor
and any limit, on every path; it is true as listed, not a snapshot.

A request for `prefix` or `prefixIDs` without a cursor always lists the keys, so it shows what was written before it.
graph-ingest keeps the listing, one for each verb and each prefix or pattern, and cuts the later pages from it:

- **How long:** one minute from the start of the listing.
- **How much:** 64 MiB for all kept listings together, each key counted as its length plus 48 bytes. That is an
  estimate, not a limit on the heap. The oldest are dropped to make room. One that is over 64 MiB by itself, about
  220,000 keys of the longest length or 600,000 of 64 bytes, is not kept.
- **After that,** or after a restart, a later page lists the keys again and goes on from the same cursor. No entity that
  exists the whole time is skipped or repeated, and the page costs what a first page costs. That is every page of a
  prefix over 64 MiB, and it can be every page of walks at the same time whose listings do not fit together.

A later page can therefore be up to a minute behind on which entities there are. One created after the first page can be
missing until the next first page. `prefixIDs` can return the ID of an entity deleted since. `prefix` leaves that entity
out, and a page whose entities were all deleted is empty and still has a `next_cursor` when more keys follow: go on
until `next_cursor` is absent. The entities themselves are read when their page is asked for.

Every first page costs one listing of the keys, and replaces the listing kept for its verb and prefix. Another caller's
later pages are then cut from the new one. They list the keys again only when no listing is kept that they can use.

`graph.ingest.query.prefixIDs` takes the same `graph.PrefixQueryRequest` and answers `graph.PrefixIDsResponse`: `ids`
(the page's keys in order), `total` (counted as above) and `next_cursor`. It reads no stored value, so an entity whose
stored value cannot be read is listed like any other, where `prefix` refuses the whole page. A caller that must
find such an entity lists its IDs here and reads them with `batch`, which returns the readable entities and names
each damaged ID in `missing` with reason `damaged`, or one at a time with `entity`, which refuses a damaged ID with
`graph_state_reset_required`. `batch` does not refuse for damage, even when every requested ID is damaged; a read
fault that is not damage still fails the whole call, transient `internal`.

`graph.ingest.query.appliedSequence` takes a `graph.AppliedSequenceRequest`: `entity_id`, `stream` and `sequence`,
all three from the caller's own publish (the stream and sequence its acknowledgement reports). It answers
`graph.AppliedSequenceResponse` with one field, `reached`. `reached` is true only when the entity's applied-sequence
record for that stream holds the stream's generation as the server reports it while the request is answered, and a
sequence at or above `sequence`. Then that input, and every earlier input of the entity on that stream, was applied,
or will arrive late and never create an absent entity. Every other case is false, a missing record included, so
false means "not known applied" and never licenses acting on absence; wait and ask again. After the stream is deleted
and created again while graph-ingest runs, the answer stays false until graph-ingest restarts and applies an input of
the entity from the new stream. The answer speaks only for that one stream: a caller publishing the entity's inputs
to several streams asks for each. Every request reads the record and asks the server for the stream's creation time.
A malformed request or entity ID, a zero `sequence`, or a stream this graph-ingest did not bind when it started is
refused with class invalid and code `invalid_request`. A failed record or stream read, or a stored record that cannot
be decoded, is refused transient `internal`; the undecodable record's key is in `detail.key`, and deleting it repairs
it. graph-query does not forward this verb.

## Hierarchy inference

When `enable_hierarchy` is on, the component creates container entities from the 6-part entity ID structure:

```text
org.platform.system.domain.type.instance
 │      │       │      │     │      │
 └──────┴───────┴──────┴─────┴──────┴─► Real entity
        │       │      │     │
        └───────┴──────┴─────┴─► Type container (5-part prefix + .group)
                │      │
                └──────┴─► Taxonomy container (4-part prefix, source × domain, + .group.container)
                       │
                       └─► Source container (3-part prefix + .group.container.level)
```

The padding tokens `group`, `container` and `level` are reserved instance values
(`pkg/types.IsReservedInstanceToken`). Containers are minted only for entities under the deployment's own
authority; an imported entity gets none. The payload registry must hold the hierarchy container type, or the
component is refused at construction.

## Dependencies

- **Upstream:** none; graph-ingest is the entry point.
- **Downstream:** components that watch `ENTITY_STATES`: graph-index, graph-lexical, graph-embedding and
  graph-clustering, which build their indexes from it; the rule processor, for a pack with an entity input; and the
  websocket output, whose default input is a watch of it.

## Metrics

Every collector is registered on the `MetricsRegistry` in the component's dependencies; with none, the collectors are
registered nowhere, and nothing is registered on Prometheus' global registry.

Give each graph-ingest its own registry. A registry holds one instance's series: gauges such as the readiness gauges
are set from that instance's own state. A second graph-ingest on the same registry shares each collector, so the two
overwrite each other's gauges, and which instance's value a scrape shows is not promised. No configuration we know of
runs two on one registry.

| Metric | Type | Labels |
| --- | --- | --- |
| `semengine_graph_ingest_entities_updated_total` | counter | |
| `semengine_graph_ingest_indexing_profile_default_total` | counter | `message_type` |
| `semengine_graph_ingest_mutation_rejections_total` | counter | `subject`, `reason` |
| `semengine_graph_ingest_graph_mutation_outcomes_total` | counter | `operation`, `outcome` |
| `semengine_graph_ingest_batch_query_missing_total` | counter | `reason` (`not_found`, `error`, `damaged`) |
| `semengine_graph_ingest_predicate_contract_rejections_total` | counter | `lane`, `reason` |
| `semengine_graph_ingest_entity_state_contract_rejections_total` | counter | `lane`, `field`, `reason` |
| `semengine_graph_ingest_processing_duration_seconds` | histogram | |
| `semengine_graph_ingest_ingest_lag_seconds` | histogram | |
| `semengine_graph_ingest_redeliveries_dropped_total` | counter | |
| `semengine_graph_ingest_late_inputs_total` | counter | |
| `semengine_graph_ingest_guard_record_refusals_total` | counter | |
| `semengine_graph_ingest_unguarded_inputs_total` | counter | |
| `semengine_graph_ingest_work_interrupted_total` | counter | `cause` |
| `semengine_graph_ingest_cas_retries_total` | counter | |
| `semengine_graph_ingest_stale_sets_total` | counter | |
| `semengine_graph_ingest_duplicate_triples_suppressed_total` | counter | `lane` |
| `semengine_graph_ingest_poisoned_entities` | gauge | |

The readiness gauges of `graph/readiness` (`readiness`, `lag`, `staleness_seconds`, `bootstrap_complete`,
`readiness_state` and `status_publish_failures_total`, under the `graph_ingest` subsystem) and the ingest pool's
`semengine_dispatch_*` collectors are registered on the same registry.

`readiness` is 1 when the latest heartbeat observation reports caught-up coverage, otherwise 0, and it may
remain 0 under continuous load. `staleness_seconds` is the age of the producer's view at that observation: 0 when
caught up, NaN when not known. To judge keeping up, check that a present sample stays under a bound you choose over a
period you choose; NaN or a missing sample is not a pass.

## Health

`Health()` reports stuck states, not past errors (ADR-109 Decision 2). The component is healthy when it is running, no
stored entity fails to decode (the poison inventory is empty), and the latest readiness status tick read the backlog of
every consumer it bound. While either of the last two fails, `Healthy` is false, `Status` is `degraded`, and
`LastError` names each: a sample of the poisoned entities, or the consumers whose backlog could not be read. Both clear
without a restart: a repair or a valid write clears the poison record, and the next tick that reads every backlog
clears the other. A lost durable consumer reads unhealthy this way; graph-ingest does not bind a new one.

A third stuck state does not clear. If a status tick, run while the component is running and before `Stop` begins,
sees that a consume loop (the goroutine that pulls messages for one consumer) has ended, graph-ingest records the
binding as lost. `Healthy` is then false with `LastError` reading `input binding lost for consumer
<stream>/<consumer>: its consume loop ended; restart the process to consume again`, the readiness envelope is
degraded, and graph-ingest logs an Error once per consumer. This is what a stream deleted and created again
while the broker stays up leaves behind. Creating the consumer again under the same name does not clear it:
graph-ingest never rebinds, stops or deletes that consumer, and the process restart is the recovery. Restart on
`/readyz` failing, not `/healthz`, which stays 200 while the listener serves; after the restart, publish again from the
source. After a broker restart with a memory stream, whether the consume loop ends is nats.go behaviour that was
measured once and is not promised: in the probe
(`openspec/changes/archive/2026-10-27-fix-216-consumer-rebind/inventory.md` section 1.2, case a) the loop stayed
open and pulled a consumer that no longer existed, so the unhealthy reading there comes from the failed backlog
lookup, not from an ended loop. A file stream resumes without action in the same probe (case c).

`ErrorCount` counts processing errors since start and never lowers `Healthy`.

`DataFlow()` counts input messages since start: each delivery on a stream input, including a redelivery and a message
graph-ingest refuses, and each mutation request (`graph.mutation.*`) that reaches its handler. `BytesPerSecond` counts
those messages' payload sizes. Queries and the containers hierarchy inference creates inside the process are not
input messages and are not counted. `ErrorRate` is `ErrorCount` divided by the input
messages counted; an append counts an error for each subject it cannot write, an absent one included, so the rate can
exceed 1.

`semengine_graph_ingest_entities_updated_total` counts every write that changed an entry: a create, a reconcile that
applied, a stream merge, a container born by hierarchy inference, and each subject an append applied. A delete is not
counted; deletes show on `graph_mutation_outcomes_total{operation="entity.delete"}`.

Running implies the boot sweep of `ENTITY_STATES` completed: `Start` fails when the sweep cannot reach the end of the
snapshot. So the readiness envelope's `bootstrap_complete` is true from the first one graph-ingest publishes, whatever
backlog stands; `ready` and `lag` report the backlog.
