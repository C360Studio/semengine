# component-lifecycle Specification

## Purpose

The processor shell, `component.Lifecycle`: the lifecycle and the two reads every component shares (ADR-108). A
component holds one as a field and delegates `Initialize`, `Start`, `Stop`, `Health` and `DataFlow` to it; the
component keeps its own resources, run context and stuck states (`component/lifecycle_type.go`; design D1-D5 of
`openspec/changes/archive/2026-10-26-setup-04a-04-graph-roots-processor-shell/`).

## Requirements

### Requirement: The shell admits one Start after Initialize

`component.Lifecycle`'s `Initialize` SHALL return nil every time and do no I/O. A `Start` before `Initialize` SHALL
return an error and leave the shell unused, so that a `Start` after `Initialize` is admitted. After `Initialize`,
`Start` and `Stop` SHALL follow the lifecycle suite's portable floor and the retained failed-start cleanup rule.

#### Scenario: Start before Initialize

- **WHEN** `Start` is called on a shell that was never initialized, then `Initialize` and `Start` are called
- **THEN** the first `Start` returns an error and runs nothing, and the second is admitted
- **AND** the test that verifies this is `TestLifecycleStartBeforeInitializeIsRefusedAndLeavesItUnused`

#### Scenario: A shell-only owner passes the suite

- **WHEN** the lifecycle suite runs over an owner built only from a shell and one worker
- **THEN** every check passes, the failed-start check on a factory whose start fails
- **AND** the test that verifies this is `TestLifecycleOwnerPassesTheLifecycleSuite`

### Requirement: The shell is running from start's return until cleanup begins

A shell SHALL be running from the moment the `start` function given to `Start` returns nil until the `cleanup`
function begins, whether for a `Stop` (under a live or already-ended non-nil context) or a failed start's rollback. A
`start` that fails or panics SHALL never make the shell running.

#### Scenario: Reads during Stop

- **WHEN** `Health` is called while the cleanup of a `Stop` is held open
- **THEN** it reports `Healthy` false and `Status` `stopped`
- **AND** the test that verifies this is the `stop cleanup held open` row of `TestLifecycleReadsInEveryPhase`

#### Scenario: Stop with an ended context begins cleanup

- **WHEN** `Stop` is called on a running shell with an already-cancelled context
- **THEN** `cleanup` runs, `Health` reports `Healthy` false and `Status` `stopped`, `Stop` returns `context.Canceled`,
  and a subsequent `Stop` with a live context returns nil once `cleanup` succeeds
- **AND** the test that verifies this is `TestLifecycleStopWithEndedContextBeginsCleanup`

#### Scenario: A failed start

- **WHEN** the `start` given to `Start` returns an error
- **THEN** no read taken during or after that `Start` reports running
- **AND** the test that verifies this is `TestLifecycleFailedStartNeverRuns`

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

### Requirement: DataFlow reports counted inputs and their rates

A shell's `DataFlow` SHALL report as `Messages` and `Bytes` the `CountInput` totals since construction, running or
not; as `MessagesPerSecond` and `BytesPerSecond` those totals over uptime while running, else zero; as `ErrorRate`
counted errors per counted input while running with at least one input, else zero; and as `LastActivity` the time of
the last `CountInput`, or the zero time before the first.

#### Scenario: Totals and rates while running and after Stop

- **WHEN** inputs and errors are counted on a running shell and it is then stopped
- **THEN** the totals equal what was counted throughout, and the rates are above zero while running and zero after
- **AND** the test that verifies this is `TestLifecycleReadsInEveryPhase`

#### Scenario: graph-ingest's exact counts

- **WHEN** graph-ingest receives a known number of stream messages and mutation requests
- **THEN** `DataFlow().Messages` and `DataFlow().Bytes` equal the test's own tally
- **AND** the test that verifies this is `TestIntegration_DataFlowCountsInputMessages`

### Requirement: The shell's reads never wait

A shell's `Health` and `DataFlow` SHALL return without waiting for a `Start` or `Stop` in progress, at any time.

#### Scenario: Reads while start and cleanup are held open

- **WHEN** both reads are called while `start` is held open, then while `cleanup` is held open
- **THEN** each read returns
- **AND** the test that verifies this is `TestLifecycleReadsDoNotWaitForStartOrStop`

### Requirement: The shell holds no context

A shell SHALL hold no `context.Context` and no `context.CancelFunc` and SHALL create neither. The component's `start`
creates the run context for its continuing work and its `cleanup` ends it (ADR-113), so a component whose start runs
continuing work under the Start context fails the lifecycle suite.

#### Scenario: Work under the Start context is caught

- **WHEN** a shell owner's `start` runs its worker under the Start context
- **THEN** the suite's check that ending the Start context stops nothing fails for it
- **AND** the test that verifies this is `TestLifecycleSuiteCatchesWorkUnderTheStartContext`

### Requirement: A health report's status is one of three words

`component.HealthStatus.Status` SHALL have the type `component.HealthState`, whose constants `HealthRunning`,
`HealthDegraded` and `HealthStopped` are the only words `Lifecycle.Health` writes, `running`, `degraded` and
`stopped` on the wire. That no component builds a `HealthStatus` outside `Lifecycle` is a review rule, not checked.

#### Scenario: The words on the wire

- **WHEN** a `HealthStatus` holding each of the three constants is encoded as JSON and decoded again
- **THEN** its `status` is `running`, `degraded` or `stopped` and decodes to the same constant
- **AND** the test that verifies this is `TestHealthStatesOnTheWire`
