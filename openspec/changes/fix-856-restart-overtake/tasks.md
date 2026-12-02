# Tasks: fix-856-restart-overtake

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`, ruling Open Question
  3 of `design.md` (Open Questions 1 and 2 answered by the owner, 2 after the Fable read).
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 Probe at the pinned nats.go v1.55.0 with nats-server v2.15.3 and the pinned image: after the consuming
  process goes away holding input 1 unsettled, input 2, which it never received, is delivered first. Recorded in
  `notes/probe.md`; the last-delivery probe is carried in `notes/park-probe.md`.
- [ ] 2.2 Tests first, seen to fail on today's code: the restart test and its in-process twin of `design.md` "Proving
  tests" 1 and 2, beside `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck`
  (`processor/graph-ingest/settlement_integration_test.go:220`); each asserts `late_inputs_total` rose by one.
- [ ] 2.3 An input equal to the record is dropped; one below it is applied late (`keyed_ingest.go:274-289`,
  `entity_writes.go:179-247`) as the ADDED Requirements state; `semengine_graph_ingest_late_inputs_total` is
  registered on the injected registry. A late input checks the entity's presence before hierarchy inference and does
  not call `recordApplied`. Unit tests, hierarchy inference on and off (a birth is refused whatever the presence read
  saw): the newest input's redelivery is dropped, counted and reads nothing; a late input on a deleted entity is
  dropped, counted and writes no container; an equal-time set keeps the stored one; the message type is kept.
- [ ] 2.4 A generated check through the lane and the real record: generated inputs with distinct times per set,
  delivered in a generated order with repeated deliveries, leave the same (predicate, source) sets as in-order
  application; seed and completed checks recorded.
- [ ] 2.5 The graph-ingest README's guard paragraph and metrics table, and `docs/contract.md`'s disk-stream row, state
  late application, the new counter and the declared limits in `design.md` "Risks"; the README tells producers that
  after a restart statement time decides, not arrival, so each update needs a newer time.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
