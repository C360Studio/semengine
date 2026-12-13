# merge-gate

## MODIFIED Requirements

### Requirement: Verify runs both unit steps, the repeat step last

`scripts/verify.sh` SHALL run `task test:unit`, `task test:tools:changed` and `task test:repeat`, with `test:repeat`
last. Every test without a build tag in a unit package then runs once under the race detector at one CPU, and in a
repeat package also five times without it at one CPU in shuffled order. In a package whose integration tests
`task test:integration:changed` runs, it also runs once under the race detector on every CPU.

#### Scenario: Step removed from verify

- **WHEN** `scripts/verify.sh` does not list `test:repeat`
- **THEN** the pinning test fails naming the missing step

#### Scenario: Repeat step not last

- **WHEN** `scripts/verify.sh` lists a step after `test:repeat`
- **THEN** the pinning test fails saying `test:repeat` must be the last step

#### Scenario: Tool step removed from verify

- **WHEN** `scripts/verify.sh` does not list `test:tools:changed`
- **THEN** the pinning test fails naming the missing step

### Requirement: Verify runs in groups

`scripts/verify.sh` SHALL take an optional group name and walk its one step list in order: with no name it runs every
step; `checks` runs every step but `test:integration:changed` and `cover:check`; `integration` runs only
`ateam:doctor`, `test:integration:changed` and `cover:check`. Each run SHALL print its host lines and step timings and
fail when tracked files changed. Any other name SHALL fail before any step. `task verify` SHALL pass the arguments
after `--` to it.

#### Scenario: Full run

- **WHEN** `scripts/verify.sh` runs with no argument
- **THEN** it runs every step of its list in order, `test:integration:changed` and `cover:check` included

#### Scenario: The checks group

- **WHEN** `scripts/verify.sh checks` runs
- **THEN** it runs every step of its list in order but `test:integration:changed` and `cover:check`

#### Scenario: The integration group

- **WHEN** `scripts/verify.sh integration` runs
- **THEN** it runs `ateam:doctor`, `test:integration:changed` and `cover:check`, in that order, and no other step

#### Scenario: An unknown group

- **WHEN** `scripts/verify.sh bogus` runs
- **THEN** it runs no step, exits non-zero and names `checks` and `integration`

### Requirement: How the changed files are found

`scripts/changed-files.sh` SHALL print the changed files, one per line, for `scripts/tools-changed.sh` and
`scripts/integration-changed.sh`. Outside GitHub Actions they SHALL be what `git diff --name-only --no-renames`
reports against `git merge-base HEAD origin/main`, plus untracked files git does not ignore. In a `pull_request` run
the base SHALL be the merge base with `origin/$GITHUB_BASE_REF`, and CI's `checks` and `integration` jobs SHALL check
out with `fetch-depth: 0`.

#### Scenario: A push to main

- **WHEN** `GITHUB_ACTIONS` is `true` and `GITHUB_EVENT_NAME` is `push`
- **THEN** `task test:tools` runs, and `task test:integration` runs every integration package

#### Scenario: No base to compare against

- **WHEN** `origin/main` does not exist in a local clone
- **THEN** `task test:tools` runs and the output says no merge base was found

#### Scenario: Full history dropped from CI

- **WHEN** the `checks` or `integration` job's checkout step in `.github/workflows/ci.yml` has no `fetch-depth: 0`
- **THEN** `TestCIWorkflowPinned` fails naming the job and the setting

## ADDED Requirements

### Requirement: Every test runs when the changed files cannot be found

A `push` run, any other event, or a git command that fails SHALL make `scripts/changed-files.sh` exit 3 with the
reason on standard error, and each caller SHALL then run every test of its lane, saying why.

#### Scenario: Another CI event

- **WHEN** `GITHUB_ACTIONS` is `true` and `GITHUB_EVENT_NAME` is `workflow_dispatch`
- **THEN** `scripts/changed-files.sh` exits 3 naming the event, and `task test:tools` runs
- **AND** the test that verifies this is `TestChangedFiles`
