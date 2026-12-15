# integration-test-runner

## MODIFIED Requirements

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
