# integration-test-runner

## MODIFIED Requirements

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
