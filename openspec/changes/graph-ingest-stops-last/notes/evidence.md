# Evidence

Run on 2026-12-31 on a 12-core Mac, nats-server from the repository's pinned image, at `2d249375` plus the tests of task
1.1. The prototype is the change of task 1.2, applied only at build time (`go test -overlay`); it is in no commit. The
overlay, and the probe that counts entities, are local to that machine; their results are copied here.

## The issue's case

`go test -tags integration -run TestSmoke_RuleWritesWhenStoppedUnderLoad ./internal/smoke`: the nine graph components
and a pack named `alerts` with one `add_triple` rule, SIGTERM right after 3,000 matching entities were published, then a
second start.

| Code | Runs | Entities without the statement at the end |
| --- | --- | --- |
| unchanged | 5 | 871, 868, 867, 872, 871 |
| prototype | 9, one of them with the whole package | 0 in each |

In each of the first two runs the log had one `rule action failed` line for each missing entity, all "no responders".

The probe counted `ENTITY_STATES` just before SIGTERM and after the program had exited:

| Code | At SIGTERM: stored, with the statement | After the exit | Stop took |
| --- | --- | --- | --- |
| unchanged | 124, 27 | 1,164, 292 | 340 ms |
| unchanged | 136, 30 | 1,175, 304 | 344 ms |
| prototype | 118, 27 | 1,752, 182 | 254 ms |
| prototype | 127, 30 | 1,861, 209 | 270 ms |
| prototype | 125, 27 | 1,813, 194 | 264 ms |

So with the prototype the pack still wrote 155 to 179 statements after SIGTERM, and none failed. The rest of the 3,000
were written after the second start.

## The order

`TestComponentManagerStopsGraphIngestAfterTheComponentsThatWriteThroughIt` fails in all three cases on the unchanged
code, for example `rule, graph-ingest, alerts, store` where `rule, alerts, graph-ingest, store` is wanted, and passes
with the prototype.

## The other components

- With the prototype, all tests of `internal/smoke` (169 s) and of `service` (`-race -tags integration`) pass.
- By reading, not by a test of its own: the `Stop` of graph-index, graph-index-spatial, graph-index-temporal,
  graph-embedding, graph-clustering and graph-gateway ends its input and joins its own work. None waits for
  `ENTITY_STATES` to fall quiet. In the load test all of them but graph-embedding stop while graph-ingest still
  writes. graph-lexical follows the same bucket and already stopped before graph-ingest.
- semteams' names are from `configs/flow-bootstrap.json` on its default branch, read on GitHub. Its `agentic-model`,
  `agentic-tools` and `graph-gateway` sort before `graph-ingest`; its pack is `rule`.

## Not run

- No consumer's program was started.
- A stop whose time runs out while a pack still has work queued: by reading only.
- graph-embedding is in none of these stacks, since it needs a provider.
