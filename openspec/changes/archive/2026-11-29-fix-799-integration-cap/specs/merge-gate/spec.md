# merge-gate

## MODIFIED Requirements

### Requirement: Each CI job has a time limit

In `.github/workflows/ci.yml` the job `checks` SHALL have a limit of 15 minutes, about twice its estimated 4 to 7
minutes on `ubuntu-24.04` with 4 cores (owner ruling of 2026-11-11, #599), and the job `integration` a limit of 40
minutes, twice its slowest measured run: its 68 green runs from 2026-11-26 to 2026-11-29 took 14.9 to 19.9 minutes,
median 16.4 (owner ruling of 2026-11-29, #799).

#### Scenario: A limit changed

- **WHEN** the `checks` job has a limit other than 15 minutes, or the `integration` job one other than 40 minutes
- **THEN** the contract test fails naming the job and the limit

#### Scenario: A limit removed

- **WHEN** the `checks` or `integration` job has no `timeout-minutes`
- **THEN** the contract test fails naming the job and the required limit
