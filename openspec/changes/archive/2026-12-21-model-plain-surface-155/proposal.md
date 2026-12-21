# Proposal: model-plain-surface-155

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:0c09c5f006d0

Track: `design`. Exported surface changes in `model`, with its callers in `config`; no capability spec changes
(`design.md`, Context). Closes #155. Milestone `v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A capability the registry does not bind resolves to nothing, and asking for its endpoint is an error**
  (`design.md`, D1). Today an unbound name quietly routes to the default model, which once sent semsource's
  answer and classification calls to its embedder. An operator who relied on that must now bind the capability.
  Owner's choice (A, on PR #1072): change it and disclose it. The disclosure names semsource's startup check
  `validateCapabilityRoles`, which then stops refusing an unbound chat capability (its test
  `TestCapabilityRoleCheckCatchesTheOriginalBug`); semsource checks unbound capabilities itself when it upgrades.
  Open issue: #1074.
- **The two endpoint lookups stay, and resolve once** (D2): the one that also returns the endpoint's settings
  (semsource, semmachina, the embedding guide) resolves and checks the name once; the short one (semmachina's tests)
  calls it and drops the settings. Recommended: keep both. The other choice removes the short one.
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
  `ResolveEndpointWithConfig` refuse it naming the capability; `ResolveEndpoint` calls `ResolveEndpointWithConfig`.
- `RegistryReader.ListCapabilities`, `Registry.ListCapabilities`, `HealthAwareRegistry` and `ComposeHealth` go.
- `model.Watch` becomes `Watch(ctx, watcher, apply) error`: an error for a nil argument, `ctx.Err()` when the
  context ends, nil when the watcher's channel closes. Its callers in `config`'s tests follow.
- The `model` admission-ledger row records each change; the pull request body lists them for the upgrade page.

## Capabilities

None changed. The `config-manager` scenario that runs `model.Watch` still holds as written.

## Impact

- Consumers searched by symbol at their local checkouts' heads (semteams, semsource, semmachina, semconnect,
  semboids, semvocab, semsparql): none calls a removed symbol or `model.Watch`.
- Disclosed (#1074): semsource's `validateCapabilityRoles` (`config/config.go:528-560`) treats `""` as unbound,
  so a chat capability left to an embedding `defaults.model` passes it after D1; semteams' unbound
  `intent_classification` timeout becomes its own default, not the default endpoint's.
- Shared files with other open units: `docs/admission-ledger.yaml` (#930, #635; a different row). No other open pull
  request touches `model`.
