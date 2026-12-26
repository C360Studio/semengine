# config-loading

## MODIFIED Requirements

### Requirement: A stream captures its output ports' subjects

When a JetStream output port in an enabled component's configuration names a stream that the configuration declares
elsewhere with subjects, `Config.Validate` and `Config.ValidateDocument` SHALL refuse each well-formed port subject when
any concrete subject it can publish falls outside all subjects of that declaration, and SHALL accept one that the
declaration covers as a whole.

#### Scenario: A subject outside the entry

- **WHEN** an output port's subject is outside the stream's `streams` entry, or is wider than the entry as a whole
- **THEN** `Validate` returns an error naming the stream, the component, the port, the subject and the entry's subjects
- **AND** a subject the entry lists, or covers with a wildcard, is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUncapturedOutputSubjects`

#### Scenario: Several entry subjects cover one port subject

- **WHEN** an output port's subject is `a.>` and the entry lists `a.*` and `a.*.>`
- **THEN** `Validate` accepts the configuration
- **AND** it refuses the same port when the entry lists `a.*` and `a.*.*.>`, because `a.x.y` is missing
- **AND** the tests that verify this are `TestConfigValidate_RefusesUncapturedOutputSubjects` and
  `TestOutputSubjectCoverMatchesEnumeration`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with such a port
- **THEN** it reports one `config_invalid` finding naming the stream, the component and the subject
- **AND** the test that verifies this is `TestUncapturedPortSubjectRefused`

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with such a port
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_UncapturedSubjectFailsBeforeAnyJetStreamCall`

### Requirement: An input port's subjects can match its stream

When a JetStream input port in an enabled component's configuration names a stream the configuration declares with subjects,
`Config.Validate` and `Config.ValidateDocument` SHALL refuse each well-formed port subject that shares no subject with
the stream's declaration, and SHALL accept one that is wider than the declaration.

#### Scenario: An input that can receive nothing

- **WHEN** one of an input port's subjects shares no subject with the stream's declaration
- **THEN** `Validate` refuses the configuration, naming that subject, also when only an output of a component later in
  name order declares the stream
- **AND** an input wider than the stream, and an input on a stream the configuration does not declare, are accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnreachableInputSubjects`

#### Scenario: The verdict agrees with the server

- **WHEN** ports with accepted and refused subjects are tried on a stream created from a declaration with subjects
- **THEN** a publish outside the stream's subjects fails and an accepted one is stored, also when several of the stream's
  subjects together cover the port's
- **AND** a consumer on a refused input subject receives nothing, and one on an accepted wider subject receives the
  stored message
- **AND** the test that verifies this is `TestPortSubjectVerdictsMatchTheServer`

### Requirement: One declaration decides a stream's subjects

A port's subjects, on an output and on an input, SHALL be compared with the declaration its stream policy is compared
with. A `streams` entry that lists no subjects for a stream the framework declares SHALL keep the framework's subjects,
in that comparison and in `EnsureStreams`. `Validate` SHALL NOT compare any other declaration without subjects with a
port, and `EnsureStreams` SHALL leave the subjects of an existing stream as they are, none included, and report no
difference in them.

#### Scenario: Another declaration decides

- **WHEN** an output port's subject is outside the framework's own declaration of its stream, or outside the first output
  port's subjects on an archival stream with no entry
- **THEN** `Validate` refuses the configuration
- **AND** it accepts two output ports of an archival stream whose entry lists the subjects of both
- **AND** the test that verifies this is `TestConfigValidate_PortSubjectsAgainstOtherDeclarations`

#### Scenario: An entry without subjects

- **WHEN** the stream's `streams` entry lists no subjects and the framework does not declare the stream
- **THEN** `Validate` accepts an output port and an input port on any subject
- **AND** the tests that verify this are `TestConfigValidate_RefusesUncapturedOutputSubjects` and
  `TestConfigValidate_RefusesUnreachableInputSubjects`

#### Scenario: A framework stream's entry without subjects

- **WHEN** the entry for `LOGS` sets other bounds and lists no subjects
- **THEN** `EnsureStreams` applies those bounds and the stream stores `logs.>`, also when it stored only `LOGS` before
- **AND** `Validate` accepts an output port on `logs.x` and refuses one on `LOGS`
- **AND** the tests that verify this are `TestEnsureStreams_FrameworkEntryWithoutSubjectsKeepsThem` and
  `TestConfigValidate_PortSubjectsAgainstOtherDeclarations`

#### Scenario: New bounds leave the subjects of an existing stream alone

- **WHEN** a stream `NAMED` stores `work.>` and its entry changes `max_age` and lists no subjects
- **THEN** `EnsureStreams` applies the new age, a publish on `work.x` is stored in `NAMED`, and the next run reports no
  difference
- **AND** an entry that lists `NAMED` as its subject sets the stream to that subject
- **AND** the test that verifies this is `TestEnsureStreams_EntryWithoutSubjectsKeepsLiveSubjects`

#### Scenario: A stream created from an entry without subjects

- **WHEN** `EnsureStreams` creates a stream from such an entry and runs again
- **THEN** the stream stores its own name as its subject, and the second run reports no difference
- **AND** the test that verifies this is `TestEnsureStreams_EntryWithoutSubjectsKeepsLiveSubjects`

#### Scenario: A stream that copies other streams

- **WHEN** an existing stream has another stream as its source, or mirrors one, its entry lists no subjects, and an input
  port reads the copied subjects from it
- **THEN** `Validate` accepts the configuration, `EnsureStreams` applies the bounds and adds no subject, and a consumer
  on those subjects receives the copied messages
- **AND** the test that verifies this is `TestEnsureStreams_EntryWithoutSubjectsOnACopyingStream`

## ADDED Requirements

### Requirement: Boot checks output ports on a stream declared without subjects

`StreamsManager.EnsureStreams` SHALL compare each configured JetStream output port on a stream whose deciding declaration
has no subjects with the subjects that stream has on the server, or with its name when it does not exist. It SHALL refuse
every well-formed subject they do not cover as a whole, in one fatal error, before it creates or changes any stream.

#### Scenario: Another stream would take the message

- **WHEN** an output port on `NAMED` publishes `alerts.raised`, the entry for `NAMED` lists no subjects, and another
  stream, declared or only on the server, stores `alerts.>`
- **THEN** `Validate` accepts the configuration and `EnsureStreams` refuses it, naming the port, the subject and what
  `NAMED` stores, whether `NAMED` is new or exists on `work.>`
- **AND** no stream has been created or changed
- **AND** the test that verifies this is `TestEnsureStreams_RefusesOutputTheLiveStreamDoesNotStore`

#### Scenario: The stream on the server stores the subject

- **WHEN** the entry for `NAMED` lists no subjects and `NAMED` exists on `alerts.>`, or is new and the port's subject is
  `NAMED`
- **THEN** `EnsureStreams` succeeds and the port's publish is stored in `NAMED`
- **AND** the test that verifies this is `TestEnsureStreams_RefusesOutputTheLiveStreamDoesNotStore`

#### Scenario: An output port on a stream that only copies others

- **WHEN** an existing stream has a source and no subjects of its own, its entry lists none, and an output port names it
- **THEN** `EnsureStreams` refuses the port before any change
- **AND** the test that verifies this is `TestEnsureStreams_RefusesOutputTheLiveStreamDoesNotStore`

#### Scenario: The stream cannot be read

- **WHEN** reading such a stream fails for another reason than that it does not exist
- **THEN** `EnsureStreams` returns that error before it creates or changes any stream
- **AND** the test that verifies this is `TestEnsureStreams_UnreadableOutputStreamFailsBeforeAnyChange`
