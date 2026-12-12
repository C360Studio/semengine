# Proposal: adopt-ateam-v065

Approved-by: Coby Leuschke (2026-12-12) sha256:ba24dbaae7a5

Track: `quick`. One capability changes, `harness-boundaries` (the pin, the Codex model pins). No Requirement is
added. The merge check's
code (`internal/review`) and doctor are unchanged between v0.6.1 and v0.6.5, so `merge-gate` is untouched.
Closes #971. Bucket `harness`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **How a judge places an unplaced issue.** v0.6.5's judge contract drops the sentence that sent every new feature
  to ateam's own `Under consideration` milestone, so it now gives no placement rule at all. Recommended: remove our
  protocol's "this sentence does not apply here" wording and keep our one rule (place by the open milestones'
  descriptions and the four release rules, else "cannot decide"). The other choice is to drop the paragraph, which
  leaves a judge with no rule.
- **Codex routing moves to the newest models** (owner, 2026-12-12: 6.1 goes away; 6.3 Astra and 6.2 Sol are out).
  The architect, reviewer and judge move to `gpt-6.3-astra`, the developer and writer to `gpt-6.2-sol`; both join
  the review policy's frontier tier, as `gpt-6-sol` is ranked here. `codex:gpt-6.1-sol` leaves the policy.
- **Which model judges a third review rejection.** v0.6.5 starts that judge on a provider other than both runs, or
  else on a model other than both runs' models. With the reviewer on `gpt-6.3-astra`, the README names Codex
  `gpt-6.2-astra` at `high` for that one ruling; it stays in our frontier tier.
- **One judged continuation.** A judge may allow one extra review round; a fourth rejection stops for you. Our
  stricter rule for designs (open findings after three rounds go to you) stays. No text change.
- **The nine reworded skills and two contracts** are taken unedited, as `TestAteamTemplatesUnchanged` requires; the
  pull request lists every sentence whose meaning changed. We keep no local edits in those files.
- **The review policy lists the current Claude models** (owner: "check our claude setup as well"): Fable 5.2 and
  5.1, Sonnet 5.5, Haiku 5.5 and the dated Haiku 4.5, and Codex `gpt-6-luna`, each in the tier ateam's table gives
  it. The Claude adapters' `opus` and `sonnet` aliases already run Opus 5.5 and Sonnet 5.5 and do not change.
  Doctor's two remaining ranking warnings (`gpt-6-sol`, `gemini-3.8-flash`) stay for a separate change.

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
- `.agents/protocol.md` (hold-my-beer paragraph), `.agents/README.md` and `.agents/rules-index.md` (models),
  the four `.codex/agents/` adapters, `agentsetup_test.go` and `.agents/review-policy.json`.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.6.5`; Agent setup step 8: the new models).

## Impact

- The shared `.tools/bin/ateam` becomes v0.6.5; an older worktree fails `task ateam:doctor` until it merges `main`.
- Checked with a v0.6.5 build on 2026-12-12: every open milestone's `Order:` and `After:` lines parse
  (`state next --milestone` names an issue or "no order" for each), and no open issue has a `Depends on:` line naming
  another repository.
- The only other open pull request is Dependabot's #926; it touches no ateam pin site.
