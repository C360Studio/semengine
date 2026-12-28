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
- **Existing wait.** `internal/resource` repeats a check until it passes or its attempts run out. The entity input uses
  it through `follower.Open`; `natsclient.WaitForBucket` bounds it by a deadline.
- **Open pull requests.** None overlaps; no other is open.

## Goals / Non-Goals

Goals: at a start, every entity a graph-writing rule matches gets the rule's statement, in both cases of the issue.
Non-goals: retrying a failed action; an outage of NATS or graph-ingest while the rules run; the stop order (#1210).

## The three directions

"Run" means a probe or test was run; "read" means by the code only.

| | 1. graph-ingest answers before it takes inputs | 2. the rules wait for graph-ingest | 3. a write that was never sent does not count as done |
| --- | --- | --- | --- |
| One program, inputs waiting | yes (read) | yes (run) | yes for a list that starts with the write (read) |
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
- **D2. What counts as an answer.** The processor reads one entity that does not exist, through the existing exact
  reader (`graph.ExactEntityReader`). Any reply other than a transient refusal is an answer: `entity_not_found` is the
  usual one. No responder, `component not started`, a timeout and a lost connection are not. graph-ingest sets
  `startCompleted` after its mutation handlers are registered, so an answer to a query also means it takes writes. The
  stored readiness record is not used: after a restart it is still the previous process's.
- **D3. Who waits.** A pack with an enabled rule holding, in any list, a triple, reconcile or workflow action, or a
  product's own action type when `enable_graph_integration` is on, since that is when such an action can write triples.
  `publish` and `update_kv` never write the graph.
- **D4. The limit.** `startup_attempts` × `startup_interval_ms`, 30 × 500 ms when they are 0 or the pack has no entity
  input. A look every 100 ms, so a start in one program ends at most about that long after graph-ingest answers. The
  wait begins after the bucket was found, so a first start can wait for both.
- **D5. After the limit** one Warn names the pack, how long it waited and the last failure, and says that graph writes
  fail and are not run again until graph-ingest answers. Then the start goes on.

### What could go wrong

- **Two starts waiting on each other.** graph-ingest's start waits for its stream, its buckets and NATS, never for a
  rule processor. Were a stream to come from a rule processor's own start, the limit ends the wait.
- **A write run twice.** Nothing is retried. The entity read changes nothing.
- **A false ready.** `/readyz` answers ready only after every component's start returned. The pack's readiness record is
  written by the watch, which starts after the wait.
- **An early acknowledgement.** No message is taken during the wait.
- **A stop during the wait.** Ending the start's context ends it. A `Stop` whose caller leaves that context running
  waits up to the limit, as it does for the bucket today.

## Risks / Trade-offs

- A core NATS message sent during the wait is not received. Today it is received, and its graph write is lost.
- A deployment whose graph-ingest needs more than 15 s loses writes as today, with the new Warn. The measured start is
  0.14 s for 20,000 entities, 0.62 s for 100,000 and 1.9 s for 300,000. Slower disks were not measured.

## Migration Plan

None. The release note says that a pack with a graph-writing rule now waits up to 15 s for graph-ingest at a start.

## Open Questions

None beyond the decisions in `proposal.md`.
