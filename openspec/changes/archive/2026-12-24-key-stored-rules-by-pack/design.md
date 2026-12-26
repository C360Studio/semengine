# Design: key-stored-rules-by-pack

## Context

Premises are at base `c9e50318`; the code cited is the same at `f14811fd`.

- The key has no pack: `rulesFamily = "rules"` (`processor/rule/config_manager.go:21`, marked as a limit at `:38`).
  `NewConfigManager(logger)` builds the family. `Start` takes exactly one processor and awaits the initial set (`:120-136`).
- A key family's watch is `<prefix>.*`, so it delivers keys with exactly one token after the prefix
  (`config/key_family.go:164`). `NewKeyFamily` accepts one token as the prefix (`:93`).
- The initial-set check compares the last stream sequence on the family's own pattern (`config/manager.go:558-578`), so
  a family with a narrower prefix is not disturbed by writes outside it.
- The configuration manager looks the whole prefix up in a map of its own first tokens (`config/manager.go:160`,
  `:182`), so a prefix `services.x` would pass.
- Pack IDs: a rule processor's configuration passes `rulepack.ValidateID` (`processor/rule/config.go:137`), which
  requires 1 to 246 bytes of `[A-Za-z0-9_=-]` and calls `natsclient.ValidateKVLiteralToken`. A rule ID is one literal
  token (`processor/rule/load.go:91`) of at most 512 bytes (`natsclient/kv_key_contract.go:13`). The longest key is
  6 + 246 + 1 + 512 = 765 bytes; the limit is 1,024 (`:15`).

**Consumers**, read on 2026-12-23 from GitHub snapshots of each `main`, searched for `rule.NewConfigManager`,
`SaveRule`, `KeyFamily` and a `rules.` key:

| Repository | Commit | Engine | Stored rules |
| --- | --- | --- | --- |
| semteams | `6d329c7f` | alpha.16 | yes: `cmd/semteams/main.go:218,346,813`; tools in `internal/agentic/tools/executors/rules.go` (`create_rule`, `update_rule`, `delete_rule`, and a list); `rules.` key by hand in `cmd/semteams/rule_restart_integration_test.go:104`; pack ID `semteams` |
| semboids | `b152b66d` | alpha.16 | no: `Rules` and `ApplyRules` (`internal/api/service.go:373,391`) |
| semsource | `a10ac269` | alpha.18 | no |
| semmachina | `4812ac1d` | alpha.16 | no |
| bbops | `e9dd4c78` | alpha.17.1 | no |
| semconnect | `d0d06e00` | SemStreams beta.160 | no |

**Open pull requests.** #1106 also changes `config/manager.go`, in other functions (`applyConfigKey`, `syncFromKV`),
`config/README.md`, `config/doc.go` and other `config-manager` requirements. It ignores unknown bucket keys, which does
not conflict with D4. #1102 to #1106 share the ledger, #1105 `docs/contract.md`. Any merge order works.

## Goals / Non-Goals

Two packs of one program both reload from stored rules, and an upgrade drops no stored rule silently. Not here:
moving rules between packs, and compatibility code.

## Decisions

### D1. One config manager per pack

`NewConfigManager(packID, logger)` refuses an ID `rulepack.ValidateID` refuses, then builds the family
`rules.<pack_id>`. `SaveRule`, `DeleteRule`, `GetRule` and `ListRules` keep their signatures. Errors and rule sources
name `rules.<pack_id>.<id>`.

- **Recommended: one per pack.** The server's subject filter keeps packs apart, so no code routes by pack, and each pack
  has its own initial-set check. Cost: a program with two packs builds, registers, starts and stops two config managers.
- *One for all packs.* It finds the packs at `Start`. Cost: four methods gain a pack argument, the worker tracks which
  packs changed, key families need members of several tokens, and one pack's write during a boot fails every pack.

Adopter seam: doing nothing gives a compile error. The program passes the ID as a constant, because the effective
configuration is known only after the family is registered. If they disagree, `Start` names both.

### D2. `Start` binds the processor of its pack

`Start(ctx, processors)` keeps its signature. It picks the one processor whose pack ID is the config manager's, and
refuses a nil processor, no match, or several, naming the packs given. So a program passes every rule processor.

### D3. A key prefix of several tokens

`NewKeyFamily` accepts a literal key of at most 511 bytes and 63 tokens, so the watch filter and every valid member's key
are within the limits. A key another program writes with a longer name still reaches the handler; `Load` refuses it as a
rule ID. The configuration manager checks the
prefix's **first token** against its own keys, so `services.x` is refused as `services` is. A family `rules` and a family
`rules.a` do not overlap: `rules.*` does not match `rules.a.b`.

### D4. Old keys stop `Start`

`KeyFamily` gains `ParentNames(ctx)`: the names of current keys directly under the prefix's parent. For `rules.semteams`
these are the keys `rules.<name>`, the old layout. It lists keys only, and refuses a family with no parent.
Once the initial set is complete and before anything is applied, `ConfigManager.Start` calls it and, given
a name, fails with an invalid error. The error lists each old key with its `rules.<pack_id>.<id>` in this config
manager's pack, and says to copy the value and delete the old key; with several packs the operator chooses the pack.

| Option | A deployment with old keys | Cost |
| --- | --- | --- |
| **Refuse (recommended)** | does not start until the keys are moved or deleted | a manual step in each such deployment |
| Move them automatically | starts, with the rules under its pack | writes at start, which the spec forbids today; two packs race for the keys; an interrupted move must be resumable; code to remove later |
| Read both layouts | starts | the second layout stays, which the owner's decision avoids |
| Ignore, with a warning | starts with the file's rules | a rule someone turned off runs again |

The check runs at start only. An old key written later, by hand or by an older copy still running, stops the *next*
start, so stopping every old copy is an upgrade step. A program with no rule config manager does not check.

### D5. Another pack's keys

They never reach a config manager: its watch, reads and writes are limited to `rules.<pack_id>.*`. Rules under a pack no
config manager was built for stay in the bucket, unused and unreported. Renaming a pack therefore leaves its stored
rules behind, as it already leaves its `RULE_STATE` records. A warning at each start needs a listing of every pack's
keys and cannot tell a renamed pack from one another program runs.

## Tests

Each is seen to fail first. Examples suffice: `TestValidateIDEveryByte` covers the pack ID alphabet, and a subject
filter keeps packs apart, with no history to explore.

| Test | Shows |
| --- | --- |
| `TestNewKeyFamilyPrefix` (replaces the one-token test) | several tokens accepted; empty, wildcard, empty position, space, 512 bytes and 64 tokens refused |
| `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` | also refuses `services.x` and each other owned first token |
| `TestNestedKeyFamiliesAreSeparate` (integration) | two families under one parent: each receives only its own members, and a write to one leaves the other's last sequence unchanged |
| `TestKeyFamilyLongestMember` (integration) | at the longest prefix, a 512-byte name is stored, delivered, listed and read |
| `TestKeyFamilyParentNames` (integration) | lists `rules.x`, not a deleted key, `rules.a.x` or a key outside `rules.` |
| `TestNewConfigManagerTakesEveryPackID` | a 246-byte pack ID works, and with a 512-byte rule ID gives a valid key; IDs `ValidateID` refuses are refused |
| `TestConfigManagerRefusesAmbiguousSelection` | no match, two matches and nil are refused, naming packs; one match among two packs binds |
| `TestConfigManagersKeepPacksApart` (integration) | the same rule ID stored for two packs: each processor runs its own; a save to one leaves the other's rules and reload counts unchanged |
| `TestConfigManagerRefusesRulesWithoutAPack` (integration) | `Start` fails naming old and new keys and applies nothing; after the move it starts with the rule |

## Risks / Trade-offs

- An older engine watches `rules.*`, so after a rollback it never sees a moved key and silently runs the file's rules.

## Migration Plan

`processor/rule/MIGRATION.md` gains the constructor change, the semteams test that stays green for the wrong reason, and
these steps, with `nats` commands first run against the pinned server:

1. Stop every copy of the old program. Use `semengine_config_<org>_<stem>`, where `<stem>` is the file's declared
   `platform.id` before the engine adds any suffix.
2. Save each `rules.<id>` value to a file, create `rules.<pack_id>.<id>` from it, delete the old key, and start alpha.21.
   Each command runs only if the one before it succeeded, here and in step 3.
3. To go back, stop every copy of alpha.21. Move only the current rules of the one pack the older program reloads
   from `rules.<pack_id>.<id>` back to `rules.<id>`. Leave other packs' keys alone. Then start the older release.
