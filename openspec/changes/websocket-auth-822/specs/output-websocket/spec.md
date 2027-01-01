# Delta: output-websocket

## ADDED Requirements

### Requirement: A product can require a credential on each upgrade

`RegisterWithCredentialCheck(registry, check)` SHALL register the output with a product's
`check func(*http.Request) bool`. Every output built from it SHALL call `check` first for each request to its path, and
SHALL upgrade only when it returns true. Otherwise it SHALL answer 403 and send no frame. A nil `check` SHALL be
refused. With `Register`, the output SHALL accept every origin and require no credential.

#### Scenario: Credential required

- **WHEN** the output is registered with a check for one bearer token, over either kind of input, and clients connect
  with that token, with another and with none
- **THEN** the first is upgraded and receives frames, and each other gets 403 and adds one to
  `errors_total{type="refused"}` (`TestCredentialCheckGuardsUpgrade`)

#### Scenario: Refused before readiness

- **WHEN** `ENTITY_STATES` does not exist and a client connects without the credential
- **THEN** it gets 403, not the 503 that names the readiness state (`TestCredentialCheckComesBeforeReadiness`)

#### Scenario: No check given

- **WHEN** `RegisterWithCredentialCheck` is called with a nil check
- **THEN** it returns an invalid-class error and the registry holds no `websocket` factory
  (`TestRegisterRefusesNilCredentialCheck`)

#### Scenario: Default unchanged

- **WHEN** an output without a check gets a connection with a foreign `Origin` and no credential
- **THEN** the client is upgraded and receives frames (`TestSubjectFanOut`)
