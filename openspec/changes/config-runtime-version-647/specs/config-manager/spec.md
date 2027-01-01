# Delta: config-manager

## ADDED Requirements

### Requirement: A program can advance the stored version

`AdvanceVersion` SHALL raise the stored `version` by one patch and change no other key. It SHALL write only if the
stored version is still the one it read, reading again after a conflict. Before a successful Start it SHALL return the
error every bucket write returns then. Component writes SHALL NOT change the stored version.

#### Scenario: The unchanged file is older after an advance

- **WHEN** a file at `3.1.0` is running, a component is stored with `PutComponentToKV`, `AdvanceVersion` is called, and
  a Manager with the same file starts
- **THEN** the stored version is `3.1.1`, that Start has the component, and it logs the older-file warning

#### Scenario: A file raised by its minor number still wins

- **WHEN** the stored version was advanced from `3.1.0` to `3.1.1` and the file is raised to `3.2.0`
- **THEN** Start pushes the file and the stored version is `3.2.0`

#### Scenario: A file raised by one patch does not win

- **WHEN** the stored version was advanced from `3.1.0` to `3.1.1` and a file at `3.1.1` has an edit
- **THEN** Start selects the bucket and the edit is not in the effective configuration

#### Scenario: Two Managers advance at once

- **WHEN** two Managers on one bucket advance the version repeatedly at the same time
- **THEN** the patch number has risen by the number of calls that succeeded

#### Scenario: A component write alone

- **WHEN** a component is put and another deleted, and `AdvanceVersion` is not called
- **THEN** the `version` key keeps its value and its revision

### Requirement: A stored version that cannot be raised is refused

When the stored version is missing, does not decode as a string or is not a semantic version, `AdvanceVersion` SHALL
write nothing and SHALL return an error that names which of the three it found and the bucket.

#### Scenario: A version that cannot be raised

- **WHEN** the stored version is missing, `42`, `null`, `"latest"` or `"1.0"`
- **THEN** the call returns an error naming the bucket and the fault, which is missing for the first, not a string for
  `42` and not a semantic version for the other three, and the bucket's stream has no new message

### Requirement: The older-file warning says what raising the file removes

When Start selects the bucket because the file's `version` is older, its warning SHALL give both versions and SHALL say
that a file raised above the stored version removes the stored services, components and model registry it lacks.

#### Scenario: The operator reads the warning

- **WHEN** a Manager starts with a file at `3.1.0` over a bucket at `3.1.1`
- **THEN** the log has one warning with both versions and that consequence
