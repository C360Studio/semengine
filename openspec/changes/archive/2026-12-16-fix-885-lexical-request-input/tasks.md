# Tasks: fix-885-lexical-request-input

One pull request. Premises are at base `5a6147e7`.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. The first version was ruled No at `sha256:5db188ef2778`:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7769383720>.
  The second was judged Yes at `sha256:d18829be7a66`; the review below then changed D1:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7769505249>.
  The third, this one, is judged by codex (gpt-6.3-astra, high) at `sha256:4693c4340ec9`:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7771784104>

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

### Review round 1

The record: <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7771556526>. Tasks 1.1 to 1.5 describe the
version it read; 1.6 to 1.8 change it.

- [x] 1.6 The added input names the `search` row's subject from `graph.QueryVerbs()` and no interface type
  (`processor/graph-lexical/component.go:101-121`; D3). Checks, seen to fail first: `TestLexicalBootsBesideTypedRequests`
  in `service` (through `NewComponentManager`, the review's reproduction and the typed client of the search) and
  `TestOneLexicalBesideTypedRequests` in `composition` (the first four rows of D3's table). `task mutate:check` detects
  the wildcard subject and the interface type, each put back alone. `TestDeclaresSearchInput`, the README and the spec
  delta name the same port.
- [x] 1.7 `requireRefused` checks the invalid class and every expected text on `DeclarePorts` too
  (`processor/graph-lexical/config_test.go:31-49`). Check: the review's mutant, `DeclarePorts` returning a bare error,
  is detected where it survived.
- [x] 1.8 Check: `task verify` passes on a clean tree. Passed at `249e9765`.

- Evidence: `notes/2.md`.

## 2. Review and archive

- [x] 2.1 `main` with PR #1007 merged into this branch, then another agent's review approves the head. Check: the
  record's URL. Approved by codex (gpt-6.3-astra, high) at `d1029d3e`:
  <https://github.com/C360Studio/semengine/pull/1024#issuecomment-7772708062>
- [x] 2.2 Archive: `openspec archive fix-885-lexical-request-input` in one documents-only commit, syncing the
  `graph-lexical` delta. Check: `task spec:check`.
