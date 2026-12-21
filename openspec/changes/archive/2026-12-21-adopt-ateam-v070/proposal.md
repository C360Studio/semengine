# Proposal: adopt-ateam-v070

Approved-by: Coby Leuschke (2026-12-21) sha256:fbc77b28f6ad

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
- **Reviews launch on the herdr app.** v0.7.0's `.agents/hosts/herdr.toml` is added unedited, so under herdr
  `ateam review request` tells the implementer how to start the reviewer in a new `hc` terminal and the reviewer's
  notify reaches the implementer with `hc send`. A codex reviewer runs unattended in codex's `workspace-write` sandbox.
  ateam refuses a codex reviewer there until codex trusts this checkout's hooks: you run `codex` once in the main
  checkout and approve them. A host manifest decides what `review_launch: agent` runs, so ateam counts it as a gate
  file. Recommended: accept. The other choice is to keep starting reviewers yourself under herdr.
- **Four gate files change**: the new `.agents/hosts/herdr.toml` above, and three others only in the version string:
  `Taskfile.yml`, `.github/workflows/ci.yml` and `.github/workflows/merge-check.yml`. No check is added, removed or
  reordered.

## Why

ateam v0.7.0 adds the usage hold and milestone progress the coordinator now uses, makes `ateam review request` read
earlier rejections from the pull request itself, and makes `ateam state prune` ask git again before it removes a
branch. SemEngine pins v0.6.7.

## What Changes

- The pin moves from `v0.6.7` to `v0.7.0` in `Taskfile.yml`, `.agents/ateam.json`, both workflows, the merge-gate
  tool tests, `.agents/README.md` and the `harness-boundaries` spec.
- `.agents/hosts/herdr.toml` is v0.7.0's file, unedited; `.agents/protocol.md` names it beside `enjoy.toml`.
- v0.7.0's text replaces the judge contract and the `coordinate` and `review-pr` skills. No other template taken
  unedited changed.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify).

## Impact

- `.tools/bin/ateam` is shared by every worktree, and each `task` run installs its own worktree's pin. No other lane is
  open today; one opened before this merges replaces this lane's binary and the reverse.
- No open pull request touches a pin site's line; Dependabot's #926 edits other lines of `ci.yml`.
