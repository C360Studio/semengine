# Tasks: test-file-selection-1003

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:42fa5f48b886`:
  <https://github.com/C360Studio/semengine/pull/1009#issuecomment-7740668936>

## 1. The change

- [x] 1.1 `TestIntegrationChanged` gains planted cases, written first: a `_test.go` file of a package an integration
  package depends on (no integration tests of its own) runs nothing; a `_test.go` file of an integration package that
  another one imports runs only its own package and names the importer as skipped; a non-test file of that same
  package runs both; a `_test.go` file and a non-test file of one package together still reach the importers; a
  non-test helper file whose package imports `testing` reaches its importers; a deleted `_test.go` file runs only its
  own package. Check: the `_test.go`-only cases fail on the script of `main`, and the rest pass there.
  Evidence: on the script of `main`, `go test ./internal/harness/toolcheck -run TestIntegrationChanged -count=1` failed
  three cases, `a test file of an integration package another one imports`, `a test file of a package with no
  integration tests` and `a deleted test file`, each because the importers ran; the other three new cases passed.
- [x] 1.2 `scripts/integration-changed.sh` keeps the packages with only `_test.go` changes apart and matches them
  against the integration package itself, never its `Deps`. Its header comment says so. Check: every
  `TestIntegrationChanged` case passes; treating `_test.go` files as before fails the `_test.go`-only cases, and
  dropping them altogether fails the own-package case.
  Evidence: every case passes. With the `_test.go` match disabled, the three cases of 1.1 fail. With the own-package match
  removed, `a test file of an integration package another one imports` and `a deleted test file` fail.
- [x] 1.3 On the real tree, record what the script selects for a `natsclient/*_test.go` edit, a non-test `natsclient`
  edit and an `internal/harness/` helper edit, and the replay behind the proposal's table, in `notes/1.3.md`.
  Evidence: [notes/1.3.md](notes/1.3.md).
- [x] 1.4 `docs/testing.md`, "Integration tests", says what a changed test file reaches. Check: `task docs:check`;
  `task verify`.
  Evidence: `task verify` passed on a clean tree at `c5803f82`, and at `10444ee3` after merging `main`, each running all
  29 integration packages.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
  Done: codex (gpt-6.3-astra, high) APPROVE at `c5803f82`,
  <https://github.com/C360Studio/semengine/pull/1009#issuecomment-7742602690>.
- [x] 2.2 Archive: `openspec archive test-file-selection-1003` in one documents-only commit. Check:
  `task spec:check`.
