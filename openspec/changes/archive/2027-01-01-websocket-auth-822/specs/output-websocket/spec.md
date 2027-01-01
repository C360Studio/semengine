# Delta: output-websocket

## ADDED Requirements

### Requirement: A product can require a credential on each upgrade

`RegisterWithCredentialCheck(registry, check)` SHALL register the output with a product's
`check func(*http.Request) bool`. Every output built from it SHALL call `check` first for each request admitted to
`serveUpgrade`. When it returns false, the output SHALL answer 403 before attaching to the view or upgrading, and SHALL
send no frame. A nil `check` SHALL be refused. With `Register`, the output SHALL accept every origin and require no
credential.

#### Scenario: Credential required

- **WHEN** the output is registered with a check for one bearer token, over either kind of input, and clients connect
  with that token, with another and with none
- **THEN** the first is upgraded and receives frames, and each other gets 403 (`TestCredentialCheckGuardsUpgrade`)

#### Scenario: No check given

- **WHEN** `RegisterWithCredentialCheck` is called with a nil check
- **THEN** it returns an invalid-class error and the registry holds no `websocket` factory
  (`TestRegisterRefusesNilCredentialCheck`)

#### Scenario: Default unchanged

- **WHEN** an output registered with `Register` gets a connection with a foreign `Origin` and no credential
- **THEN** the client is upgraded and receives frames (`TestSubjectFanOut`)

## MODIFIED Requirements

### Requirement: No stream before the view is caught up

Until the view has caught up or while its watch is lost, `Health` SHALL be degraded naming why. An upgrade with no check
configured or with a passing check SHALL receive 503 during that time. A lost watch SHALL close every client with code
1013.

#### Scenario: Not caught up

- **WHEN** `ENTITY_STATES` does not exist and no check is configured
- **THEN** an upgrade gets 503 and `Health` is degraded; once the bucket exists and the view catches up, an upgrade
  succeeds (`TestNotReadyRefusesUpgrade`)

#### Scenario: Not caught up, with a check

- **WHEN** `ENTITY_STATES` does not exist and a check is configured
- **THEN** a request that fails the check gets 403, and one that passes it gets 503
  (`TestCredentialCheckComesBeforeReadiness`)
