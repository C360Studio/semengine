# Tasks: evidence-folder-collision-1043

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:181ac18865da`:
  <https://github.com/C360Studio/semengine/pull/1053#issuecomment-7806701654>

## 1. The change

- [x] 1.1 Test first, in `internal/harness/natsfixture/evidence_test.go`, without Docker: evidence for `TestRead/a/b`,
  `TestRead/a_b` and `TestRead/a_b` again under one root leaves three folders, all directly below the package's
  folder, and each `server.log` and `jetstream.json` still holds its own test's content. Check: it fails when the
  folder is reused.
  Evidence: `TestEvidenceOfEarlierFailuresIsKept`, run with the old reuse of the folder, failed on both files of the
  first two failures, each holding the third's content.
- [x] 1.2 `keepEvidence` creates its folder, with a random suffix when the name is taken; a failure to create it is
  logged as a write failure is today. Check: 1.1 passes; `task mutate:check` detects the fallback removed; the
  package's integration tests pass unchanged.
  Evidence: the test passes; with the fallback removed `task mutate:check` reports detection;
  `go test -tags integration ./internal/harness/natsfixture/` passes with no change to its test files.
- [x] 1.3 `docs/test-infrastructure.md` says when a folder carries the suffix and how to find a test's own. Check:
  `task docs:check`.
- [x] 1.4 Review round 1: the suffix also works for a name that fills or exceeds a file name's 255 bytes. The name
  before the suffix is cut to 200 characters, in `writeNewEvidence` and in `ownFolder`, which an explicit `Stop` uses.
  Check: `TestEvidenceOfEarlierFailuresIsKept` writes a 255-byte name twice and a 256-byte name once, and
  `TestOwnFolderFitsAFileName` covers the other path; both fail without the cut.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  APPROVE at `918cec1c` by codex (gpt-6.3-astra, medium):
  <https://github.com/C360Studio/semengine/pull/1053#issuecomment-7809532594>
- [x] 2.2 Archive: `openspec archive evidence-folder-collision-1043` in one commit that touches only `openspec/` and,
  for the review's wording note, `docs/test-infrastructure.md`. Check: `task spec:check`.
