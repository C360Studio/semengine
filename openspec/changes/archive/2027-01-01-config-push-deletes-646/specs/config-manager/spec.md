# Delta: config-manager

## ADDED Requirements

### Requirement: A newer file removes the stored entries it lacks

When Start pushes a file because its `version` is newer than the stored one, it SHALL delete every `services.<name>`,
`components.<name>` and `model_registry` key that the bucket held when Start listed it and that the file does not have,
whoever wrote it. It SHALL delete no other key, and a Start that selects the bucket SHALL delete nothing.

#### Scenario: A removed entry does not return

- **WHEN** a bucket was filled from a file at `3.0.0` with two services, two components and a model registry, and the
  file at `3.1.0` has one service, one component and no model registry
- **THEN** after the first Start and after the second with that file, the effective services, components and model
  registry are exactly the file's

#### Scenario: A component added at run time

- **WHEN** `PutComponentToKV` stored a component the file does not have, and the file's `version` is raised
- **THEN** neither the next Start with that file nor a later one has the component

#### Scenario: Keys a boot does not read stay

- **WHEN** the bucket also holds `rules.a.x`, whose key family is not registered, `nats.x`, `components.a.b` and an
  unknown key, and a newer file is pushed
- **THEN** each of them keeps its value and its revision

#### Scenario: An equal or older file

- **WHEN** the file's `version` is equal to or older than the stored one and the bucket holds a component the file lacks
- **THEN** the component is in the effective configuration and stays in the bucket

### Requirement: Removals are logged first and a failed one stops Start

Before the first delete of a newer file's push, Start SHALL log one warning that names every key it will delete, and no
value; with nothing to delete it SHALL log none. A delete that fails SHALL fail Start, naming the key.

#### Scenario: The operator reads what was removed

- **WHEN** a newer file is pushed over a bucket that holds two entries the file lacks
- **THEN** the log has one warning naming both keys, and the next Start with that file logs none

#### Scenario: A push stopped between its deletes

- **WHEN** Start fails on a delete of a newer file's push, and a Manager with the same file starts once deletes work
- **THEN** the failed Start returns an error naming the key and leaves the stored `version` as it was, and the second
  Start completes the push

## MODIFIED Requirements

### Requirement: A push writes the version last

A push SHALL encode every value before its first write. It SHALL then write every key but `version`, make the deletes of
"A newer file removes the stored entries it lacks", and write `version` after all of them.

#### Scenario: Version is the last key written

- **WHEN** Start pushes the file configuration
- **THEN** every value is encoded before the first write and `version` is written after every other key;
  `TestPushWritesVersionLast` verifies this

#### Scenario: Deletes come between

- **WHEN** Start pushes a newer file to a bucket that holds an entry the file lacks
- **THEN** in the bucket's stream the delete comes after every other key's write and before the write of `version`

### Requirement: A stored value Start cannot apply names its repair

When Start fails because it cannot apply a stored `services.*`, `components.*`, `nats` or `model_registry` value, the
error SHALL say how to repair it: correct the stored value or, if the versions compare, set the file's `version` higher
than the bucket's, which replaces the stored settings with the file's and removes the stored services, components and
model registry the file lacks.

#### Scenario: The operator reads the repair at the failed boot

- **WHEN** the selected bucket holds `components.udp` with the key `"confg"`
- **THEN** the error Start returns names both repairs, and that the second removes what the file lacks
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

#### Scenario: A newer file without the refused entry repairs it

- **WHEN** the bucket holds a `components.udp` or `model_registry` value Start cannot apply, the file has no such entry,
  and its `version` is raised
- **THEN** that Start and the next one at the same version both succeed
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`
