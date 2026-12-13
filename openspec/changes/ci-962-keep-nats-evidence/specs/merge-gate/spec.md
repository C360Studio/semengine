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
