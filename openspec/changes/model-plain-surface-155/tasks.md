# Tasks: model-plain-surface-155

Track: `design` (`design.md`). One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Resolution (D1, D2)

- [ ] 1.1 `Registry.Resolve` returns `""` for a name that is not a configured capability; `ResolveEndpoint` and
  `ResolveEndpointWithConfig` refuse it naming the capability; `ResolveEndpointWithConfig` resolves and validates
  once, and `ResolveEndpoint` calls it and discards the config (no third helper);
  `ResolveEndpointName`'s and the `Capability*` constants' comments stop describing the fallback. Premises:
  `model/registry.go:82-123`, `:225-236`, `:630-641`. Failing first: `TestResolve`'s unknown row
  (`registry_test.go:322`), `TestMinimalRegistry` (`:747`), `TestResolveEndpoint`'s missing-capability subtest
  (`:1000`), a `ResolveCapabilityTimeout` row for an unbound capability. Check: `go test -race ./model/`.

## 2. Removals (D3)

- [ ] 2.1 Remove `RegistryReader.ListCapabilities`, `Registry.ListCapabilities`, `HealthAwareRegistry` and
  `ComposeHealth` with their tests (`registry_test.go:490`, `health_test.go:28-70`). Check: `task build`,
  `go test -race ./model/`.

## 3. Watch (D4)

- [ ] 3.1 `model.Watch(ctx, watcher, apply) error`: an error naming a nil ctx, watcher or apply; `ctx.Err()` when
  the context ends; nil when the channel closes; the doc example waits for it. Premise: `model/watch.go:15-51`.
  Failing first: `TestWatch_NilArgs` asserts the three errors; the context and close tests assert the return, in
  `synctest`. `config`'s callers (`manager_lifecycle_integration_test.go:204`,
  `manager_lifecycle_adapter_integration_test.go:197`) check the return. Check: `go test -race ./model/ ./config/`.

## 4. Records

- [ ] 4.1 The `model` admission-ledger row's `contract`, `known_risks` and `proving_tests` record D1 to D4 and name
  the kept `RegistryReader` and `HealthPolicy` as framework API with their consumer callers. Check:
  `task ledger:check`.
- [ ] 4.2 The pull request body lists each change for the upgrade page, including the D1 disclosure naming
  semsource's `validateCapabilityRoles` and `TestCapabilityRoleCheckCatchesTheOriginalBug` (#1074).

## 5. Verify and land

- [ ] 5.1 `task verify` passes on a clean tree at the last code commit; the PR records the commit and result.
- [ ] 5.2 Another agent's approving review record names the head; `reviewed-by:` is in the PR body.
- [ ] 5.3 Archive the change (`openspec archive model-plain-surface-155`) in one documents-only commit.
