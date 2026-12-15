# Delta: transport-client

## ADDED Requirements

### Requirement: Server URLs are logged without their credentials

Every log line in which the client names its servers SHALL show scheme, host and port only. An entry that does not
parse, or whose apparent host could be part of a credential, SHALL be shown as `[unreadable server URL]`; where a
comma could have split user info, the whole list SHALL be shown so. The client SHALL dial, and `URLs()` SHALL return,
the URLs as given.

#### Scenario: A token in the URL

- **WHEN** a client created with `nats://<token>@host:4222` connects
- **THEN** its log lines name `nats://host:4222`, and no log record holds the token

#### Scenario: An ordinary list

- **WHEN** a client is created with `nats://a:4222,nats://<token>@b:4222`
- **THEN** its log line names `nats://a:4222,nats://b:4222`

#### Scenario: A comma in the credential

- **WHEN** a client is created with `nats://user:1234,rest@host:4222`
- **THEN** its log line shows `[unreadable server URL]` and no part of the credential

### Requirement: Connect's error quotes no credential from a server URL

When a server URL does not parse, or its apparent host could be part of a credential, a failed `Connect` SHALL return
a fixed message that quotes nothing from the URLs, in place of the cause. The error SHALL stay transient. The error
of a failed `Connect` whose URLs are all readable SHALL carry its cause.

#### Scenario: A password that breaks the URL

- **WHEN** Connect is called on a client created with `nats://user:pa/ss@host:4222`
- **THEN** it returns a transient error with the fixed message and no part of the password

#### Scenario: A token whose first part reads as a host

- **WHEN** Connect fails on a client created with `nats://secret.invalid/part@host:4222`
- **THEN** the error holds neither `secret.invalid` nor `part`

#### Scenario: A server that is down

- **WHEN** Connect is called on a client created with `nats://<token>@host:4222` and nothing listens there
- **THEN** the error matches `nats.ErrNoServers`
