# Delta: transport-client

## ADDED Requirements

### Requirement: A direct key read returns every live key or an error

`KVStore.KeysByPrefixDirect` SHALL return the live keys under a prefix, read with one batched direct get, and nil with
no error when there is none. Keys that were deleted or purged SHALL be left out. It SHALL refuse a nil context, and a
prefix that is not a valid key filter once `>` is added, before any request. When rows are missing from the reply, or
the context or the store's operation timeout ends first, it SHALL return no keys and an error.

#### Scenario: The reply equals the bucket

- **WHEN** keys under several prefixes are put, deleted, purged and put again in a generated order on a real server
- **THEN** each read equals a model of the live keys, an unwritten prefix gives nil, and no other prefix's key is
  present (`TestIntegration_KeysByPrefixDirectMatchesModel`)

#### Scenario: A reply cut short

- **WHEN** a reply stops before its end marker, loses its first or a later row, or ends with rows unsent
- **THEN** the call returns no keys and an error (`TestKeysByPrefixDirectCutShort`)

#### Scenario: The account forbids the request

- **WHEN** the client's user may list the bucket and may not publish the direct get subject
- **THEN** the call returns no keys and an error matching `context.DeadlineExceeded`
  (`TestKeysByPrefixDirectForbidden`)

### Requirement: A declined direct key read lists instead

When the server answers a direct key read with an error status, or nothing serves the request, `KeysByPrefixDirect`
SHALL list the keys as `KeysByPrefix` does, within the same timeout, and SHALL log the server's reason at debug level.

#### Scenario: More rows than one reply holds

- **WHEN** a prefix on a real server holds 1,024 rows, 1,025 rows, or 25 rows and the markers of 1,000 deleted ones
- **THEN** each call returns every live key; only the first is answered without a listing
  (`TestIntegration_KeysByPrefixDirectAtServerLimit`)

#### Scenario: A server that does not offer it

- **WHEN** the bucket's stream has direct get switched off, or the server answers `408 Empty Request`, or
  `404 Message Not Found`
- **THEN** the call returns the keys the listing returns (`TestKeysByPrefixDirectListsWhenDeclined`)
