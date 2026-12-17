# Tasks: test-cleanup-root-994

One pull request. Each code task ends with `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:c37495cd5d1c`:
  <https://github.com/C360Studio/semengine/pull/1063#issuecomment-7814667062>

## 1. The check and the places

- [x] 1.1 The check counts a cleanup-root limit outside the three places the proposal names. Check: the sensitivity test
  refuses one in a test body, one in a helper a body also calls, and one in an argument of a deferred call, and passes
  one in each of the three places. In one `*testing.M` function holding the same limit before and after the `m.Run()`
  assignment, it reports only the first. On the real tree it names the places `notes/1.1.md` lists, less the 27 that
  stay as cleanup and the 8 already marked.
- [x] 1.2 Every place outside `service` takes the form of its case. Before a limit goes, the awaited call is read for a
  shorter limit of its own that would let wrong code pass. Check: `notes/1.1.md` and `notes/1.2.md` give each place's
  final form.
- [x] 1.3 `service`, in a commit of its own, the same way.
- [x] 1.4 `ownDeadlineRecord` is empty; `docs/testing.md`, `.agents/rules-index.md` and the two SemEngine contracts say
  what the check sees. `docs/testing.md` also adds the stop right after `m.Run()` to the cleanup row, and names the
  eight hour-long stops (seven packages' helpers and graph-ingest's fixture) as its exceptions, with the reason.
  Check: `task docs:check`, `task ateam:doctor`.
- [x] 1.5 Review round 1: the check resolves `m` to the `*testing.M` parameter it names, in function literals too, and
  recognises a cleanup helper called with explicit type arguments. Check: the sensitivity test's cases for both;
  `notes/1.1-mutations.md`. Record:
  <https://github.com/C360Studio/semengine/pull/1063#issuecomment-7816311446>

Evidence: `notes/1.1.md` (the places), `notes/1.1-mutations.md` (the check shown able to fail) and `notes/1.2.md` (the
final forms and the shorter limits looked for). The `task verify` result is in the pull request description.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL.
  <https://github.com/C360Studio/semengine/pull/1063#issuecomment-7817230537>
- [x] 2.2 Archive in one documents-only commit. Check: `task spec:check`.
