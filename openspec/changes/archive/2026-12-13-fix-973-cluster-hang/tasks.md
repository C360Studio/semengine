# Tasks: fix-973-cluster-hang

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:e3a84f690621`:
  <https://github.com/C360Studio/semengine/pull/975#issuecomment-7673672757>

## 1. The fix

- [x] 1.1 In `runThreeNodeCluster`, count the two names other than the reporting server's own name in the leader's
  `JetStreamClusterPeers()`. Require exactly two remote peers, one leader, two distinct routes per node and current
  metadata on every node. Explain why the leader can omit itself. Keep the existing startup sequence, delivery
  assertions and verification plan. Premises: `internal/maxdelivery/runtime_integration_test.go:313-396`;
  `nats-server` v2.15.3 `jetstream_cluster.go:961-988`, `server.go:836-850`. Check: `-run TestThreeNodeCluster` under
  `-race -tags integration` passes 40 runs in a row and the shuffled package passes 5 runs; `task verify`.

- Evidence for 1.1: the fix is commit `4905bb5a`. On it, 40 of 40 targeted runs and 5 of 5 shuffled package runs
  passed; 60 instrumented runs of the same predicate passed, the seed leading in 4 (`notes/probe.md`). `task verify`
  on a clean tree at `4905bb5a` (load 6.7 at start, 3.9 at end, 12 cores): `verify: ok`, `internal/maxdelivery`
  integration 15.3 s.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `daaca6c1` by codex (gpt-6.3-astra, high): <https://github.com/C360Studio/semengine/pull/975#issuecomment-7674540513>
- [x] 2.2 Archive: `openspec archive fix-973-cluster-hang` in one documents-only commit. Check: `task spec:check`.
