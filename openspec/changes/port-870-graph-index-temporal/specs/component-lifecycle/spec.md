# Delta: component-lifecycle

## ADDED Requirements

### Requirement: A health report's status is one of three words

`component.HealthStatus.Status` SHALL have the type `component.HealthState`, whose constants `HealthRunning`,
`HealthDegraded` and `HealthStopped` are the only words `Lifecycle.Health` writes, `running`, `degraded` and
`stopped` on the wire. That no component builds a `HealthStatus` outside `Lifecycle` is a review rule, not checked.

#### Scenario: The words on the wire

- **WHEN** a `HealthStatus` holding each of the three constants is encoded as JSON and decoded again
- **THEN** its `status` is `running`, `degraded` or `stopped` and decodes to the same constant
- **AND** the test that verifies this is `TestHealthStatesOnTheWire`

## MODIFIED Requirements

### Requirement: Health reads running and the stuck states it is given

A shell's `Health(stuck...)` SHALL report: when not running, `Healthy` false, `Status` `HealthStopped`, `Uptime` zero
and no `LastError`; when running with no stuck state, `Healthy` true and `Status` `HealthRunning`; when running with
one or more non-empty stuck states (an empty string is ignored), `Healthy` false, `Status` `HealthDegraded` and
`LastError` the states joined by `"; "`. `ErrorCount` SHALL be the number of `CountError` calls and SHALL never lower
`Healthy`.

#### Scenario: Every state

- **WHEN** `Health` is read in each state, with and without stuck states, with and without counted errors
- **THEN** each field matches the rule above
- **AND** the test that verifies this is `TestLifecycleReadsInEveryPhase`
