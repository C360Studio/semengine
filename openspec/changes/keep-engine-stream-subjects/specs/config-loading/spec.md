# config-loading

## MODIFIED Requirements

### Requirement: One declaration decides a stream's subjects

A port's subjects, on an output and on an input, SHALL be compared with the declaration its stream policy is compared
with. A `streams` entry that lists no subjects for a stream the framework declares SHALL keep the framework's subjects,
in that comparison and in `EnsureStreams`. Any other declaration without subjects SHALL be compared, with a port and
with an existing stream, as the stream's own name; `EnsureStreams` SHALL NOT add a subject to an existing stream that has
none.

#### Scenario: Another declaration decides

- **WHEN** an output port's subject is outside the framework's own declaration of its stream, or outside the first output
  port's subjects on an archival stream with no entry
- **THEN** `Validate` refuses the configuration
- **AND** it accepts two output ports of an archival stream whose entry lists the subjects of both
- **AND** the test that verifies this is `TestConfigValidate_PortSubjectsAgainstOtherDeclarations`

#### Scenario: An entry without subjects

- **WHEN** the stream's `streams` entry lists no subjects and the framework does not declare the stream
- **THEN** `Validate` accepts an output port whose subject is the stream's name and refuses any other
- **AND** the test that verifies this is `TestConfigValidate_RefusesUncapturedOutputSubjects`

#### Scenario: A framework stream's entry without subjects

- **WHEN** the entry for `LOGS` sets other bounds and lists no subjects
- **THEN** `EnsureStreams` applies those bounds, the stream stores `logs.>`, also when it stored only `LOGS` before, and
  `Validate` accepts an output port on `logs.x`
- **AND** the tests that verify this are `TestEnsureStreams_FrameworkEntryWithoutSubjectsKeepsThem` and
  `TestConfigValidate_PortSubjectsAgainstOtherDeclarations`

#### Scenario: A later boot changes nothing

- **WHEN** `EnsureStreams` runs again for an entry without subjects, on the stream it created or on an existing stream that
  has no subjects because it copies other streams
- **THEN** it reports no difference in subjects and leaves them as they are
- **AND** the test that verifies this is `TestEnsureStreams_EntryWithoutSubjectsIsNotDrift`
