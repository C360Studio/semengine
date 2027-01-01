# Delta: composition-validation

## ADDED Requirements

### Requirement: The offline verbs accept NATS authentication settings

`validate` and `graph` SHALL load a file that sets `nats.credentials_file`, `nats.nkey_seed_file`, `nats.token_file` or
`nats.tls`, and SHALL print one line on stderr that names the keys set and says that the program must accept them to
start. The exit code SHALL be the same as without the keys.

#### Scenario: A file with a token file

- **WHEN** `validate <path>` runs on a valid file that sets `nats.token_file`
- **THEN** it exits 0, and stderr names `nats.token_file`
