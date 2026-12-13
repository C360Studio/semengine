# nats-fixture

## ADDED Requirements

### Requirement: A failed test leaves its server's evidence

When the environment variable `SEMENGINE_NATS_EVIDENCE_DIR` names a folder and a test has failed, natsfixture SHALL
write under it one folder per test and server holding `server.log`, the container's log, and `jetstream.json`, the
stream and consumer information as the server reports them. An own server SHALL write it in `New`'s cleanup before
`Stop`.

#### Scenario: A failed test with its own server

- **WHEN** the variable is set and a test that created a stream and a durable consumer on its own server fails
- **THEN** that test's folder holds `server.log` and `jetstream.json` naming the stream and the consumer, and the
  container is gone after the test

### Requirement: The shared server keeps evidence after its own checks

Once the shared server is available, the reset SHALL register the failure-only evidence cleanup before its reset
assertions, so it runs after the test's cleanups and the end-of-test connection check, before the next reset or
`Stop`. A reset assertion or a connection check that first fails the test SHALL leave evidence too.

#### Scenario: A test failed by the connection check

- **WHEN** the variable is set and a test on the shared server creates a stream and a durable consumer, passes every
  assertion, and ends with a client connection open
- **THEN** the connection check fails the test, and that test's folder holds `server.log` with the server's ready
  line and `jetstream.json` naming the stream and the consumer

#### Scenario: A reset that fails with the server running

- **WHEN** the variable is set, a connection no test closed holds a stream and a durable consumer on the running
  shared server, and a test's reset fails on that open connection
- **THEN** that test's folder holds `server.log` and `jetstream.json` naming the stream and the consumer

### Requirement: Evidence is written only for a failure

With the variable unset, or for a test that passed, natsfixture SHALL write nothing. `natsfixture.TB` SHALL include
`Failed() bool` and `Name() string`, which the fixture reads to know its test failed and to name its folder.

#### Scenario: Nothing without a failure or the variable

- **WHEN** a test passes, or fails with the variable unset
- **THEN** nothing is written

### Requirement: Evidence is partial, never absent

A read from the server that fails SHALL be recorded in `jetstream.json` beside what was read, and `server.log` SHALL
be written whatever the connection does. A failure to write SHALL be logged to the test output without failing the
test again.

#### Scenario: Server unreachable

- **WHEN** the evidence is written while the broker refuses connections
- **THEN** `server.log` is written and `jetstream.json` records the connection error

### Requirement: Evidence from servers a dead test process left

`internal/harness/natsfixture/natsevidence`, given a folder, SHALL write `server.log` and, for a running container,
`jetstream.json` for every container carrying the label `org.c360studio.semengine.test`, one folder per container
named after its label value and short ID, reaching the broker through its mapped client port and the password in
its command.

#### Scenario: A server left running

- **WHEN** a labelled container is running with a stream and a durable consumer and the program runs
- **THEN** its folder holds `server.log` and `jetstream.json` naming the stream and the consumer, and the container
  is still running

### Requirement: The collector removes nothing

`natsevidence` SHALL remove no container, SHALL exit zero when no container carries the label, and SHALL exit
non-zero only when Docker cannot list containers.

#### Scenario: Nothing to collect

- **WHEN** no container carries the label
- **THEN** the program writes nothing and exits zero
