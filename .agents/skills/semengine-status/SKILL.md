---
name: semengine-status
description: >-
  Report SemEngine package port progress, active PR claims, known flakes, and GitHub
  milestone/issue queue hygiene, and sync the GitHub Project v2 tracker. Use when asked for port
  status, auditing the issue queue, or updating the project board.
---

# Check and sync SemEngine port status

Read [the shared protocol](../../protocol.md) first. `docs/admission-ledger.yaml` is the source of truth for package
admission against the SemStreams pin (`8b99efe9`), and GitHub milestones (`v0.1.0-alpha.7`, `v0.1.0-alpha.8`,
`v0.1.0-alpha.9`, `v0.1.0-alpha.10`, `tier-2`, `backlog`), issues, and draft PRs hold live project state.

## Run the status scoreboard and hygiene check

From the repository or worktree root, run:

```bash
task status                 # full local ledger scoreboard + live GitHub milestones, PRs, flakes, and issue hygiene
task status -- --offline    # local 65-package Tier-0 + service 7-PR scoreboard only (no network)
task status -- --check      # fail if any milestone title has whitespace or any open issue lacks a milestone/label
```

## Milestone and label rules for every issue and PR

Every open issue MUST carry:

1. **A milestone:** an active release milestone (`v0.1.0-alpha.<N>` and its successors), `tier-2` (separately
   admitted LLM-backed features), `later` (work that waits for a named event) or `tests and tooling`. `backlog` takes
   no new issue, and an issue still there waits for the owner to place or close it (protocol, "File"). A new
   milestone's title is a slug: no spaces, colons, or characters that break unquoted GitHub search. `tests and
   tooling` is the one approved title with spaces (owner, 2026-12-17): `task status -- --check` reports
   `milestone title 'tests and tooling' contains whitespace` while it is open. That line is expected; moving issues
   or renaming the milestone is not the fix, and a search for it quotes the title. Read each open milestone's current
   scope from GitHub (`gh api 'repos/C360Studio/semengine/milestones?state=open'`).
2. **At least one classification label:**
   - `bug` for defects in carried, ported, or harness code;
   - `class:port-refactor` for structural adaptations away from the pin shape;
   - `class:flake` for a test or check that passes and fails on the same tree (blocks `task merge:check`);
   - `enhancement` or `documentation` for tooling, ADR carry-ins, or doc/comment updates;
   - `type:epic`, `status:blocked`, or `status:needs-decision` where applicable per `.agents/protocol.md`.

When `task status -- --check` reports a violation, inspect the issue body and open milestones, then assign the
milestone and label with:

```bash
gh issue edit <n> --milestone "<release milestone|tier-2|later|tests and tooling>" --add-label "<label>"
```

## Sync the GitHub Project v2 board

To attach open issues and pull requests and reconcile their `Stage` column on the organization's `SemEngine Port
Tracker` GitHub Project v2 board:

```bash
task status -- --sync-project
```

`scripts/port-status.sh` matches the board's six `Stage` single-select options by numeric prefix (`1.` through `6.`):
`1. In Progress (Active PRs)`, `2. v0.1.0-alpha.7`, `3. v0.1.0-alpha.8`, `4. v0.1.0-alpha.9`, `5. v0.1.0-alpha.10`,
and `6. tier-2 / backlog`. Keep those option labels aligned with the active `v0.1.0-alpha.<N>` mapping in
`scripts/port-status.sh` whenever serial milestones advance.

If `gh` reports a missing `project` scope, ask the user to run `gh auth refresh -s project` in their terminal once, then
re-run `task status -- --sync-project`.
