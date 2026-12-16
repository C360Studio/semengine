# Tasks: check-catalog-owners-892

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `TestCatalogOwnersDeclareTheirBuckets` in `composition/owned_buckets_test.go`, sharing the registry that
  `TestOwnedBucketWriters` builds. Check: `task mutate:check` detects graph-clustering's declaration removed, a catalog
  row added for an owner the test does not register, and `COMMUNITY_SUMMARIES` declared.
- [ ] 1.2 The `AGENTS.md` row and the `.agents/rules-index.md` row say that the test covers every catalog owner and
  what stays review only. Check: `task ateam:doctor` (`AGENTS.md` under 24,000 bytes), `task docs:check`.
- [ ] 1.3 Merge `main` once PR #1027 and PR #1029 have landed. Check: `task verify` on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive check-catalog-owners-892` in one commit that touches only `openspec/`. Check:
  `task spec:check`.
