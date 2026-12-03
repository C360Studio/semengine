# Proposal: adopt-ateam-v0413

Track: quick (one capability, `harness-boundaries`; one requirement modified).

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- `.agents/protocol.md` takes none of ateam's new protocol text. v0.4.13's template adds an `agy/` branch prefix, a
  `git worktree add --no-track` recipe, a sentence that the archive commit ticks every task, and a "Gate files"
  paragraph. Recommended: leave ours as it is. `ateam doctor --check` passes without them, our protocol already
  says every task is ticked by the archive commit, and no Antigravity agent works here.
- This repository has no gate files from v0.4.13 on. The new contracts say a repository without
  `scripts/gate-files.sh` has none, and we have no such script. Recommended: accept. Workflow edits then need the
  normal review and your proposal approval, and no separate `gate-change-approved` step.
- `.agents/review-policy.json` stays as it is, as at v0.4.10 (`hold_my_beer` on, `codex:gpt-6.2-astra` frontier).
- `.agents/hosts/enjoy.toml` takes v0.4.13's shipped text, and `.agents/ateam.json` gains
  `"ateam_command": "scripts/ateam"`. A reviewer started from Enjoy is then told its own model and effort, and its
  finish command runs our pinned binary and names the host. Recommended: accept; `ateam doctor` warns about the old
  manifest.

## Why

SemEngine pins ateam v0.4.10. v0.4.13 was released on 2026-12-03 (issue #864), and the owner asked for it that day
("let's update to latest ateam and try the prepare skill it brings"). It brings the `prepare` skill, which readies
milestones and issues for a coordinator run, and three releases of review, judge and coordinator fixes.

Approved-by: Coby Leuschke (2026-12-03) sha256:5f5bc6771bd5

## What Changes

- The pin moves from `v0.4.10` to `v0.4.13` in both workflows, the merge-gate tool tests, `Taskfile.yml`,
  `.agents/ateam.json`, `.agents/README.md` and the `harness-boundaries` spec.
- The files `ateam init` writes that changed take v0.4.13's text unedited (`TestAteamTemplatesUnchanged`): the
  `coordinator`, `developer`, `judge` and `reviewer` contracts, and the `coordinate`, `handoff` and `review-pr`
  skills.
- The new `prepare` skill arrives with its Claude and Gemini adapters, and joins the list of ateam's skills in
  `.agents/README.md`, `.agents/rules-index.md` and `agentsetup_test.go`.

## Capabilities

- Modified `harness-boundaries` (ateam doctor gates verify: pin `v0.4.13`).

## Impact

- `.github/workflows/{ci,merge-check}.yml`, `internal/harness/toolcheck/mergegate_test.go`,
  `internal/harness/contract/agentsetup_test.go`, `Taskfile.yml`, `.agents/{ateam.json,README.md,rules-index.md}`,
  `.agents/contracts/`, `.agents/skills/`, `.agents/hosts/enjoy.toml`, `.claude/skills/prepare/`,
  `.gemini/commands/prepare.toml`, `.markdownlint-cli2.yaml`, the spec.
- `spec:check` now fails a changed Requirement over 500 characters and an open task in a newly archived change.
- The only open PRs are Dependabot's (#760 to #764); none touches an ateam pin site. Closes #864.
