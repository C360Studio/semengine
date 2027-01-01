# What SemEngine guarantees

SemEngine is a Go framework for building applications around a knowledge graph stored in NATS: you send it facts
about things, it stores and indexes them, answers queries, and runs rules and step-by-step workflows over them. Its
core needs no outside service, so it runs offline and on small edge machines. The owner describes it as "TrustGraph
and Temporal had a tiny baby — a pragmatic, Go-idiomatic, NATS-based, offline-first and edge-capable baby."

This page lists what the engine promises at its base level (tier 0, explained below): how writes report their
outcome, what survives a restart, how undeliverable messages stay visible, how rules and workflows behave, and how you
watch changes and operate it. It also says what is left to your application. The reasoning and the test for each
promise are in the [design record for this contract](../openspec/changes/archive/2026-10-01-setup-03b-contract-boundary/design.md).

**Status:** most of the tier-0 code is in this repository, and the rest is not yet ported. This page states what the
tier-0 release must implement; each promise becomes a test as its code lands. Code not yet ported lives in
[SemStreams](https://github.com/C360Studio/semstreams) at commit `8b99efe9`, and SemEngine is being built by copying
the needed parts out of it.

A few words used throughout:

- **Entity:** one thing in the graph (a file, a sensor, a person), with an ID and a set of facts about it.
- **Fact (triple):** one statement about an entity: subject, predicate, object, plus where it came from and when.
- **Consumer:** an application built on SemEngine. The first four are semsource, semconnect, semboids and semteams.
- **NATS stream:** a NATS JetStream log of messages. **KV bucket:** a NATS key-value store.
- **Provider:** an outside service the engine calls, such as an embedding model or a large language model (LLM).

## Tiers: what runs where, and what degrades

A tier is a level of capability. A deployment runs at the highest tier whose providers are reachable. If a provider
goes away, the deployment drops to the tier below and keeps working.

| Tier | Needs | Adds | If the provider is lost |
| --- | --- | --- | --- |
| 0 | NATS only | the whole graph, keyword search (BM25, computed in process), area and time-range search, rules, workflows, clustering, change feeds, the operator endpoints | — (nothing outside NATS to lose) |
| 1 | an embedding service | search by meaning ("neural" search) | drops to tier 0; keyword search still answers; tier 1 comes back without a restart once the provider answers again |
| 2 | an LLM service | nothing yet: reserved for summaries, review, query classification, and agent features | drops to tier 1 or 0 |

Three fields of a query reply tell a caller where it stands on this ladder:

- **`index_not_ready`** is a transient refusal code meaning "not yet", never "none"; do not read it as an empty
  answer. Among its causes: the index is still rebuilding after a start, which ends on its own; some of the index's
  own work failed (graph-index's index writes, graph-embedding's record writes and entity reads), which the
  component retries on its own and which clears once it succeeds; or the index has lost its feed, which holds until
  the component's process restarts, so retrying alone does not clear it. The component's health report names failed
  work and a lost feed.
- **`merge`**, in a search reply that combines keyword and meaning search, says whether the tier-1 merge happened. When
  it is not honoured, the answer is the keyword list alone: the deployment answered at tier 0 for that request.
- **`damaged_entities`**, when present, counts stored entities the engine could not read and left out of the answer.
  Above 0, rows may be missing; the answer about every other entity stands.

The [graph-query README](../processor/graph-query/README.md) and the
[graph-index README](../processor/graph-index/README.md) have the details.

The rest of this page is about tier 0, because that is what every deployment gets.

## What the engine guarantees at tier 0

### Identity and authority

- Every entity ID follows one fixed grammar, and every deployment has its own **authority**: an
  `org.platform` prefix that says which deployment owns an entity.
- The engine refuses a write that would create an entity under another deployment's authority. The error code is
  `authority_foreign`.
- An entity owned elsewhere can enter only through an **import lane** that an operator declares. It is stored as a
  read-only copy. You can always refer to a foreign entity by its ID without copying it.
- A deployment's platform ID is minted at its first start: the declared stem, a hyphen and six random hex characters
  (3 bytes). It is not guaranteed unique. Among deployments that share an org and a stem, such as copies of one
  template, the probability that any two of them draw the same ID is about 2.9% for 1,000 deployments and about 52.5%
  for 5,000. A collision matters only when the two deployments' graphs meet.

### Connecting to NATS

Your program makes the connection, with `natsclient`. It can log in with a user name and password, a token, an NKey or
a credentials file, and can require TLS with its own CA and a client certificate. Two ways to log in at once are
refused before anything is dialled, except that a user name and password given by option may stand beside a login in a
server URL. The configuration file can name the files that hold these secrets; the [`config`
README](../config/README.md#logging-in-to-nats-and-tls) has the keys, and the [`natsclient`
README](../natsclient/README.md#logging-in-and-tls) the options. Nothing else is supported, and the engine does not
check who asks it for a write: NATS permissions decide what a connection may do.

### Writes and their outcomes

- Writes go through a typed client with three operations: create, reconcile (set an entity's facts to a given
  state), and delete.
- A reconcile can carry the **revision** you last read. It applies only if the entity is still at that revision.
  Otherwise you get a `revision-conflict` error, and nothing changes. The error always names the revision you
  sent. It also names the entity's current revision when the engine saw that revision as it read the entity; when
  another write lands just after that read, the error names only the revision you sent.
- Every write reports one of three outcomes:
  - **committed:** the change is stored;
  - **not committed:** it was rejected before anything was stored (invalid request, revision conflict, entity not
    found);
  - **commit unknown:** the engine cannot tell whether it was stored. A storage timeout is the usual cause.
- On *commit unknown*, re-read the entity and compare before you retry. The engine does not offer a lookup of past
  outcomes by request ID. A *commit unknown* error is classed fatal, whatever class the failed reply carried:
  `errs.IsTransient` reports false for it, so a retry loop keyed on that check does not repeat the write blindly.
  The reply's error code is kept. A request that no service answered ("no responders") is different: nothing was
  stored, and its error is *not committed* with class transient. So is a write the client refused before sending it
  because the connection to NATS was reconnecting.
- "The stream accepted my message" is not the same as "my data is stored". Data is stored once the entity's state is
  in the `ENTITY_STATES` KV bucket and its content is in the object store.
- Facts sent on a stream (the **stream lane**) are grouped by predicate and source. Each group replaces the stored
  group with the same predicate and source (after a restart, a message delivered late follows the stricter rule under
  "Recovery after a restart"); groups the message does not carry are left as they were. So a producer
  cannot remove a predicate by no longer sending it: it stays stored until a write through the typed client removes
  it.
- A stream-lane group keeps the timestamp its producer gave it. A group older than the stored one is skipped. The
  stream lane sends no reply, so the only signs are the `semengine_graph_ingest_stale_sets_total` counter and a Debug
  log line. A producer whose clock goes backwards, such as a simulation that restarts its clock, sees entity state
  stop changing with no error. The [`graph-entity-writes`
  spec](../openspec/specs/graph-entity-writes/spec.md) states the rule under "Timestamp orders a replace".

### Recovery after a restart

What happens to messages in flight depends on how your input reaches the engine.

| Input path | After a broker or process restart | Your part |
| --- | --- | --- |
| NATS stream in memory | accepted messages that were not yet applied are lost; stored entities survive; the ingest component then reports unhealthy and stays so until its process restarts, unless the consumer is created again under the same name (see the graph-ingest README) | restart the process when `/readyz` fails (`/healthz` only says the listener answers), then re-publish from your source (semsource does this) |
| NATS stream on disk | unacknowledged messages are delivered again, sometimes after newer messages of the same entity; a repeat of the newest message applied to an entity changes nothing; an older one is applied late each time it is delivered, adding only what is newer, by statement time, than what is stored (the graph-ingest README, "Inputs applied late", lists where that differs from in-order application) | nothing, unless a message is parked ("Delivery and parked input" below) |
| request/reply (no stream) | you have the reply, or a *commit unknown* | handle *commit unknown* as above |

On a disk stream, statement time decides after a restart, not arrival: give each update of a predicate from a source a
newer statement time than the one before. A message applied late differs from in-order application in a few declared
cases: two updates at the same statement time can end with the older one's statements; a statement deleted with its
entity or cleared by a reconcile can return; a mutation's statements older than the message's are replaced; the
entity keeps its earlier storage reference when the newer message carried none. The
[graph-ingest README](../processor/graph-ingest/README.md#inputs-applied-late) lists them all.

If a stream is deleted and recreated, re-sending your current data after the ingest component has started again
applies it; sequence numbers the old stream already used do not cause it to be skipped. There are a few exceptions:
the [`graph-ingest-recovery` spec](../openspec/specs/graph-ingest-recovery/spec.md) lists them under "Replay
protection uses the generation read before the bind".

All of this is about a program that stops, not a machine that does. After a power cut on the NATS host, the engine
promises that acknowledged work survives only when the NATS server is v2.15.4 or later and runs with
`sync_interval: always`, which is not its default. [When the NATS host loses power](power-loss.md) says who should turn
it on, what it costs, and what to do after a cut without it.

### Delivery and parked input

- The ingest component acknowledges a message only after its effect is stored and its duplicate-detection mark is
  saved. A message being processed for a long time signals progress, so the broker does not hand it out again.
- A message that cannot be decoded is acknowledged, dropped and counted, so that it does not block the queue.
- A message the ingest component cannot apply, because storage does not answer for example, is delivered again after 5
  seconds the first time and after 30 seconds each later time. With the default of 3 deliveries, none of them used up
  by a stop or a crash (next item), it survives an outage of about 35 seconds. A longer one needs a larger
  `max_deliver` on the input port
  ([graph-ingest README](../processor/graph-ingest/README.md#when-an-input-cannot-be-applied)).
- After 3 deliveries without an acknowledgement, the broker stops retrying. Three is the engine's own default for a
  JetStream input (`MaxDeliver`); a plain NATS consumer retries without limit unless you set it. The broker counts
  deliveries, not attempts: a stop that runs out of time, or a crash, can use up a delivery of a message the ingest
  component had received but not started to apply. A parked message may therefore never have been tried
  ([graph-ingest README](../processor/graph-ingest/README.md#when-an-input-cannot-be-applied)). The engine records each
  **parked** message in the `MAX_DELIVERY_EVENTS` stream (kept on disk for 7 days), which stores the NATS server's
  notice for each one, so a parked message is visible rather than silently gone. The `max-delivery-observer` service,
  on by default in every composition that does not set `"enabled": false`, reads those notices: for each it adds one
  to `semengine_nats_max_delivery_exhaustions_total{domain,stream,consumer}` and writes an error-level log record,
  at least once. A composition with no NATS client or no `MAX_DELIVERY_EVENTS` stream, or whose NATS user may not use
  the observer's subjects, must turn it off or it does not boot (`service/README.md`, "The max-delivery observer").

### Rules and entity workflows

- **Rules:** a rule waits for an input that matches its condition and then runs actions. Rules come in JSON rule
  packs; a pack's rules share one `pack_id`, which is validated when the pack is loaded, and one rule processor runs
  one pack. A rule's input is one of:
  - a message on a core NATS or JetStream input of the processor;
  - a change to an entity, through the processor's watch of `ENTITY_STATES`;
  - a schedule: a `cron` rule runs its actions on its schedule.

  An entity rule can also set a `deadline`, whose `on_deadline` actions run once its condition has held for an entity
  that long.
- **Actions:** `publish`, `add_triple`, `remove_triple`, `update_triple`, `reconcile_predicates` and `update_kv`, plus
  the three workflow actions below. A product adds its own action types by registering the processor with
  `rule.RegisterWith`. A pack that names an action type the engine does not know stops the program at startup, with
  the type and the file named, rather than failing later when the rule fires.
- **A failed action is not retried.** It is logged at Error and counted in `semengine_rule_action_failures_total`, the
  rule's next action runs, and the rule's record is saved, so that action does not run again for the same change.
  Nothing retries it. If an action must happen, your program has to watch that counter or the Error log.
  - At a start, a pack that can write the graph waits until graph-ingest answers before any rule runs, so that no graph
    write is lost to the start order. It stops asking after 15 s by default, logs a warning, counts the start in
    `semengine_rule_starts_without_graph_ingest_total` and goes on. A graph write is lost when graph-ingest answers later.
  - When graph-ingest goes away while the rules run, a graph write it did not take waits for as long, 15 s by default for
    each outage, and is sent again; the actions before it do not run again. The rules queued behind it wait too. A write
    is lost when graph-ingest stays away longer, or when the rules' own program stops while graph-ingest is away. When
    graph-ingest was killed or hung with the write in flight, the write may or may not have been made, and it is not sent
    again ([the full account](../processor/rule/docs/operations.md#when-graph-ingest-goes-away-while-the-rules-run)).
- **Changing rules while running:** `Processor.ApplyRules` replaces the live rules, and a `rule.ConfigManager` applies
  one pack's rules, stored in the configuration bucket under `rules.<pack_id>.<id>`, as they change. Work already
  accepted finishes under the rules it started with.
- **Run one copy of a pack** that has an entity input, a `nats` input or an enabled cron rule. Each running copy
  evaluates its rules on its own, so with a second copy an action can run twice
  ([How many copies of a pack to run](../processor/rule/docs/configuration.md#how-many-copies-of-a-pack-to-run)).
- The [rule processor README](../processor/rule/README.md) is the full account.
- **Entity workflows:** an entity can follow a declared set of phases, for example `active → culled | expired`.
  - The engine checks each move against the allowed transitions and stores the phase and its history as facts on the
    entity itself, so the entity's phase survives a restart because the entity does. Work that was in progress is not
    resumed (see below).
  - Updates are checked against the entity's revision, so two concurrent moves cannot both win.
  - Rules move entities between phases with `lifecycle_transition`, `lifecycle_complete` and `lifecycle_fail`.
- Not in this release:
  - durable execution beyond phases: a record of each attempt with one owner for its final outcome, a guard that
    stops an outside call from running twice after a restart, typed reasons an attempt is blocked and may be
    retried, and replay of unfinished work at startup. They are planned as their own piece of work.

### Observing changes

- The graph's current state is the `ENTITY_STATES` KV bucket, and clusters are in `COMMUNITY_INDEX`. To follow
  changes, watch those buckets. A watcher started later first receives every current value, then each change.
- The engine provides a view helper (`pkg/graphview`) that gives you a snapshot followed by a stream of changes.
- For browsers and other remote clients, the websocket output component streams changes to stored state. It does
  not relay raw input by default: its default input is a watch of `ENTITY_STATES`; a core NATS subject is the
  configured alternative (`output/websocket/README.md`). It accepts every client by default. A program can require a
  credential by registering it with `websocket.RegisterWithCredentialCheck` and its own check of each request to
  connect.
- For operators, the service's HTTP endpoint `GET {prefix}kv/{bucket}/watch` streams the same changes as server-sent
  events.

### Operator endpoints and metrics

Each running engine serves the following. `{prefix}` is the path the component manager is mounted under.

| What | Where |
| --- | --- |
| liveness and readiness | `/health`, `/healthz`, `/readyz` (ready once every service and component has started and is healthy; see below); also on the health listener, when the program opens it |
| services and their health | `/services`, `/services/health` |
| API description | `/openapi.json`, with a browsable version at `/docs` |
| graph triples (read-only) | `/graph/triples` |
| component health, list, types, status, config | `{prefix}health`, `{prefix}list`, `{prefix}types` and `{prefix}types/{id}`, `{prefix}status/{name}`, `{prefix}config/{name}` |
| how the running components are wired, as a graph | `{prefix}flowgraph`, `{prefix}validate`, `{prefix}paths` |
| message trace by ID, KV query and watch | the message logger's HTTP endpoints |
| storage report | the storage observability endpoint |
| metrics | a Prometheus endpoint |

With `security.tls.server` enabled, every route of the main listener is served over `https` only, and needs a client
certificate where the block requires one. The metrics endpoint and the websocket output apply the same block; the
health listener stays plain HTTP ([service/README.md](../service/README.md#tls)).

`/readyz` does not wait for the indexes to finish their initial build. An index component's start returns before it
has read the whole `ENTITY_STATES` bucket, and building is healthy, so `/readyz` can answer ready while queries are
still refused with `index_not_ready`. To see that an index finished its initial build, read its entry in the
`GRAPH_STATUS` bucket (`bootstrap_complete` is true) or its `semengine_<index>_bootstrap_complete` gauge (1), such as
`semengine_graph_index_bootstrap_complete`. Either says the initial build finished, not that a later query cannot be
refused.

The `flowgraph` response and the metrics are part of the contract. For a metric, the promise is its name, its type
(counter, gauge or histogram) and its label names. Every metric is listed with all three in
[metric_names.txt](../internal/smoke/testdata/metric_names.txt). A test starts every component and built-in service
and fails when a listed metric is no longer registered as the list has it, or a registered one is not on the list. The
list does not cover label values, help texts or histogram buckets.

Six listed metrics are there for your program to record. The engine registers them and never writes them, so a scrape
shows no series for them until your program records a value through the registry's `CoreMetrics()`. Until then an alert
that compares a value, such as `semengine_health_status == 0`, never fires:

| Metric | How your program records it |
| --- | --- |
| `semengine_health_status` | `RecordHealthStatus` |
| `semengine_messages_received_total` | `RecordMessageReceived` |
| `semengine_messages_processed_total` | `RecordMessageProcessed` |
| `semengine_messages_published_total` | `RecordMessagePublished` |
| `semengine_processing_duration_seconds` | `RecordProcessingDuration` |
| `semengine_log_entries_total` | the `LogEntriesTotal` counter; it has no method of its own |

To see how a program's components are wired without any UI, render it as a Mermaid diagram with `composition.Mermaid`.
To check a configuration before you boot it, serve `composition/cli`'s `catalog`, `validate` and `graph` verbs from
your own `main`: call `cli.IsVerb` on the first argument and, when it answers true, exit with `cli.Main`.

## What is your job as a consumer

- **Register what you use.** The engine has no list of "all components". Your `main` registers each component it
  wires into the program's startup, and each payload type it uses (a payload type is the Go type of a message body,
  which the engine looks up by name to decode), so your program builds only what it names. The sketch below
  shows the registration; the order of the whole startup is in [Booting SemEngine from your own main](boot.md).

```go
package main

import (
    "log"

    "github.com/c360studio/semengine/component"
    "github.com/c360studio/semengine/message"
    "github.com/c360studio/semengine/payloadregistry"
    graphindex "github.com/c360studio/semengine/processor/graph-index"
    graphingest "github.com/c360studio/semengine/processor/graph-ingest"
    graphquery "github.com/c360studio/semengine/processor/graph-query"
    "github.com/c360studio/semengine/storage/objectstore"
)

func main() {
    components := component.NewRegistry()
    for _, register := range []func(*component.Registry) error{
        graphingest.Register,
        graphindex.Register,
        graphquery.Register,
        objectstore.Register,
    } {
        if err := register(components); err != nil {
            log.Fatal(err)
        }
    }

    payloads := payloadregistry.New()
    for _, register := range []func(*payloadregistry.Registry) error{
        message.RegisterPayloads,
        objectstore.RegisterPayloads,
    } {
        if err := register(payloads); err != nil {
            log.Fatal(err)
        }
    }
    // Next: connect, start the configuration manager, create the streams, then build and start the managers.
    // The order, and what each step does when skipped, is in docs/boot.md.
}
```

- **Own your public interfaces.** HTTP APIs, MCP (Model Context Protocol) tools for AI agents, and any other front door
  are yours (semsource's MCP gateway, semconnect's `cs-api`). SemEngine offers one optional piece: a read-only GraphQL
  endpoint over the graph (`gateway/graph-gateway`), which your program registers like any other component.
- **Own your UI.** UI work for SemEngine-based apps lives in `semteams/ui`, using only the documented endpoints above.
- **Own your domain.** Vocabularies, query lenses (how a search in your field is resolved and ranked), prompts and
  policy for your field stay in your repository. A process has one vocabulary, which your packages and packs register
  into: a later registration can fill a detail an earlier one left empty, and one that would change a set detail is
  refused. Two vocabularies that disagree need two deployments.

## What is deliberately not in the engine

| Left out | Why |
| --- | --- |
| Agent features (tool calling, approvals, governance) | They need an LLM, so they belong to tier 2, which is empty for now. semteams brings them when it moves over. |
| LLM features (community summaries, answer generation, review) | Tier 2 is reserved and empty at the first release; tier 0 must run with no provider. |
| A SemEngine UI | The engine serves data and endpoints; drawing them is an application's job. A shared component is extracted only when a second app wants the same view. |

## Where to look

- What a product on `v0.1.0-alpha.16` or later changes to move to beta.1:
  [Upgrading to v0.1.0-beta.1](upgrade-to-beta.1.md).
- The full contract, with each promise's test and the reasoning behind it: the
  [design record for this contract](../openspec/changes/archive/2026-10-01-setup-03b-contract-boundary/design.md).
- Which SemStreams package is copied, adapted or left out, and why: the
  [admission ledger](admission-ledger.yaml).
- Which other repositories may be read, and for what: [inventory scope](inventory-scope.md).
- The plan and the order of work: [setup plan](setup-plan.md).
- The four starter consumers: [semsource](https://github.com/C360Studio/semsource),
  [semconnect](https://github.com/C360Studio/semconnect), [semboids](https://github.com/C360Studio/semboids),
  [semteams](https://github.com/C360Studio/semteams).
