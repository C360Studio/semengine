# Design: model-plain-surface-155

## Context

`model` was carried whole from the SemStreams pin (`8b99efe9`; ledger row `model`). #155 lists five items from the
2026-10-09 review; item 5, the half-open breaker, closed with #114. The rest, at `main` `de04db2b`:

- **Readers here.** Production reads `model` only through `component.Dependencies.ModelRegistry`
  (`component/dependencies.go:48`, a `RegistryReader`), set by `service/component_manager.go:234-237` and
  `config.Config.ModelRegistry` (`config/config.go:54`), and through `config.Manager.WatchModelRegistry`
  (`config/manager.go:284`). No component here calls a `RegistryReader` method.
- **Consumers** (local checkouts; semteams and semsource import `semengine/model`, semmachina `semstreams/model`):
  - semteams production calls `GetFallbackChain`, `GetEndpoint`, `GetCapability`, `GetMaxTokens`, `GetDefault`,
    `ListEndpoints`, `ResolveSummarization` (`internal/agentic/model/component.go:902`, `:935`, `:1097`;
    `internal/agentic/dispatch/intent_classifier.go:169-184`; `internal/agentic/loop/context_manager.go:104`,
    `graph_writer.go:245`, `component.go:470`), `ResolveEndpointName`, `ResolveCapabilityTimeout`
    (`intent_classifier.go:121`), and `HealthPolicy` with `NewRollingWindowBreaker`
    (`internal/agentic/model/component.go:41`, `:186`, `:761`, `:914`).
  - semsource calls `Registry.Resolve` (`config/config.go:331`, `:520`) and `ResolveEndpointWithConfig`
    (`cmd/semsource/embedder.go:40`); semmachina calls `ResolveEndpointWithConfig` (`internal/persona/spec.go:278`)
    and, in tests, `ResolveEndpoint` (`internal/mockmodel/client_test.go:286`).
  - None calls `ListCapabilities`, `ComposeHealth`, `HealthAwareRegistry` or `model.Watch`. Neither does the pin
    outside `model` (pin tarball searched; its only `model.Watch` reader is `config/manager_test.go`).
- **Three resolutions.** `ResolveEndpoint` (`model/registry.go:82-97`); `ResolveEndpointWithConfig` (`:115-123`),
  which calls `ResolveEndpoint` and then resolves the name again; `ResolveEndpointName` (`:225-236`), whose comment
  says its endpoint-first probe exists because `Resolve` maps any unknown name to `Defaults.Model` (`:630-641`).
- **The fallback's cost.** semsource's `validateCapabilityRoles` (`config/config.go:503-514`) exists because "every
  shipped config came to route query_classification and answer_synthesis to the embedder via defaults.model".
  The pin's adapters resolve LLM capabilities the same way (`processor/graph-query/component.go:426`, `:459`).
- **Health layer.** `HealthAwareRegistry` and `ComposeHealth` (`model/health.go:173-200`) join a reader and a
  `HealthPolicy`; only `model/health_test.go:28-70` calls them.
- **Watch.** `model.Watch` (`model/watch.go:35-51`) says it "never panics", yet a nil ctx panics at
  `ctx.Done()`; a nil watcher or apply returns silently (`TestWatch_NilArgs`, `watch_test.go:26`); its example starts
  a goroutine nobody waits for (`:21-27`). The `background-work` spec makes `Run(ctx) error` the preferred shape and
  requires a nil context refused at the call (`openspec/specs/background-work/spec.md:24-32`, `:79-95`).

No capability spec names these symbols; `config-manager` (`spec.md:34`) runs `model.Watch` and still holds.

## Goals / Non-Goals

- Goal: one resolution with an unbound capability refused, no surface nothing reads, and a `Watch` that follows
  `background-work`.
- Non-goal: folding endpoint health into the registry (D3), the `Capability*` constants, `EndpointConfig`'s
  provider fields, `Defaults.Capability`, the breaker, the HTTP client. These are inherited shapes, optional under
  Bounded port scope, and semteams reads them.

## Decisions

### D1. An unbound capability resolves to nothing (recommended)

- **Option A (recommended).** `Resolve` returns `""` for a name that is not a configured capability.
  `ResolveEndpoint`/`WithConfig` refuse it, naming the capability. `ResolveCapabilityTimeout` then skips the endpoint
  level for it. `ResolveSummarization` and `GetDefault` keep their own explicit default. Cost: a few lines and the
  tests asserting the fallback (`registry_test.go:322`, `:747`, `:1000-1011`). Blast radius: every consumer of
  `Resolve`; signatures unchanged. Forecloses: routing an unbound capability by default.
- **Option B.** Keep the fallback. Cost: none now; keeps the misroute semsource had to guard against.

Owner's choice: A, with disclosure (owner's words relayed by the coordinator: "#155: A"; issue #1074).

Adopter seam: a deployment whose code resolves a capability it never bound now gets an error at resolution, naming
the capability; the fix is to bind it in `model_registry.capabilities`. Disclosed: semsource's
`validateCapabilityRoles` (`config/config.go:528-560`) reads `""` as unbound and skips it, so a registry binding only
`embedding` with `defaults.model` an embedder, refused today (`TestCapabilityRoleCheckCatchesTheOriginalBug`,
`config/capability_role_test.go:57-88`), passes after D1; semsource refuses an unbound chat capability itself when
it upgrades.
semteams resolves its unbound `intent_classification` through its own `GetDefault` fallback, so its call is
unchanged. `ResolveCapabilityTimeout` then applies semteams' own default, not the default endpoint's
`request_timeout`.

### D2. Both endpoint lookups stay, over one resolution (recommended)

- **Option A (recommended).** `ResolveEndpointWithConfig` resolves and validates once; `ResolveEndpoint` calls it
  and discards the config. No third helper. Blast radius: `model` only.
- **Option B.** Remove `ResolveEndpoint`. semmachina's tests move to `ResolveEndpointWithConfig` when it migrates.

`ResolveEndpointName` stays (semteams production; the pin's agentic-loop); its comment loses the fallback premise.

### D3. Remove what nothing reads; keep what semteams reads

`ListCapabilities` (interface and method), `HealthAwareRegistry` and `ComposeHealth` go with their tests.
`RegistryReader`'s other eight methods and `HealthPolicy` stay, and the ledger `contract` names them as framework API
with the consumer calls above. Folding health into the registry would break semteams' model component and its
`WithHealthPolicy` option, with no reader asking for it.

### D4. Watch takes the Run shape (recommended)

- **Option A (recommended).** `Watch(ctx, watcher, apply) error`. It returns an error naming a nil ctx, watcher or
  apply before reading anything, `ctx.Err()` when the context ends, and nil when the channel closes. The example runs
  it on a goroutine the caller waits for (an `errgroup` or `WaitGroup`). Proof: `synctest` tests for each return,
  `TestWatch_NilArgs` asserting the errors. Blast radius: `model`, `config`'s three test callers.
- **Option B.** Remove `Watch` and `Watcher`; callers range over `WatchModelRegistry()`. Rewrites the
  `config-manager` scenario.

## Risks / Trade-offs

- D1 changes behaviour without a compile error. A consumer branch not on `main` that relies on the fallback sees
  an error at resolution, which names the capability; the upgrade list in the pull request body names it.

## Migration Plan

None for stored state. The pull request body lists each change for the upgrade page.

## Open Questions

- D1: answered, A with disclosure (owner, "#155: A"; #1074).
- D2: keep both lookups over one resolution (recommended), or remove `ResolveEndpoint`. By approval.
- D4: `Watch` returns an error (recommended), or remove `Watch`. By approval.
