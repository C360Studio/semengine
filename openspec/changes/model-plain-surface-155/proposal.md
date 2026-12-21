# Proposal: model-plain-surface-155

Approved-by:

Track: `design`. Exported surface changes in `model`, with its callers in `config`; no capability spec changes
(`design.md`, Context). Closes #155. Milestone `v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A capability the registry does not bind resolves to nothing, and asking for its endpoint is an error**
  (`design.md`, D1). Today an unbound name quietly routes to the default model, which once sent semsource's
  answer and classification calls to its embedder. An operator who relied on that must now bind the capability.
  Recommended: change it. The other choice keeps the quiet fallback.
- **The two endpoint lookups stay, and share one resolution** (D2): the one that also returns the endpoint's
  settings is what semsource, semmachina and the embedding guide use; the short one is in semmachina's tests.
  Recommended: keep both. The other choice removes the short one.
- **Removed, as nothing reads them** (D3): the registry's list of capability names, and the wrapper that joins a
  registry and an endpoint health tracker into one value. No code here, no consumer, and no consumer adapter at the
  SemStreams pin calls either.
- **Kept, because a consumer calls them** (D3): the nine-method registry reader components receive (semteams calls
  seven of its methods in production) and the endpoint health tracker (semteams' model component).
- **The registry watch refuses a missing context, watcher or callback with an error and says why it stopped**
  (D4), and its example shows the caller waiting for it to end. Recommended: change it. The other choice removes
  the watch, since no consumer calls it.

## Why

beta.1 means SemEngine stops breaking its consumers, so the `model` surface is settled before the tag. #155 lists
what a plain port of the package looks like; its fifth item, the half-open breaker (#114), is already fixed.

## What Changes

- `model.Registry.Resolve` returns `""` for a name that is not a configured capability; `ResolveEndpoint` and
  `ResolveEndpointWithConfig` refuse it naming the capability, and resolve once.
- `RegistryReader.ListCapabilities`, `Registry.ListCapabilities`, `HealthAwareRegistry` and `ComposeHealth` go.
- `model.Watch` becomes `Watch(ctx, watcher, apply) error`: an error for a nil argument, `ctx.Err()` when the
  context ends, nil when the watcher's channel closes. Its callers in `config`'s tests follow.
- The `model` admission-ledger row records each change; the pull request body lists them for the upgrade page.

## Capabilities

None changed. The `config-manager` scenario that runs `model.Watch` still holds as written.

## Impact

- Consumers searched by symbol at their local checkouts' heads (semteams, semsource, semmachina, semconnect,
  semboids, semvocab, semsparql): none calls a removed symbol or `model.Watch`; semsource's capability check
  already treats `""` as unbound (`config/config.go:520-523`).
- Shared files with other open units: `docs/admission-ledger.yaml` (#930, #635; a different row). No other open pull
  request touches `model`.
