# Delta: composition-validation

## ADDED Requirements

### Requirement: The offline verbs accept NATS authentication settings

`validate` and `graph` SHALL load a file that sets NATS authentication settings, without opening the files they name or
a connection. When the load returns any client option they SHALL print one line on stderr saying to pass the options to
`natsclient.NewClient`. The exit code and standard output SHALL be the same as without the settings.

#### Scenario: A file with a token file

- **WHEN** `validate <path>` runs on a valid file whose `nats.token_file` names a file that does not exist
- **THEN** it exits 0, and stderr holds the one reminder

#### Scenario: A file without the settings

- **WHEN** `validate <path>` runs on a valid file that sets none of them
- **THEN** stderr holds no reminder
