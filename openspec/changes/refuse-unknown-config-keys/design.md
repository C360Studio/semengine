# Design: refuse-unknown-config-keys

Issue #1086. Base `c9e50318`; every `file:line` is at that commit.

## Context

- **One parse for both loaders.** `LoadFile` and `LoadFromBytes` go through `loadRawJSONFromBytes`
  (`config/config.go:419`), which refuses removed `platform` fields, unapplied `nats` keys and keys in another letter
  case, in that order, on the raw document. After it, `mergeFromMap` decodes into `Config`, and `encoding/json` drops
  every key with no field. This is the last place an unknown key can be seen.
- **Declared names have one source.** `rejectCaseVariantKeys` (`config/config.go:744`) already walks `Config`'s own JSON
  tags through `internal/keycase`.
- **Pinned today.** `TestLoad_AcceptsNamesOutsideTheLetterCaseRule` (`config/load_test.go:370`) accepts top-level `tier`
  and `nats.extra`; `config-loading` says "An unknown key stays accepted". `config/README.md:130` and `config/doc.go:48`
  say the same.
- **Offline check and boot.** The offline check, `composition/cli`, loads with `config.NewLoader().LoadFile`
  (`composition/cli/main.go:114`). It is the only production caller of the loader here; a product's `main` calls the
  same function.
- **The bucket.** The Manager stores one key per section, not a document. `encodePush` (`config/manager.go:1121`) writes
  `services.*`, `components.*`, `platform`, `nats`, `model_registry` and `version`, each encoded from the typed `Config`.
  An unknown key was therefore dropped before any engine write. `NATSConfig` has had the same five JSON names in every
  tag that contains the package, so no earlier alpha stored a `nats` key that is now unknown.
- **Reading the bucket.** `syncFromKV` runs `rejectStoredNATSKeys` (`config/manager.go:1628`), which covers unapplied keys
  only. `applyConfigKey` (`:841`) applies `nats` at Start and from the watch; the watch path has no key check. It never
  applies the stored `platform`, and ignores a bucket key it does not know, because the bucket also holds key families
  and the identity record.

### Consumers read

Default branches on 2026-12-23, as GitHub snapshots. Every `.json` file outside `node_modules` was parsed and its keys at
the top level, in `platform`, `nats` and `nats.jetstream` compared with the declared names; every call to the loader and
every `config.Config` built in Go was listed. Files under semteams' `docs/migrations` are recorded evidence, not
configuration, and are left out.

| Consumer | Commit | Engine today | How it configures the engine |
| --- | --- | --- | --- |
| semsource | `a10ac269` | alpha.18 | own format; builds `Config` in Go (`cmd/semsource/run.go:667`) |
| semconnect | `d0d06e00` | SemStreams beta.160 | `deploy/semstreams.json`, `conformance/compose.semstreams.config.json` |
| semteams | `6d329c7f` | alpha.16 | `LoadFile` (`cmd/semteams/main.go:1131`) |
| semboids | `b152b66d` | alpha.16 | `LoadFromBytes` (`cmd/semboids/main.go:256`), `configs/flock.json` |
| semmachina | `4812ac1d` | alpha.16 | own format; builds `Config` in Go |
| boxbotix/bbops | `e9dd4c78` | alpha.17.1 | `LoadFromBytes` (`internal/host/config.go:161`), `configs/bbops.json` |

semteams also gives an agent a tool that loads a document it is handed
(`internal/agentic/tools/executors/composition_tools.go:123`); the agent now gets the refusal as the tool's error.

Probe: with the refusal overlaid on `config/config.go`, `go test ./...` (unit tests) fails only in
`TestLoad_AcceptsNamesOutsideTheLetterCaseRule`, `TestLoader_Validation` (its documents carry `object_store`) and
`TestConfigValidate_MigrationOverrideKeyAdmitsNothing`. Integration tests were not run with it.

## Goals / Non-Goals

Goals: no key at the four levels is dropped silently; the offline check and boot answer alike for a file. Non-goals:
unknown keys inside `streams`, `security`, `components` and `model_registry` (#1108), and any engine use of `product`.

## Decisions

- **D1. The place is one top-level key, `product`, a `json.RawMessage` field on `Config`.** It takes any JSON value, and
  the walk stops there as it does for a component's `config`. It is framework API under the `config-loading`
  requirement: no consumer reads such a value today, and its test decodes it as a product would. It is not written to
  the bucket: like `streams` and `security`, it comes from the file on every boot, so editing it needs no version change.
  - *A list of accepted keys given to the loader in Go.* Files stay unchanged. The offline check builds its own loader,
    so each program would pass the list twice, and a forgotten one makes the check and boot disagree. Rejected.
  - *No place.* Deleting `tier` would serve every file read. Smallest, but the owner ruled that there is a place.
  - *Adopter seam:* a product that does nothing gets a load error naming its key and `product`.
- **D2. The refusal runs last in `loadRawJSONFromBytes`.** Keys refused today keep their own, more useful messages. The
  declared names come from the same struct tags, with no second list. One error lists every undeclared key by dotted path
  in sorted order; for a top-level key it adds that a product's own data goes under `product`. A key set to `null` is
  refused too. So is `stream_migration_overrides`, already removed and inert; no consumer's configuration sets it.
- **D3. A stored `nats` value gets every check the loader runs on a `nats` section.** The check moves from `syncFromKV`
  into the `nats` case of `applyConfigKey`, so Start and the watch share it. Start fails, naming the key. The watch logs
  the error it logs today for a value that does not decode, and keeps the previous value. A key in another letter case is
  now refused there too; today it is decoded into the field.
  - *Refuse at Start only:* a bad value written at run time is part-applied, then stops the next boot. Rejected.
  - *Warn and ignore:* keeps the silent drop this change removes, one step later. Rejected.
  - *Cost:* a `nats` key a future release adds and stores stops an older release started on the same bucket.
- **D4. Unknown bucket keys stay ignored.** The bucket is shared by design, so an unknown key there is not a mistake the
  Manager can judge.

### How the offline check and boot agree

For a file, both call `LoadFile`, so both refuse the same document with the same text. The offline check prints it on
standard error and exits 2, its code for a configuration that does not load. It does not read the bucket, so only Start
reports a bad stored `nats` value, as with every stored value today.

### What happens to a stored configuration

| Stored in the bucket | At Start |
| --- | --- |
| `nats` with an undeclared key, bucket selected | Start fails naming the key |
| the same, but the file's `version` is newer | the file's `nats` overwrites it; Start succeeds |
| `platform` with an undeclared key | never read; no effect |
| a top-level bucket key SemEngine does not know | ignored, as today |

## Tests

| Behaviour | Test |
| --- | --- |
| undeclared keys at each of the four levels, both loaders, several at once | `TestLoad_RefusesUndeclaredKeys` |
| `product` arrives intact, through `Clone` too, and is not in the bucket's writes | `TestLoad_CarriesProductData` |
| the offline check exits 2 with the loader's text | a row in `TestCLIExitCodes` |
| stored `nats`: undeclared key, other letter case, newer file | `TestStoredUndeclaredNATSKeyFailsStart` |
| watched `nats` with an undeclared key changes nothing | `TestUpdateConfigRefusesUndeclaredNATSKey` |

Examples suffice: the rule is set membership over a fixed list of names, with no interacting inputs.

## Risks

A deployment whose file carries an extra key stops booting on upgrade; files outside the repositories read may be affected.

## Merge order

PR #1101 (#1088) merges first. Shared files: `config/README.md`, `docs/admission-ledger.yaml` and the `config-loading` spec
(it adds requirements, this change replaces another). No open pull request changes `config/config.go` or
`config/manager.go`. #1087, which follows, concerns stored rules in the same bucket and is untouched by D4.

## Open Questions

None beyond the decisions listed in the proposal.
