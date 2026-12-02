# Tasks: fix-830-redelivery-overtake

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Probe at the pinned nats.go v1.55.0 and nats-server v2.15.3, in graph-ingest's integration tests: an input
  negatively acknowledged with a delay on its last allowed delivery, and one left unacknowledged past its `AckWait`
  on its last delivery, are delivered no more, and the server publishes a max-deliveries advisory for each, which the
  `MAX_DELIVERY_EVENTS` stream records. A different result stops the change for a new ruling.
- [ ] 2.2 Test first, seen to fail on today's code. In `processor/graph-ingest`, input N of an entity fails once with
  a retryable error while N+1 and N+2 of the same entity, stream and generation, each carrying a different predicate,
  are queued on the same lane; N+2 comes back before N+1. After all three are applied, the entity holds all three
  predicates and nothing was counted as a dropped redelivery.
- [ ] 2.3 The lane keeps the sequences it sent back unapplied, as the modified Requirement states: an input above the
  lowest kept is negatively acknowledged with a requested delay of the consumer's `AckWait` through
  `DelayedDeliveryRetry`, logged and counted; a sequence leaves on apply, redelivery drop, terminate, or a last
  delivery. Tests cover an interrupted application, a last delivery, and another entity on the same lane that is
  applied without waiting.
- [ ] 2.4 The graph-ingest README's guard paragraph and metrics table, and `docs/contract.md`'s file-stream row,
  state the in-process guarantee, the new counter, and the restart limitation.
- [ ] 2.5 The restart limitation is filed as its own defect issue, linked from the pull request body as a follow-up
  and from this change's modified "Recovery on a file stream is redelivery" Requirement before the archive.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
