# integration-test-runner

## MODIFIED Requirements

### Requirement: Integration test command

`task test:integration` SHALL run `go test -race -failfast -tags=integration -count=1 -p 2 -shuffle=on -timeout 10m
-coverprofile=coverage/integration.coverprofile <packages>`, with the packages given after `--`, or else the
integration packages. The same task SHALL run locally and in CI. A pinning test SHALL fail when the command, with the
`coverage/integration.tree` and `coverage/integration.pkgs` lines in the requirement "The task records which tree
its profile measured", differs from this requirement.

#### Scenario: Task and CI converge

- **WHEN** `task test:integration` runs locally or in CI
- **THEN** the same command and flags are used

#### Scenario: Command drift fails

- **WHEN** the `test:integration` command in `Taskfile.yml` lacks `-shuffle=on`
- **THEN** the pinning test fails naming the task and the required command

### Requirement: The task records which tree its profile measured

`task test:integration` SHALL remove `coverage/integration.tree` and `coverage/integration.pkgs` before `go test`
starts and, only when `go test` exits zero, write the packages it ran to `coverage/integration.pkgs` and then the tree
fingerprint `scripts/tree-state.sh` prints to `coverage/integration.tree`.

#### Scenario: A failed run's profile is refused

- **WHEN** `go test` fails in `task test:integration` and `task cover:check` runs next
- **THEN** `coverage/integration.tree` is absent and `cover:check` exits non-zero saying no passing integration run
  measured this tree

#### Scenario: A focused run records its packages

- **WHEN** `task test:integration -- ./natsclient` passes
- **THEN** `coverage/integration.pkgs` holds `./natsclient` and nothing else

### Requirement: Cover check refuses a profile from another tree

`task cover:check` SHALL read the integration profile from `coverage/integration.coverprofile` and the packages it
measured from `coverage/integration.pkgs`, and SHALL refuse both when `coverage/integration.tree` or
`coverage/integration.pkgs` is missing, or the fingerprint differs from the tree as it is now.

#### Scenario: A profile from a changed tree

- **WHEN** `coverage/integration.tree` differs from the fingerprint of the tree as it is now
- **THEN** `task cover:check` refuses the integration profile

#### Scenario: No package list

- **WHEN** `coverage/integration.pkgs` is absent and the fingerprint matches
- **THEN** `task cover:check` exits non-zero saying no passing integration run measured this tree

## ADDED Requirements

### Requirement: Integration tests run when a change can reach them

`task test:integration:changed` SHALL run `scripts/integration-changed.sh`, which SHALL run each integration package
that a changed package reaches: the package itself, or one in the `Deps` that `go list -tags integration -test`
reports for any of its test variants. A file from `scripts/changed-files.sh` SHALL belong to the nearest folder at or
above it that holds a `.go` file, or to no package.

#### Scenario: A change in a package another one imports

- **WHEN** the only changed file is a non-test `.go` file of a package that an integration package's tests import,
  directly or through another package
- **THEN** that integration package's integration tests run
- **AND** the test that verifies this is `TestIntegrationChanged`, in a planted module, which fails when the script
  leaves that package out

#### Scenario: A test data file

- **WHEN** the only changed file is under `processor/rule/testdata/`
- **THEN** `processor/rule` counts as changed and every integration package it reaches runs

### Requirement: The selection says what it ran

`scripts/integration-changed.sh` SHALL print the integration packages it runs and those it skips, then run
`task test:integration -- <packages>`. When no package is reached it SHALL run no test, print that it skipped every
integration package, and write an empty `coverage/integration.pkgs`, a profile with no blocks to
`coverage/integration.coverprofile`, and the tree fingerprint to `coverage/integration.tree`.

#### Scenario: A change no integration package reaches

- **WHEN** the changed files are `docs/testing.md` and a file under `openspec/`
- **THEN** no integration test runs and the output says every integration package was skipped
- **AND** `task cover:check` then checks every floor not read from the integration profile

### Requirement: Changes the import graph cannot see run every integration test

`scripts/integration-changed.sh` SHALL hold, in one list, the paths whose change runs `task test:integration` with no
packages: `go.mod`, `go.sum`, `.task-version`, `Taskfile.yml`, `.github/workflows/ci.yml`,
`internal/harness/natsfixture/nats-image`, the scripts `verify.sh`, `test-pkgs.sh`, `tree-state.sh`,
`cover-check.sh`, `changed-files.sh` and `integration-changed.sh` under `scripts/`, `graph/lexical/testdata/` and
`configs/`. A path ending in `/` SHALL match every file under it.

#### Scenario: A module file changed

- **WHEN** the changed files include `go.sum`
- **THEN** every integration package runs and the output names `go.sum`

### Requirement: Every integration test runs when the selection cannot be made

When `scripts/changed-files.sh` exits 3, or `go list` fails, `scripts/integration-changed.sh` SHALL run
`task test:integration` with no packages and print why.

#### Scenario: A push to main

- **WHEN** `GITHUB_ACTIONS` is `true` and `GITHUB_EVENT_NAME` is `push`
- **THEN** every integration package runs

#### Scenario: The import graph cannot be read

- **WHEN** `go list` exits non-zero
- **THEN** every integration package runs and the output says the import graph could not be read

### Requirement: Cover check checks the floors whose tests ran

`task cover:check` SHALL skip each floor read from the `integration` or `merged` profile whose package is an
integration package (`scripts/test-pkgs.sh integration`) not listed in `coverage/integration.pkgs`, printing that it
was skipped because its integration tests did not run. Every other floor SHALL be checked as before.

#### Scenario: A floor whose package did not run

- **WHEN** `coverage/integration.pkgs` lists `./natsclient` only
- **THEN** the `processor/rule` floor is skipped and named, and the `natsclient` floor is checked

#### Scenario: A floor below its threshold still fails

- **WHEN** `coverage/integration.pkgs` lists `./natsclient` and its merged coverage is below 80%
- **THEN** `task cover:check` exits non-zero naming `natsclient`
