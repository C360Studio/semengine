# Delta: config-loading

## MODIFIED Requirements

### Requirement: NATS settings nothing applies are refused at load

`LoadFile` and `LoadFromBytes` SHALL refuse a document that sets any of `nats.username`, `nats.password`, `nats.token`,
`nats.max_reconnects`, `nats.reconnect_wait`, `nats.jetstream.domain`, `nats.jetstream.retention_policy` or
`nats.jetstream.replication_factor`, with an error that names the key and says it is not applied. `nats.urls`,
`nats.jetstream.enabled`, `nats.jetstream.max_memory` and `nats.jetstream.max_file_store` SHALL load.

#### Scenario: A token in the file

- **WHEN** `LoadFromBytes` reads a document whose `nats` block sets `"token": "x"`
- **THEN** it returns an error naming `nats.token` and `nats.token_file`, and not holding the value

#### Scenario: A password in the file

- **WHEN** `LoadFromBytes` reads a document whose `nats` block sets `"password": "x"`
- **THEN** it returns an error naming `nats.password` and saying that the server URL can carry it

### Requirement: Environment overrides use the SEMENGINE_ prefix

The loader SHALL override `platform.id`, `platform.type`, `platform.region` and `nats.urls` from
`SEMENGINE_PLATFORM_ID`, `SEMENGINE_PLATFORM_TYPE`, `SEMENGINE_PLATFORM_REGION` and `SEMENGINE_NATS_URLS`
(comma-separated) when set and not empty. The loader SHALL refuse a load when `SEMENGINE_NATS_USERNAME`,
`SEMENGINE_NATS_PASSWORD` or `SEMENGINE_NATS_TOKEN` is set and not empty, with an error naming the variable and what to
use in its place.

#### Scenario: URLs from the environment

- **WHEN** `SEMENGINE_NATS_URLS` is `nats://a.invalid:14222,nats://b.invalid:14222` and the document sets other URLs
- **THEN** the loaded `NATS.URLs` are the two URLs from the environment

#### Scenario: A password in the environment

- **WHEN** `SEMENGINE_NATS_PASSWORD` is `x` and `LoadFile` reads a valid document
- **THEN** it returns an error naming `SEMENGINE_NATS_PASSWORD`

## ADDED Requirements

### Requirement: NATS authentication settings load only on request

A loader on which `AcceptNATSAuth` was called SHALL accept `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` and `nats.tls`. Any other loader SHALL refuse a document that sets one, naming the key and saying that
the program does not apply it. A value that is `null`, or a path that is empty, SHALL be refused by both.

#### Scenario: A program that was not updated

- **WHEN** a loader on which `AcceptNATSAuth` was not called reads a document that sets `nats.tls`
- **THEN** it returns an error naming `nats.tls` and no `Config`

#### Scenario: A program that applies them

- **WHEN** a loader on which `AcceptNATSAuth` was called reads a document that sets `nats.token_file`
- **THEN** the returned `Config` holds the path

#### Scenario: An empty path

- **WHEN** a loader on which `AcceptNATSAuth` was called reads a document that sets `nats.token_file` to `""`
- **THEN** it returns an error naming `nats.token_file`

### Requirement: The NATS section gives the options that apply it

`NATSConfig.ClientOptions` SHALL return the `natsclient` options for every authentication setting the section holds, and
none when it holds none. When a file it reads is missing or unusable, it SHALL return an error that names the key and the
path and holds none of the content.

#### Scenario: A product connects from its file

- **WHEN** a product loads a document that names a credentials file, an NKey seed file, a token file or a TLS block, and
  passes the returned options to `natsclient.NewClient`
- **THEN** the client connects to a server that requires that way

#### Scenario: A missing token file

- **WHEN** `nats.token_file` names a file that does not exist
- **THEN** `ClientOptions` returns an error naming `nats.token_file` and the path
