# Delta: config-loading

## ADDED Requirements

### Requirement: An undeclared key inside a section's entries is refused

`LoadFile` and `LoadFromBytes` SHALL refuse a document that holds, inside a `streams`, `archival_streams` or
`components` entry or at any depth of `security` or `model_registry`, a key SemEngine does not declare there, whatever
its value. The error SHALL be the one the requirement "An undeclared key is refused" describes, naming the keys of every
section together, with the declared names the requirement "The refusal lists the declared names" asks for.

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

Loading SHALL accept any key inside a component entry's `config` and inside a model endpoint's `options`.

#### Scenario: Free-form values

- **WHEN** `LoadFromBytes` reads a document with an unknown key inside a component's `config` and inside an endpoint's
  `options`
- **THEN** it returns no error and both values arrive as written
- **AND** the test that verifies this is `TestLoad_LeavesFreeFormValuesUnchecked`
