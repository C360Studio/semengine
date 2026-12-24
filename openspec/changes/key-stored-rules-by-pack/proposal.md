# Proposal: key-stored-rules-by-pack

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:622054bc44c3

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
- One correction rides along: the spec and two comments name a stored rule `rules.<id>@<revision>`; no code adds one.

Every accepted pack ID already works as one part of a key: `rulepack.ValidateID` checks exactly that, and the longest
pack ID and rule ID together make a 765-byte key, under the 1,024-byte limit.

## Who breaks

semteams: its `main` (alpha.16) starts a rule config manager and gives agents tools that write rules, so a deployment
may hold old keys. The owner accepted this break on 2026-12-24. semteams has to:

- pass its pack ID to `rule.NewConfigManager` as a constant, `"semteams"`;
- change the test that writes `rules.refused_stored_rule`. It stays green unchanged, but for the wrong reason: the start
  now fails on the old key, not on the refused rule;
- in each deployment with stored rules: stop every copy of the old program, save each old value to a file, copy it to
  `rules.semteams.<id>`, delete the old key, then start alpha.21. The old keys cannot stay as a fallback.

An older release ignores the new keys and silently runs the file's rules, so before a rollback, put them back under
`rules.<id>`. semboids, semsource, semconnect, semmachina and bbops store no rules (commits in `design.md`). No bucket
was read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Old keys stop the program at start, and the operator moves them** (recommended). Ignoring them would silently undo a
  stored change, such as a rule someone turned off. The other option moves them automatically: less work for the
  operator, but the engine cannot tell which of two packs owned them, and the move code stays until a later release.
- **One config manager per pack, with the pack named when it is built** (recommended). The other option, one for all
  packs, breaks every save, delete, get and list call, because each must then name a pack.
- **Rules stored for a pack that no config manager was built for are left alone, unlogged** (recommended). A renamed
  pack's stored rules stop applying until they are copied; the guide will say so. The other option logs a warning.

## Impact

Code: `processor/rule/config_manager.go`, `config/key_family.go`, `config/manager.go`, tests. Docs: task 1.6's list.
Not here: a tool that moves rules between packs.
