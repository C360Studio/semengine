# Delta: config-loading

## ADDED Requirements

### Requirement: A program can load NATS authentication settings with their options

`LoadFileWithNATSOptions` and `LoadFromBytesWithNATSOptions` SHALL accept `nats.credentials_file`,
`nats.nkey_seed_file`, `nats.token_file` and `nats.tls`, and return the `natsclient` options that apply them beside the
`Config`, and no option when none is set. The `Config` SHALL hold none of them. In all else they SHALL accept and refuse
what `LoadFile` and `LoadFromBytes` do.

#### Scenario: A product connects from its file

- **WHEN** a product loads a document that names a credentials file, an NKey seed file, a token file or a TLS block, and
  passes the returned options to `natsclient.NewClient`
- **THEN** the client connects to a server that requires that way

#### Scenario: TLS asked of a plain server

- **WHEN** the document sets `"tls": {}` and the product passes the returned options on
- **THEN** the client does not connect to a server that offers no TLS

#### Scenario: A secret typed into the file

- **WHEN** either load reads a document that sets `nats.token`
- **THEN** it returns an error naming `nats.token`

### Requirement: Loads without the options refuse the settings

`LoadFile` and `LoadFromBytes` SHALL refuse a document that sets `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` or `nats.tls`, naming the key.

#### Scenario: A program that was not updated

- **WHEN** `LoadFile` reads a document that sets `nats.tls` or `nats.token_file`
- **THEN** it returns an error naming that key and no `Config`

### Requirement: An unusable NATS authentication setting is refused

The loads that return the options SHALL refuse, naming the key, an empty path, a `null`, an undeclared key inside
`nats.tls`, and `nats.tls.insecure_skip_verify` set to true.

#### Scenario: An empty path

- **WHEN** the document sets `nats.token_file` to `""`
- **THEN** the load returns an error naming `nats.token_file`

#### Scenario: Server verification turned off

- **WHEN** the document sets `nats.tls.insecure_skip_verify` to true
- **THEN** the load returns an error naming `nats.tls.insecure_skip_verify`

### Requirement: Secret files are read when the client is built

The loads that return the options SHALL open none of the files the settings name. An error about one SHALL come from
`natsclient.NewClient`, name the key and the path, and hold none of the content.

#### Scenario: A missing token file

- **WHEN** `nats.token_file` names a file that does not exist
- **THEN** the load succeeds, and `NewClient` with the returned options returns an error naming `nats.token_file` and the
  path
