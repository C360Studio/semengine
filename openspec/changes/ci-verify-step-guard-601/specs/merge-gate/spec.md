# merge-gate changes: ci-verify-step-guard-601

## MODIFIED Requirements

### Requirement: CI runs verify as two parallel jobs

In `.github/workflows/ci.yml` the job `checks` SHALL run `task verify -- checks` and the job `integration` SHALL run
`task verify -- integration`, in parallel, neither needing the other. `checks` SHALL end with its verify step; only
`integration` MAY append steps that run when the job has failed (`if: failure()`) after its verify step. Neither verify
step SHALL set `if` or `continue-on-error`. Local `task verify` with no argument stays the full gate (owner ruling of
2026-11-11, #599).

#### Scenario: A job loses its group

- **WHEN** the `integration` job runs `task verify` with no group, or both jobs run the same group
- **THEN** the contract test fails naming the job and its required run line

#### Scenario: A step that always runs follows the integration run line

- **WHEN** a step without `if: failure()` follows the `integration` job's run line
- **THEN** the contract test fails naming the job and its required run line

#### Scenario: A step follows the checks run line

- **WHEN** any step, even one with `if: failure()`, follows the `checks` job's run line
- **THEN** the contract test fails naming the job and its required run line

#### Scenario: A verify step that can be skipped or allowed to fail

- **WHEN** the verify step of `checks` or of `integration` sets `if` or `continue-on-error`, whatever the value
- **THEN** the contract test fails naming the job, its required run line and the field
