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
- The integration tests of `processor/rule`: 223 s unchanged. 433 s when every pack with graph integration, a lifecycle
  manager or a projection contract waits, because 14 tests and subtests start one without graph-ingest. 220 s when only
  packs with an action that writes the graph wait. With D3's condition, firing caps included, the times of the tests add
  up to 217 s: two tests reach the wait, both with graph-ingest running, 1 ms each. All pass in each.

## A firing cap reached before a restart

One entity rule with `rerun_on_recovery` and one `on_enter` publish; the pack runs until the action has reached its cap,
then restarts over the unchanged entity, with graph-ingest starting 2 s after it. One run each.

| Pack | Unchanged code, and a wait for writing actions only | Prototype with D3's condition |
| --- | --- | --- |
| integration on, `max_iterations: 1` | no `rule.action.capped` statement, one failed write | one statement, no failed write, `Start` 2.06 s |
| integration on, `max_iterations` omitted (cap 3) | the same | the same, 2.07 s |
| integration on, `max_iterations: 0` | no cap: published again | the same, and `Start` does not wait |
| integration off, `max_iterations: 1` | no statement, no failed write | the same, and `Start` does not wait |

At the cap nothing was published again in any run.

## Consumers

Read on GitHub on 2026-12-28, default branches; none was run.

- semteams, `configs/flow-bootstrap.json`: components `graph-ingest` and `rule` (pack `semteams`,
  `enable_graph_integration` on, entity input), one component manager. Its rule files hold lists that mix graph writes
  with its own action type `publish_agent`, in both orders, for example
  `configs/rules/create-change/01-coordinator-create-change-spawn.json`: `publish_agent`, then `add_triple`.
- semmachina (`4812ac1d`), `internal/boot/components.go`: the rule processor starts behind a separate step ("StepGraph,
  StepWorld, and StepRules"), after graph-ingest's. Its pack holds `lifecycle_transition` actions. Its tests that start
  the pack run graph-ingest first (`internal/testinfra/harness.go`).
- semteams (`6d329c7f`): `TestScheduledCronInflightAndCooldownContainment` runs a cron rule without graph-ingest, with
  `enable_graph_integration` off, so it does not wait.
- semboids (`b152b66d`), `configs/flock.json`: `graph-ingest` and `rule-processor` in one program, graph integration
  off. The pack waits for the `lifecycle_transition` of its rule `predator-cull`; every `publish` has
  `max_iterations: 0`. `startZoneRig` in `componentregistry/zonerules_integration_test.go` starts that pack without
  graph-ingest for two tests, each under a context of 90 s, so each starts 15 s later.
- semsource (`a8c7b84d`), semconnect (`d0d06e00`), bbops (`fab3b49f`): no code or configuration starts a rule processor.

Rules changed at a start, read at the same commits:

- semteams applies stored rules before it starts the components (`cmd/semteams/main.go`). Its agents can save a rule at
  any time (`internal/agentic/tools/executors/rules.go`), on a pack that always waits.
- semboids switches rules by `ApplyRules` from an HTTP request (`internal/api/service.go`), on a pack that waits for the
  `lifecycle_transition` of `predator-cull`, enabled in its rule file. semmachina changes no rule while it runs.
- `TestStoredGraphWriterMakesStartWait`: a stored rule that writes the graph, over a file rule that only publishes,
  makes `Start` wait, and so does a second one saved during the wait; both statements are stored (3 of 3 runs, `-race`).

## Found beside it

The stop order (#1210): a pack named `alerts` lost 808 to 861 of 3,000 writes at a stop under load in five runs, with
the prototype in place; a pack named `rule` lost none in three.
