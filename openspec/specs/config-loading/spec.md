# config-loading Specification

## Purpose

`config` loads a deployment's configuration: `config.NewLoader().LoadFile(path)` and `LoadFromBytes(data)` merge one
JSON document over the loader's defaults and apply the `SEMENGINE_` environment overrides. Loading refuses what
SemEngine does not apply or cannot decode, rather than dropping it silently. Validation is a separate call
(`Config.Validate`).

## Requirements

### Requirement: Loading applies one document over the defaults and does not validate

`config.NewLoader().LoadFile(path)` and `LoadFromBytes(data)` SHALL start from the loader's defaults, deep-merge
one JSON document over them, apply the environment overrides, and refuse an authority pair over its declared budget
or a `platform.instance_id` key (ADR-102, ADR-104). They SHALL NOT run `Config.Validate`; a caller that needs a
validated configuration SHALL call `Validate` on the result.

#### Scenario: A document that omits nats keeps the default URL

- **WHEN** `LoadFile` reads `{"platform":{"org":"acme","id":"p1"}}`
- **THEN** it returns a `Config` whose `NATS.URLs` are the loader's default and no error

### Requirement: Loading refuses oversized documents and unsafe paths

Both loaders SHALL refuse a document over 10 MB or nested deeper than 100 levels. `LoadFile` SHALL also refuse a path
outside the working directory when the path is relative, and a file that is not regular after following links.

#### Scenario: A document over the size or depth bound

- **WHEN** `LoadFromBytes` reads a document over 10 MB, or one nested deeper than 100 levels
- **THEN** it returns an error and no `Config`

#### Scenario: A path the loader will not follow

- **WHEN** `LoadFile` is given a relative path outside the working directory, or a path to a file that is not regular
  after following links
- **THEN** it returns an error and no `Config`

### Requirement: The default services are the heartbeat alone

`LoadFile` and `LoadFromBytes` SHALL default `Services` to one entry, `heartbeat`, enabled, and SHALL default no other
service, so a loaded document holds the services it names and the heartbeat.

#### Scenario: A document that names no services

- **WHEN** `LoadFile` or `LoadFromBytes` reads `{"platform":{"org":"acme","id":"p1","type":"vessel"}}`
- **THEN** the returned `Config.Services` has exactly one key, `heartbeat`, and that entry is enabled

### Requirement: A malformed document is refused

When a document is valid JSON but one of its values does not fit the field it names, or a strictly decoded entry
(`services.<name>`) carries a field it refuses, `LoadFile` and `LoadFromBytes` SHALL return an error naming the decode
failure, and SHALL NOT return the defaults in its place.

#### Scenario: A URL list written as a string

- **WHEN** `LoadFile` reads `{"platform":{"org":"acme","id":"p1"},"nats":{"urls":"nats://a.invalid:14222"}}`
- **THEN** it returns an error and no `Config`

#### Scenario: A service entry with an unknown field

- **WHEN** `LoadFromBytes` reads `{"platform":{"org":"acme","id":"p1"},"services":{"metrics":{"name":"m","enabled":true}}}`
- **THEN** it returns an error and no `Config`

### Requirement: NATS settings nothing applies are refused at load

Until SemEngine's boot applies them, `LoadFile` and `LoadFromBytes` SHALL refuse a document that sets any of
`nats.username`, `nats.password`, `nats.token`, `nats.tls`, `nats.max_reconnects`, `nats.reconnect_wait`,
`nats.jetstream.domain`, `nats.jetstream.retention_policy` or `nats.jetstream.replication_factor`, with an error that
names the key and says it is not applied. `nats.urls`, `nats.jetstream.enabled`, `nats.jetstream.max_memory` and
`nats.jetstream.max_file_store` SHALL load.

#### Scenario: A token in the file

- **WHEN** `LoadFromBytes` reads a document whose `nats` block sets `"token": "x"`
- **THEN** it returns an error naming `nats.token`

### Requirement: Environment overrides use the SEMENGINE_ prefix

The loader SHALL override `platform.id`, `platform.type`, `platform.region` and `nats.urls` from
`SEMENGINE_PLATFORM_ID`, `SEMENGINE_PLATFORM_TYPE`, `SEMENGINE_PLATFORM_REGION` and `SEMENGINE_NATS_URLS`
(comma-separated) when set and not empty. Until boot applies NATS credentials, the loader SHALL refuse a load when
`SEMENGINE_NATS_USERNAME`, `SEMENGINE_NATS_PASSWORD` or `SEMENGINE_NATS_TOKEN` is set and not empty, with an error
naming the variable.

#### Scenario: URLs from the environment

- **WHEN** `SEMENGINE_NATS_URLS` is `nats://a.invalid:14222,nats://b.invalid:14222` and the document sets other URLs
- **THEN** the loaded `NATS.URLs` are the two URLs from the environment

#### Scenario: A password in the environment

- **WHEN** `SEMENGINE_NATS_PASSWORD` is `x` and `LoadFile` reads a valid document
- **THEN** it returns an error naming `SEMENGINE_NATS_PASSWORD`

### Requirement: A key in another letter case is refused

`LoadFile` and `LoadFromBytes` SHALL refuse a document holding a key that differs only in letter case from the name
of the struct field it is decoded into, at any depth; a key exactly equal to a declared name is accepted. The error
SHALL name the key's dotted path as written and as declared.

#### Scenario: NATS written in capitals

- **WHEN** `LoadFile` reads `{"platform":{"org":"acme","id":"p1"},"NATS":{"urls":["nats://a.invalid:14222"]}}`
- **THEN** it returns an error naming `NATS` and `nats` and no `Config`

#### Scenario: A nested key in another letter case

- **WHEN** `LoadFromBytes` reads `{"platform":{"org":"acme","id":"p1"},"nats":{"URLs":["nats://a.invalid:14222"]}}`
- **THEN** it returns an error naming `nats.URLs` and `nats.urls` and no `Config`

#### Scenario: A case variant inside a service entry

- **WHEN** `LoadFromBytes` reads a document whose `services.heartbeat` entry sets `"Enabled": false`
- **THEN** it returns an error naming `services.heartbeat.Enabled` and `services.heartbeat.enabled` and no `Config`

#### Scenario: Both spellings in one document

- **WHEN** `LoadFromBytes` reads a document that sets both `nats` and `NATS`
- **THEN** it returns an error naming `NATS` and `nats` and no `Config`

### Requirement: Names a deployment chooses are not checked for letter case

`LoadFile` and `LoadFromBytes` SHALL NOT check map keys a deployment chooses (component, service, stream, archival
and model registry names) or the contents of a component's or service's `config` payload for letter case.

#### Scenario: Names a deployment chooses are not checked

- **WHEN** `LoadFromBytes` reads a document with a component named `Config` whose `config` payload holds `"Port"`
- **THEN** it returns a `Config` holding that component, with the payload unchanged, and no error

### Requirement: A removed or unapplied key is named before a case variant

When the document also sets a removed or unapplied key, the refusal naming that key SHALL be returned.

#### Scenario: A case variant beside an unapplied key

- **WHEN** `LoadFromBytes` reads a document that sets `NATS` in capitals and also sets `nats.token`
- **THEN** it returns the error naming `nats.token`

### Requirement: Document validation reads no file and is stable

`config.Config.ValidateDocument` SHALL run every check `Config.Validate` runs except the host checks, and SHALL read no
file and write nothing. The host checks are that a configured server certificate, server key and client CA file
exists, and the warning on standard error when `insecure_skip_verify` is set.

#### Scenario: A missing TLS file

- **WHEN** a configuration enables server TLS with a certificate path that does not exist
- **THEN** `ValidateDocument` returns nil and `Validate` refuses it naming `tls.server.cert_file`
  (`TestValidateDocumentReadsNoFile`, `TestConfigValidateRefusesMissingTLSFiles`)

### Requirement: Validate runs the document checks and then the host checks

`Config.Validate` SHALL run `ValidateDocument` and then the host checks.

#### Scenario: A document error is also a Validate error

- **WHEN** a configuration has an invalid component entry
- **THEN** `ValidateDocument` and `Validate` both return an error

### Requirement: Validation visits entries in name order

Both `ValidateDocument` and `Validate` SHALL visit component entries in instance-name order, and the model registry's
endpoints and capabilities in name order, so the first error returned for a given document is the same on every run.

#### Scenario: Several invalid components

- **WHEN** a configuration has invalid component entries `bad3`, `bad1` and `bad2`
- **THEN** every call returns the error naming `bad1` (`TestConfigValidateNamesFirstInvalidComponentByName`)
- **AND** a model registry with several invalid endpoints is refused naming the first endpoint in name order
  (`TestRegistryValidateNamesFirstInvalidEndpointByName`)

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

### Requirement: Validation refuses an unknown stream value

`Config.Validate` and `Config.ValidateDocument` SHALL refuse a `streams` entry whose nonempty `storage` or `retention`
is not an accepted name, `work_queue` included, whose nonempty `max_age` or `duplicates` is neither a Go duration nor
a number of days from `-106751d` to `106751d`, or whose `replicas` is negative, with one error that names every such
stream, its field and its value. Once every declaration is resolved, this error SHALL come before those
about port mismatches and missing bounds.

#### Scenario: A misspelled value in the streams section

- **WHEN** a configuration declares one stream with `retention: "work_queue"` and another with `storage: "Memory"`
- **THEN** `Validate` returns one error naming both streams, both fields and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An age that is not a duration

- **WHEN** an ordinary stream declares `max_age: "soon"` or `"106752d"`, with or without a port that sets
  `retention_days: 2` for it
- **THEN** `Validate` returns that error, naming the stream and the value, and it does not match
  `ErrStreamBoundsUndeclared`
- **AND** an ordinary stream whose `max_age` is omitted, `0s` or `-5h` is refused with `ErrStreamBoundsUndeclared` when
  no port sets `retention_days` for it, and as a port mismatch, which does not match that error, when one does
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: A negative replica count

- **WHEN** a stream, archival or not, declares `replicas: -2`, with or without a port that sets `replicas: 3` for it
- **THEN** `Validate` returns that error, naming the stream and the value
- **AND** a stream whose `replicas` is omitted or `0` is accepted when no port sets a replica count for it, and created
  with one replica
- **AND** the test that verifies this is `TestConfigValidate_RefusesNegativeReplicas`

#### Scenario: A duplicate window that is not a duration

- **WHEN** a stream, archival or not, declares `duplicates: "soon"`, `"106752d"` or `" "`
- **THEN** `Validate` returns that error, naming the stream and the value
- **AND** a stream whose `duplicates` is omitted, `0s`, `30m` or `7d` is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnparseableDuplicates`

#### Scenario: An earlier check refuses first

- **WHEN** a stream declares `max_age: "soon"`, and a port sets `retention_days: 106752` for it or its `archival_streams`
  entry has no reason
- **THEN** `Validate` returns the error about the port's value or about the `archival_streams` entry
- **AND** the test that verifies this is `TestConfigValidate_RefusesUnknownStreamValues`

#### Scenario: An archival stream is not exempt

- **WHEN** a stream listed in `archival_streams` declares an unknown `retention`, or `max_age: "soon"` or `"106752d"`
- **THEN** `Validate` refuses it
- **AND** it accepts an archival stream whose `max_age` is omitted, `7d`, `0s` or `-5h` and for which no port sets a policy
- **AND** the tests that verify this are `TestConfigValidate_RefusesUnknownStreamValues` and
  `TestArchivalStream_UnparseableAgeIsRefusedBeforeAnyJetStreamCall`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with an unknown stream `retention`, a stream with
  `max_age: "soon"`, archival or not, a stream with `replicas: -2`, or one with `duplicates: "soon"`
- **THEN** it reports one `config_invalid` finding naming the stream and the value
- **AND** the tests that verify this are `TestUnknownStreamValueRefused` and `TestArchivalAgeRefused`

### Requirement: EnsureStreams refuses an unknown stream value before any change

`StreamsManager.EnsureStreams` SHALL refuse a configuration with an unknown stream `storage` or `retention`, a
`max_age` or `duplicates` that validation refuses as unknown, or a negative `replicas`, with a fatal error, before it
creates or changes any stream.

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with an unknown `retention` or `storage` value, a stream with
  `max_age: "soon"`, archival or not, a stream with `replicas: -2`, or one with `duplicates: "soon"`
- **THEN** it returns a fatal error before any JetStream call
- **AND** the tests that verify this are `TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall` and
  `TestArchivalStream_UnparseableAgeIsRefusedBeforeAnyJetStreamCall`

### Requirement: An undeclared key is refused

`LoadFile` and `LoadFromBytes` SHALL refuse a document that holds, at the top level or inside `platform`, `nats` or
`nats.jetstream`, a key `Config` does not declare there, whatever its value. When one object repeats a key, only its last
value is checked. One error SHALL name every such key by its dotted path. When the document also sets a removed or
unapplied key, or a key in another letter case, that key's own refusal SHALL be returned instead.

#### Scenario: A misspelt section

- **WHEN** `LoadFile` reads `{"platform":{"org":"acme","id":"p1"},"stream":{}}`
- **THEN** it returns an error naming `stream` and no `Config`
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

#### Scenario: Several undeclared keys

- **WHEN** `LoadFromBytes` reads a document that sets `tier`, `platform.zone`, `nats.extra` and `nats.jetstream.extra`
- **THEN** it returns one error naming all four paths
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

#### Scenario: The offline check refuses the same file

- **WHEN** `cli.Main` runs `validate` on a file that sets top-level `tier`
- **THEN** it writes the loader's error to standard error, writes nothing to standard output and returns `ExitUsage`
- **AND** the test that verifies this is `TestCLIExitCodes`

#### Scenario: A repeated section

- **WHEN** `LoadFromBytes` reads a document that sets `nats` twice and only the first value sets `extra`
- **THEN** it loads with the second value
- **AND** the test that verifies this is `TestLoad_ChecksTheLastOfARepeatedKey`

### Requirement: The refusal lists the declared names

The error for an undeclared key SHALL list the names declared at each level that holds one. For the top level it SHALL
say to correct the name and that only a product's own data goes under `product`.

#### Scenario: The right name is in the error

- **WHEN** `LoadFromBytes` reads a document that sets top-level `stream`
- **THEN** the error lists `streams` among the names declared at the top level
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

### Requirement: A product's own data goes under product

`LoadFile` and `LoadFromBytes` SHALL accept any JSON value under the top-level key `product`, within the document's
size and nesting limits, and return it as `Config.Product`, equal as JSON to the value in the document, except that
`null` SHALL mean the key is absent and leave `Config.Product` empty. SemEngine SHALL NOT check the keys inside it, and
the configuration manager SHALL NOT write it to the configuration bucket.

#### Scenario: A product reads its own value

- **WHEN** `LoadFromBytes` reads a document with `"product": {"tier": "edge"}`
- **THEN** decoding the returned `Config.Product` gives an object whose `tier` is `edge`
- **AND** the test that verifies this is `TestLoad_CarriesProductData`

#### Scenario: A null product

- **WHEN** `LoadFromBytes` reads a document with `"product": null`
- **THEN** it returns no error and `Config.Product` is empty, as when the key is absent
- **AND** the test that verifies this is `TestLoad_CarriesProductData`

#### Scenario: Data nested past the document's limit

- **WHEN** `LoadFromBytes` reads a document whose `product` value takes it past 100 levels of nesting
- **THEN** it returns an error and no `Config`
- **AND** the test that verifies this is `TestLoad_ProductCountsTowardNesting`

### Requirement: An undeclared key inside a section's entries is refused

`LoadFile` and `LoadFromBytes` SHALL refuse a document that holds, inside a `streams`, `archival_streams` or
`components` entry or anywhere in `security` or `model_registry`, a key SemEngine does not declare there, whatever its
value. A component's `config` and an endpoint's `options` are exempt. The error SHALL be the one "An undeclared key is
refused" describes, naming the keys of every section together, with the declared names "The refusal lists the declared
names" asks for.

#### Scenario: A misspelt TLS block

- **WHEN** `LoadFromBytes` reads a document with `"security": {"tls": {"serve": {"enabled": true}}}`
- **THEN** it returns an error that names `security.tls.serve` and lists `server` among the names declared in
  `security.tls`, and no `Config`
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

#### Scenario: A misspelt key in an entry

- **WHEN** `LoadFile` reads a document whose stream `S` sets `max_byte`, whose component `x` sets `confg` and whose
  `model_registry` sets `endpoint`
- **THEN** it returns one error naming `streams.S.max_byte`, `components.x.confg` and `model_registry.endpoint`
- **AND** the test that verifies this is `TestLoad_RefusesUndeclaredKeys`

### Requirement: Values owned by a component or a provider are not checked

Loading SHALL NOT refuse a key inside a component entry's `config` or a model endpoint's `options` for being
undeclared. A component's `config` SHALL keep each number as written. The values in `options` are decoded as Go decodes
any JSON value, a number to a `float64`: a large integer can be rounded, and a number out of range fails the load.

#### Scenario: Free-form values

- **WHEN** `LoadFromBytes` reads a document whose component `config` is
  `{"unknown":{"Enabled":1e400},"serial":9007199254740993}` and whose endpoint `options` is `{"unknown":{"Model":"m"}}`
- **THEN** it returns no error, the component's `config` holds the same keys and numbers, and `options` holds the string
  `m` under `unknown` and `Model`
- **AND** the test that verifies this is `TestLoad_LeavesFreeFormValuesUnchecked`

### Requirement: A port's stream policy matches the stream's declaration

When a JetStream port in an enabled component's configuration sets `retention`, `storage`, `replicas`, `retention_days`
or `max_size_gb` and the configuration declares its stream elsewhere, `Config.Validate` and `Config.ValidateDocument`
SHALL refuse a declaration that has another value or omits it. One error SHALL name every such stream, component, port,
field and value, and SHALL say to remove the field from the port to keep the declared policy.

#### Scenario: The entry has another value or none

- **WHEN** an output port sets one of the five fields and the stream's `streams` entry sets another value or omits it
- **THEN** `Validate` returns an error naming the stream, the component, the port, the field and both values
- **AND** the test that verifies this is `TestConfigValidate_RefusesPortPolicyMismatch`

#### Scenario: An input port

- **WHEN** an input port sets `retention: "workqueue"` for a stream whose entry omits `retention`
- **THEN** `Validate` refuses the configuration
- **AND** it refuses the same input port when only an output of a component later in name order declares the stream, with
  another value
- **AND** an input port that names a stream the configuration does not declare is accepted
- **AND** the test that verifies this is `TestConfigValidate_RefusesInputPortPolicyMismatch`

#### Scenario: The offline check reports it

- **WHEN** `composition.Validate` judges a configuration with such a mismatch
- **THEN** it reports one `config_invalid` finding naming the stream, the component and the value
- **AND** the test that verifies this is `TestPortPolicyMismatchRefused`

#### Scenario: Boot creates nothing

- **WHEN** `EnsureStreams` is given a configuration with such a mismatch
- **THEN** it returns a fatal error before any JetStream call
- **AND** the test that verifies this is `TestEnsureStreams_PortPolicyMismatchFailsBeforeAnyJetStreamCall`

### Requirement: One declaration decides a stream's policy

The declaration a port is compared with SHALL be the stream's `streams` entry, else the framework's own declaration,
else the first output port by component name and then port order. `retention_days` SHALL be compared with its `max_age`
and `max_size_gb`, in GiB, with its `max_bytes`, as amounts.

#### Scenario: The same amount in another spelling

- **WHEN** a port sets `retention_days: 2` and `max_size_gb: 1`, and the entry sets `max_age: "48h"` and
  `max_bytes: 1073741824`
- **THEN** `Validate` accepts the configuration
- **AND** the test that verifies this is `TestConfigValidate_RefusesPortPolicyMismatch`

#### Scenario: Another declaration decides

- **WHEN** a port sets a field that the framework's own declaration of its stream omits, or two output ports of one
  archival stream with no entry set different values
- **THEN** `Validate` refuses the configuration
- **AND** the test that verifies this is `TestConfigValidate_PortPolicyAgainstOtherDeclarations`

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

### Requirement: One error lists a port's policy and subject mismatches

A configuration with both stream policy mismatches and subject mismatches SHALL be refused with one error that lists
every one of them in a stable order and gives the way out for each kind present.

#### Scenario: Both kinds at once

- **WHEN** one port sets a policy field its stream's entry omits and names a subject the entry does not capture
- **THEN** the one error has a line for each and says how to correct each
- **AND** the test that verifies this is `TestConfigValidate_ListsPolicyAndSubjectMismatchesTogether`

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

### Requirement: A program can load NATS authentication settings with their options

`LoadFileWithNATSOptions` and `LoadFromBytesWithNATSOptions` SHALL accept `nats.credentials_file`,
`nats.nkey_seed_file`, `nats.token_file` and `nats.tls`, and return the `natsclient` options that apply them beside the
`Config`, and no option when none is set. The `Config` SHALL hold none of them. In all else they SHALL accept and refuse
what `LoadFile` and `LoadFromBytes` do.

#### Scenario: A product connects from its file

- **WHEN** a product loads a document that names a credentials file, an NKey seed file, a token file or a TLS block, and
  passes the returned options to `natsclient.NewClient`
- **THEN** the client connects to a server that requires that way

#### Scenario: TLS asked of a plain server

- **WHEN** the document sets `"tls": {}` and the product passes the returned options on
- **THEN** the client does not connect to a server that offers no TLS

#### Scenario: A secret typed into the file

- **WHEN** either load reads a document that sets `nats.token`
- **THEN** it returns an error naming `nats.token`

### Requirement: Loads without the options refuse the settings

`LoadFile` and `LoadFromBytes` SHALL refuse a document that sets `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` or `nats.tls`, naming the key.

#### Scenario: A program that was not updated

- **WHEN** `LoadFile` reads a document that sets `nats.tls` or `nats.token_file`
- **THEN** it returns an error naming that key and no `Config`

### Requirement: An unusable NATS authentication setting is refused

The loads that return the options SHALL refuse, naming the key, an empty path, a `null`, an undeclared key inside
`nats.tls`, and `nats.tls.insecure_skip_verify` set to true.

#### Scenario: An empty path

- **WHEN** the document sets `nats.token_file` to `""`
- **THEN** the load returns an error naming `nats.token_file`

#### Scenario: Server verification turned off

- **WHEN** the document sets `nats.tls.insecure_skip_verify` to true
- **THEN** the load returns an error naming `nats.tls.insecure_skip_verify`

### Requirement: Secret files are read when the client is built

The loads that return the options SHALL open none of the files the settings name. An error about one SHALL come from
`natsclient.NewClient`, name the key and the path, and hold none of the content.

#### Scenario: A missing token file

- **WHEN** `nats.token_file` names a file that does not exist
- **THEN** the load succeeds, and `NewClient` with the returned options returns an error naming `nats.token_file` and the
  path
