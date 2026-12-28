# Tasks: rules-wait-for-graph-ingest

One pull request, #1209. Premises are at base `8c6ce22f`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. An earlier version was judged at `sha256:8bfed8fd58c9`; the first code review changed it. Judged by codex
  (gpt-6.3-astra, high) at `sha256:8fca8ccebcf0`:
  <https://github.com/C360Studio/semengine/pull/1209#issuecomment-8158871322>

## 1. The change

- [x] 1.1 Both cases of the issue as tests that boot the stack in a child process, seen to fail on the unchanged code:
  `TestSmoke_RuleWritesForInputsWaitingAtStart` and `TestSmoke_NewRuleWritesForStoredEntities` in `internal/smoke`.
  Check: `notes/evidence.md`, "The two cases".
- [x] 1.2 `processor/rule`: `Start` waits for graph-ingest before any input opens (D1 to D6). Check: the tests of
  1.1 and of the table below pass. All were seen to fail first but two, which `notes/1.md` names: the control
  `TestStartWithoutGraphWritesAsksNothing`, and `TestStoredGraphWriterMakesStartWait`, added when the wait existed.
  Mutants show that both can fail.
- [x] 1.3 The new assertions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 Documents, only what is then false or missing: `processor/rule/docs/operations.md` (the steps of a start, and
  the troubleshooting row), `entity-watching.md` ("Starting and stopping", the two `startup_*` rows),
  `configuration.md` (the same rows, and `enable_graph_integration`: a pack that only publishes can wait),
  `docs/contract.md` ("A failed action is not retried": what the start now prevents, and that writes are still lost when
  graph-ingest answers after the limit or restarts alone), the doc comment of `Processor.Start`, and the ledger row of
  `processor/rule`. `docs/power-loss.md` needs no change: its row on rules after a reset is true once a start loses no
  write. Check: `task docs:check`, `task ledger:diff`.
- [x] 1.5 The pull request body carries the release note. Check: the body.
- [x] 1.6 Check: `task verify` passes on a clean tree. Passed at `0e0c1a8c`, as its two groups `checks` and
  `integration` side by side.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record on the pull request:
  <https://github.com/C360Studio/semengine/pull/1209#issuecomment-8159916348>
- [x] 2.2 Archive in one documents-only commit, syncing the spec deltas. Check: `task spec:check`.

## Tests the tasks name

| Behaviour | Test drives |
| --- | --- |
| both cases | the two tests of 1.1 |
| D2 | table of errors: no responders, not connected, a timeout and a transient refusal are no answer; a success and `entity_not_found` are; the probe's ID is a valid entity ID |
| D1, D2 | a processor started over a stored matching entity while the entity verb has no responder, then refuses as not started: no rule fires and `Start` has not returned; once graph-ingest answers, the rule fires once |
| D1, other inputs | the same with a message waiting on a stream: it is not taken before the answer |
| D3 | table. Waits: each writing action type in each list; with graph integration on, a product type, and `publish` and `update_kv` with `max_iterations` omitted and 1. Does not wait: a disabled rule; `publish` and `update_kv` with integration off, with `max_iterations: 0`, and in a cron rule |
| D3, a cap reached before a restart | a rule with `rerun_on_recovery` and one `on_enter` publish, `max_iterations: 1`: it publishes once and its record is saved; the processor restarts over the unchanged entity with graph-ingest held back. `Start` waits; once graph-ingest answers, the entity holds `rule.action.capped` once and nothing is published again |
| D4, D5 | no responder and a short limit: `Start` succeeds, one Warn names the pack, the limit and the measured time, the start is counted once, and a publish rule fires; a start that is answered or given up is not counted |
| D6 | a stored rule that writes the graph, over a file rule that only publishes: `Start` waits; so does a second one saved during the wait; both statements are stored |
| ended context | the start's context ends during the wait: `Start` fails as transient and holds nothing |
