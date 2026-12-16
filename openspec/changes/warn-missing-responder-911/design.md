# Design: warn-missing-responder-911

## Context

Read at `79227453`.

- `processor/graph-query/query.go:158-168` (`enableKey`) maps three responders to their configuration keys:
  graph-embedding, graph-index-spatial, graph-index-temporal. A key that is true makes the verb forward; with nothing
  serving the subject the caller gets transient `internal` (`TestNoRespondersIsTransient`).
- `composition/analyze.go:28`: `Analyze(declarations, streams)` sees ports and factory names, never a setting.
- Both callers hold the settings beside the declarations. `Validate` has `working.Components` and the declarations it
  accepted (`composition/validate.go:68`). The component manager has `cm.componentConfigs`, from the same boot snapshot
  it constructs from (`service/component_manager.go:47`), and `cm.registry.Snapshots()` (`:429`). It logs each warning
  and refuses boot only on an error finding (`:444`).
- `componentConfigs` and `working.Components` hold disabled entries too, and in `Validate` entries that were refused.
- `processor/graph-query/component.go:68`: a configuration is decoded strictly, so one that was accepted holds each key
  as a boolean, `null` or not at all; `null` and absent read false.
- `processor/graph-query/factory_test.go` imports `composition` from package `graphquery`, so `composition` importing
  that package would be an import cycle in its tests.
- graph-embedding declares no input for the requests it answers, so a check by subject cannot tell that it is there. A
  check by factory name can, as `requestConflictFindings` already does.
- `openspec/specs/service-lifecycle/spec.md:489` says that `NewComponentManager` runs `composition.Analyze`.
- Open pull requests: #1007 edits `processor/graph-query/{README.md,MIGRATION.md}` and the ledger; #1024 edits
  `composition/lexical_test.go`; #1023 will edit the ledger. None edits a file under `composition/` or `service/` that
  this change edits.

## Goals / Non-Goals

Goal: one warning for each graph-query enable key that is true with no accepted instance of its responder, the same at
boot and offline. Non-goals: an error; a switch to silence it; graph-query's unconditional dependencies; #886; any change
to registrations, declarations or ports.

## Decisions

### D1. One configuration-aware check, called at both places

Registrations, declarations and ports are unchanged. `composition` gains one exported function:

```go
func AnalyzeConfigured(declarations []component.Declaration, streams config.StreamConfigs,
    components config.ComponentConfigs) *Result
```

It calls `Analyze`, adds the `missing_responder` warnings and finalizes the combined result, also when the graph could not
be built. `Validate` calls it with `working.Components`, and the component manager with `cm.componentConfigs`.

For each declaration whose factory is graph-query, it looks up that instance's own configuration by instance name and
reads the three booleans through a private struct with graph-query's JSON names and defaults. Each true key is matched
against the factory names of the declarations, spelled as `graph.ResponderGraphEmbedding`,
`graph.ResponderGraphIndexSpatial` and `graph.ResponderGraphIndexTemporal`. The map supplies settings only: a disabled or
refused responder is in it but has no declaration, so it does not satisfy the key, and an instance under another name
does. No configuration is kept in a declaration or a finding.

There is no new refusal. An accepted instance's configuration has already passed graph-query's own decoder. A caller
that passes a map without the instance, or with an entry that does not decode, gets no warning for it; the function's
comment says so.

| Option | Cost | Forecloses |
| --- | --- | --- |
| **A. A second function that calls `Analyze` (recommended)** | one exported function | nothing |
| B. Add the components to `Analyze` | no new name; every caller of a public function breaks, and callers with no configuration must pass nil | the graph-only function |
| C. Each registration says what its configuration turns on | a public type, two public fields, a copy at admission and a clone | nothing, but callers already hold what it would carry |

Adopter seam: a product that calls `Validate`, or boots, gets the warning and does nothing. One that calls `Analyze` itself
sees no change and no warning until it calls `AnalyzeConfigured`.

### D2. A new finding type, `missing_responder`, always a warning

One finding for each key, with `component` the instance that sets it, no `port`, and this message:

```text
instance "graph-query" of factory "graph-query" sets "spatial_enabled" to true, but this composition has no instance of
factory "graph-index-spatial", which answers the requests that key turns on
```

Suggestions: enable a component of that factory; or set the key false or remove it; or, when the component runs in
another process, no change is needed. `semantic` and `similar` share one key, so a missing graph-embedding is one
warning. Reusing `orphaned_port` instead would name a port where none is involved.

### D3. How it is proved

The input is three booleans and three components present or absent: 64 cases, all run, with the expected pairs written
out in the test. Enumeration covers the space, so no generated check is used. The tests drive the real factories
through `Validate`.

The three key names are now written in two packages. One test reads graph-query's registered schema, takes every key that
ends in `_enabled`, sets it true alone, and expects one warning naming it. A key renamed or added in graph-query fails it.

One integration test boots the component manager with the real graph-query factory and compares the kept warnings with
`Validate`'s for the same configuration.

## Risks / Trade-offs

- A responder whose own configuration is refused has no declaration, so `validate` reports that error and this warning
  together. The other graph findings behave the same way; fixing the error clears both.
- **Declared cost:** a responder in another process draws the warning at every boot.

## Migration Plan

None. No configuration changes. `processor/graph-query/MIGRATION.md` names the warning beside the keys.

## Open Questions

None beyond the decisions in `proposal.md`.
