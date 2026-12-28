# Evidence

Run on 2026-12-28 on a 12-core Mac, Go 1.27.5, nats-server from the repository's pinned image, at `8c6ce22f` plus the
two tests of commit `0b73898c`. The prototype is the wait of the design, applied only at build time (`go test
-overlay`); it is in no commit. The probe files are local to that machine; their results are copied here.

## The two cases

`go test -tags integration -count=5 -run 'TestSmoke_RuleWrites|TestSmoke_NewRule' ./internal/smoke/`

| Test | Unchanged code | With the prototype |
| --- | --- | --- |
| `TestSmoke_RuleWritesForInputsWaitingAtStart` | fails 5 of 5: 8 of 20 without the statement each time | passes 5 of 5 |
| `TestSmoke_NewRuleWritesForStoredEntities` | fails 5 of 5: 8, 8, 8, 8 and 16 of 20 | passes 5 of 5 |

With the wait limited to packs that can write the graph (D3), both pass 3 of 3 more.

## Deployments

graph-ingest and the rule processor in one test process on a connection each, 20 matching entities, an `add_triple`
rule. Each line was the same in two runs.

| Deployment | Unchanged code: entities with the statement | Prototype |
| --- | --- | --- |
| rule processor starts, graph-ingest 2 s later | 0 of 20 | 20 of 20, `Start` returned after about 2.1 s |
| rule processor starts, graph-ingest 17 s later | 0 of 20 | 0 of 20: the 15 s limit passed, one Warn, then as today |
| graph-ingest stopped, 20 inputs published, graph-ingest started, the rules running throughout | 12 of 20 | 12 of 20 |
| no graph-ingest | `Start` took 12 and 17 ms | `Start` took 15.0 s and succeeded |

## Times

- The wait in the smoke stack, all components in one process: 169 ms and 103 ms (two starts).
- graph-ingest's own `Start` over stored entities of five statements each: 137 ms for 20,000, 622 ms for 100,000,
  1.928 s for 300,000 (one run).
- The integration tests of `processor/rule`: 223 s unchanged. 433 s when every pack with graph writes switched on
  waits, because 14 tests and subtests start one without graph-ingest. 220 s with D3's condition. All pass in each.

## Consumers

Read on GitHub on 2026-12-28, default branches; none was run.

- semteams, `configs/flow-bootstrap.json`: components `graph-ingest` and `rule` (pack `semteams`,
  `enable_graph_integration` on, entity input), one component manager. Its rule files hold lists that mix graph writes
  with its own action type `publish_agent`, in both orders, for example
  `configs/rules/create-change/01-coordinator-create-change-spawn.json`: `publish_agent`, then `add_triple`.
- semmachina, `internal/boot/components.go`: the rule processor starts behind a separate step ("StepGraph, StepWorld,
  and StepRules"), after graph-ingest's.

## Found beside it

The stop order (#1210): a pack named `alerts` lost 808 to 861 of 3,000 writes at a stop under load in five runs, with
the prototype in place; a pack named `rule` lost none in three.
