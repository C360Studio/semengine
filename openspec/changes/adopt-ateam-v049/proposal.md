# Proposal: adopt-ateam-v049

Track: quick (one capability, `harness-boundaries`; one requirement modified, the pin).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- The coordinator and judge files ateam now writes are carried unused; recommended: no coordinator runs and
  `hold_my_beer` stays off, so every gate stays yours.
- An OpenSpec change is archived after the approving review, not before ready; recommended: yes, as v0.4.7 does on
  GitHub, so archiving no longer needs a second review.
- A PR's `reviewed-by:` line names only the review record's run; recommended: yes, since the v0.4.9 merge check fails
  any other text there.
- Milestones get no `Order:` lines yet; recommended: leave them, `ateam state next` then reports them unordered.

## Why

SemEngine pins ateam v0.4.5; v0.4.9 was released on 2026-11-29 (issue #785 lists every change from v0.4.6 to v0.4.9
against `main`). The owner asked for the pin before alpha.9 starts (Enjoy, 2026-11-29). Nothing on `main` turns red:
we set `ATEAM_REQUIRED_CHECKS` ourselves, so v0.4.9's `Gate files` pin does not apply; our recent `reviewed-by:` lines
match their records; there is no open change, and no `Judged-by:` line.

Approved-by:

## What Changes

- The pin moves from `v0.4.5` to `v0.4.9` in both workflows, the merge-gate tool tests, `Taskfile.yml`,
  `.agents/ateam.json`, `.agents/README.md` and the `harness-boundaries` spec.
- ateam's base contracts (developer, reviewer, and the new coordinator and judge), its `design`, `handoff`, `pickup`
  skills and the new `coordinate` skill with its Claude and Gemini adapters take v0.4.9's text unedited
  (`TestAteamTemplatesUnchanged` requires every file `ateam init` writes).
- SemEngine's own text: `.agents/protocol.md` takes v0.4.9's Clarify (recommended options) and Close (archive after
  approval on GitHub) wording and says `reviewed-by:` names the record's run; `AGENTS.md` and `.agents/rules-index.md`
  follow where a row says archive is the last content commit; the preflight skill and `openspec/config.yaml` take
  v0.4.9's template changes merged with ours.

Not taken: coordinator use, `hold_my_beer`, milestone `Order:` lines, a `gate-files.yml` workflow.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.4.9`).

## Impact

- `.github/workflows/{ci,merge-check}.yml`, `internal/harness/toolcheck/mergegate_test.go`, `Taskfile.yml`,
  `.agents/{ateam.json,README.md,protocol.md,rules-index.md}`, `AGENTS.md`, `.agents/contracts/`, `.agents/skills/`,
  `.claude/skills/coordinate/`, `.gemini/commands/coordinate.toml`, `openspec/config.yaml`, the spec.
- No open PR overlaps (the five open Dependabot PRs touch no ateam file). Closes #785.
