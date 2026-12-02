# Tasks: fix-842-consumer-docs

Gates per task: `task docs:check` for Markdown; `task verify` on a clean tree for a task that edits Go comments.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 `docs/contract.md`: drop the paused-client clause; say there is no parked-message metric yet; bring "Rules
  and entity workflows" up to alpha.9, including that a failed action is not retried; remove the graph gateway from
  what is left out; describe the stream lane's replace and timestamp rules; tell a caller how to read
  `index_not_ready`, `merge` and `damaged_entities`; state the platform ID's collision odds. Check:
  `task docs:check`.
- [ ] 2.2 `docs/repository-map.md`, `docs/boot.md`, `processor/rule/docs/examples.md`,
  `processor/graph-ingest/README.md` and `processor/rule/docs/operations.md` as the proposal lists. Check:
  `task docs:check`.
- [ ] 2.3 `pkg/lifecycle` doc comments: qualify restart recovery, say a `TransitionWith` mutator can run more than once,
  and drop the ADR-047, ADR-049 and ADR-068 citations; `natsclient` comments stop naming `processor/gated-dag`.
  Check: `task verify`.
- [ ] 2.4 Add a root `README.md`. Check: `task docs:check`.

## 3. Land

- [ ] 3.1 After the approving review record, archive the change in one documents-only commit. Check:
  `task spec:check`.
