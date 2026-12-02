# Tasks: fix-856-restart-overtake

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`, after the Fable read
  of this change, which decides Open Question 2 as the owner answered it and reads Open Question 3 (Open Question 1
  answered by the owner).
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 Probe at the pinned nats.go v1.55.0 with nats-server v2.15.3 and the pinned image: after the consuming
  process goes away holding input 1 unsettled, input 2, which it never received, is delivered first. Recorded in
  `notes/probe.md`.
- [ ] 2.2 Test first, seen to fail on today's code: the restart test of `design.md` "Proving tests" 1, beside
  `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck` (`processor/graph-ingest/settlement_integration_test.go:220`);
  it also asserts `late_inputs_total` rose by one.
- [ ] 2.3 A covered input is applied late (`keyed_ingest.go:274-289`, `entity_writes.go:179-247`) as the ADDED
  Requirements state; the counter `semengine_graph_ingest_late_inputs_total` is registered on the injected registry.
  A late input checks the entity's presence before hierarchy inference and does not call `recordApplied`. Unit tests,
  hierarchy inference on and off (a birth is refused whatever the presence read saw): exact redelivery keeps the
  revision, a late input on a deleted entity is dropped, counted and writes no container, an equal-time set keeps the
  stored one, the message type is kept.
- [ ] 2.4 A generated check: any delivery order of generated inputs with distinct times per set leaves the same
  (predicate, source) sets as in-order application; seed and completed checks recorded.
- [ ] 2.5 Order with #853, as Open Question 2 was answered. Under (a): the PR body adds `Closes #830`, the restart
  test's in-process twin (a retryable failure of N while N+1 applies) is added to 2.2, #853's still-valid restart and
  contract docs and any probe evidence it needs are carried here, and this change's deltas stay
  against today's Requirements. Under (b) or (c): this branch merges `origin/main` after #853 merges, the deltas are
  rewritten against #853's archived Requirements, and under (b) the wait is removed with its tests adjusted.
- [ ] 2.6 The graph-ingest README's guard paragraph and metrics table, and `docs/contract.md`'s disk-stream row, state
  late application, the new counter and the declared limits in `design.md` "Risks".

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
