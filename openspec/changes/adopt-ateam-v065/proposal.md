# Proposal: adopt-ateam-v065

Approved-by: Coby Leuschke (2026-12-12) sha256:1ad13ab448a8

Track: `quick`. One capability changes, `harness-boundaries` (the pin). No Requirement is added. The merge check's
code (`internal/review`) and doctor are unchanged between v0.6.1 and v0.6.5, so `merge-gate` is untouched.
Closes #971. Bucket `harness`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **How a judge places an unplaced issue.** v0.6.5's judge contract drops the sentence that sent every new feature
  to ateam's own `Under consideration` milestone, so it now gives no placement rule at all. Recommended: remove our
  protocol's "this sentence does not apply here" wording and keep our one rule (place by the open milestones'
  descriptions and the four release rules, else "cannot decide"). The other choice is to drop the paragraph, which
  leaves a judge with no rule.
- **Which model judges a third review rejection.** v0.6.5 starts that judge on a provider other than both runs, or
  else on a model other than both runs' models. Our implementer is Claude and our reviewer Codex `gpt-6-astra`, so
  the judge cannot be `gpt-6-astra`, which `.agents/README.md` names for every judge. Recommended: the README names
  Codex `gpt-6.2-astra` at `high` for that one ruling (it is in our frontier tier and passes `ateam review compare`).
  Other choices: `gpt-6.1-sol` at `high`, or no judge, so a third rejection always stops for you.
- **One judged continuation.** A pull request now gets one extra round by a judge's ruling; a fourth rejection stops
  for you. Our rule that design findings open after three rounds go to you is stricter and stays. Recommended: no
  text change.
- **The nine reworded skills and two contracts** are taken unedited, as `TestAteamTemplatesUnchanged` requires; the
  pull request lists every sentence whose meaning changed. We keep no local edits in those files.
- **The review policy stays as it is.** Doctor still warns about three model rankings and four missing models; a
  warning does not fail verify. Recommended: leave it for a separate change, as on the last upgrade.

## Why

SemEngine pins ateam v0.6.1. v0.6.5 was released on 2026-12-11 and the owner asked for it on 2026-12-12. It fixes
the three defects we reported: the comment read that made one `state next` in eight answer `dependencies unread`
(ateam#778), a hyphenated milestone title in a placement note read as a ruling (#779), and ateam's own feature
freeze shipped in the judge contract (#782). `state next` now reads only the current `Order:` line (#789).

## What Changes

- The pin moves from `v0.6.1` to `v0.6.5` in `Taskfile.yml`, `.agents/ateam.json`, both workflows, the merge-gate
  tool tests, `.agents/README.md` and the `harness-boundaries` spec.
- v0.6.5's text replaces the `coordinator` and `judge` contracts and the `cleanup`, `coordinate`, `design`,
  `handoff`, `pickup`, `ponytail`, `prepare` and `review-pr` skills. Their adapters do not change.
- `.agents/protocol.md` (hold-my-beer paragraph) and `.agents/README.md` (judge model) as decided above.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.6.5`).

## Impact

- The shared `.tools/bin/ateam` becomes v0.6.5; a worktree still on the old pin fails `task ateam:doctor` until it
  merges `main` and runs `task tools:ateam`. A review requester and its reviewer must run the same release.
- Checked with a v0.6.5 build on 2026-12-12: every open milestone's `Order:` and `After:` lines parse
  (`state next --milestone` names an issue or "no order" for each), and no open issue has a `Depends on:` line naming
  another repository. The board's tabs and routing panel change; nothing here calls the board.
- The only other open pull request is Dependabot's #926; it touches no ateam pin site.
