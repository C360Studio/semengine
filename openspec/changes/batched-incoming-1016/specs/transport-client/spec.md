# Delta: transport-client

## ADDED Requirements

### Requirement: One listing takes several filters

`KVStore.KeysByFilter` SHALL accept one or more filters and list the keys that match any of them through one watcher.
It SHALL refuse a call with no filter before opening a watcher, since a watcher with no filter lists the whole bucket.
A filter that matches no key SHALL not fail the listing. Filters that overlap are refused by the server, and that
refusal SHALL be returned.

#### Scenario: Several filters

- **WHEN** a bucket on a NATS server is listed with three filters, one of which matches nothing
- **THEN** the call returns exactly the keys the other two match (`TestKVStore_KeysByFilterSeveral`)

#### Scenario: No filter

- **WHEN** `KeysByFilter` is called with no filter
- **THEN** it returns an error and opens no watcher (`TestKeysByFilterRefusesNoFilter`)

#### Scenario: Overlapping filters

- **WHEN** the same filter is passed twice
- **THEN** the call returns no keys and an error (`TestKVStore_KeysByFilterSeveral`)
