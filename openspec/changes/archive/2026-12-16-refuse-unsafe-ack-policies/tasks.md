# Tasks: refuse-unsafe-ack-policies

One pull request, #1049. Premises are at base `c885d1d0`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. An earlier version was approved at `sha256:6d5f123e7393`
  (<https://github.com/C360Studio/semengine/pull/1049#issuecomment-7786330589>); review round 1 changed what D2 costs.
  This version is judged by codex (gpt-6.3-astra, high) at `sha256:e79e4d6d611c`:
  <https://github.com/C360Studio/semengine/pull/1049#issuecomment-7787488169>

## 1. The change

- [x] 1.1 `processor/graph-ingest/config.go`, the input loop of `Validate`: refuse `ack_policy` `all` and `none`,
  naming the port and the policy (D1). Check, seen to fail first: `TestConfigRefusesAckPolicy`.
- [x] 1.2 `storage/objectstore/component.go`, `resolvePorts`: the same, on inputs only (D1). Check, seen to fail first:
  `TestComponentRefusesAckPolicy`.
- [x] 1.3 `composition`: `TestUnsafeAckPolicyRefused`, an error from the offline check for each component and policy.
  Check: seen to fail before 1.1 and 1.2.
- [x] 1.4 `TestIntegration_Settlement_LaterInputFinishesFirst` (graph-ingest): two entities in different lanes, the
  first held while the second is acknowledged; the first is still pending, then applied. Check: passes, and fails with
  `all` and with `none` when 1.1 is taken out.
- [x] 1.5 `TestFailedPublishStaysOwedAfterLaterSuccess` (objectstore): the first reference cannot be published, the
  second message succeeds; the first is still pending, then delivered again and published. Check: passes, and fails
  with `all` and with `none` when 1.2 is taken out.
- [x] 1.6 `processor/graph-ingest/README.md`, `storage/objectstore/README.md`, `storage/objectstore/doc.go` and the
  objectstore row of `docs/admission-ledger.yaml`: the rule. In each README also the upgrade steps in the
  proposal's order (D2): the warning to check `deliver_policy`, and what reading the stream again does to that
  component, comes before the step that deletes the consumer. graph-ingest's says older inputs can be applied late and
  bring back removed facts. Check: `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree. Passed at `4daad1df`.

- Evidence: `notes/1.md`.

### Review round 1

The record: <https://github.com/C360Studio/semengine/pull/1049#issuecomment-7787325148>. One blocking finding, on the
upgrade steps that 1.6 wrote.

- [x] 1.8 Reproduce it on the pinned server. Check: `notes/probe-interest.md`.
- [x] 1.9 Both READMEs, the proposal, the design and the pull request body: retention, unfinished work, publishers and
  the starting position are checked before the deletion, and an `interest` stream stops the operator there. Check: every
  copy of the steps is in the same order, and `task docs:check` passes.
- [x] 1.10 Check: `task verify` passes on a clean tree. Passed at `7fc56065`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved by codex (gpt-6.3-astra, high) at
  `56df3e84`: <https://github.com/C360Studio/semengine/pull/1049#issuecomment-7788189356>
- [x] 2.2 Archive: `openspec archive refuse-unsafe-ack-policies` in one documents-only commit, syncing both spec deltas.
  Check: `task spec:check`.
