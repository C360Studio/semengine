# Delta: transport-client

## ADDED Requirements

### Requirement: Server URLs are named without their credentials

Every log line the client writes that names its servers, and the error `Connect` returns for a server URL that cannot
be parsed, SHALL name each server by scheme, host and port only, and SHALL name an entry that cannot be read that way
as `[unreadable server URL]`. `URLs()` SHALL return the URLs as given.

#### Scenario: A token in the URL

- **WHEN** a client created with `nats://<token>@host:4222` connects
- **THEN** its log lines name `nats://host:4222`, and no log record holds the token

#### Scenario: A password that breaks the URL

- **WHEN** Connect is called on a client created with `nats://user:pa/ss@host:4222`
- **THEN** it returns an error that holds `[unreadable server URL]` and no part of the password
