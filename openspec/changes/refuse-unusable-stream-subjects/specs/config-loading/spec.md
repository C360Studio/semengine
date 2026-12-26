# config-loading

## ADDED Requirements

### Requirement: A stream's own subjects can be stored together

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a stream that declares a malformed subject, the same
subject twice, or two subjects that can match the same message. A subject is malformed when it is empty, has an empty
token, has a `>` token before the last, or contains whitespace. A wildcard character inside a longer token SHALL be
read as plain text.

#### Scenario: A list the server refuses by itself

- **WHEN** a stream, archival or not, lists `""`, `a..b`, `a.>.b` or `a b`, lists `w.a` twice, or lists `w.a.>` and
  `w.>`
- **THEN** `Validate` returns an error naming the stream and the subjects
- **AND** a stream that lists `a*`, `*`, or `a.*` and `a.*.>` is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnusableSubjectLists`

#### Scenario: The verdict agrees with the server

- **WHEN** accepted and refused lists are given to a real server, in one stream and divided between two
- **THEN** the server refuses each refused list and stores each accepted one
- **AND** the tests that verify this are `TestSubjectListVerdictsMatchTheServer` and
  `TestStreamSubjectGrammarMatchesTheServer`

### Requirement: Two streams do not declare the same subject

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a configuration when a subject of one stream it
provisions and a subject of another can match the same message. The framework's own streams SHALL be compared too,
with the subjects that apply to them after the `streams` section is read.

#### Scenario: Two streams store the same subject

- **WHEN** one entry lists `w.>` and another lists `w.a`, or an archival stream declared only by an output port
  overlaps an entry
- **THEN** `Validate` returns an error naming both streams, both subjects and both declarations
- **AND** the test that verifies this is `TestConfigValidate_RefusesOverlappingStreams`

#### Scenario: A stream overlaps one of the framework's

- **WHEN** an entry other than `LOGS` lists `logs.>`, and `LOGS` has no entry or one without subjects
- **THEN** `Validate` returns an error naming both streams
- **AND** it accepts the same entry when the `LOGS` entry lists only `LOGS`
- **AND** it refuses an entry that lists `>`, `*.b` or `$JS.EVENT.ADVISORY.>`, naming the framework's stream
- **AND** the test that verifies this is `TestConfigValidate_RefusesOverlappingStreams`

### Requirement: Subjects that depend on the live stream are not judged

The checks of declared subjects SHALL NOT refuse a declaration for having no subjects, or a subject only because the
server reserves it, such as `$JS.API.X`: the server's answer depends on the stream that exists.

#### Scenario: The answer depends on the stream that exists

- **WHEN** an entry lists `$JS.API.X`, or one stream's entry lists no subjects and another stream lists its name
- **THEN** `Validate` accepts the configuration
- **AND** `EnsureStreams` succeeds when the first stream exists with `no_ack`, or the second exists with other subjects
- **AND** the test that verifies this is `TestEnsureStreams_SubjectsThatDependOnTheLiveStream`

### Requirement: Subject faults are reported together before any change

One error SHALL name every malformed, repeated and overlapping subject, its stream and where that is declared. Once
every declaration is resolved, it SHALL come after the error about unknown stream values and before those about port
mismatches and missing bounds. `EnsureStreams` SHALL return it as a fatal error before it creates or changes any
stream.

#### Scenario: Every fault in one error

- **WHEN** a configuration has a malformed subject in one stream, an overlap between two others and a port that does
  not match its stream
- **THEN** `Validate` returns one error with a line for each of the first two, in a stable order, and none for the port
- **AND** the test that verifies this is `TestConfigValidate_ListsEverySubjectFault`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with such a list
- **THEN** it reports one `config_invalid` finding naming the stream and the subject
- **AND** the test that verifies this is `TestUnusableStreamSubjectsRefused`

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with such a list
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_UnusableSubjectsFailBeforeAnyJetStreamCall`
