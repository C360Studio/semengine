# Design: refuse-undeclared-entry-keys

## Context

Issue #1108. The code this extends is PR #1106 at `9a7a10f0`, not yet on `main`; every `file:line` is at that commit.

- `undeclaredKeys` (`config/config.go:808`) walks the raw document beside `Config`, through pointers, map values and the
  fields of the types in `closedTypes` (`:764`). It stops at a type that is not listed. `rejectKeys` (`:448`) runs it
  last, after the refusals with a more useful message.
- `applyConfigKey` (`config/manager.go:841`) applies one bucket value, at Start and from the watch. For the exact key
  `nats` it first calls `rejectStoredNATSKeys` (`:1635`), which wraps the value in its section and runs `rejectKeys`.
  `syncFromKV` adds the repair text for `nats` only (`:1617`).
- **Types reachable from `Config`** (listed by reflection): the four closed today, the fourteen in D1, and
  `types.ServiceConfig`, which refuses unknown keys in its own decoder. None embeds another struct or holds a slice of
  structs. `ComponentConfig.Config` is raw JSON and `EndpointConfig.Options` a free map; the walk stops at both.
- **Values older releases stored:** none of the 21 alpha tags declares a JSON name in these types' files that is now
  gone, and the engine writes these values from the typed structs, so a value it wrote is never refused.
- **What a push leaves:** `pushToKV` (`:1209`) writes the file's entries and deletes nothing. A stored component the file
  lacks survives a version bump and is read again at the next boot.
- **`security`** is never stored. The component manager hands it to every component (`service/component_manager.go:536`).

### Consumers read

Default branches on 2026-12-24, as GitHub snapshots. The check below was run on the five sections of every `.json` file
outside `node_modules` that has one (39 files), and Go, TypeScript, JavaScript, Python, shell and YAML sources were
searched for code that writes these keys to a bucket.

| Consumer | Commit | Undeclared keys in the five sections |
| --- | --- | --- |
| semsource | `35dcede2` | none (own format) |
| semconnect | `d0d06e00` | none |
| semteams | `6d329c7f` | the seven `_comment` keys |
| semboids | `b152b66d` | none |
| semmachina | `4812ac1d` | none (own format) |
| boxbotix/bbops | `e9dd4c78` | none |

- semteams: `ui/Taskfile.yml:473` derives a third file from `flow-bootstrap.json` with `jq`, which follows. Its agent
  tool that loads a document it is handed (`internal/agentic/tools/executors/composition_tools.go:123`) returns the
  refusal to the agent.
- The only production writer found is semsource, through `PutComponentToKV` (`cmd/semsource/discovery.go:290`), which
  encodes the typed struct. No consumer writes one of these values as raw JSON outside its tests.

Probe, in a scratch copy with D1 and the check of D2 applied: the four documents of the issue and an `archival_streams`
one are refused; `go test ./...` passes, and so do the integration tests of `config`, `internal/smoke` and `composition`.
The other integration tests were not run with it.

## Goals / Non-Goals

Goals: no key SemEngine declares a place for is dropped in silence, in a file or in the bucket. Non-goals: keys inside a
component's `config` (each ported component refuses its own), inside `options`, and unknown bucket keys (#1086, D4).

## Decisions

- **D1. Fourteen more types in `closedTypes`, and no change to the walk.** `StreamConfig`, `ArchivalStream`,
  `types.ComponentConfig`; `Config`, `TLSConfig`, `ServerTLSConfig`, `ServerMTLSConfig`, `ClientTLSConfig`,
  `ClientMTLSConfig` and `ACMEConfig` of `pkg/security`; `Registry`, `EndpointConfig`, `CapabilityConfig` and
  `DefaultsConfig` of `model`. A nested type left off the list would be ignored in silence again, so one test walks the
  types reachable from `Config` and fails on a struct that is neither listed nor `types.ServiceConfig`.
  - Rejected: *drop the list and close every struct that does not decode itself*. It is shorter and needs no such test,
    but rewrites a check approved this week for the same behaviour.
  - *Cost:* the names are listed once for each entry with a bad key, so semteams' first error repeats the endpoint names
    four times. Accepted: it is read once, and one entry is the usual case.
- **D2. A stored `components.<name>` or `model_registry` value gets every check the loader runs on that section.**
  `rejectStoredNATSKeys` becomes one function that takes the bucket key and wraps the value under it, so the error
  reads `components.udp.confg`. `applyConfigKey` calls it for `nats`, `model_registry` (exact keys) and
  `components.<name>`, after the empty value that means deletion. A key in another letter case is refused there too;
  today it is decoded into the field.
  - Rejected: *warn and ignore* (keeps the silent drop); *refuse at Start only* (part-applies the value now and stops
    the next boot later).
  - *Cost:* a key a future release stores stops an older release started on the same bucket, as with `nats` today.
- **D3. The repair text loses its `nats` condition** and covers every stored value Start cannot apply, a `services` entry
  and a value that does not decode included. It says: correct the stored value or, if the file has this entry too and
  both versions are semantic versions, set the file's `version` higher than the bucket's.

| Stored in the bucket | At Start |
| --- | --- |
| `components.udp` or `model_registry` with an undeclared key, bucket selected | fails naming the key and the repair |
| the same, the file is newer and has the entry | the file's value overwrites it; Start succeeds |
| the same, the file is newer and lacks the entry | this Start succeeds; the next one at that version fails as in the first row |

## Tests

| Behaviour | Test |
| --- | --- |
| an undeclared key in each of the fourteen types, both loaders; a misspelt `server` and `enabled` by name | rows in `TestLoad_RefusesUndeclaredKeys` |
| any key inside a component's `config` and an endpoint's `options` loads | `TestLoad_LeavesFreeFormValuesUnchecked` |
| every struct reachable from `Config` is on the list | `TestClosedTypesCoverConfig` |
| stored values: undeclared, other letter case, newer file; the repair, for a stored service too | `TestStoredUndeclaredNATSKeyFailsStart`, renamed `TestStoredUndeclaredKeyFailsStart`, with rows added |
| a watched value changes nothing | `TestUpdateConfigRefusesUndeclaredNATSKey`, renamed `TestUpdateConfigRefusesUndeclaredKey`, with rows added |

Examples suffice: the rule is set membership over fixed lists of names, with no interacting inputs.

## Risks and merge order

A file or stored value outside the repositories read that carries such a key stops a boot on upgrade. The error names it.

PR #1106 merges first; this branch then merges `main`, and code starts after that. PR #1107 also changes
`config/manager.go` in other functions, `config/README.md`, `config/doc.go`, the `config` ledger row and other
`config-manager` requirements; either order works. The open PRs #1102, #1103, #1104 and #1105 change other rows of the
ledger. PR #1100 shares no file.

## Open Questions

None beyond the decisions listed in the proposal.
