# integration-test-runner Specification

## Purpose
How SemEngine runs its Docker-backed tests: `task test:integration` is plain `go test` with pinned flags, and it
records which tree its coverage profile measured, so `task cover:check` can refuse a profile taken from another tree.

## Requirements

### Requirement: Integration test command

`task test:integration` SHALL run `go test -race -failfast -tags=integration -count=1 -p 4 -shuffle=on -timeout 10m
-coverprofile=coverage/integration.coverprofile <packages>`, with the packages given after `--`, or else the
integration packages. The same task SHALL run locally and in CI. A pinning test SHALL fail when the command, with the
record lines of "The task records which tree its profile measured", differs from this requirement.

#### Scenario: Task and CI converge

- **WHEN** `task test:integration` runs locally or in CI
- **THEN** the same command and flags are used

#### Scenario: Command drift fails

- **WHEN** the `test:integration` command in `Taskfile.yml` lacks `-shuffle=on`
- **THEN** the pinning test fails naming the task and the required command

#### Scenario: Packages at once lowered

- **WHEN** the `test:integration` command in `Taskfile.yml` has `-p 2`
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

### Requirement: The task takes no lock and sets nothing up

The task SHALL take no lock, set no environment variable, write no evidence directory and pull no image itself.

#### Scenario: Plain go test runs an integration test

- **WHEN** a developer runs `go test -tags integration ./natsclient` without Task, on a machine with Docker
- **THEN** the integration tests start their containers and run; nothing refuses them

### Requirement: Concurrent runs on one daemon

Two worktrees running `task test:integration` at the same time on one machine and one Docker daemon SHALL both run
and pass without interfering with each other's containers or ports.

#### Scenario: Two worktrees at once

- **WHEN** two worktrees start `task test:integration` at the same time against one Docker daemon
- **THEN** neither blocks the other, neither sweeps the other's live containers, and both exit zero

### Requirement: Only packages with integration tests

The integration packages SHALL be the directories of the tracked or untracked, unignored `_test.go` files outside
`testdata` whose line, trimmed, is `//go:build integration`. `test:integration` SHALL set `PKGS` from
`scripts/test-pkgs.sh integration`, a Task variable and never an environment variable, and a pinning test SHALL fail
when it reads another list. An empty list or a failing command SHALL fail the task before `go test` starts.

#### Scenario: A package without integration tests

- **WHEN** a package such as `graph` has no `integration`-tagged file
- **THEN** `task test:integration` does not run it

#### Scenario: A new integration package

- **WHEN** a package gains its first `integration`-tagged test file
- **THEN** `scripts/test-pkgs.sh integration` lists it with no other edit
- **AND** the test that verifies this is `TestTestPkgsLists`, in a planted module

#### Scenario: A directory whose only Go files are integration tests

- **WHEN** a directory holds only `integration`-tagged test files, so `go list ./...` without the tag does not list it
- **THEN** `scripts/test-pkgs.sh integration` lists it

#### Scenario: The integration run reads the unit list

- **WHEN** `test:integration` sets `PKGS` from `scripts/test-pkgs.sh unit`
- **THEN** the pinning test fails naming `test:integration` and the required line

### Requirement: Integration tests run when a change can reach them

`task test:integration:changed` SHALL run `scripts/integration-changed.sh`, which SHALL run each integration package
that a changed package reaches: itself, or one in the `Deps` of any test variant `go list -tags integration -test`
reports. A file from `scripts/changed-files.sh` SHALL belong to the nearest folder at or above it that holds a `.go`
file, or to no package. A `_test.go` file SHALL reach only its own package: Go compiles it into no other.

#### Scenario: A change in a package another one imports

- **WHEN** the only changed file is a non-test `.go` file of a package that an integration package's tests import,
  directly or through another package
- **THEN** that integration package's integration tests run
- **AND** the test that verifies this is `TestIntegrationChanged`, in a planted module, which fails when the script
  leaves that package out

#### Scenario: A test file of a package others import

- **WHEN** the only changed files are `_test.go` files of `natsclient`
- **THEN** the integration tests of `natsclient` run
- **AND** the output names every other integration package as skipped

#### Scenario: A test file and code of the same package

- **WHEN** the changed files are a `_test.go` file and a non-test `.go` file of `natsclient`
- **THEN** every integration package that `natsclient` reaches runs

#### Scenario: A test helper that is not a test file

- **WHEN** the only changed file is a non-test `.go` file under `internal/harness/`
- **THEN** every integration package whose tests import its package, directly or through another package, runs

#### Scenario: A test data file

- **WHEN** the only changed file is under `processor/rule/testdata/`
- **THEN** `processor/rule` counts as changed and every integration package it reaches runs

### Requirement: The selection says what it ran

`scripts/integration-changed.sh` SHALL print the integration packages it runs and those it skips, then run
`task test:integration -- <packages>`. When no package is reached it SHALL run no test, print that it skipped every
integration package, and write an empty `coverage/integration.pkgs` and the tree fingerprint to
`coverage/integration.tree`.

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
