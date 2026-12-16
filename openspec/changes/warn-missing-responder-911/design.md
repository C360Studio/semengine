# Design: warn-missing-responder-911

## Context

Read at `79227453`.

- `processor/graph-query/query.go:158-168` (`enableKey`) maps three responders to their configuration keys:
  graph-embedding, graph-index-spatial, graph-index-temporal. A key that is true makes the verb forward; with nothing
  serving the subject the caller gets transient `internal` (`TestNoRespondersIsTransient`).
- `composition/analyze.go:28` (`Analyze`) takes declarations and streams. `component/registry.go:65` (`Declaration`) holds
  an instance name, a factory name, a type and ports. No configuration reaches it.
- Both callers build declarations in `component/registry.go`: `Validate` through `Declare` (`:277`, `declare` at `:311`),
  boot through `prepareComponent` (`:192`), which also runs `declare` and compares its ports with the constructed
  component's. Boot passes `Registry.Snapshots()` to `Analyze` (`service/component_manager.go:429`), logs each warning,
  and refuses boot only on an error (`:445`).
- `graph.QueryVerbs()` names each verb's responder, but graph-query's table rows name graph-query. Which verb needs which
  other component is known only to graph-query.
- graph-embedding declares no input for the requests it answers, so a check by subject cannot tell that it is there. A
  check by factory name can: `requestConflictFindings` already compares `FactoryIdentity` with a verb's responder.
- Open pull requests: #1007 edits `processor/graph-query/{query.go,README.md,MIGRATION.md}` and the ledger; #1024 edits
  `composition/lexical_test.go`; #1023 will edit the ledger. None edits `component/registry.go` or
  `composition/analyze.go`.

## Goals / Non-Goals

Goal: one warning for each graph-query enable key that is true with no enabled instance of its responder, at boot and
offline. Non-goals: an error; a switch to silence it; graph-query's unconditional dependencies; #886.

## Decisions

### D1. The registration says which responders a configuration turns on

`component` gains:

```go
// EnabledResponder is a component an instance sends requests to because a configuration key is true.
type EnabledResponder struct {
    Key     string // the configuration key
    Factory string // the factory whose instance answers
}
```

`Registration.EnabledResponders func(rawConfig json.RawMessage) ([]EnabledResponder, error)` is optional, and
`Declaration.EnabledResponders []EnabledResponder` carries its answer. `declare` calls it after `Ports`, so `Validate` and
boot read the same answer; `prepareComponent` copies it from the declared value onto the admitted one; `Snapshots`
clones it. An error from it is handled as an error from `Ports` is. graph-query's uses `resolveConfig`, the derivation
its `Ports` and its factory use, so it fails only for a configuration those already refuse: no boot is newly refused.

| Option | Cost | Forecloses |
| --- | --- | --- |
| **A. A function on the registration (recommended)** | one type, two optional fields | nothing |
| B. graph-query declares a NATS-request output per true key | no new API, and the diagram gains edges; but graph-embedding declares no matching input, so every correct tier 1 composition gets an `orphaned_port` warning, until graph-embedding changes too; graph-query's rule "any output is refused" goes | the port list as what the operator may write |
| C. `Declaration` carries the raw configuration and `composition` reads graph-query's keys | no new type; `composition` learns one component's keys, and configuration, which can hold secrets, reaches `Snapshots` | a check that any component can use |
| D. A static map from key to factory on the registration | no function; the key is read a second time, by other rules than the component's own decoder | a responder chosen by anything but one true key |

Adopter seam: a component author who never reads this leaves the field nil, and analysis behaves as today. An author who
adds an enable key and forgets the field gets today's silence for that key.

In graph-query, one list of key, responder and value serves both `enableKey` and `EnabledResponders`, so a new key cannot
be in one and not the other.

### D2. A new finding type, `missing_responder`, always a warning

One finding for each key, with `component` the instance that sets it, no `port`, and this message:

```text
instance "graph-query" of factory "graph-query" sets "spatial_enabled" to true, but no enabled component is of factory
"graph-index-spatial", which answers the requests that key turns on
```

Suggestions: enable a component of that factory; or set the key false or remove it; or, when the component runs in
another process, no change is needed. Any instance of the factory satisfies the key, whatever its instance name. The
check reads declarations alone and runs beside the second-responder check, before `Analyze`'s early returns.

| Option | Cost | Forecloses |
| --- | --- | --- |
| **A. New type (recommended)** | the closed list grows from sixteen to seventeen | nothing |
| B. Reuse `orphaned_port` | no new type | that type means a port, and no port is involved |

Adopter seam: a product whose test requires no `warnings` at all sees a new one only if it has this fault. None of the
consumers checked in `proposal.md` has such a test.

### D3. How it is proved

The input is three booleans and three components present or absent: 64 cases, all run, each expecting a warning exactly
where a key is true and its component absent. The expected pairs are written out in the test. Enumeration covers the
space, so no generated check is used. The test drives the real factories through `Validate`; one integration test boots
the component manager and shows that it starts and serves the warning.

## Risks / Trade-offs

- A responder whose own configuration is refused is not in the declarations, so `validate` reports that error and this
  warning together. The other graph findings behave the same way; fixing the error clears both.
- **Declared cost:** a responder in another process draws the warning at every boot.

## Migration Plan

None. Additive: no configuration changes and no existing registration changes. `MIGRATION.md` names the warning beside
the keys.

## Open Questions

None beyond the decisions in `proposal.md`.

Reusable primitive: `Registration.EnabledResponders`. Adopters today: graph-query only, the one component with keys that
turn on requests to another.
