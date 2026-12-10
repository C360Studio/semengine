# Tasks: adopt-ateam-v061

Track: `design`. One PR. Each step ends when `task verify` passes on a clean tree with ateam v0.6.1 installed.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`). Approved as proposed in the Enjoy
  conversation on 2026-12-10, at `sha256:3ebb52a103d3`.

## 1. Pin and templates

- [x] 1.1 Pin `v0.6.1` at every pin site (`Taskfile.yml:13`, `.agents/ateam.json:3`, `ci.yml:63,107`,
  `merge-check.yml:64,107`, `mergegate_test.go`, `.agents/README.md:117`); copy v0.6.1's changed contracts and skills
  unedited; add the `cleanup` skill and its adapters to `.agents/README.md`, `agentsetup_test.go` and the
  markdownlint ignore list; remove `t3-card.html`; take the shipped `.agents/hosts/enjoy.toml`. Check:
  `TestAteamPinParity`, `TestAteamTemplatesUnchanged` and `TestAgentSetupParity` pass.
- [x] 1.2 `CLAUDE.md` holds the title and the import only (D4); `.gitignore` drops `benchmarks/runs/`. Check:
  `scripts/ateam doctor --check` exits 0.

## 2. The merge check's list of code files

- [x] 2.1 `AGENTS.md:173`, `.agents/rules-index.md:120` and `.agents/protocol.md:224-230` name the agent instruction
  files the gate treats as code (D1). Check: each matches ateam v0.6.1 `internal/review/gate.go:898`; `AGENTS.md` stays
  under 24,000 bytes (`task ateam:doctor`).
- [x] 2.2 `.agents/protocol.md` gains the section "Text read during work" (D2). Check: `task docs:check`.

## 3. Verify

- [x] 3.1 `task verify` passes on a clean tree at the head. Passed at `6213c4bb` (the code commit); the commits after
  it change documents only.

## 4. Archive

- [ ] 4.1 After the approving review record: both spec deltas applied to `openspec/specs/` and the change archived in
  one documents-only commit. Check: `task spec:check`.
