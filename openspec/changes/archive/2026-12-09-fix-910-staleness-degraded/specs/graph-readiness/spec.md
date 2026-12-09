# Delta: graph-readiness

## MODIFIED Requirements

### Requirement: Every producer exports its staleness

The gauge set built for any producer, revision-lag or backlog, SHALL export `staleness_seconds`, set by the same
projection as every other readiness gauge: 0 when the envelope is `ready`, or when its indexed revision has reached a
target revision above 0, which is current even while degraded; the envelope's `staleness_ms` divided by 1000 when
it is above 0; NaN otherwise, so an age that is not known never reads as fresh.
Before the first envelope is set it SHALL read NaN.

#### Scenario: A producer behind by two and a half seconds

- **WHEN** a gauge set publishes a not-ready envelope with `staleness_ms` 2500
- **THEN** `semengine_<subsystem>_staleness_seconds` reads 2.5
- **AND** the test that verifies this is `TestGaugesProjectStaleness`

#### Scenario: A caught-up producer

- **WHEN** a gauge set publishes a `ready` envelope
- **THEN** `staleness_seconds` reads 0

#### Scenario: A caught-up producer that is degraded

- **WHEN** a gauge set publishes a not-ready, `degraded` envelope whose `indexed_revision` equals a `target_revision`
  above 0, with `staleness_ms` 0
- **THEN** `staleness_seconds` reads 0
- **AND** the test that verifies this is `TestGaugesProjectStaleness`

#### Scenario: An age that is not known

- **WHEN** a gauge set publishes a not-ready envelope with `staleness_ms` 0 whose indexed revision is below its target
  revision, or whose target revision is 0
- **THEN** `staleness_seconds` reads NaN

#### Scenario: Before the first envelope

- **WHEN** a gauge set is registered and gathered before any envelope is set
- **THEN** `staleness_seconds` reads NaN, not 0
