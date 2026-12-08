# Delta: graph-readiness

## ADDED Requirements

### Requirement: Every producer exports its staleness

The gauge set built for any producer, revision-lag or backlog, SHALL export `staleness_seconds`, set by the same
projection as every other readiness gauge: 0 when the envelope is `ready`; the envelope's `staleness_ms` divided by
1000 when it is above 0; NaN otherwise, so an age that is not known never reads as fresh. Before the first envelope is
set it SHALL read NaN.

#### Scenario: A producer behind by two and a half seconds

- **WHEN** a gauge set publishes a not-ready envelope with `staleness_ms` 2500
- **THEN** `semengine_<subsystem>_staleness_seconds` reads 2.5
- **AND** the test that verifies this is `TestGaugesProjectStaleness`

#### Scenario: A caught-up producer

- **WHEN** a gauge set publishes a `ready` envelope
- **THEN** `staleness_seconds` reads 0

#### Scenario: An age that is not known

- **WHEN** a gauge set publishes a not-ready envelope with `staleness_ms` 0
- **THEN** `staleness_seconds` reads NaN

#### Scenario: Before the first envelope

- **WHEN** a gauge set is registered and gathered before any envelope is set
- **THEN** `staleness_seconds` reads NaN, not 0

### Requirement: The readiness gauge says what it measures

The `readiness` gauge's help SHALL say that it reads 1 when the latest producer observation reports caught-up
coverage, otherwise 0, that it may remain 0 under continuous load, and that `staleness_seconds` is for assessing lag in
time.

#### Scenario: Reading the help

- **WHEN** a gauge set is registered and gathered
- **THEN** the help of `semengine_<subsystem>_readiness` names `staleness_seconds`
- **AND** the test that verifies this is `TestGaugesProjectStaleness`
