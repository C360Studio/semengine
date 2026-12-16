# Tasks: fix-885-lexical-request-input

One pull request. Premises are at base `5a6147e7`.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. The first version was ruled No at `sha256:5db188ef2778`:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7769383720>.
  This one is judged by codex (gpt-6.3-astra, high) at `sha256:d18829be7a66`:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7769505249>

## 1. The change

- [x] 1.1 `composition/lexical_test.go`, `TestTwoLexicalInstancesRefused`: with no `ports` and with an explicit
  watch-only block, two instances give one `request_subject_conflict` error, on the second, port `lexical_queries`;
  one gives none. Check: seen to fail before 1.2.
- [x] 1.2 `resolveConfig` adds the search input after the configured ones (`processor/graph-lexical/component.go:76-94`;
  D1, D2); `config.go` keeps its behaviour. Check, seen to fail first: `TestDeclaresSearchInput` (no `ports`,
  watch-only, a custom watch name, a watch named `lexical_queries`: `DeclarePorts` and the built component report the
  watch as configured and exactly one search input, names unique). `task mutate:check` detects the input not being
  added, and the name clash not being handled.
- [x] 1.3 `TestConfigRefusesPortsItDoesNotRead` gains the case of a watch beside a listed `lexical_queries`, refused
  naming it. Its other cases and `Validate` are unchanged. Check: the test passes before and after 1.2.
- [x] 1.4 `processor/graph-lexical/README.md` (its example stays as it is; the `ports` row and a paragraph say the
  component adds the search input, that it is not listed in a configuration, and that two instances are refused at
  boot) and `doc.go`. Check: `task docs:check`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `cbc3f16d`.

- Evidence: `notes/1.md`.

## 2. Review and archive

- [ ] 2.1 `main` with PR #1007 merged into this branch, then another agent's review approves the head. Check: the
  record's URL.
- [ ] 2.2 Archive: `openspec archive fix-885-lexical-request-input` in one documents-only commit, syncing the
  `graph-lexical` delta. Check: `task spec:check`.
