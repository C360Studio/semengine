# Delta: config-loading

## ADDED Requirements

### Requirement: A stream captures its output ports' subjects

When a JetStream output port in an enabled component's configuration names a stream that the configuration declares
elsewhere, `Config.Validate` and `Config.ValidateDocument` SHALL refuse each well-formed port subject when any concrete
subject it can publish falls outside all subjects of that declaration, and SHALL accept one that the declaration covers
as a whole.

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

When a JetStream input port in an enabled component's configuration names a stream the configuration declares,
`Config.Validate` and `Config.ValidateDocument` SHALL refuse each well-formed port subject that shares no subject with
the stream's declaration, and SHALL accept one that is wider than the declaration.

#### Scenario: An input that can receive nothing

- **WHEN** one of an input port's subjects shares no subject with the stream's declaration
- **THEN** `Validate` refuses the configuration, naming that subject, also when only an output of a component later in
  name order declares the stream
- **AND** an input wider than the stream, and an input on a stream the configuration does not declare, are accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnreachableInputSubjects`

#### Scenario: The verdict agrees with the server

- **WHEN** ports with accepted and refused subjects are tried on a stream created from the declaration
- **THEN** a publish outside the stream's subjects fails and an accepted one is stored, also when several of the stream's
  subjects together cover the port's
- **AND** a consumer on a refused input subject receives nothing, and one on an accepted wider subject receives the
  stored message
- **AND** the test that verifies this is `TestPortSubjectVerdictsMatchTheServer`

### Requirement: One declaration decides a stream's subjects

A port's subjects, on an output and on an input, SHALL be compared with the declaration its stream policy is compared
with. A declaration without subjects SHALL be compared as the stream's own name.

#### Scenario: Another declaration decides

- **WHEN** an output port's subject is outside the framework's own declaration of its stream, or outside the first output
  port's subjects on an archival stream with no entry
- **THEN** `Validate` refuses the configuration
- **AND** it accepts two output ports of an archival stream whose entry lists the subjects of both
- **AND** the test that verifies this is `TestConfigValidate_PortSubjectsAgainstOtherDeclarations`

#### Scenario: An entry without subjects

- **WHEN** the stream's `streams` entry lists no subjects
- **THEN** `Validate` accepts an output port whose subject is the stream's name and refuses any other
- **AND** the test that verifies this is `TestConfigValidate_RefusesUncapturedOutputSubjects`

### Requirement: One error lists a port's policy and subject mismatches

A configuration with both stream policy mismatches and subject mismatches SHALL be refused with one error that lists
every one of them in a stable order and gives the way out for each kind present.

#### Scenario: Both kinds at once

- **WHEN** one port sets a policy field its stream's entry omits and names a subject the entry does not capture
- **THEN** the one error has a line for each and says how to correct each
- **AND** the test that verifies this is `TestConfigValidate_ListsPolicyAndSubjectMismatchesTogether`
