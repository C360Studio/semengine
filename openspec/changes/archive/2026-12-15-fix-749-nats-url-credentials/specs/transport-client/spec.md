# Delta: transport-client

## ADDED Requirements

### Requirement: Server URLs are logged without their credentials

Every log line in which the client names its servers SHALL show scheme, host and port only. An entry that does not
parse, or whose apparent host could be part of a credential, SHALL be shown as `[unreadable server URL]`. The client
SHALL dial, and `URLs()` SHALL return, the URLs as given.

#### Scenario: A token in the URL

- **WHEN** a client created with `nats://<token>@host:4222` connects
- **THEN** its log lines name `nats://host:4222`, and no log record holds the token

#### Scenario: An ordinary list

- **WHEN** a client is created with `nats://<token>@a:4222,nats://b:4222`
- **THEN** its log line names `nats://a:4222,nats://b:4222`

### Requirement: A list with user info after its first entry is not named

When any entry after the first contains `@`, the log SHALL show one `[unreadable server URL]` for the whole list,
whatever scheme the entry starts with. A valid, fully qualified list with user info after its first entry therefore
loses its names in the log and the cause in a failed `Connect`'s error.

#### Scenario: A list with user info after its first entry

- **WHEN** a client is created with `nats://a:4222,nats://<token>@b:4222`
- **THEN** its log line shows one `[unreadable server URL]` and neither host

#### Scenario: A scheme inside the credential

- **WHEN** a client is created with `nats://user:pa,MARKER,nats://tail@host:4222`
- **THEN** its log line shows one `[unreadable server URL]` and no part of the credential

#### Scenario: A comma in the credential

- **WHEN** a client is created with `nats://user:1234,rest@host:4222`
- **THEN** its log line shows `[unreadable server URL]` and no part of the credential

### Requirement: Connect's error quotes no credential from a server URL

When the log would show any part of the URLs as `[unreadable server URL]`, a `Connect` that cannot establish its
connection SHALL return a fixed message that quotes nothing from the URLs, in place of the cause. The error SHALL stay
transient. An ended context SHALL still be reported as the context's error. When the URLs are all readable, the error
SHALL carry its cause.

#### Scenario: A password that breaks the URL

- **WHEN** Connect is called on a client created with `nats://user:pa/ss@host:4222`
- **THEN** it returns a transient error with the fixed message and no part of the password

#### Scenario: A token whose first part reads as a host

- **WHEN** Connect fails on a client created with `nats://secret.invalid/part@host:4222`
- **THEN** the error holds neither `secret.invalid` nor `part`

#### Scenario: A lookup failure that names part of a token

- **WHEN** Connect is called on a client created with `nats://MARKER.invalid,nats://tail@host:4222` and the lookup of
  `MARKER.invalid` fails
- **THEN** the error is the fixed message and holds neither `MARKER` nor `tail`

#### Scenario: A server that is down

- **WHEN** Connect is called on a client created with `nats://<token>@host:4222` and nothing listens there
- **THEN** the error matches `nats.ErrNoServers`
