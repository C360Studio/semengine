# Proposal: remove-unread-exports-930

Approved-by:

Track: `design`. One capability changes, `object-store`: its StoreContent requirement is replaced by a narrower
one (`design.md`, D1). Closes #930. Milestone `v0.1.0-alpha.19`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Removed, as nothing reads them** (no production caller here, none in a consumer, none in a consumer adapter at
  the SemStreams pin): `natsclient.Client.CreateStream` (use `EnsureStream`); `graph.Provider`; `pkg/types.Keyable`;
  `config.SafeConfig.Update` (`Mutate` stays); and the dead internal code, `internal/resource`'s `Watcher.Run` and
  `IsAvailable` and 10 of `internal/timestamp`'s 13 functions.
- **The object store stops checking payloads for binary content** (`design.md`, D1). Storing a payload's text body
  keeps every guarantee it has; what goes is a refusal of binary data that no producer ever declares. Recommended:
  remove. The other choice keeps the refusal.
- **Kept, because a consumer calls them**, each with a contract line (its package README or ledger `contract` field)
  and a test:
  `natsclient.WaitForBucket` (semboids production, `internal/boidgraph/probe.go:80`, `internal/sim/lifecycle.go:137`),
  `RequestWithRetryClassified` (semteams production, `cmd/semteams/tools/addsource/executor.go:183`),
  `retry.Persistent` (semsource production, `processor/git-source/component.go:250` and four more) and
  `payloadregistry.Registry.Contracts` (semteams tests; the pin's boot path, `internal/boot/run.go:223`).
- **`payloadregistry`'s `Builder` type, `Registration.Builder` and `Registry.Build` are kept**: semboids sets
  `Builder` in three production registrations (`internal/boidgraph/payload.go:141`, `fence.go:110`,
  `internal/zone/payload.go:113`), and `Build` is the only code that reads it. Recommended: keep all three. The other
  choice keeps the field and type but removes `Build`, so a registered builder is stored and never run.
- **`payloadregistry.Registry.ListByDomain` is kept**: semteams' tests call it
  (`internal/agentic/rule_fields_test.go:28`, `:354`), so removing it breaks semteams' build at its next bump.
  Recommended: keep. The other choice removes it and semteams filters `List()` itself.
- **`retry.Quick` is kept**: the pin's `frameworkcapabilities/graphresearch/register_tool.go:48`, a consumer
  adapter (agentic), calls it in production, which makes it framework API (protocol, Bounded port scope, #190).
  Recommended: keep. The other choice removes it, as `rulepacks.ValidateConfig` was removed with the same kind of
  only reader.

## Why

beta.1 stops breaking consumers, so surface nothing reads goes first; #918 (from #844, #877) lists these symbols.

## What Changes

- The removals above, with their tests, doc comments, README lines, the developer and reviewer contract lines naming
  `CreateStream`, and the admission-ledger rows (all `adapt`) recording each removal.
- Kept symbols gain a contract line where they have none: `WaitForBucket` and `RequestWithRetryClassified` in
  `natsclient/README.md`; `Contracts`, `ListByDomain`, `Build`, `Builder` in the `payloadregistry` ledger row.
  `WaitForBucket` gains behaviour tests; the others have them.
- The pull request body lists every removal for the upgrade page; the matching boxes in #918 are ticked.

## Capabilities

- Modified `object-store`: "StoreContent references the raw body" is replaced by "StoreContent stores only the raw
  body", without "binary fields included" and the two binary-field scenarios.

## Impact

- Consumers searched by symbol at `main` (semteams `6d329c7f`, semboids `b152b66d`, semsource `7535f68c`, semconnect
  `d0d06e00`; semmachina, semvocab, semsparql, bbops locally, matched by method and field name): none uses a removed symbol.
- `tlsutil.LoadClientTLSConfig` (#284) and `graph/readiness`'s `Watcher` (#635) are left to their issues. No open
  pull request touches these packages; the six open ones are Dependabot bumps.
