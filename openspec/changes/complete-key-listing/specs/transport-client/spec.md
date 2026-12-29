# transport-client Specification Delta

## ADDED Requirements

### Requirement: A key listing names every key that exists throughout

A key listing over a bucket opened through the client SHALL name every matching key that exists from the call's start
until it returns, whatever is written meanwhile, or return no keys and an error. A key created or deleted during the
call MAY be named or not. The promise is not made for a bucket with more than one replica, where a replica that is
behind can answer, or for a bucket that mirrors another. A listing answers a mirror of a bucket in the same account with
no keys and no error.

#### Scenario: A key is overwritten during the listing

- **WHEN** a key that exists throughout is overwritten after the listing starts and before the watcher's
  end-of-snapshot marker, in a bucket that keeps one version or several
- **THEN** the listing names it (`TestIntegration_ListingNamesKeyOverwrittenMeanwhile`)

#### Scenario: Keys are written, deleted and created during the listing

- **WHEN** keys are listed while generated writes, deletes and re-creations run (seed recorded)
- **THEN** every key that existed throughout is named, and no key deleted before the call and not created again is
  (`TestIntegration_ListingMatchesModel`)

#### Scenario: More names than one server reply holds

- **WHEN** a bucket of 150,000 keys is listed while about 1,000 keys a second are created and others are overwritten
- **THEN** the listing names every key that existed throughout (`TestIntegration_ListingPagesNamesWhileKeysAreCreated`)

### Requirement: Names that come in several replies have no gap

When the server's names need more than one reply, each further reply SHALL start at or before the end of the one before
it. When one does not, or holds no name, the listing SHALL return no keys and an error.

#### Scenario: Names are removed and created between two replies

- **WHEN** the watcher did not deliver a key that exists throughout, that key is the first name past the first reply,
  and between the two replies one name before it is removed and one after it is created
- **THEN** the names asked for hold the key, and the listing names it
  (`TestIntegration_ListingNamesHaveNoGapBetweenReplies`)

#### Scenario: More names are removed than the replies overlap

- **WHEN** the same happens with as many names removed and created as the replies overlap
- **THEN** the listing returns no keys and an error (`TestIntegration_ListingNamesHaveNoGapBetweenReplies`)

### Requirement: Every key listing over a client's bucket makes that promise

The promise, with the exceptions it states, SHALL hold for `KVStore.Keys`, `KVStore.KeysByPrefix`,
`KVStore.KeysByFilter`, `natsclient.FilteredKeys` and `Client.KeysByPrefixDirect`. A bucket opened through the client is
one that `Client.CreateKeyValueBucket`, `Client.GetKeyValueBucket` or `kvcatalog.OpenCatalogReader` returned.

#### Scenario: A catalog reader

- **WHEN** `FilteredKeys` lists a reader from `kvcatalog.OpenCatalogReader` while a key is overwritten
- **THEN** it names the key (`TestIntegration_CatalogReaderListingIsChecked`)

### Requirement: A listing that cannot be checked returns no keys

When the server does not answer the check, refuses it for another reason than an exhausted consumer count, or the
caller's context ends before the check does, the listing SHALL return no keys and an error. A key name that the server
gave and the watcher does not deliver, as a value or as a deletion, SHALL fail the listing when its context ends. A
caller whose context has no deadline waits until it is cancelled.

#### Scenario: The check fails

- **WHEN** the watcher's snapshot completes and the server refuses the request that checks it, for another reason than
  an exhausted consumer count
- **THEN** the listing returns no keys and an error (`TestListingCheckFailureReturnsNoKeys`)

#### Scenario: Cancelled in the last part of the check

- **WHEN** the caller's context is cancelled during the check, and the check still succeeds
- **THEN** the listing returns no keys and the context's error (`TestListingCancelledDuringItsCheckReturnsNoKeys`)

#### Scenario: A name that never arrives

- **WHEN** the server names a key that the watcher did not deliver, and the listing's time ends without its entry
- **THEN** the listing returns no keys and an error (`TestListingFailsOnANameThatNeverArrives`)

#### Scenario: Cancelled while it waits for a name

- **WHEN** a caller whose context has no deadline cancels it while the listing waits for such a name
- **THEN** the listing returns no keys and the context's error (`TestListingCancelledWhileItWaitsForAName`)

### Requirement: The check keeps within the limits that the watch keeps within

The check's consumer SHALL leave its inactivity threshold unset, and the listing SHALL request its deletion as soon as
the server has answered. On a stream whose configuration limits its consumers, the listing SHALL create none for the
check, unless the names cannot be asked for.

#### Scenario: The stream limits how long a consumer may be inactive

- **WHEN** a bucket's stream allows an inactivity threshold of 500 ms at most, and the bucket is listed
- **THEN** the listing names its keys (`TestListingUnderAShortInactiveThresholdIsChecked`)

#### Scenario: No consumer is left for the check

- **WHEN** the stream or the account allows one consumer, which the listing's watcher is, and the bucket is listed, both
  quiet and while a key is overwritten
- **THEN** the listing names every key that exists throughout (`TestListingWithOneConsumerAllowedIsChecked`)

#### Scenario: A limited stream keeps its places

- **WHEN** a bucket is listed whose stream limits its consumers
- **THEN** the server creates one consumer, the watcher's (`TestListingTakesOnePlaceOnALimitedStream`)

### Requirement: Names are asked for only where the reply can arrive

When the stream is on another server and cluster than the connection's, and the names delivered show that the reply
could pass the connection's `max_payload`, the listing SHALL NOT ask for the names. It SHALL read on and check again
until no matching key is newer than the last entry received, or return no keys and an error when its context ends.

#### Scenario: A large listing over a leaf node link

- **WHEN** a client behind a leaf node lists a bucket whose names take more than `max_payload`, quiet and with a key
  overwritten during the listing
- **THEN** the listing names every key that exists throughout and the link stays up (`TestListingOverALeafNodeLink`)

### Requirement: The check needs no new permission and requests no stored value

A checked listing SHALL publish only to the subjects that opening a bucket and watching it with the listing's filter
use: `$JS.API.STREAM.INFO.KV_<bucket>`, consumer creation and deletion, and flow control. No value SHALL be requested or
sent to the listing. The direct read that `Client.KeysByPrefixDirect` tries before it lists is not a listing.

#### Scenario: A user who may only open and watch

- **WHEN** a user who may not publish to `$JS.API.DIRECT.GET.KV_<bucket>.>` or `$JS.API.STREAM.MSG.GET.KV_<bucket>`
  lists a bucket, through each entry point, while a key is overwritten
- **THEN** the listing names every key that exists throughout (`TestListingNeedsNoPermissionToReadEntries`)

#### Scenario: Large values

- **WHEN** a bucket is listed whose values are 900,000 bytes, quiet and with a key written past the last entry delivered
- **THEN** the connection receives no more than a listing of 1-byte values does, within 1,000 bytes
  (`TestListingReceivesNoStoredValue`)

### Requirement: A quiet listing whose check is accepted needs no names

When the watch delivered an entry and the server accepts the check consumer, a start at or below the last delivered
revision needs no names: the listing SHALL NOT ask for them, whatever was written outside the filter. If the consumer
count is exhausted, the listing SHALL check the names even when it is quiet.

#### Scenario: The last write is outside the filter

- **WHEN** a bucket on a stream without a limit on consumers is listed with a filter that does not match its last
  written key, and nothing writes a matching key
- **THEN** the listing creates one consumer to check it and asks for no names (`TestQuietListingAsksForNoNames`)
