# Delta: config-manager

## ADDED Requirements

### Requirement: NATS authentication settings never reach the bucket

No value a Manager stores and nothing `GetConfig` returns SHALL hold `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` or `nats.tls`, whichever load read the file. `Start` SHALL fail on a stored `nats` value that sets one,
naming the key, and the Manager SHALL NOT apply a watched value that does.

#### Scenario: A first boot

- **WHEN** a file that names a token file is loaded with its options and pushed at a first boot
- **THEN** no value in the bucket holds the key or the path

#### Scenario: A stored credentials file

- **WHEN** the selected bucket's `nats` value sets `credentials_file`
- **THEN** `Start` returns an error naming `nats.credentials_file`

#### Scenario: A watched TLS block

- **WHEN** a `nats` value that sets `tls` is written while the Manager runs
- **THEN** the configuration stays as it was
