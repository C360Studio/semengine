# Tasks: fix-830-redelivery-overtake

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Test first, seen to fail on today's code. In `processor/graph-ingest`, input N of an entity fails once with a
  retryable error while input N+1 of the same entity and stream, carrying a different predicate, is queued on the same
  lane: after N's redelivery applies, the entity holds N's predicate and N+1's, and N was not counted as a dropped
  redelivery.
- [ ] 2.2 A later input waits behind an unsettled one of its entity, stream and generation, as the modified
  Requirement states: it is negatively acknowledged after the consumer's `AckWait`, logged and counted; the wait ends
  on apply, redelivery drop, terminate, or a last delivery. Tests cover an interrupted application, a last delivery,
  and another entity on the same lane that does not wait.
- [ ] 2.3 The graph-ingest README's guard paragraph and metrics table describe the wait and the new counter.
- [ ] 2.4 The restart case (inputs delivered again after a restart in an order the server does not promise) is filed
  as its own issue and linked from the pull request.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
