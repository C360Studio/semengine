# Tasks: adopt-ateam-v070

Track: `quick`. One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`). Approved as proposed in the developer conversation on
  2026-12-20, at `sha256:a3d999aa3422`.

## 1. Pin and templates

- [x] 1.1 Pin `v0.7.0` at every pin site (`Taskfile.yml:13`, `.agents/ateam.json:3`, `ci.yml:63,107`,
  `merge-check.yml:64,107`, `mergegate_test.go`, `.agents/README.md:118`); copy v0.7.0's `judge` contract and
  `coordinate` and `review-pr` skills unedited. Check: `TestAteamPinParity`, `TestAteamTemplatesUnchanged` and
  `TestAgentSetupParity` pass, and `scripts/ateam doctor --check` exits 0.

## 2. Verify

- [x] 2.1 `task verify` passes on a clean tree at the head. Passed at `784591fc`.

## 3. Archive

- [ ] 3.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
