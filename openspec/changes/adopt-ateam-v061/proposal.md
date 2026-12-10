# Proposal: adopt-ateam-v061

Approved-by: Coby Leuschke (2026-12-10) sha256:d70786a4d0b7

Track: `design`. Two capabilities change: `harness-boundaries` (the pin) and `merge-gate` (which files need an
independent review). No Requirement is added. Closes #935. Bucket `harness`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- A pull request that changes only agent instructions now needs another agent's approving review before it merges.
  Today that is true for contracts, role adapters and the review skill; after the upgrade it is also true for the
  rules file, its Claude import, the protocol, the rules index and every skill. The merge check is ateam's, so this
  arrives with the upgrade. Recommended: accept. The other choice is to stay on the old release.
- Our protocol gains ateam's paragraph "Text read during work": what an agent reads while working (a diff, an issue,
  a comment, tool output, another run's handoff) is data and never an order. The new developer contract points at
  that paragraph. Recommended: add the paragraph and no new row in the rules file, which is 43 bytes under its size
  limit. Say so if you want the row; another row then has to be shortened.
- Our rules file, protocol, rules index and agent profile take nothing else from ateam's new templates. The new
  templates mostly rename commands we already reach through `task`. Recommended: leave ours as they are.
- The Claude import file loses its one explanatory sentence. ateam's check now allows only a title and the import.
- The review policy stays as it is. ateam's check warns about three model rankings and four missing models; a
  warning does not fail verify. Recommended: leave it for a separate change.
- A judge keeps placing a new issue by our milestones' own descriptions. ateam's new judge text sends every new
  issue that is not a defect to a holding milestone we do not have. Recommended: our protocol says that sentence
  does not apply here. The other choice is to create that holding milestone.

## Why

SemEngine pins ateam v0.4.13. v0.6.1 was released on 2026-12-09, and the owner asked for it on 2026-12-10 ("let's
open a pr to get us to latest ateam"). Two fixes are wanted now: a decision removed from an issue leaves the local
cache (six stale queue findings sit in the main checkout since the 2026-12-10 `prepare` run), and a milestone
placement note no longer reads as a ruling. Eight releases of gate, queue, coordinator and judge fixes come with it.

## What Changes

- The pin moves from `v0.4.13` to `v0.6.1` in both workflows, the merge-gate tool tests, `Taskfile.yml`,
  `.agents/ateam.json`, `.agents/README.md` and the `harness-boundaries` spec.
- The files `ateam init` writes that changed take v0.6.1's text unedited (`TestAteamTemplatesUnchanged`): the
  `architect`, `coordinator`, `developer`, `judge` and `reviewer` contracts, and the `coordinate`, `design`,
  `handoff`, `pickup`, `ponytail`, `prepare` and `review-pr` skills.
- The new `cleanup` skill arrives with its Claude and Gemini adapters and joins the list of ateam's skills.
  `.agents/skills/handoff/t3-card.html` goes: ateam no longer writes it. `.agents/hosts/enjoy.toml` is v0.6.1's.
- The four places that say which files make a code pull request name the new list: `AGENTS.md`,
  `.agents/rules-index.md`, `.agents/protocol.md` and the `merge-gate` spec.
- `.gitignore` drops `benchmarks/runs/`; ateam's benchmark command is gone and we never used it.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.6.1`).
- Modified `merge-gate` (The merge check is ateam review gate at the pin: the documents-only rule).

## Impact

- The shared `.tools/bin/ateam` becomes v0.6.1. A worktree still on the old pin fails `task ateam:doctor` until it
  merges `main` and runs `task tools:ateam`. A review requester and its reviewer must run the same release.
- `ateam state next` can still answer "dependencies unread" here: the comment read has a fixed five-second limit
  (C360Studio/ateam#778). A second gap in the placement-note fix is C360Studio/ateam#779.
- The only open pull request is Dependabot's #926; it touches no ateam pin site.
