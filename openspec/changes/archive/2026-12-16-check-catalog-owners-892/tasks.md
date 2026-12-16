# Tasks: check-catalog-owners-892

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `TestCatalogOwnersDeclareTheirBuckets` in `composition/owned_buckets_test.go`, sharing the registry that
  `TestOwnedBucketWriters` builds. Check: `task mutate:check` detects graph-clustering's declaration removed, a catalog
  row added for an owner the test does not register, and `COMMUNITY_SUMMARIES` declared.
- [x] 1.2 The `AGENTS.md` row and the `.agents/rules-index.md` row say that the test covers every catalog owner and
  what stays review only. Check: `task ateam:doctor` (`AGENTS.md` under 24,000 bytes), `task docs:check`.
- [x] 1.3 Merge `main` once PR #1027 and PR #1029 have landed. Check: `task verify` on a clean tree.
- [x] 1.4 Review round 1: the test reads outputs as `Registry.Declare` resolves them, and refuses a declared bucket the
  catalog gives to another owner, a concrete configuration bucket included. Check: a probe owner that also declares a
  configuration bucket, or `COMMUNITY_SUMMARIES` by pointer or by value, fails the test; one that declares its own
  bucket by pointer passes.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1030#issuecomment-7779603681>.
- [x] 2.2 Archive: `openspec archive check-catalog-owners-892` in one commit that touches only `openspec/`. Check:
  `task spec:check`.
