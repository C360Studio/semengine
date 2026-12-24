# Tasks: batched-incoming-1016

Track: `design` (`design.md`). One PR. Gate per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The read (D1, D2, D3)

- [ ] 1.1 `Client.KeysByPrefixDirect` in `natsclient`, taking the bucket's name: the request, its completeness checks and
  the fallback, through one JetStream handle and under one deadline. Check: the `transport-client` scenarios, two
  same-named buckets holding different keys among them. The model test is generated, because the law is
  equality with a map and puts, deletes, purges and re-puts interact; each named case also runs on its own first.
- [ ] 1.2 `handleQueryIncoming` (`processor/graph-index/query.go:122`) calls it. Check: the `graph-index` scenarios; the
  package's existing tests pass unchanged.
- [ ] 1.3 Each new assertion is shown able to fail with `task mutate:check`; the results go in `notes/`.

## 2. What consumers read

- [ ] 2.1 READMEs of `natsclient` (the method, and when to use the listing) and `processor/graph-index` (the permitted
  subject), and the PR body's upgrade notes. Check: `task docs:check`.
- [ ] 2.2 The whole-stack timing is run again on the final code and posted on the PR.

## 3. Verify and land

- [ ] 3.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
- [ ] 3.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
- [ ] 3.3 Archive the change (`openspec archive batched-incoming-1016`) in one documents-only commit.
