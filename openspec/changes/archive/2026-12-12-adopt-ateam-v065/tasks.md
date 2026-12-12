# Tasks: adopt-ateam-v065

Track: `quick`. One PR. Each step ends when `task verify` passes on a clean tree with ateam v0.6.5 installed.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`). Approved as proposed in the Enjoy conversation on
  2026-12-12, at `sha256:1ad13ab448a8`; approved again with the Codex routing and Claude model lines, the same day,
  at `sha256:63bd242520c4`; approved again with the routing on `gpt-6.3-astra` and `gpt-6.2-sol`, the same day, at
  `sha256:ba24dbaae7a5`.

## 1. Pin and templates

- [x] 1.1 Pin `v0.6.5` at every pin site (`Taskfile.yml:13`, `.agents/ateam.json:3`, `ci.yml:63,107`,
  `merge-check.yml:64,107`, `mergegate_test.go`, `.agents/README.md:117`); copy v0.6.5's changed contracts and skills
  unedited. Check: `TestAteamPinParity`, `TestAteamTemplatesUnchanged` and `TestAgentSetupParity` pass, and
  `scripts/ateam doctor --check` exits 0.

## 2. Local text

- [x] 2.1 `.agents/protocol.md`'s hold-my-beer paragraph drops the `Under consideration` exception and keeps the
  placement rule; `.agents/README.md` names the third-rejection judge's model. Check: `task docs:check`.
- [x] 2.2 The Codex adapters, README, rules index and agent-setup test name `gpt-6.3-astra` (architect, reviewer)
  and `gpt-6.2-sol` (developer, writer); the review policy adds both, drops `codex:gpt-6.1-sol` and adds the current
  Claude models and `codex:gpt-6-luna`, with the Codex frontier entries newest first, since `ateam review request`
  takes the first eligible one. Check: `TestAgentSetupParity` passes; in a clone whose `origin/main` is set to this
  branch's head (the candidate policy), `ateam review compare --implementer claude:opus:high --reviewer
  codex:gpt-6.3-astra:high` passes and `ateam review request --dry-run --implementer claude:opus:high 972` launches
  `gpt-6.3-astra` at `high`; against today's `main` the compare rejects `gpt-6.3-astra` as unranked.
- [x] 2.3 The pull request answers the six checks of #971, listing each reworded skill or contract sentence whose
  meaning changed. Check: the answers are posted on the pull request.

## 3. Verify

- [x] 3.1 `task verify` passes on a clean tree at the head, and `scripts/ateam state sync`, `queue-check` and `next`
  run eight times in a fresh checkout with no `dependencies unread`. Check: counts recorded on the pull request.
  Fresh-checkout runs: 8 of 8 clean (PR #972 comment 7651622298). `task verify` at `efe86cc5` failed only on #973's
  hung `maxdelivery` test and `cover:check` after it; accepted by the owner's waiver recorded on PR #972.

## 4. Archive

- [x] 4.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
  Approving record: round 2, `Verdict: APPROVE` at `f34e70b2` (PR #972 comment 7652168784).
