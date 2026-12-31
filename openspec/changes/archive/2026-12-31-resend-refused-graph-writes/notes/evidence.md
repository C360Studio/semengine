# Evidence

Run on 2026-12-31 on a 12-core Mac, Go 1.27.5, nats-server from the repository's pinned image, at `1eae65de` plus the
tests of task 1.1. The prototype is the design's change, applied only at build time (`go test -overlay`); it is in no
commit. The probe files are local to that machine; their results are copied here.

## The two cases

`go test -tags integration -run <test> ./processor/rule/`

| Test | Unchanged code | With the prototype |
| --- | --- | --- |
| `TestGraphIngestRestartedAloneLosesNoWrite`, `add_triple` | fails 2 of 2: 8 of 20 without the statement each time | passes 7 of 7 |
| the same, `update_triple` | fails 2 of 2: 5 and 8 of 20 | passes 7 of 7 |
| `TestFirstGraphWriterAppliedLiveKeepsItsWrite` | fails 5 of 5: no statement | passes 7 of 7 |

Each test also checks that the `publish` before the write in the same list ran once for each entity.

## Under load

A probe: 3,000 inputs are published while a pack with a `publish` and one graph write runs. graph-ingest is stopped with
about 1,100 of them stored, and started again. Entities without the statement at the end, two runs of each:

| Action | Unchanged code | With the prototype |
| --- | --- | --- |
| `add_triple` | 774 and 793 of 3,000 | 0 and 0 |
| `update_triple` | 769 and 803 of 3,000 | 0 and 0 |

On the unchanged code 1,563 of the 3,139 failures were "no responders" for a mutation, 25 were "component not started",
and the other 1,551 were `update_triple` failures that were not split by cause. No action failed with the prototype.

## What "nothing was done" may match

A first prototype sent again after any transient refusal with no code. A product's lifecycle manager, and the
manager's own "retries exhausted", return such errors as well, so the package's tests that make a lookup fail waited
15 s each. All integration tests of `processor/rule` passed, in 311 s. With the refusal marked where the reply is read
(D2) they pass in 217 s; PR #1209 measured 217 to 223 s before this change.

## The prototype of this design

The numbers above are from the first prototype, which waited around the whole triple writer. The prototype was then
changed to what the design now says: the code given in graph-ingest's wrapper (D2), the wait inside the triple writer's
attempt loop (D3), `ExecutionContext.Lifecycle` left alone (D3a) and any reply ending the outage (D4). With it, at
`8eabacbf` on 2026-12-31:

- The whole integration package of `processor/rule` passed in 234 s, the two cases and the load probe among it.
- The two cases passed in 5 of 5 runs.
- The load probe lost 0 of 3,000 for `add_triple` and 0 of 3,000 for `update_triple`, one run.

## The code after review round 1

The load probe on 2026-12-31, three runs of each action: 0 of 3,000 entities without the statement each time, no failed
action, and the `publish` ran once for each entity. The Warn that a wait has begun came 4 to 6 times in one restart,
within 4 ms: a stopping graph-ingest still answers the requests it holds, and each reply ends the outage.

## Attempts across an outage

A probe on a stand-in requester: four conditional writes meet a mismatch, the fifth read finds no responder, the next is
answered, the fifth write meets a mismatch, and a sixth would succeed. Remove and update gave the same:

| Where the wait is | Reads | Conditional writes | Result |
| --- | --- | --- | --- |
| inside the attempt loop (D3) | 6 | 5 | the last mismatch |
| around the whole triple writer | 7 | 6 | success, past the limit of five |

## How long graph-ingest is away

A probe on unchanged code at `db9c8ab5`: a store is filled, graph-ingest is stopped and started in the test process, and
an entity read is repeated every 10 ms until it is answered. Three rounds each; nats-server in Docker on the Mac's SSD.

| Entities stored | Statements each | Store | Inputs waiting | From the end of the stop to the first answer |
| --- | --- | --- | --- | --- |
| 22,002 | 5 | 26 MB | 0 | 141 to 149 ms |
| 22,002 | 20 | 90 MB | 0 | 453 to 470 ms |
| 22,002 | 5 | 26 MB | 20,000 | 157 to 212 ms |
| 100,000 | 5 | 121 MB | 0 | 630 to 638 ms |
| 300,000 | 5 | 361 MB | 0 | 1.82 to 1.87 s |

The stop itself took 1 to 3 ms, and 114 to 390 ms with inputs waiting. That is about 5 ms for each MB stored, so 15 s
would be reached near 3 GB; nothing above 361 MB was run. PR #1209 measured 137 ms for 20,000, 622 ms for 100,000 and
1.928 s for 300,000 entities of five statements. Not in these numbers: the start of an operating-system process, a
container or its image, and a slower disk.

## Consumers

Read on GitHub on 2026-12-31, default branches; none was run.

All three run graph-ingest and the rules in one program.

- semteams, `configs/flow-bootstrap.json`: the pack's only input is `ENTITY_STATES`; no `max_live_deliveries`.
  `cmd/semteams/main.go:259` builds the engine's `lifecycle.Manager`.
- semmachina, `internal/boot/components.go:55` and `:122`: the engine's `lifecycle.Manager`. Its pack's only input is
  `ENTITY_STATES` (`internal/rulepack/config.go`). It gives the pack a reconciler of its own,
  `crossSourceRuleReconciler` (`components.go:352-428`): one call reads the entity, writes the wanted statement, then
  clears each other source's statements of the group, one request each, at the revision of the write before. The engine
  sends it no revision (`processor/rule/builtin_reconcile.go:102-109`), so a call made again reads a fresh one, writes
  the same statement with the same request ID, and clears what is left. By reading, not run.
- semboids, `configs/flock.json`: the pack has a core NATS input, `boids.zone.events`, and runs beside graph-ingest in one
  program. Its message rate was not measured.

## The NATS client's buffer

A probe on 2026-12-31, nats.go v1.56.0 against the repository's pinned nats-server: `natsclient.Client.Subscribe` with
no option, as a `nats` input of the rules subscribes, with its handler held. Another connection publishes, both
connections are flushed, and `PendingLimits`, `Pending` and `Dropped` of the subscription are read.

| Published | Limits reported | Held | Dropped |
| --- | --- | --- | --- |
| 600,000 of 16 bytes | 500,000 messages, 67,108,864 bytes | 500,000 messages, 8,000,000 bytes | 100,001 |
| 80,000 of 1,024 bytes | the same | 65,536 messages, 67,108,864 bytes | 14,465 |

So both default limits hold, and what comes after is dropped and logged as `slow consumer`. They are this version's
defaults, which nats.go does not promise to keep. The probe is not committed, as it tests the library; the line logged
for a drop is held by `TestIntegration_ClientHandleErrorLogsObservedSlowConsumerDropCount`, which sets a limit of its own.

## Not run

- graph-ingest killed with a request in flight, or hung: by reading, that request times out and is commit-unknown.
- graph-ingest as a separate process: the tests stop and start it in the test process, on the rules' own connection.
- The lifecycle lookup of a rule's conditions, reconcile and workflow actions during an outage: by reading only, until
  the tests of task 1.3.
