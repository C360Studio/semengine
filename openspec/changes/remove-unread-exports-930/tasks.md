# Tasks: remove-unread-exports-930

Track: `design` (`design.md`). One PR.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`).
  Hold: OPEN-Q proposal awaits owner approval

## 1. Removals

- [ ] 1.1 Remove `natsclient.Client.CreateStream`; tests that reached a refusal through it reach it through
  `EnsureStream` or are removed with it; the doc example and the developer and reviewer contract lines naming it
  are updated. Check: `task build`, `task test:unit`.
- [ ] 1.2 Remove `payloadregistry.Registry.Build`, the `Builder` type and `Registration.Builder`, and the GenericJSON
  builder that only `Build` ran. Check: `task build`, `task test:unit`.
- [ ] 1.3 Remove `graph.Provider` and `pkg/types.Keyable`, with the README and doc lines naming them. Check:
  `task build`.
- [ ] 1.4 Remove `message.BinaryStorable` and `message.BinaryContent`, and `StoreContent`'s binary-field check
  (`storage/objectstore/content.go:97-103`), with the `one binary field` case, the empty-binary-field subtest and the
  type `media` (`store_integration_test.go:204-257`); the other `StoreContent` tests stay unchanged (design D1).
  Check: `task build`, `task test:unit`, `task spec:check`.
- [ ] 1.5 Remove `config.SafeConfig.Update` and its README lines; its tests move to `Mutate` where `Mutate` does not
  already cover them. Check: `task test:unit`.
- [ ] 1.6 Remove `internal/resource`'s `Watcher.Run` and `IsAvailable` and the 10 `internal/timestamp` functions no
  production code calls. Check: `task build`, `task test:unit`.

## 2. Kept surface

- [ ] 2.1 `WaitForBucket` and `RequestWithRetryClassified` gain a line in `natsclient/README.md`; `WaitForBucket`
  gains a test that it returns a bucket created after the wait began, shown able to fail.
- [ ] 2.2 `Contracts`, `ListByDomain`, `Quick` and `Persistent` have a contract line (README or ledger `contract`
  field) and a test, each named in the pull request.

## 3. Records

- [ ] 3.1 The admission-ledger rows of each changed package record the removals. Check: `task ledger:check`.
- [ ] 3.2 The pull request body lists every removal for the upgrade page, and the matching boxes in #918 are ticked.

## 4. Verify

- [ ] 4.1 `task verify` passes on a clean tree at the last code-changing commit.

## 5. Archive

- [ ] 5.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
