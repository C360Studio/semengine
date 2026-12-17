# Tasks: unreadable-key-coalescer-825

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 In `processor/graph-index/damaged_integration_test.go`, replace
  `TestUnreadableKeyRemovalOutlastsCoalescedWrite` with `TestUnreadableKeySkipsTheCoalescer`, and correct the sentence
  naming it in `docs/admission-ledger.yaml`. Check: the new test fails with the unreadable key's write routed through
  the coalescer, and with its delete recorded as damage, with both outputs on the pull request; `task verify` passes.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive unreadable-key-coalescer-825` in one documents-only commit. Check:
  `task spec:check`.
