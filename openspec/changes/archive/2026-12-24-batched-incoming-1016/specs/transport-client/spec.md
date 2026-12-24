# Delta: transport-client

## ADDED Requirements

### Requirement: A direct key read returns every live key or an error

`Client.KeysByPrefixDirect` SHALL return the live keys under a prefix of the named bucket on that client's server, read
with one batched direct get, and nil with no error when there is none. Keys that were deleted or purged SHALL be left
out. It SHALL refuse a nil context, and a prefix that is not a valid key filter once `>` is added, before any request.
When rows are missing from the reply, it SHALL return no keys and an error.

#### Scenario: The reply equals the bucket

- **WHEN** keys under several prefixes are put, deleted, purged and put again in a generated order on a real server
- **THEN** each read equals a model of the live keys, an unwritten prefix gives nil, and no other prefix's key is
  present (`TestIntegration_KeysByPrefixDirectMatchesModel`)

#### Scenario: A reply cut short

- **WHEN** a reply stops before its end marker, loses its first or a later row, or ends with rows unsent
- **THEN** the call returns no keys and an error (`TestKeysByPrefixDirectCutShort`)

### Requirement: A declined direct key read lists instead

An initial `404 No Results` SHALL return nil without a listing. On any other error status, including `404 Message Not
Found`, or a no-responder error, `KeysByPrefixDirect` SHALL discard any direct rows, log the reason at debug level and
list the same bucket under the original deadline. Silence until the deadline SHALL fail.

#### Scenario: Two buckets of one name

- **WHEN** two servers each hold a bucket of the same name with different keys under one prefix, few enough to be
  answered directly and then too many, and a client of each server reads it
- **THEN** each client gets its own server's keys, from the direct read and from the listing after a decline
  (`TestIntegration_KeysByPrefixDirectReadsOneBucket`)

#### Scenario: More rows than one reply holds

- **WHEN** a prefix on a real server holds 1,024 rows, 1,025 rows, or 25 rows and the markers of 1,000 deleted ones
- **THEN** each call returns every live key; only the first is answered without a listing
  (`TestIntegration_KeysByPrefixDirectAtServerLimit`)

#### Scenario: A server that does not offer it

- **WHEN** the bucket's stream has direct get switched off, or the server answers `408 Empty Request`, or
  `404 Message Not Found`
- **THEN** the call returns the keys the listing returns (`TestKeysByPrefixDirectListsWhenDeclined`)

### Requirement: The deadline of a direct key read covers receiving the keys

The caller's context and a 5 s limit SHALL bound the direct read and the listing together. When either ends before the
complete set of keys has arrived, the call SHALL return no keys and an error. They do not bound stopping the listing's
watcher afterwards, which "A filtered listing stops its watcher before returning" governs, so the call MAY return its
keys later.

#### Scenario: The account forbids the request

- **WHEN** the client's user may list the bucket and may not publish the direct get subject
- **THEN** the call returns no keys and an error matching `context.DeadlineExceeded`
  (`TestKeysByPrefixDirectForbidden`)

#### Scenario: The context ends between the two reads

- **WHEN** the context ends after a direct read is declined and before the listing begins
- **THEN** the call returns no keys and an error matching the context's
  (`TestKeysByPrefixDirectListsUnderTheSameContext`)

#### Scenario: Stopping the watcher is held

- **WHEN** a listing has its complete snapshot and stopping its watcher does not return
- **THEN** the listing does not return until it does (`TestKVStoreFilteredStopIsSynchronous`)

### Requirement: Each declined direct key read is counted

A client built with `WithMetrics` SHALL register a counter `semengine_nats_direct_read_fallbacks_total` with the one
label `reason`, and SHALL add one each time a direct key read is declined and a listing takes its place: under
`too_many_results` for `413`, `no_responders` when nothing serves the request, and `other` for any other status.

#### Scenario: A decline and a direct answer

- **WHEN** a read is declined for each of those reasons, and others are answered directly or with an initial
  `404 No Results`
- **THEN** each decline adds one under its reason, and the others add nothing
  (`TestKeysByPrefixDirectListsWhenDeclined`, `TestKeysByPrefixDirectLeavesOutMarkers`)
