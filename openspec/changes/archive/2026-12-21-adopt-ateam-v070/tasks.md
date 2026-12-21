# Tasks: adopt-ateam-v070

Track: `quick`. One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`). `sha256:a3d999aa3422` was approved on 2026-12-20; the
  owner then asked for herdr support, and approved the changed proposal on 2026-12-21 at `sha256:fbc77b28f6ad`.

## 1. Pin and templates

- [x] 1.1 Pin `v0.7.0` at every pin site (`Taskfile.yml:13`, `.agents/ateam.json:3`, `ci.yml:63,107`,
  `merge-check.yml:64,107`, `mergegate_test.go`, `.agents/README.md:118`); copy v0.7.0's `judge` contract and
  `coordinate` and `review-pr` skills unedited. Check: `TestAteamPinParity`, `TestAteamTemplatesUnchanged` and
  `TestAgentSetupParity` pass, and `scripts/ateam doctor --check` exits 0.
- [x] 1.2 Add v0.7.0's `.agents/hosts/herdr.toml` unedited and name it in `.agents/protocol.md`. Check: it matches
  the file at ateam's `v0.7.0` tag, and `ateam review request --dry-run` under herdr prints its launch text.

## 2. Verify

- [x] 2.1 `task verify` passes on a clean tree at the head. Passed at `d466af29`.

## 3. Archive

- [x] 3.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
  Approving record: `Verdict: APPROVE` at `9c1f1f98` (https://github.com/C360Studio/semengine/pull/1068#issuecomment-7914167770).
