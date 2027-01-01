# Delta: config-manager

## ADDED Requirements

### Requirement: A refused component is not stored

Before it writes, `PutComponentToKV` SHALL validate the configuration `GetConfig()` holds with the new component in it.
When validation refuses it, the call SHALL return an error that names the component and says nothing was stored, and
SHALL change neither the bucket nor `GetConfig()`. On that Manager, no other component write or delete and no watcher
apply SHALL run between that validation and the component's in-memory apply. A failed put SHALL leave `GetConfig()`
unchanged.

#### Scenario: The next start after a refusal

- **WHEN** `PutComponentToKV` is called with a component of type `bogus`, and a Manager with the same file then starts
- **THEN** the call returns an error naming the component, the bucket's stream has no new message, `GetConfig()` is
  unchanged, and that Start succeeds

#### Scenario: A refused replacement keeps the stored component

- **WHEN** `components.a` is stored and `PutComponentToKV("a", …)` is refused
- **THEN** the bucket and `GetConfig()` both still hold the earlier `a`

#### Scenario: A component that conflicts with another one

- **WHEN** a component with an output port on one stream is stored, and another is put whose port gives the same subject
  to a second stream
- **THEN** the second call is refused and its component is not in the bucket

#### Scenario: Two conflicting components put at once

- **WHEN** two goroutines each put one of two components that cannot both be valid
- **THEN** one call succeeds, the other is refused, and the bucket holds only the component of the call that succeeded

#### Scenario: A put the server refuses

- **WHEN** the component is valid and the write to the bucket fails
- **THEN** the call returns an error and `GetConfig()` does not have the component
