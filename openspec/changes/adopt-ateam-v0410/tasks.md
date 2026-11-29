# Tasks: adopt-ateam-v0410

Each step ends when `task verify` passes on a clean tree at its commit, with ateam v0.4.10 installed. One PR.

## 0. Approval

- [ ] 0.1 The proposal is approved.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Pin and template

- [ ] 1.1 Pin `v0.4.10` in both workflows, the merge-gate tool tests, `Taskfile.yml`, `.agents/ateam.json` and
  `.agents/README.md`; copy v0.4.10's `.agents/contracts/judge.md` unedited. Accept: `ateam doctor --check`,
  `TestAteamTemplatesUnchanged` and `TestAteamPinParity` pass.

## 2. Archive

- [ ] 2.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Accept: `task spec:check`.
