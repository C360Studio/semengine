# Proposal: adopt-ateam-v070

Approved-by: Coby Leuschke (2026-12-20) sha256:a3d999aa3422

Track: `quick`. One capability changes, `harness-boundaries` (the pinned release only). No Requirement is added.
Closes #1067. Bucket `tests and tooling`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **ateam's board goes away.** v0.7.0 removes `ateam serve`, its web page and its webhook endpoints. Nothing in this
  repository uses them, and no workflow or script starts the server. If you run `ateam serve` on your own machine,
  stop it and delete any webhook that points at it. Recommended: accept.
- **The judge contract and the `coordinate` and `review-pr` skills are taken unedited**, as
  `TestAteamTemplatesUnchanged` requires. What changes for you: a coordinator checks `ateam usage` before it starts a
  developer, judge or reviewer run, and holds that run while the subscription limit it would spend is used up; it
  names the hold and its reset time in its message to you, and you can tell it to start the run anyway. Its messages
  to you end with the `ateam usage` output and the milestone progress lines of `ateam state next`. The judge text
  drops a mention of the board; `review-pr` changes one ateam-only example.
- **Three gate files change**, each only in the version string: `Taskfile.yml`, `.github/workflows/ci.yml` and
  `.github/workflows/merge-check.yml`. No check is added, removed or reordered.

## Why

ateam v0.7.0 adds the usage hold and milestone progress the coordinator now uses, makes `ateam review request` read
earlier rejections from the pull request itself, and makes `ateam state prune` ask git again before it removes a
branch. SemEngine pins v0.6.7.

## What Changes

- The pin moves from `v0.6.7` to `v0.7.0` in `Taskfile.yml`, `.agents/ateam.json`, both workflows, the merge-gate
  tool tests, `.agents/README.md` and the `harness-boundaries` spec.
- v0.7.0's text replaces the judge contract and the `coordinate` and `review-pr` skills. No other template taken
  unedited changed.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify).

## Impact

- `.tools/bin/ateam` is shared by every worktree, and each `task` run installs its own worktree's pin. No other lane is
  open today; one opened before this merges replaces this lane's binary and the reverse.
- No open pull request touches a pin site's line; Dependabot's #926 edits other lines of `ci.yml`.
