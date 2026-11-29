# Proposal: adopt-ateam-v049

Track: design (two capabilities, `harness-boundaries` and `merge-gate`; one requirement modified in each).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- Hold-my-beer mode is on (`"hold_my_beer": true`), so a coordinator runs alpha.9 and a judge, not you, approves
  proposals, rules design and developer questions, a third rejection, milestone scope and order, and
  `status:needs-decision` issues; gate-file changes and releases still stop for you.
- Judges and coordinators run at the frontier tier, `high` effort, as ateam's defaults say; with `cross_provider` on, a
  judge ruling on Claude's work is Codex (`gpt-6-astra`), and Fable stays out of the loop.
- An OpenSpec change is archived after the approving review, not before ready; recommended: yes, as v0.4.7 does on
  GitHub, so archiving no longer needs a second review.
- A PR's `reviewed-by:` line names only the review record's run; recommended: yes, since the v0.4.9 merge check fails
  any other text there.
- This PR writes no milestone `Order:` lines; the coordinator's first alpha.9 run puts the order to a judge.
- A PR that changes only `.claude/skills/review-pr/` needs a review record, as the v0.4.9 merge check requires; the
  `merge-gate` spec says so.

## Why

SemEngine pins ateam v0.4.5; v0.4.9 was released on 2026-11-29 (issue #785 lists every change from v0.4.6 to v0.4.9
against `main`). The owner asked for the pin before alpha.9 starts, and to finish alpha.9 in hold-my-beer mode, which
ateam built from the process SemEngine runs by hand (Enjoy, 2026-11-29). Nothing on `main` turns red: we set
`ATEAM_REQUIRED_CHECKS` ourselves, so v0.4.9's `Gate files` pin does not apply; our recent `reviewed-by:` lines match
their records; there is no open change, and no `Judged-by:` line.

Approved-by: Coby Leuschke (2026-11-29) sha256:88dab6a2a08c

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
- Hold-my-beer: `.agents/review-policy.json` sets `"hold_my_beer": true`; `AGENTS.md` (Roles, Working here) and
  `.agents/protocol.md` say a judge may rule the gates the coordinator contract lists and records `Judged-by:`, never
  `Approved-by:`, with one new rule row in `AGENTS.md` and `.agents/rules-index.md`; `.agents/README.md` names the
  coordinator and judge model and effort.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.4.9`).
- Modified `merge-gate` (the merge check is ateam review gate at the pin: the documents-only scenario names
  `.claude/skills/review-pr/`).

## Impact

- `.github/workflows/{ci,merge-check}.yml`, `internal/harness/toolcheck/mergegate_test.go`, `Taskfile.yml`,
  `.agents/{ateam.json,README.md,protocol.md,rules-index.md,review-policy.json}`, `AGENTS.md`, `.agents/contracts/`, `.agents/skills/`,
  `.claude/skills/coordinate/`, `.gemini/commands/coordinate.toml`, `openspec/config.yaml`, both specs.
- No open PR overlaps (the five open Dependabot PRs touch no ateam file). Closes #785.
