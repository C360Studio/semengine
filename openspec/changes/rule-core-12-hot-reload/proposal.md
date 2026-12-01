# Proposal: rule-core-12-hot-reload

Approved-by:

Track: `design`. Split plan PR 12. Changes `rule-processor`; adds `rule-config`. Closes #791. Addresses #9.

## Why

A running rule processor cannot change its rules: the set is fixed at construction. ADR-094 makes rule definitions the
one thing a running process may change. semteams edits rules from agent tools through the configuration bucket;
semboids switches rule pairs on and off from its UI. Both boot only once this lands.

## What changes

`Processor.ApplyRules` checks a whole new rule set and switches to it in one step, or changes nothing; `Rules` returns
the live set. A `ConfigManager` applies the rules stored under `rules.<id>` over the processor's file rules, before
the processor starts and then on every change. Cron entries follow the set. The pin's `map[string]any` controls,
`HotReloadTarget`, seeding and debounce are not carried.

## Owner questions (each recommendation is in the design; approving accepts it)

- **Q1. What does a reload do to work in flight and saved state?** Recommended: work already accepted finishes under the
  rule set it was accepted with; `RULE_STATE` records are kept by rule ID through edits, removals and re-adds, cron's record
  included (the pin deleted cron's); a rule added while running sees an entity from its next change, with no replay
  (D4). Other: delete a removed rule's records, which puts I/O and a partial-failure case into every apply.
- **Q2. Files or the bucket: which wins?** Recommended: a stored rule overrides the file rule with its ID; nothing is
  written at startup; deleting a stored rule brings the file's version back (D6). Other: the pin's seeding, where the
  stored copy wins after the first boot, so a later edit to the rules file is ignored and a deleted file rule
  returns at the next restart (F5).
- **Q3. What happens to an invalid stored set?** Recommended: at boot it fails the boot, naming the rule, as a bad file
  rule does; while running the whole set is refused, the live set stays, and every later change retries (ADR-094).
  Other: the pin logs and keeps the file rules at boot; or apply the valid rules and skip the bad ones.
- **Q4. ADR-094's activation facts?** Recommended: not built; the outcome is `ApplyRules`' return, a log line and
  `semengine_rule_reloads_total{outcome}` (D5, D7). The pin never built them. Other: build the per-revision outcome
  bucket ADR-094 describes, new durable surface no consumer reads.

## Decisions you are making by approving

Approving accepts each decision as written unless you name another.

- A cross-provider judge rules on the design before code (owner ruling, 2026-11-29).
- Q1-Q4 as recommended above.
- `Rules()` and `ApplyRules(defs)` replace the three map methods; no `HotReloadTarget` (D1).
- One check for construction and apply, which also refuses an ID used twice; the owner lane is not carried, each
  delivery takes the current set once (D2, ruling item 4).
- Cron entries are added and removed on the running timer (D3).
- `ConfigManager.Start(ctx, processor)` runs before `StartAll`, never lists the family after `Start`, retries a failed
  read after one second, and serves one pack per deployment as a marked shortcut (D6).
- semboids and semteams change their bindings as D8 lists.
- ADR-094's rule-activation parts are ported, with D7 named in its header (D9).

## Impact

`processor/rule` (the set, apply, cron entries, metrics, the config manager), `docs/boot.md`, rule docs, ADR-094's
header, the ledger. Estimate: about 450 production and 1,200 test lines. semboids and semteams change their bindings
(D8). Merge `origin/main` before the final review.
