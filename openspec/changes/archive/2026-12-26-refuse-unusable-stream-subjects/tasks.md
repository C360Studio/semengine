# Tasks: refuse-unusable-stream-subjects

One pull request. Premises are at `main` `321d46e7`; task 1.1 reads them again after PR #1178 merges. No task changes a
gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 Merge `main` with PR #1178 in it and read the premises again. Check: an entry without subjects for `LOGS`
  resolves to `logs.>`; any difference from `design.md` is in `notes/1.md`.
- [x] 1.2 `planStreams` (`config/stream_bounds.go`): the check of D1, D2 and D4. Check, seen to fail first:
  `TestConfigValidate_RefusesUnusableSubjectLists`, `TestConfigValidate_RefusesOverlappingStreams`,
  `TestConfigValidate_ListsEverySubjectFault` and `TestEnsureStreams_UnusableSubjectsFailBeforeAnyJetStreamCall`.
- [x] 1.3 The verdict against the server. Check: `TestStreamSubjectGrammarMatchesTheServer`, a unit test over every
  subject of up to three parts from a fixed set and every pair of the valid ones, against `server.IsValidSubject` and
  `server.SubjectsCollide`; `TestSubjectListVerdictsMatchTheServer`, the D1 table on a real server.
- [x] 1.4 What must stay accepted (D3), on a real server: `TestEnsureStreams_SubjectsThatDependOnTheLiveStream`.
  Check: it passes before and after 1.2.
- [x] 1.5 `composition`: `TestUnusableStreamSubjectsRefused`. Check: seen to fail first.
- [x] 1.6 Each new branch shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.7 `config/README.md` § Streams: replace a narrower subject with the wider one, never list both, also for two
  ports of an archival stream; what is refused, and what is not and why. `config/doc.go` § Streams, the `planStreams`
  and `Subjects` comments, the `config` row of `docs/admission-ledger.yaml`. Check: `task docs:check`.
- [x] 1.8 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1181#issuecomment-8109446876>.
- [x] 2.2 Archive: `openspec archive refuse-unusable-stream-subjects` in one documents-only commit, syncing the spec
  delta. Check: `task spec:check`.
