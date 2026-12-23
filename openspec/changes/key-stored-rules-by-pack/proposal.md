# Proposal: key-stored-rules-by-pack

Approved-by:

Track: `design` (adds Requirements, and touches `rule-config`, `config-manager` and `rule-definitions`). Closes #1087.
Milestone `v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

A rule config manager applies rules stored in the configuration bucket to a running rule processor. It keeps them under
`rules.<id>`, with no pack in the key, so a deployment with two rule packs can hot-reload only one of them. The owner
decided on 2026-12-23 (#1087) that stored rules are keyed `rules.<pack_id>.<id>` before beta.

## What changes

- A stored rule lives under `rules.<pack_id>.<id>`. A program builds one rule config manager per pack that reloads,
  naming the pack: `rule.NewConfigManager(packID, logger)`.
- Each config manager sees only its own pack's keys. It neither reads, applies, counts nor reports another pack's rules,
  and a write to one pack while the process starts no longer fails another pack's start.
- `Start` takes all of the program's rule processors and binds the one that runs its pack. It fails, naming the packs,
  when none or several do.
- A bucket that still holds a key in the old layout, `rules.<id>`, stops the start. The error lists each old key and the
  new key it should have.
- `config.NewKeyFamily` accepts a prefix of several tokens (`rules.semteams`).

Every accepted pack ID already works as one part of a key: `rulepack.ValidateID` checks exactly that, and the longest
pack ID and rule ID together make a 765-byte key, under the 1,024-byte limit.

## Who breaks

The issue says no consumer uses stored rules yet. **That is out of date: semteams does.** Its `main` runs
`v0.1.0-alpha.16`, starts a rule config manager, and gives agents `create_rule`, `update_rule` and `delete_rule` tools
that write to it. A semteams deployment may therefore hold rules under the old keys. semteams has to:

- pass its pack ID, `semteams`, to `rule.NewConfigManager`, called in one place outside its tests;
- change one test that writes `rules.refused_stored_rule` by hand;
- in each deployment with stored rules, copy each `rules.<id>` to `rules.semteams.<id>` and delete the old key, or start
  from an empty bucket.

semboids, semsource, semconnect, semmachina and bbops store no rules. The commits read are listed in `design.md`. No
deployment's bucket was read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Rules stored under the old keys stop the program at start, and the operator moves them** (recommended). Ignoring them
  would silently undo a stored change, such as a rule someone turned off. The other option moves them automatically to
  the pack being started: less work for a semteams operator, but the engine cannot tell which of two packs owned them,
  and the move code has to be kept until a later release.
- **One config manager per pack, with the pack named when it is built** (recommended). The other option is one config
  manager for all packs. It breaks every save, delete, get and list call, because each must then name a pack.
- **Rules stored for a pack that no config manager was built for are left alone, unlogged** (recommended). A renamed
  pack's stored rules stop applying until they are copied; the guide will say so. The other option logs a warning.

## Impact

Code: `processor/rule/config_manager.go`, `config/key_family.go`, `config/manager.go`, and tests. Docs: the rule guides,
`processor/rule/MIGRATION.md`, `docs/boot.md`, `docs/contract.md`, `config/README.md`, ADR-094's port note, ledger rows.
Not here: a tool that moves rules between packs.
