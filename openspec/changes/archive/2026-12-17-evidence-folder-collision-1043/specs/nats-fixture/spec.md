# Spec delta: nats-fixture

## MODIFIED Requirements

### Requirement: A failed test leaves its server's evidence

When the environment variable `SEMENGINE_NATS_EVIDENCE_DIR` names a folder and a test has failed, natsfixture SHALL
write under it one folder per test and server holding `server.log`, the container's log, and `jetstream.json`, the
stream and consumer information as the server reports them. It SHALL NOT replace an earlier failure's files. If the
test has not already stopped its own server, `New`'s cleanup SHALL write the evidence before calling `Stop`.

#### Scenario: A failed test with its own server

- **WHEN** the variable is set and a test that created a stream and a durable consumer on its own server fails
- **THEN** that test's folder holds `server.log` and `jetstream.json` naming the stream and the consumer, and the
  container is gone after the test

#### Scenario: Two failures whose names give the same folder name

- **WHEN** `TestRead/a/b` and `TestRead/a_b` both fail on the shared server, and `TestRead/a_b` fails again in a
  repeated run
- **THEN** there are three folders below the package's folder, each with its own failure's `server.log` and
  `jetstream.json`
