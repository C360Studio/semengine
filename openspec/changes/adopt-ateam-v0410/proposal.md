# Proposal: adopt-ateam-v0410

Track: quick (one capability, `harness-boundaries`; one requirement modified).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- `.agents/review-policy.json` stays as it is. v0.4.10's `ateam doctor` warns that our `model_tiers` ranks
  `codex:gpt-6-sol` and `codex:gpt-6.1-sol` frontier and `gemini:gemini-3.8-flash` workhorse, one tier above ateam's
  reference table, and lacks four of its entries. Recommended: keep it. The warning does not fail verify, and
  re-ranking reviewers is its own call, as it was at v0.4.5.
- `.agents/ateam.json` gets no `default_branch`. Our default branch is `main`, which ateam finds unaided.
- Epic #9 has 100 comments, so v0.4.10 counts it as unread. Recommended: no action. `ateam state next` does not stop
  on it today (it names #25).

## Why

SemEngine pins ateam v0.4.9. v0.4.10 was released on 2026-11-29 (issue #807). The owner asked for it on 2026-11-29 in
the alpha.9 coordinator conversation ("You can pin latest ateam to get fix"). v0.4.9's 2.5 s comment budget in
`ateam state sync` times out on this repository, so `ateam state next` always printed `next: none (dependencies
unread)` (ateam#507). At v0.4.10 a sync here took 4.9 s and `next` names #25. `ateam review compare` and `review
request` now rank runs by `main`'s committed review policy, the copy the merge check reads (ateam#509).

Approved-by: Coby Leuschke (2026-11-29) sha256:c01b38d0bd94

## What Changes

- The pin moves from `v0.4.9` to `v0.4.10` in both workflows, the merge-gate tool tests, `Taskfile.yml`,
  `.agents/ateam.json`, `.agents/README.md` and the `harness-boundaries` spec.
- `.agents/contracts/judge.md` takes v0.4.10's text unedited (`TestAteamTemplatesUnchanged`). It is the only file
  `ateam init` writes that changed between the two releases. The new sentence tells a judge to rerun compare when the
  quoted output names a policy other than the default branch's.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.4.10`).

## Impact

- `.github/workflows/{ci,merge-check}.yml`, `internal/harness/toolcheck/mergegate_test.go`, `Taskfile.yml`,
  `.agents/{ateam.json,README.md}`, `.agents/contracts/judge.md`, the spec.
- The workflows are gate files, so the merge needs the owner's `gate-change-approved`.
- None of the open PRs (#793, #794, #796, #801 and the Dependabot PRs) touches an ateam pin site. Closes #807.
