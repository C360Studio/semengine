# Delta: config-manager

## ADDED Requirements

### Requirement: NATS authentication settings are neither stored nor read back

A push SHALL store the `nats` section without `credentials_file`, `nkey_seed_file`, `token_file` and `tls`. `GetConfig`
SHALL return the file's. `Start` SHALL fail on a stored `nats` value that sets one of them, naming the key.

#### Scenario: A first boot

- **WHEN** a file that names a token file is pushed at a first boot
- **THEN** no value in the bucket holds the key or the path, and `GetConfig` returns the file's path

#### Scenario: A stored credentials file

- **WHEN** the selected bucket's `nats` value sets `credentials_file`
- **THEN** `Start` returns an error naming `nats.credentials_file`
