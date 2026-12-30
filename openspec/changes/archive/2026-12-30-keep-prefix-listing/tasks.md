# Tasks: keep-prefix-listing

One pull request, #1222 (`Closes #1017`). Line numbers are at `c2b3067b`, the merge of #1219. No task changes a gate
file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 2. The change

- [x] 2.1 Take `main` in once #1218 and #1219 have merged, and check the premises below again. Check: `task build`, and
  the changed line numbers corrected here.
- [x] 2.2 The kept listings, an unexported type in `processor/graph-ingest` that follows D2 and D3, with the time passed
  in. Check: `TestKeptListings` (generated histories of callers, verbs, filters, sizes, expiry and dropping against a
  reference model, seed recorded, each verb one request at a time) for two laws: no page uses a listing older than its
  caller's first page, and when every listing has at least two keys, all fit together and none expires, there are as
  many listings as first pages. Named cases run before it:
  a first page whose result is over the budget, a listing that expired, one dropped for room. `task mutate:check` with
  each part of the rule removed in turn.
- [x] 2.3 `listPrefixKeys` (`query.go:288-372`) uses it for a request with a cursor and lists for one without. Checks,
  each counting the listings at the bucket, seen to fail first: `TestStaggeredVerbsListOnceEach`, the ruling's order with
  both listings fitting and every listing held and released by the test (`prefixIDs` starts, `prefix` starts, `prefixIDs`
  ends and asks for its next page before `prefix` ends, and so on): one listing a verb;
  `TestIntegration_ContinuedPagesListOnce`, whole walks of `prefix`, `prefixIDs`, a pattern, and two walks of one verb at
  once (two listings), under `-race`; `TestFirstPageListsAgain`, an entity just written.
- [x] 2.4 The status loop (`readiness.go:157-163`) frees expired listings. Check: `TestExpiredListingIsFreed`, and
  `TestListingOverBudgetIsNotKept`: every page is answered and each one lists.
- [x] 2.5 The page promise with a kept listing. #821's `TestIntegration_PrefixPagesHoldEveryEntityThroughout` still
  passes, and `TestIntegration_WalkGoesOnAfterRestart` walks across a restart of graph-ingest. Deletes after the first
  page: `TestIntegration_PageAfterDeletes`, for both verbs, the empty page included.
- [x] 2.6 Cost on the built code, with the load average: the walks of the proposal's table, quiet and with every
  entity being overwritten, the number of listings, and the memory of the kept listing. Check: the table in
  `notes/2.6.md`; one listing for each walk under a minute, and a later page's median at most a quarter of `main`'s in
  the same run.
- [x] 2.7 The sentences this makes false or leaves out: `graph/query_prefix_types.go:27-36`, `:64-70` and `:86-93`,
  `query.go:243-247`, `processor/graph-ingest/README.md:252-260` (with the age, the budget and what happens past
  them), and graph-ingest's admission-ledger row. Check: `task docs:check`, `task ledger:diff`.

## 3. Close

- [x] 3.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [x] 3.2 Corrections of review round 1, at `5953dcae`: the integration tests' listing counter waits under the test's own
  context; the 21 wrong changes of 2.2 were run again on that commit and are listed one by one on #1222; the README says
  that each first page costs one listing, and when a later page lists again; the loop that drops listings for room has a
  `shortcut` comment. Check: the review record's round 2, and `task verify` on a clean tree at that commit.
- [x] 3.3 Archive the change and sync the specs, after the approving review record. Check: `task spec:check`.
