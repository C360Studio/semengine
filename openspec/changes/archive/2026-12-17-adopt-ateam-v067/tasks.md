# Tasks: adopt-ateam-v067

Track: `quick`. One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`). Approved as proposed in the coordinator conversation on
  2026-12-17, at `sha256:fa5e23cddedd`.

## 1. Pin and templates

- [x] 1.1 Pin `v0.6.7` at every pin site (`Taskfile.yml:13`, `.agents/ateam.json:3`, `ci.yml:63,107`,
  `merge-check.yml:64,107`, `mergegate_test.go`, `.agents/README.md:118`); copy v0.6.7's `coordinator`, `developer`
  and `judge` contracts and `coordinate` skill unedited. Check: `TestAteamPinParity`, `TestAteamTemplatesUnchanged` and
  `TestAgentSetupParity` pass, and `scripts/ateam doctor --check` exits 0.
- [x] 1.2 Show the fix on this repository: with the process slowed until the hook reads over 100 ms, `doctor --check`
  exits 1 at v0.6.5 and 0 with a warning at v0.6.7. Check: both outputs are on the pull request.

## 2. Verify

- [x] 2.1 `task verify` passes on a clean tree at the head. Passed at `0d98d6a8`, and at `4ce0bfa8`
  after merging `main`.

## 3. Archive

- [x] 3.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
  Approving record: `Verdict: APPROVE` at `4ce0bfa8` (PR #1051 comment 7814509667).
