# Tasks: adopt-ateam-v049

Each step ends when `task verify` passes on a clean tree at its commit, with ateam v0.4.9 installed. One PR.

## 0. Approval

- [x] 0.1 The owner approves the proposal (Enjoy, 2026-11-29: "Approve as drafted; fill in the approval line for me").

- [x] 0.2 The owner re-approves the proposal and design after the review added the `merge-gate` delta (Enjoy,
  2026-11-29: "Approve as drafted; fill in the approval line for me").

## 1. Pin and templates

- [x] 1.1 Pin `v0.4.9` in both workflows, the merge-gate tool tests, `Taskfile.yml`, `.agents/ateam.json` and
  `.agents/README.md`; copy v0.4.9's base contracts, skills and adapters unedited, including the new coordinator,
  judge and `coordinate` files. Accept: `ateam doctor --check`, `TestAteamTemplatesUnchanged` and
  `TestAteamPinParity` pass.

## 2. SemEngine's own text

- [x] 2.1 Protocol, `AGENTS.md`, rules index, `.agents/README.md`, review policy (`hold_my_beer`), preflight
  skill and `openspec/config.yaml` as the proposal lists.
  Accept: `task ateam:doctor` (size and row parity) and `task docs:check`.
- [x] 2.2 After the approving review record: the spec delta applied to `openspec/specs/` and the change archived in
  one documents-only commit. Accept: `task spec:check`.
