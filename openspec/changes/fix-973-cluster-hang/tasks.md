# Tasks: fix-973-cluster-hang

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The fix

- [ ] 1.1 In `runThreeNodeCluster`, count the two names other than the reporting server's own name in the leader's
  `JetStreamClusterPeers()`. Require exactly two remote peers, one leader, two distinct routes per node and current
  metadata on every node. Explain why the leader can omit itself. Keep the existing startup sequence, delivery
  assertions and verification plan. Premises: `internal/maxdelivery/runtime_integration_test.go:313-396`;
  `nats-server` v2.15.3 `jetstream_cluster.go:961-988`, `server.go:836-850`. Check: `-run TestThreeNodeCluster` under
  `-race -tags integration` passes 40 runs in a row and the shuffled package passes 5 runs; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-973-cluster-hang` in one documents-only commit. Check: `task spec:check`.
