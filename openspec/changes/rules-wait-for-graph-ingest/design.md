# Design: rules-wait-for-graph-ingest

Issue #1207. Base `8c6ce22f`; every `file:line` is at that commit. Measurements: `notes/evidence.md`.

## Context

- **Start order.** `startPhase` starts every component that provides no store at once
  (`service/component_manager_lifecycle.go:75-84`). graph-ingest and the rule processor are both among them.
- **graph-ingest.** It binds its inputs, then registers the query and the mutation handlers, and sets `startCompleted`
  last (`processor/graph-ingest/component.go:464-485`). Before the handlers exist a request finds no responder; until
  `startCompleted` it is refused as transient, `component not started` (`:497-509`), a rule of the
  `graph-transport-boundary` spec.
- **Rule processor.** `start` opens the entity input, which waits only for the `ENTITY_STATES` bucket, then binds the
  message and deadline inputs, starts the watch, and starts the cron timer last (`processor/rule/processor.go:356-433`).
- **A failed action counts as done** (`processor/rule/fire.go:236-238`), so its record is saved and the rule does not
  fire again for that entity.
- **A firing cap writes the graph too.** The first skip of an action at its cap adds a `rule.action.capped` statement to
  the entity, before and without the action's handler, whatever the action's type, when `enable_graph_integration` is on
  (`fire.go:221-230,316-340`). A failed write is tried again only at the next skip. The count outlives a restart and
  an omitted `max_iterations` is a cap of 3 (`action_id.go:15`); cron lists have no cap (`fire.go:129-130`).
- **Existing wait.** `internal/resource` repeats a check until it passes or its attempts run out. The entity input uses
  it through `follower.Open`; `natsclient.WaitForBucket` bounds it by a deadline.
- **Open pull requests.** None overlaps; no other is open.

## Goals / Non-Goals

Goals: at a start, every entity a graph-writing rule matches gets the rule's statement, in both cases of the issue,
when graph-ingest answers within the limit. Non-goals: retrying a failed action; an outage of NATS or graph-ingest while
the rules run (#1211); the stop order (#1210).

## The three directions

"Run" means a probe or test was run; "read" means by the code only.

| | 1. graph-ingest answers before it takes inputs | 2. the rules wait for graph-ingest | 3. a write that was never sent does not count as done |
| --- | --- | --- | --- |
| One program, inputs waiting | yes (read) | yes within the limit (run) | yes for a list that starts with the write (read) |
| One program, new rule over stored entities | **no**: the rule reads the store before any handler exists (read) | yes (run) | the same (read) |
| Rules' program first | no (read) | yes within the limit (run) | the same, with no limit for entity rules (read) |
| graph-ingest alone | inputs waiting for it: yes (read) | **no** (run) | the same (read) |
| A list `publish`, then a write | as above | nothing ran before, so nothing repeats | the publish repeats, or the write is lost |
| Message, cron and deadline rules | as above | yes: no input is open | cron: the tick is lost; messages: up to `max_deliver` |
| No graph-ingest at all | as today | start up to 15 s later (run) | matching entities wait for ever, holding their queue about 3 s each turn, and Health reads degraded |
| Contract changed | a request is served before `Start` completes | none | an action's failure needs a new outcome, and `component not started` has no code to recognise it by |

Direction 2 is the only one that covers both cases for every rule list, and it is the smallest.

## Decisions

- **D1. Where.** In `start`, after the entity input is opened and before any input is bound or run. Nothing is held
  then, so a start whose context ends during the wait fails as transient and has nothing to release.
- **D2. What counts as an answer.** The processor reads one entity that does not exist, under a constant, valid six-part
  ID, through the existing exact reader (`graph.ExactEntityReader`). An answer is a reply that graph-ingest sent, other
  than a transient refusal: `entity_not_found` is the usual one. Without a reply there is no answer, whatever the
  error's class: no responder, a timeout, a lost connection, an error made in this process. graph-ingest sets
  `startCompleted` after its mutation handlers are registered, so an answer to a query also means it takes writes; it
  does not promise that a given write succeeds. The stored readiness record is not used: after a restart it is still
  the previous process's.
- **D3. Who waits.** A pack whose live set has an enabled rule holding, in any of the six action lists:
  - a triple, reconcile or workflow action; or
  - with `enable_graph_integration` on, a product's own action type, which can then write triples; or
  - with `enable_graph_integration` on and the rule not a cron rule, any action with a firing cap (`max_iterations`
    omitted or above 0), `publish` and `update_kv` included.

  Stored records are not read to see which counts are near their cap. So a publish-only pack can wait without a skip to
  write; it costs one request where graph-ingest runs.
- **D4. The limit.** `startup_attempts` × `startup_interval_ms`, 30 × 500 ms when they are 0 or the pack has no entity
  input. A look every 100 ms, so a start in one program ends at most about that long after graph-ingest answers. The
  wait begins after the bucket was found, so a first start can wait for both. It is a deadline for asking, as is the
  caller's own: a request held behind a write the NATS server does not read ends only with that write, after nats.go's
  write timeout, one minute by default (ADR-112 §1; the reviewer measured 552 ms for a 50 ms limit under a 550 ms write
  timeout).
- **D5. After the limit** one Warn names the pack, the limit, the measured time and the last failure, and says that
  graph writes fail and are not run again until graph-ingest answers. `semengine_rule_starts_without_graph_ingest_total`
  counts the start, by `pack_id`. Then the start goes on.
- **D6. Which rule set decides.** The live set, read once as the wait begins. `ConfigManager.Start` applies every stored
  rule before the processor starts (`docs/boot.md`, step 9), so stored rules are in it, and a set applied during a wait
  is held by that wait. A set applied later is not waited for. When it is the first that can write the graph and
  graph-ingest does not answer yet, its write can be lost. That needs a live change to a pack that could not write the
  graph before, within the time graph-ingest takes to answer: 0.10 and 0.17 s measured in one program, longer when it
  starts later. No known consumer reaches it: the file rules of semteams, semmachina and semboids each hold a
  graph-writing action, so their packs always wait, and none changes rules as a step of its boot. Holding a new set back
  would need a task that outlives `Start`, a second set waiting beside the live one, and a rule for what `Rules` and the
  reload counter say meanwhile. A retry of refused writes (#1211) would cover this case too.

### What could go wrong

- **Two starts waiting on each other.** graph-ingest's start waits for its stream, its buckets and NATS, never for a
  rule processor. Were a stream to come from a rule processor's own start, the limit ends the wait.
- **A write run twice.** Nothing is retried. The entity read changes nothing.
- **A false ready.** `/readyz` answers ready only after every component's start returned. The pack's readiness record is
  written by the watch, which starts after the wait.
- **An early acknowledgement.** No message is taken during the wait, and no consumer is bound.
- **A stop during the wait.** Ending the start's context ends it. A `Stop` whose caller leaves that context running
  waits up to the limit, as it does for the bucket today.

## Risks / Trade-offs

- A core NATS message sent during the wait is not received. Neither is a stream message sent before the pack's consumer
  first exists, under `deliver_policy: new`, the default. Later starts find the durable consumer and miss nothing.
- A `Start` whose caller allows less than the wait fails as transient where it succeeds today without graph-ingest.
- A deployment whose graph-ingest needs more than 15 s loses writes as today, with the new Warn, in one program too:
  graph-ingest alone may wait about 47 s for its stream (`processor/graph-ingest/consume.go:185`). The measured start is
  0.14 s for 20,000 entities, 0.62 s for 100,000 and 1.9 s for 300,000. Slower disks were not measured.

## Migration Plan

None. The release note says which packs now wait up to 15 s for graph-ingest at a start, and how a pack that only
publishes avoids it.

## Open Questions

None beyond the decisions in `proposal.md`.
