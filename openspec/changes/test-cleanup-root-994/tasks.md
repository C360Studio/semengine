# Tasks: test-cleanup-root-994

One pull request. Each code task ends with `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The check and the places

- [ ] 1.1 The check counts a cleanup-root limit outside the three places the proposal names. Check: the sensitivity test
  refuses one in a test body, one in a helper a body also calls, and one in an argument of a deferred call, and passes
  one in each of the three places. In one `*testing.M` function holding the same limit before and after the `m.Run()`
  assignment, it reports only the first. On the real tree it names the places `notes/1.1.md` lists, less the 27 that
  stay as cleanup and the 8 already marked.
- [ ] 1.2 Every place outside `service` takes the form of its case. Before a limit goes, the awaited call is read for a
  shorter limit of its own that would let wrong code pass. Check: `notes/1.1.md` gives each place's final form.
- [ ] 1.3 `service`, in a commit of its own, the same way.
- [ ] 1.4 `ownDeadlineRecord` is empty; `docs/testing.md`, `.agents/rules-index.md` and the two SemEngine contracts say
  what the check sees. `docs/testing.md` also adds the stop right after `m.Run()` to the cleanup row, and names the
  eight hour-long stops (seven packages' helpers and graph-ingest's fixture) as its exceptions, with the reason.
  Check: `task docs:check`, `task ateam:doctor`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive in one documents-only commit. Check: `task spec:check`.
