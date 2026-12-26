# Delta: config-manager

## ADDED Requirements

### Requirement: Server URLs are neither stored nor read back

A push SHALL store the `nats` section without its `urls`, which can carry a credential. When a stored or watched `nats`
value sets `urls`, the Manager SHALL keep the URLs it already has, apply the value's other settings, and log a warning
that names the bucket and the key and holds no part of the URLs.

#### Scenario: A credential in the file's URL

- **WHEN** a file whose URL is `nats://user:password@host:4222` is pushed at a first boot, or because its `version` is newer
- **THEN** no value in the bucket holds the user, the password or the host

#### Scenario: The next boot selects the bucket

- **WHEN** a Manager with the same file and `version` starts again over that bucket
- **THEN** `GetConfig` returns the file's URLs, and a client that dials them connects

#### Scenario: A bucket that already holds URLs

- **WHEN** the selected bucket's `nats` value, or a value written while the Manager runs, sets other `urls` and
  `jetstream.max_memory`
- **THEN** `GetConfig` returns the file's URLs and the stored `max_memory`, and a warning names the bucket and `nats`

#### Scenario: Only an older revision holds URLs

- **WHEN** a newer file has been pushed over a `nats` value that set `urls`, and a Manager starts again at that version
- **THEN** no warning about stored URLs is logged, although the key's history still holds them

## MODIFIED Requirements

### Requirement: Start fails closed on a stored value it cannot use

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when reading the
stored `version` fails other than as not-found, when a stored `services.*`, `components.*`, `nats` or `model_registry`
entry does not decode, or when a stored `nats` value sets a key `config-loading` refuses in that section of a document.
Start SHALL ignore a key that adds a name to `nats` or `model_registry`, such as `nats.x`, and log a warning naming it.

#### Scenario: A malformed stored service

- **WHEN** the selected bucket holds `services.metrics` with an unknown field
- **THEN** Start returns an error naming `services.metrics`
- **AND** the test that verifies this is `TestMalformedStoredServiceFailsStart`

#### Scenario: A stored NATS token

- **WHEN** the selected bucket's `nats` value sets `"token"`
- **THEN** Start returns an error naming `nats.token`
- **AND** the test that verifies this is `TestStoredNATSTokenFailsStart`

#### Scenario: A stored undeclared NATS key

- **WHEN** the selected bucket's `nats` value sets `"extra"`
- **THEN** Start returns an error naming `nats.extra`
- **AND** the test that verifies this is `TestStoredUndeclaredNATSKeyFailsStart`

#### Scenario: A newer file replaces the stored value

- **WHEN** the bucket's `nats` value sets `"extra"` and the file's `version` is newer than the stored one
- **THEN** Start succeeds and the bucket's `nats` value is the file's without its `urls`
- **AND** the test that verifies this is `TestStoredUndeclaredNATSKeyFailsStart`

#### Scenario: A key beside the stored NATS settings

- **WHEN** the selected bucket holds `nats.anything` with other `urls`, or `model_registry.anything` with another registry
- **THEN** Start succeeds, `GetConfig` returns the settings it would return without that key, and a warning names the key
- **AND** the test that verifies this is `TestStartIgnoresKeysBesideASingleKeySection`
