# Proposal: adopt-ateam-v067

Approved-by: Coby Leuschke (2026-12-17) sha256:fa5e23cddedd

Track: `quick`. One capability changes, `harness-boundaries` (the pin, and what a slow hook does to the doctor
check). No Requirement is added. Closes #803. Bucket `harness`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A slow hook no longer fails `task verify`.** ateam v0.6.7's `doctor --check` reports a session-start hook over
  100 ms as a warning. Nothing in this repository then fails on hook latency, however slow it gets; the reading stays
  in the doctor output. Recommended: accept. The other choice is to keep the failure and #803 with it.
- **The coordinator, developer and judge contracts and the `coordinate` skill are taken unedited**, as
  `TestAteamTemplatesUnchanged` requires. What changes for you: in hold-my-beer mode a judge may answer
  `Yes, with these edits` on a proposal that needs only wording changes, the developer applies exactly those, and the
  same judge checks them before approving. In a later round a judge blocks on a new point only when the edit
  introduced it or a real input reaches it. No judge starts while `ateam state spec-check` warns about the change.
- **The review policy stays as it is.** It already ranks every model v0.6.6 added. ateam ranks `gpt-6.2-sol`
  workhorse where you ranked it frontier on 2026-12-12 (#971), so doctor prints one more ranking warning beside the
  two it prints today for `gpt-6-sol` and `gemini-3.8-flash`. Recommended: keep your ranking.
- **Three gate files change**, each only in the version string: `Taskfile.yml`, `.github/workflows/ci.yml` and
  `.github/workflows/merge-check.yml`. No check is added, removed or reordered.

## Why

`task verify` fails at `ateam:doctor` when one hook-latency sample passes 100 ms, on changes that touch no hook. #803
records it across several unrelated pull requests, at one-minute loads from 3 to 30 on 12 cores. ateam fixed it
upstream (C360Studio/ateam#800) in v0.6.7; SemEngine pins v0.6.5.

## What Changes

- The pin moves from `v0.6.5` to `v0.6.7` in `Taskfile.yml`, `.agents/ateam.json`, both workflows, the merge-gate
  tool tests, `.agents/README.md` and the `harness-boundaries` spec.
- v0.6.7's text replaces the three contracts and the `coordinate` skill. None of the other templates taken
  unedited changed.
- The spec's two doctor scenarios say that hook latency is a warning at any value.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify).

## Impact

- `.tools/bin/ateam` is shared by every worktree, and each `task` run installs its own worktree's pin. Until a parallel
  lane merges `main`, its runs and this one's replace each other's binary; a version mismatch there is this, not a
  defect.
- The merge check's code (`internal/review`) differs between the two releases only in its tests.
- No open pull request touches a pin site's line; Dependabot's #926 edits other lines of `ci.yml`.
