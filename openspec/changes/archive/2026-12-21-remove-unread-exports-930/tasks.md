# Tasks: remove-unread-exports-930

Track: `design` (`design.md`). One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`). A judge approved `sha256:3cced8f68a6b` (PR #1069 comment
  7916743077); review round 1 found a consumer of `Registration.Builder`, so the changed proposal needed a new ruling.
  Approved under hold-my-beer by `Judged-by: codex (gpt-6.3-astra, high)` at `sha256:767ac0785abb` (PR #1069 comment
  7919453401).

## 1. Removals

- [x] 1.1 Remove `natsclient.Client.CreateStream`; tests that reached a refusal through it reach it through
  `EnsureStream` or are removed with it; the doc example and the developer and reviewer contract lines naming it
  are updated. Check: `task build`, `task test:unit`.
- [x] 1.2 Keep `payloadregistry.Registry.Build`, the `Builder` type and `Registration.Builder`, which semboids sets;
  the ledger `contract` field names them, and `TestRegistry_BuildPayload_Success` and
  `TestRegistry_RegisterPayload_BuilderOptional` test them. Check: a `Registration{Builder: ...}` literal builds.
- [x] 1.3 Remove `graph.Provider` and `pkg/types.Keyable`, with the README and doc lines naming them. Check:
  `task build`.
- [x] 1.4 Remove `message.BinaryStorable` and `message.BinaryContent`, and `StoreContent`'s binary-field check
  (`storage/objectstore/content.go:97-103`), with the `one binary field` case, the empty-binary-field subtest and the
  type `media` (`store_integration_test.go:204-257`); the other `StoreContent` tests stay unchanged (design D1).
  Check: `task build`, `task test:unit`, `task spec:check`.
- [x] 1.5 Keep `config.SafeConfig.Update`, which semsource's tests call (review round 1); its README line
  (`config/README.md`) and `TestSafeConfig_ValidationDuringUpdate` stay. Check: `task test:unit`.
- [x] 1.6 Remove `internal/resource`'s `Watcher.Run` and `IsAvailable` and the 10 `internal/timestamp` functions no
  production code calls. Check: `task build`, `task test:unit`.

## 2. Kept surface

- [x] 2.1 `WaitForBucket` and `RequestWithRetryClassified` gain a line in `natsclient/README.md`; `WaitForBucket`
  gains a test that it returns a bucket created after the wait began, shown able to fail.
- [x] 2.2 `Contracts`, `ListByDomain`, `Quick` and `Persistent` have a contract line (README or ledger `contract`
  field) and a test, each named in the pull request. `Quick`, `Persistent`: `pkg/retry/README.md`,
  `TestRetry_QuickConfig`, `TestRetry_PersistentConfig`. `Contracts`, `ListByDomain`: the `payloadregistry` ledger
  `contract` field, `TestContractsReturnsIndependentSortedCopies`, `TestRegistry_ListByDomain`.

## 3. Records

- [x] 3.1 The admission-ledger rows of each changed package record the removals. Check: `task ledger:check`.
- [x] 3.2 The pull request body lists every removal for the upgrade page, and the matching boxes in #918 are ticked.
  Ticked: the timestamp, registry-surface and no-user boxes; the others stay open, as #918's comment of this PR says.

## 4. Verify

- [x] 4.1 `task verify` passes on a clean tree at the last code-changing commit. Passed at `cb14bcdb` (exit 0).

## 5. Archive

- [x] 5.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
  Approving record: `Verdict: APPROVE` at `1b527256` (PR #1069 comment 7921645776).
