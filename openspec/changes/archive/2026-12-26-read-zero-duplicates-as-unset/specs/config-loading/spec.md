# config-loading

## MODIFIED Requirements

### Requirement: A stream declaration names a known storage and retention

After trimming surrounding whitespace, a `streams` entry's nonempty `storage` SHALL be `file` or `memory`, and its
nonempty `retention` SHALL be `limits`, `interest` or `workqueue`. Empty or omitted fields SHALL default to `file` for
storage and `limits` for retention at creation and SHALL leave those fields ungoverned on an existing stream. A
`duplicates` that is omitted or zero SHALL leave the window to the NATS server at creation and SHALL leave it ungoverned
on an existing stream.

#### Scenario: An omitted value on an existing stream

- **WHEN** a declaration omits `storage` and `retention` and the live stream is in memory with `interest` retention
- **THEN** neither field is reported as a difference from the declaration
- **AND** the test that verifies this is `TestNonEditableDrift`

#### Scenario: A zero duplicate window on an existing stream

- **WHEN** a live stream has a duplicate window of one hour and its entry declares `duplicates` as `0s`, `0` or `0d`
- **THEN** `EnsureStreams` leaves the window at one hour and reports no difference
- **AND** when the same entry also changes `max_age` to a longer one, the new age is applied and the window stays
- **AND** an entry that declares `2m` sets the window to 2 minutes
- **AND** the tests that verify this are `TestReconcileStreamConfig_ZeroDuplicatesIsUnset` and
  `TestEnsureStreams_ZeroDuplicatesKeepsLiveWindow`

#### Scenario: A stream created with a zero duplicate window

- **WHEN** `EnsureStreams` creates a stream from an entry with `duplicates: "0s"` and runs again
- **THEN** the stream has the window the server chose, and the second run reports no difference
- **AND** the test that verifies this is `TestEnsureStreams_ZeroDuplicatesKeepsLiveWindow`
