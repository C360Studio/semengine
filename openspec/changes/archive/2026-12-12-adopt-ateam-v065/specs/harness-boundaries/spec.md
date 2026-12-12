# harness-boundaries

## MODIFIED Requirements

### Requirement: ateam doctor gates verify

`scripts/verify.sh` SHALL run `task ateam:doctor` first, and `task ateam:doctor` SHALL run `scripts/ateam doctor
--check` with the session variables (`ATEAM_SESSION_ID`, `CLAUDE_SESSION_ID`, `CODEX_SESSION_ID`, `GEMINI_SESSION_ID`)
unset so it never takes the writer lease. The ateam release is pinned as `v0.6.5` in `.github/workflows/ci.yml`,
`merge-check.yml`, `Taskfile.yml`, and `.agents/ateam.json`, compared by `scripts/doctor.sh` and `TestAteamPinParity`.

#### Scenario: Doctor violation fails verify

- **WHEN** `ateam doctor --check` reports a violation (a missing skill adapter, a drifted base contract, a protocol
  marker missing, `AGENTS.md` at 24,000 bytes or more, a rule-row count that differs between `AGENTS.md` and
  `.agents/rules-index.md`, a binary or hook binary version mismatch against `.agents/ateam.json`, or session-start hook
  latency above its 100 ms ceiling)
- **THEN** `task verify` fails at the `ateam:doctor` step naming the file and the rule

#### Scenario: Doctor warning does not fail verify

- **WHEN** `ateam doctor --check` reports only a warning (hook latency above the 10 ms target but below 100 ms, or a
  shared forge token)
- **THEN** `task verify` continues

### Requirement: Agent setup step 8: Codex model pins

Step 8, Codex. Codex adapters SHALL pin `model = "gpt-6.3-astra"` and `model_reasoning_effort = "medium"` for
`semengine-architect`, `model = "gpt-6.2-sol"` and `model_reasoning_effort = "medium"` for `semengine-developer` and
`semengine-technical-writer`, and `model = "gpt-6.3-astra"` and `model_reasoning_effort = "high"` for
`semengine-reviewer`.

#### Scenario: Codex model or effort changed

- **WHEN** a fixture changes a pinned Codex `model` or `model_reasoning_effort`
- **THEN** the check fails naming the file and the violated rule
