# transport-client Specification Delta

## ADDED Requirements

### Requirement: A key listing names every key that exists throughout

A key listing over a bucket opened through the client SHALL name every matching key that exists from the call's start
until it returns, whatever is written meanwhile, or return no keys and an error. A key created or deleted during the
call MAY be named or not. For a bucket with more than one replica the promise is not made: a replica that is behind can
answer the check.

#### Scenario: A key is overwritten during the listing

- **WHEN** a key that exists throughout is overwritten after the listing starts and before the watcher's
  end-of-snapshot marker, in a bucket that keeps one version or several
- **THEN** the listing names it (`TestIntegration_ListingNamesKeyOverwrittenMeanwhile`)

#### Scenario: Keys are written, deleted and created during the listing

- **WHEN** keys are listed while generated writes, deletes and re-creations run (seed recorded)
- **THEN** every key that existed throughout is named, and no key deleted before the call and not created again is
  (`TestIntegration_ListingMatchesModel`)

#### Scenario: More names than one server reply holds

- **WHEN** a bucket holds more than 100,000 keys and keys are created and overwritten during the listing
- **THEN** the listing returns before its time limit and names every key that existed throughout
  (`TestIntegration_ListingPagesNamesWhileKeysAreCreated`)

### Requirement: Every key listing over a client's bucket makes that promise

The promise SHALL hold for `KVStore.Keys`, `KVStore.KeysByPrefix`, `KVStore.KeysByFilter`, `natsclient.FilteredKeys` and
`Client.KeysByPrefixDirect`. A bucket opened through the client is one that `Client.CreateKeyValueBucket`,
`Client.GetKeyValueBucket` or `kvcatalog.OpenCatalogReader` returned.

#### Scenario: A catalog reader

- **WHEN** `FilteredKeys` lists a reader from `kvcatalog.OpenCatalogReader` while a key is overwritten
- **THEN** it names the key (`TestIntegration_CatalogReaderListingIsChecked`)

### Requirement: A listing that cannot be checked returns no keys

When the server does not answer the check, answers with an error, or the listing's time runs out during it, the listing
SHALL return no keys and an error.

#### Scenario: The check fails

- **WHEN** the watcher's snapshot completes and the server refuses the request that checks it
- **THEN** the listing returns no keys and an error (`TestListingCheckFailureReturnsNoKeys`)

### Requirement: A listing whose keys are quiet costs one more request

When no key that matches the filter was written after the last entry the listing received, the listing SHALL send one
request beside its watch and SHALL NOT ask the server for key names, whatever was written outside the filter.

#### Scenario: The last write is outside the filter

- **WHEN** a bucket is listed with a filter that does not match its last written key, and nothing writes a matching key
- **THEN** the listing sends one request to check it and asks for no names (`TestQuietListingAsksForNoNames`)
