# Tasks: fix-815-duplicate-pack-id

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Test first, seen to fail on today's code. In `service`, a composition of two enabled `rule-processor`
  instances built by the real `processor/rule` factory, sharing one `pack_id` and declaring no projection contracts:
  `NewComponentManager` (through `ConfigureFromServices`) fails naming the pack ID and both instances, and
  `ConfigureRulePackMutations` is never called.
- [ ] 2.2 The component manager's composition pass refuses the duplicate; `ConfigureRulePackMutations` loses its own
  duplicate check, and its duplicate test moves to construction.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
