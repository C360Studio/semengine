# Tasks: test-file-selection-1003

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `TestIntegrationChanged` gains planted cases, written first: a `_test.go` file of a package an integration
  package depends on (no integration tests of its own) runs nothing; a `_test.go` file of an integration package that
  another one imports runs only its own package and names the importer as skipped; a non-test file of that same
  package runs both; a `_test.go` file and a non-test file of one package together still reach the importers; a
  non-test helper file whose package imports `testing` reaches its importers; a deleted `_test.go` file runs only its
  own package. Check: the `_test.go`-only cases fail on the script of `main`, and the rest pass there.
- [ ] 1.2 `scripts/integration-changed.sh` keeps the packages with only `_test.go` changes apart and matches them
  against the integration package itself, never its `Deps`. Its header comment says so. Check: every
  `TestIntegrationChanged` case passes; treating `_test.go` files as before fails the `_test.go`-only cases, and
  dropping them altogether fails the own-package case.
- [ ] 1.3 On the real tree, record what the script selects for a `natsclient/*_test.go` edit, a non-test `natsclient`
  edit and an `internal/harness/` helper edit, and the replay behind the proposal's table, in `notes/1.3.md`.
- [ ] 1.4 `docs/testing.md`, "Integration tests", says what a changed test file reaches. Check: `task docs:check`;
  `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive test-file-selection-1003` in one documents-only commit. Check:
  `task spec:check`.
