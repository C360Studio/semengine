# Tasks: fix-885-lexical-request-input

One pull request. Premises are at base `5a6147e7`.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `composition/lexical_test.go`, `TestTwoLexicalInstancesRefused`: two instances give one
  `request_subject_conflict` error, on the second, port `lexical_queries`; one gives none. Check: seen to fail before 1.2.
- [ ] 1.2 `lexical_queries` in `DefaultConfig` and required by `Validate` (`processor/graph-lexical/config.go:53`,
  `:88-95`; D1, D2, D3). Check, seen to fail first: `TestConfigRequiresQueriesPort` (default holds it; missing,
  optional, other subject, no interface, retries, a timeout of its own and twice are each refused naming it, at
  construction and by `DeclarePorts`). `task mutate:check` detects the required-input comparison being dropped.
- [ ] 1.3 `TestConfigRefusesPortsItDoesNotRead` and its siblings in `config_test.go` list the new input where the case
  is about another one, so each still fails for its own reason. Check: each case's expected text names its own port.
- [ ] 1.4 `processor/graph-lexical/README.md` (configuration example, the `ports` row, what a configuration written
  before this must add, why two instances are refused) and `doc.go`. Check: `task docs:check`; the README's example
  builds in a test.
- [ ] 1.5 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 `main` with PR #1007 merged into this branch, then another agent's review approves the head. Check: the
  record's URL.
- [ ] 2.2 Archive: `openspec archive fix-885-lexical-request-input` in one documents-only commit, syncing the
  `graph-lexical` delta. Check: `task spec:check`.
