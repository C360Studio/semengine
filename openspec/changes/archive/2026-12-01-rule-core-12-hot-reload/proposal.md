# Proposal: rule-core-12-hot-reload

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:1497e074079e

Track: `design`. Split plan PR 12. Changes `rule-processor` and `config-manager`; adds `rule-config`. Closes #791.
Addresses #9.

## Why

A running rule processor cannot change its rules: the set is fixed at construction. ADR-094 makes rule definitions the
one thing a running process may change. semteams edits rules from agent tools through the configuration bucket; semboids
switches rule pairs on and off from its UI. Both consumers need binding changes and separate qualification before they
can boot against this port.

## What changes

`Processor.ApplyRules` checks a whole new rule set and switches to it in one step, or changes nothing; `Rules` returns a
copy of the live set. A `ConfigManager` overlays the rules stored under `rules.<id>` on the processor's file rules,
applies them before the processor starts, then validates the latest desired set from the family watch and applies it if
valid. A key family now lets its owner wait for a complete initial set, or fails startup. Cron entries follow the set.
The pin's `map[string]any` controls, `HotReloadTarget`, seeding, debounce and re-listing are not carried.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Q1.** Admitted work finishes with its starting rules; `RULE_STATE` records are kept by rule ID through edit, removal
  and re-add, cron's included; reload does no state I/O, fires no exits and replays no entities.
- **Q2.** File and inline rules are the baseline; stored rules overlay them by ID; nothing is written at boot.
- **Q3.** An invalid initial set fails boot before bootstrap and the missed-tick report; an invalid live set keeps the
  last accepted one, and the next change retries.
- **Q4.** No activation bucket: the apply result, the manager's log and a per-pack applied/refused counter, an explicit
  departure from #791, split.md's "activation facts" and ADR-094's per-revision contract.
- `Rules()` and `ApplyRules(defs)` replace the three map methods; no `HotReloadTarget`; apply shares construction's
  load, feed and existing duplicate-ID checks, and is refused once shutdown has closed admission (D1-D2).
- The first hot-added cron rule starts the timer; the overlap skip holds per rule ID across edits; obsolete callbacks
  admit nothing (D3-D4).
- A deployment using stored rules binds exactly one pack before `StartAll`. Its manager waits for the initial watch
  entries and keeps the latest bytes per member. A rules put or delete between the sequence read before the watch opens
  and the read after its initial marker fails that boot before any rule action, even if every rule is valid. Restart
  takes a fresh snapshot (D6).
- semboids and semteams migrate as D8 lists; the CRUD signatures stay as at the pin.
- ADR-094's header separates the ported whole-set activation from the omitted receipts and outcomes (D9).

## Impact

`processor/rule` (the set, apply, cron entries, metrics, the config manager), `config` (`WaitInitial` and its boot
check), `docs/boot.md`, rule docs, ADR-094's header, the ledger. Estimate: about 550 production and 1,400 test lines.
semboids and semteams change their bindings (D8). Merge `origin/main` before the final review.
