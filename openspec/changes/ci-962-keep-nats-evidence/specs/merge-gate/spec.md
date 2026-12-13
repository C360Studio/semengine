# merge-gate

## ADDED Requirements

### Requirement: A failed Integration job keeps the NATS evidence

The `Integration` job SHALL set `SEMENGINE_NATS_EVIDENCE_DIR` to a folder under the runner's temporary directory, and
only when the job has failed SHALL run `natsevidence` on that folder and then upload it as the run artifact
`nats-evidence` through `actions/upload-artifact` pinned by commit. A job that passes SHALL upload nothing.

#### Scenario: A failed assertion and a timeout

- **WHEN** one package fails an assertion and another reaches `go test -timeout`, each after creating a stream and a
  consumer
- **THEN** the run's `nats-evidence` artifact holds a folder for each package's server with `server.log` and
  `jetstream.json` naming that stream and consumer

#### Scenario: A passing job

- **WHEN** the `Integration` job passes
- **THEN** the run has no `nats-evidence` artifact

## MODIFIED Requirements

### Requirement: CI runs verify as two parallel jobs

In `.github/workflows/ci.yml` the job `checks` SHALL run `task verify -- checks` and the job `integration` SHALL run
`task verify -- integration`, neither needing the other, so they run in parallel. `checks` SHALL end with its verify
step; only `integration` MAY append steps that run when the job has failed (`if: failure()`) after its verify step.
Local `task verify` with no
argument stays the full gate (owner ruling of 2026-11-11, #599).

#### Scenario: A job loses its group

- **WHEN** the `integration` job runs `task verify` with no group, or both jobs run the same group
- **THEN** the contract test fails naming the job and its required run line

#### Scenario: A step that always runs follows the integration run line

- **WHEN** a step without `if: failure()` follows the `integration` job's run line
- **THEN** the contract test fails naming the job and its required run line

#### Scenario: A step follows the checks run line

- **WHEN** any step, even one with `if: failure()`, follows the `checks` job's run line
- **THEN** the contract test fails naming the job and its required run line
