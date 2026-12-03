# Tasks: adopt-ateam-v0413

Each step ends when `task verify` passes on a clean tree at its commit, with ateam v0.4.13 installed. One PR.

## 0. Approval

- [ ] 0.1 The owner approves the proposal.
  Hold: OPEN-Q proposal awaits owner approval

## 1. Pin and templates

- [ ] 1.1 Pin `v0.4.13` in both workflows, the merge-gate tool tests, `Taskfile.yml`, `.agents/ateam.json` and
  `.agents/README.md`; copy v0.4.13's changed contracts and skills unedited; add the `prepare` skill and its
  adapters. Accept: `ateam doctor --check`, `TestAteamTemplatesUnchanged`, `TestAteamPinParity` and
  `TestAgentSetupParity` pass.

## 2. Archive

- [ ] 2.1 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Accept: `task spec:check`.
