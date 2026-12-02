# Tasks: fix-856-restart-overtake

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`, with Open Question 2
  of `design.md` answered.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [x] 2.1 Probe at the pinned nats.go v1.55.0 with nats-server v2.15.3 and the pinned image: after the consuming
  process goes away holding input 1 unsettled, input 2, which it never received, is delivered first. Recorded in
  `notes/probe.md`.
- [ ] 2.2 Test first, seen to fail on today's code: the restart test of `design.md` "Proving tests" 1, beside
  `TestIntegration_Settlement_ProcessKilledBetweenApplyAndAck` (`processor/graph-ingest/settlement_integration_test.go:220`).
- [ ] 2.3 A covered input is applied late (`keyed_ingest.go:274-289`, `entity_writes.go:179-247`) as the ADDED
  Requirements state; the counter `semengine_graph_ingest_late_inputs_total` is registered on the injected registry.
  Unit tests: exact redelivery keeps the revision, a late input on a deleted entity is dropped and counted, an
  equal-time set keeps the stored one, the message type is kept.
- [ ] 2.4 A generated check: any delivery order of generated inputs with distinct times per set gives the entity
  in-order application gives; seed and completed checks recorded.
- [ ] 2.5 The graph-ingest README's guard paragraph and metrics table, and `docs/contract.md`'s disk-stream row, state
  late application and the declared limits in `design.md` "Risks".

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
