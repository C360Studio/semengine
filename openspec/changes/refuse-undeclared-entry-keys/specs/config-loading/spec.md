# Delta: config-loading

## ADDED Requirements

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
