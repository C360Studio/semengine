# Tasks: evidence-folder-collision-1043

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 Test first, in `internal/harness/natsfixture/evidence_test.go`, without Docker: evidence for `TestRead/a/b`,
  `TestRead/a_b` and `TestRead/a_b` again under one root leaves three folders, all directly below the package's
  folder, and each `server.log` and `jetstream.json` still holds its own test's content. Check: it fails when the
  folder is reused.
- [ ] 1.2 `keepEvidence` creates its folder, with a random suffix when the name is taken; a failure to create it is
  logged as a write failure is today. Check: 1.1 passes; `task mutate:check` detects the fallback removed; the
  package's integration tests pass unchanged.
- [ ] 1.3 `docs/test-infrastructure.md` says when a folder carries the suffix and how to find a test's own. Check:
  `task docs:check`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive evidence-folder-collision-1043` in one commit that touches only `openspec/`.
  Check: `task spec:check`.
