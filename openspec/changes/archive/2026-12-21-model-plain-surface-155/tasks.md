# Tasks: model-plain-surface-155

Track: `design` (`design.md`). One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6.3-astra, high) at `sha256:0c09c5f006d0`, after the owner chose D1 A ("#155: A"):
  <https://github.com/C360Studio/semengine/pull/1072#issuecomment-7917320900>

## 1. Resolution (D1, D2)

- [x] 1.1 `Registry.Resolve` returns `""` for a name that is not a configured capability; `ResolveEndpoint` and
  `ResolveEndpointWithConfig` refuse it naming the capability; `ResolveEndpointWithConfig` resolves and validates
  once, and `ResolveEndpoint` calls it and discards the config (no third helper);
  `ResolveEndpointName`'s and the `Capability*` constants' comments stop describing the fallback. Premises:
  `model/registry.go:82-123`, `:225-236`, `:630-641`. Failing first: `TestResolve`'s unknown row
  (`registry_test.go:322`), `TestMinimalRegistry` (`:747`), `TestResolveEndpoint`'s missing-capability subtest
  (`:1000`), a `ResolveCapabilityTimeout` row for an unbound capability. Check: `go test -race ./model/`.

## 2. Removals (D3)

- [x] 2.1 Remove `RegistryReader.ListCapabilities`, `Registry.ListCapabilities`, `HealthAwareRegistry` and
  `ComposeHealth` with their tests (`registry_test.go:490`, `health_test.go:28-70`). Check: `task build`,
  `go test -race ./model/`.

## 3. Watch (D4)

- [x] 3.1 `model.Watch(ctx, watcher, apply) error`: an error naming a nil ctx, watcher or apply; `ctx.Err()` when
  the context ends; nil when the channel closes; the doc example waits for it. Premise: `model/watch.go:15-51`.
  Failing first: `TestWatch_NilArgs` asserts the three errors; the context and close tests assert the return, in
  `synctest`. `config`'s callers (`manager_lifecycle_integration_test.go:204`,
  `manager_lifecycle_adapter_integration_test.go:197`) check the return. Check: `go test -race ./model/ ./config/`.

- [x] 3.2 Review round 1 (REQUEST CHANGES, HIGH): a watch cancelled before its channel closes returns `ctx.Err()`
  and applies no update received after cancellation, whichever select arm runs. `Watch` checks `ctx.Err()` after
  each receive. Failing first: `TestWatch_CancelBeforeCloseReturnsContextError` and
  `TestWatch_CancelledWatchAppliesNoQueuedUpdate`; notes in `notes/3.2.md`. Check:
  `go test -race -count=50 -run '^TestWatch' ./model`.

## 4. Records

- [x] 4.1 The `model` admission-ledger row's `contract`, `known_risks` and `proving_tests` record D1 to D4 and name
  the kept `RegistryReader` and `HealthPolicy` as framework API with their consumer callers. Check:
  `task ledger:check`.
- [x] 4.2 The pull request body lists each change for the upgrade page, including the D1 disclosure naming
  semsource's `validateCapabilityRoles` and `TestCapabilityRoleCheckCatchesTheOriginalBug` (#1074).

## 5. Verify and land

- [x] 5.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
  `task verify` passed (`verify: ok`) on a clean tree at `2d61c92a`; notes for 1.1 to 3.1, with the mutation
  checks, are in `notes/1.1.md`.
- [x] 5.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
  APPROVE by codex (gpt-6.3-astra, high) at `43828389`, round 2:
  <https://github.com/C360Studio/semengine/pull/1072#issuecomment-7926158688>
- [x] 5.3 Archive the change (`openspec archive model-plain-surface-155`) in one documents-only commit.
