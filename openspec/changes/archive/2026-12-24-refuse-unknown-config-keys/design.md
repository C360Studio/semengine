# Design: refuse-unknown-config-keys

## Context

Issue #1086. Base `f14811fd`; every `file:line` is at that commit.

- **One parse for both loaders.** `LoadFile` and `LoadFromBytes` go through `loadRawJSONFromBytes`
  (`config/config.go:420`), which refuses removed `platform` fields, unapplied `nats` keys and keys in another letter
  case, in that order, on the raw document. After it, the decode into `Config` drops every key with no field.
  `rejectCaseVariantKeys` (`:744`) already walks `Config`'s own JSON tags, the one source of declared names.
- **Pinned today** by `TestLoad_AcceptsNamesOutsideTheLetterCaseRule` (`config/load_test.go:374`), the `config-loading`
  requirement "An unknown key stays accepted", `config/README.md:130` and `config/doc.go:48`.
- **The bucket.** The Manager stores one key per section, not a document. `encodePush` (`config/manager.go:1121`) writes
  `services.*`, `components.*`, `platform`, `nats`, `model_registry` and `version`, each encoded from the typed `Config`.
  An unknown key was therefore dropped before any engine write, and no earlier alpha stored a `nats` key that is now
  unknown: `NATSConfig` has had the same five JSON names in every tag that contains the package.
- **Reading the bucket.** `syncFromKV` runs `rejectStoredNATSKeys` (`config/manager.go:1628`), which covers unapplied keys
  only. `applyConfigKey` (`:841`) applies `nats` at Start and from the watch; the watch path has no key check, so a
  watched `nats` that sets `token` is applied with no error (run). It never applies the stored `platform`, and ignores a
  bucket key it does not know, because the bucket also holds key families and the identity record.
- **What a stored `nats` changes:** only what `GetConfig` returns. The Manager needs an open connection to read the
  bucket, and `VerifyJetStreamLimits` (`config/streams.go:229`) has no production caller.

### Consumers read

Default branches on 2026-12-23, as GitHub snapshots: every `.json` file outside `node_modules` compared with the declared
names at the four levels, every call to the loader and every `config.Config` built in Go. Left out: the recorded
evidence under semteams' `docs/migrations`.

| Consumer | Commit | Engine today | How it configures the engine |
| --- | --- | --- | --- |
| semsource | `a10ac269` | alpha.18 | own format; builds `Config` in Go (`cmd/semsource/run.go:667`) |
| semconnect | `d0d06e00` | SemStreams beta.160 | `deploy/semstreams.json`, `conformance/compose.semstreams.config.json` |
| semteams | `6d329c7f` | alpha.16 | `LoadFile` (`cmd/semteams/main.go:1131`) |
| semboids | `b152b66d` | alpha.16 | `LoadFromBytes` (`cmd/semboids/main.go:256`), `configs/flock.json` |
| semmachina | `4812ac1d` | alpha.16 | own format; builds `Config` in Go |
| boxbotix/bbops | `e9dd4c78` | alpha.17.1 | `LoadFromBytes` (`internal/host/config.go:161`), `configs/bbops.json` |

A semteams agent tool also loads a document it is handed (`internal/agentic/tools/executors/composition_tools.go:123`)
and will return the refusal. bbops also loads a file its operator names (`internal/host/config.go:150`). semteams writes
`_comment` in seven `model_registry` entries, which this change does not check: `configs/flow-bootstrap.json` lines 47,
61, 76, 93 and 111, `configs/e2e-flow-bootstrap.json` lines 47 and 59.

Probe: with the refusal overlaid on `config/config.go`, `go test ./...` (unit tests) fails only in
`TestLoad_AcceptsNamesOutsideTheLetterCaseRule`, `TestLoader_Validation` (its documents carry `object_store`) and
`TestConfigValidate_MigrationOverrideKeyAdmitsNothing`. Integration tests were not run with it.

## Goals / Non-Goals

Goals: no key at the four levels is dropped silently; the offline check and boot answer alike for a file. Non-goals: any
engine use of `product`, and unknown keys inside `streams`, `archival_streams`, `security`, `components` and
`model_registry`. Those stay ignored, in a file and in the bucket, until #1108 lands, and the documents say so.

## Decisions

- **D1. The place is one top-level key, `product`, a `json.RawMessage` field on `Config`.** It takes any JSON value, and
  the walk stops there. It is framework API under the `config-loading` requirement: no consumer reads such a value today,
  and its test decodes it as a product would. Like `streams` and `security` it is not written to the bucket and comes
  from the file on every boot, so editing it needs no version change. The merge with the defaults drops a top-level
  `null`, so `"product": null` arrives as an empty `Config.Product`, as if absent. The document's limits (10 MB, 100
  levels of nesting) count what is inside `product`.
  - Rejected: *a list of accepted keys given to the loader in Go* (each program passes it twice, and a forgotten one
    makes the offline check and boot disagree); *no place* (smallest, but the owner ruled that there is one).
  - *Adopter seam:* a product that does nothing gets a load error naming its key.
- **D2. The refusal runs last in `loadRawJSONFromBytes`.** Keys refused today keep their own, more useful messages. One
  error lists every undeclared key by dotted path in sorted order and, for each level that has one, the names declared
  there. Only after telling the reader to correct the name does it mention `product`, because a misspelt section moved
  there would be ignored again. A key set to `null` is refused too. So is `stream_migration_overrides`, already inert.

  ```text
  config keys not declared: stream. Declared at the top level: archival_streams, components, model_registry, nats,
  platform, product, security, services, streams, version. Correct the name; only your product's own data goes under product
  ```

  It is one function that takes a decoded value, its Go type and a path prefix, and reads the names from the struct tags.
  It checks only the types in one list: `Config`, `platform.Config`, `NATSConfig`, `JetStreamConfig`. The loader calls it
  on the document, `applyConfigKey` on a stored `nats`. #1108 then adds types and calls, not a second walk.
- **D3. A stored `nats` value gets every check the loader runs on a `nats` section.** The check moves from `syncFromKV`
  into `applyConfigKey` for the exact bucket key `nats`, so Start and the watch share it. Start names the refused key
  and says to correct the stored value or, if the versions compare, use a file version higher than the bucket's to
  push the file's settings. The watch logs the error as for a decode failure, without that repair, and keeps the
  previous value. A key in another letter case is now refused there too; today it is decoded into the field.
  - Rejected: *refuse at Start only* (a bad value written at run time is part-applied, then stops the next boot); *warn
    and ignore* (keeps the silent drop this change removes, one step later).
  - *Cost:* a `nats` key a future release stores stops an older release started on the same bucket, as `token` would today.
- **D4. Unknown bucket keys stay ignored.** The bucket is shared by design.

**The offline check and boot agree** for a file because both call the loader (`composition/cli/main.go:114` and a
product's `main`). The offline check does not read the bucket, so only Start reports a bad stored `nats`, as today.

| Stored in the bucket | At Start |
| --- | --- |
| `nats` with an undeclared key, bucket selected | Start fails naming the key and the repair |
| the same, but the file's `version` is newer | the file's `nats` overwrites it; Start succeeds |
| `platform` with an undeclared key | fetched during sync but never applied |
| a top-level bucket key SemEngine does not know | ignored, as today |

## Tests

| Behaviour | Test |
| --- | --- |
| undeclared keys at the four levels, both loaders, several at once; declared names in the text | `TestLoad_RefusesUndeclaredKeys` |
| `product` arrives intact, through `Clone` too, is empty for `null`, and is not in the bucket's writes | `TestLoad_CarriesProductData` |
| the offline check exits 2 with the loader's text | a row in `TestCLIExitCodes` |
| stored `nats`: undeclared key, other letter case, newer file | `TestStoredUndeclaredNATSKeyFailsStart` |
| watched `nats` with an undeclared key changes nothing | `TestUpdateConfigRefusesUndeclaredNATSKey` |

Examples suffice: the rule is set membership over a fixed list of names, with no interacting inputs.

## Risks and merge order

A deployment whose file carries an extra key stops booting on upgrade; files outside the repositories may be affected.

PR #1101 (#1088) has merged (`f14811fd`) and is in this branch. PR #1107 (#1087) also changes `config/manager.go`, in other
functions (`NewConfigManager`, comments), `config/README.md`, `config/doc.go`, the `config` ledger row and other
`config-manager` requirements; either order works, and D4 leaves its stored rules alone. #1108 merges after this change.

## Open Questions

None beyond the decisions listed in the proposal.
