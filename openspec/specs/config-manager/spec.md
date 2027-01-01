# config-manager Specification

## Purpose

`config.Manager` keeps a deployment's configuration in a NATS KV bucket named by the deployment's authority pair. At
`Start` it establishes the platform identity, chooses between the file's configuration and the bucket's copy by
version, and watches the bucket for changes it delivers to subscribers and registered key families. It is a
lifecycle owner under ADR-113: `Start(ctx)` bounds only the start-up work, and `Stop(ctx)` is the only stop.

## Requirements

### Requirement: Start bounds Start and Stop is the only stop

`config.Manager.Start(ctx)` SHALL do its startup work under `ctx` (acquiring the configuration bucket, establishing the
platform identity, version arbitration and opening its watches) and SHALL refuse a nil context, a context that has
already ended, and any Start after the first, before contacting NATS. Ending the context given to Start after Start
returned SHALL stop nothing.

#### Scenario: The Start context ends after Start

- **WHEN** a started Manager's Start context is cancelled and another writer then puts `services.x`
- **THEN** the Manager still delivers the update, and a following Stop returns nil and leaves nothing running
- **AND** the tests that verify this are `TestStartContextEndingKeepsDelivering` (delivery) and
  `TestManagerPassesTheLifecycleSuite` (held and released handles)

### Requirement: Stop is the only stop

`Stop(ctx)` SHALL be the only stop: it SHALL return nil only after every watch is stopped, every goroutine the Manager
started has exited and every channel it returned is closed. A channel requested after Stop SHALL be returned closed. The
Manager SHALL pass the `lifecycle-suite` checks through a test-side adapter (ADR-113).

#### Scenario: A model-registry watcher does not hold Stop

- **WHEN** `model.Watch` is running on a started Manager and Stop is called with a one-second context
- **THEN** Stop returns nil and the channel `WatchModelRegistry` returned is closed
- **AND** the test that verifies this is `TestStopWithAModelRegistryWatcherReturnsPromptly`

### Requirement: Stop honours its context

If the context given to `Stop` ends first, `Stop` SHALL return that error, including while a watch's teardown is still
waiting on the server, and a later Stop SHALL wait for that teardown again.

#### Scenario: A watch teardown the server does not answer

- **WHEN** the Manager's credentials may open its watches but not delete their consumers, and Stop is called with a
  100 ms context
- **THEN** Stop returns `context.DeadlineExceeded` within a second, and a later Stop with a longer context returns nil
- **AND** the test that verifies this is `TestStopHonoursItsDeadlineWhenAConsumerDeleteIsDenied`

### Requirement: The configuration bucket is named by the declared authority pair

`config.BucketName(org, stem)` SHALL be the one derivation of a deployment's configuration bucket,
`semengine_config_<org>_<stem>`, from the declared `platform.org` and `platform.id`. It SHALL refuse an empty part, a
byte outside `[A-Za-z0-9_-]`, and a result longer than 252 bytes.

#### Scenario: Different pairs use different buckets and the same pair shares one

- **WHEN** Managers declaring `acme`/`dep` and `acme`/`other` start on one server, then a second `acme`/`dep`
- **THEN** the first two use `semengine_config_acme_dep` and `semengine_config_acme_other`, and the third adopts the
  first's recorded identifier
- **AND** the tests that verify this are `TestBucketIsNamedByTheDeclaredPair`, `TestBucketNameIsLegalForEveryValidPair`
  and `FuzzBucketName`

### Requirement: Construction names the bucket and Start acquires it

`NewConfigManager` SHALL derive the name at construction, so a minted identifier never names it, and Start SHALL acquire
the bucket through `kvcatalog.EnsureCatalogBucket` under its context. That call refuses a policy that can evict keys and
never repairs it.

#### Scenario: A bucket whose policy can evict keys

- **WHEN** the configuration bucket exists with a policy that can evict keys
- **THEN** Start refuses it and does not repair the policy

### Requirement: Start establishes the platform identity before arbitration

Before arbitration, Start SHALL decide from one read of the bucket's keys (ADR-104), as the three requirements that
follow state. The record SHALL carry exactly `org`, `stem` and `id`. Neither arbitration nor sync SHALL apply the stored
`platform` key or write the record (ADR-102 decision 7).

#### Scenario: First boot mints; later boots and co-processes adopt

- **WHEN** a Manager starts on an empty bucket, and later two processes with the same file start together
- **THEN** one record with `id` `<stem>-<six hex bytes>` exists, and every process adopts it
- **AND** the tests that verify this are `TestConfigManagerFirstBootMintsPlatformIdentity`,
  `TestConfigManagerAdoptsPersistedPlatformIdentity`, `TestConfigManagerConcurrentFirstBootConvergesOnOneIdentity`,
  `TestPreIdentityBucketRefusesStartWithoutMinting`, `TestAliasingPairsAreRefusedWithTheAliasMessage`,
  `TestFileDeclaringTheMintedIdentifierIsRefusedWithGuidance` and `TestKVPlatformKeyIsAMirrorNotASource`

### Requirement: Start adopts a recorded platform identity

When the `platform_identity` record is present, Start SHALL adopt its `id` as the effective `platform.id`. It SHALL
refuse when the record's `org` differs from `platform.org` or its `stem` from the declared `platform.id`, with guidance
when the declared value is the recorded minted identifier.

#### Scenario: Record of another authority

- **WHEN** the `platform_identity` record names another `org` or `stem` than the declared pair
- **THEN** Start refuses; when the declared `platform.id` is the recorded minted identifier, the error carries guidance

### Requirement: Start mints the platform identity on an empty bucket

When the record is absent and the bucket is otherwise empty, Start SHALL refuse if a sibling `semengine_config_<org>_*`
bucket records the declared value as its minted identifier. Otherwise it SHALL mint the six-hex-byte suffix and write
the record with an atomic `Create`, adopting the winner's on conflict.

#### Scenario: Sibling bucket records the declared value

- **WHEN** the record is absent, the bucket is otherwise empty, and a sibling `semengine_config_<org>_*` bucket records
  the declared value as its minted identifier
- **THEN** Start refuses

### Requirement: Start refuses a bucket that has keys but no identity record

When the record is absent and the bucket holds other keys, Start SHALL refuse, minting and writing nothing.

#### Scenario: Bucket of other keys without a record

- **WHEN** the record is absent and the bucket holds other keys
- **THEN** Start refuses and the bucket is unchanged

### Requirement: A refused Start leaves no writer armed

Every Start that returns an error SHALL leave `PutComponentToKV`, `DeleteComponentFromKV` and every registered key
family's reads and writes returning the not-acquired error. A Start refused before its first write (identity,
retention policy, a refused service or component name, a value that cannot be encoded, a stored entry that does not
decode) SHALL leave the bucket's contents
unchanged.

#### Scenario: Foreign identity

- **WHEN** Start refuses a bucket whose record names another authority
- **THEN** each writer returns the not-acquired error and the bucket is unchanged key for key
- **AND** the test that verifies this is `TestRefusedStartDisarmsEveryExportedWriter`

### Requirement: Version arbitration selects one source for services and components

On a first boot Start SHALL push the file configuration to the bucket. Otherwise, when the file's `version` is newer
Start SHALL push the file. When it is equal, older, or cannot be compared, Start SHALL select the bucket: the effective
`services` and `components` SHALL then be exactly the bucket's `services.*` and `components.*` entries.

#### Scenario: Leftovers of an interrupted push do not select a partial set

- **WHEN** the bucket holds the identity record and some `services.*`/`components.*` keys with no `version`, or with
  a `version` older than the file's, and a Manager starts with a file whose `version` is newer than the stored one (a
  missing stored `version` compares as `0.0.0`; a file with no `version`, or `0.0.0`, is not newer and selects the
  partial bucket)
- **THEN** the effective services and components are the file's full set, and the bucket holds the full push with the
  file's `version`
- **AND** the tests that verify this are `TestRecoveryFromAnInterruptedPush` and `TestPushWritesVersionLast`

#### Scenario: A deleted file component stays deleted

- **WHEN** a file declares component `a`, `DeleteComponentFromKV("a")` succeeds, and a Manager with the same file
  and version starts
- **THEN** the effective configuration has no component `a`
- **AND** the tests that verify this are `TestDeletedFileComponentStaysDeletedAtNextBoot` and
  `TestKVSelectionReplacesServicesAndComponents`

### Requirement: Versions compare as semantic versions

A missing stored `version`, and a stored `version` that fails to decode into a string (with a Warn), SHALL compare as
`0.0.0`; a stored string (including the empty string a stored `null` decodes to) or a file `version` that is not a
semantic version (a file with no `version` among them) cannot be compared, and Start SHALL select the bucket.

#### Scenario: File with no version

- **WHEN** on a later boot (the identity record is present) the file has no `version` and the bucket holds `services.*`
  entries
- **THEN** the version cannot be compared and Start selects the bucket

### Requirement: Start refuses names that are not one key

Before acquiring the bucket, Start SHALL refuse a file configuration holding a service or component name that is not one
NATS KV literal token after the space mapping, or two names that map to one key, naming them. Start SHALL then name each
service and component as its key does, each space written as `_`.

#### Scenario: A name the bucket cannot hold as one key

- **WHEN** the file declares a service or component named `a.b`, or two named `a b` and `a_b`
- **THEN** Start fails naming them, and the bucket is unchanged
- **AND** the test that verifies this is `TestNameThatIsNotOneKeyTokenIsRefused`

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

### Requirement: Start fails closed on the bucket it cannot use

Start SHALL return an error naming the cause, roll back what it acquired and arm no writer when any of the following
holds; a rollback that fails SHALL be joined into Start's error and SHALL leave its cleanup for the next Stop:

- the first-boot push fails, or the push when the file's version is newer fails, including a value that cannot be
  encoded (`TestPushEncodingFailureFailsStart`);
- listing or reading the bucket during arbitration fails.

#### Scenario: A value that cannot be encoded

- **WHEN** the first-boot push or the push of a newer file contains a value that cannot be encoded
- **THEN** Start returns an error naming the cause, rolls back what it acquired and arms no writer;
  `TestPushEncodingFailureFailsStart` verifies this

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

### Requirement: Component writes are next-boot desired state

`PutComponentToKV(ctx, name, cfg)` and `DeleteComponentFromKV(ctx, name)` SHALL write or delete the key
`components.<name>`, with each space in `name` written as `_`, and SHALL apply the change to `GetConfig()` before
returning. They SHALL NOT create, stop or restart a running component (ADR-094).

#### Scenario: Deleting a file component named with a space

- **WHEN** the file declares component `a b` and `DeleteComponentFromKV("a b")` succeeds
- **THEN** `components.a_b` is gone from the bucket and `GetConfig()` holds neither `a b` nor `a_b`
- **AND** the test that verifies this is `TestDeletingAFileComponentWithASpaceUpdatesMemory`

### Requirement: Component writes refuse a name that is not one key

`PutComponentToKV` and `DeleteComponentFromKV` SHALL refuse a name that is not one NATS KV literal token after the space
mapping, naming it.

#### Scenario: A dotted component name

- **WHEN** `PutComponentToKV` is called with `a.b`
- **THEN** it returns an error naming `a.b` and the bucket is unchanged
- **AND** the test that verifies this is `TestNameThatIsNotOneKeyTokenIsRefused`

### Requirement: A delete excludes watcher applies until it has removed the entry

No watcher apply SHALL run between a delete's bucket write and its in-memory removal, so a later put of the key is
applied after the removal and the delete's own, older event is not re-applied over it.

#### Scenario: A delete does not erase a later put of its key

- **WHEN** `DeleteComponentFromKV("local")` has written its delete to the bucket, an external writer then puts
  `components.local`, and the watcher delivers that put before the delete has updated `GetConfig()`
- **THEN** the put's apply waits for the delete's in-memory removal, the delete's own event is not re-applied after it,
  and `GetConfig()` holds the external value
- **AND** the test that verifies this is `TestDeleteExcludesAWatcherApplyMidTransition`

### Requirement: Writes and watcher applies are ordered by revision

A put whose key the watcher has already applied at a newer revision SHALL keep that newer value. Concurrent writes and
watcher applies SHALL each take effect (serialized through `SafeConfig.Mutate`). A watcher event at or below the
revision already applied for its key SHALL NOT be re-applied in memory but SHALL still notify subscribers; a write to
one key SHALL NOT suppress another key's event.

#### Scenario: A put keeps a newer revision of its key

- **WHEN** the watcher has already applied an external write of `components.local` at a revision above the one
  `PutComponentToKV` gets for its own write of that key
- **THEN** `GetConfig()` keeps the external value
- **AND** the test that verifies this is `TestPutKeepsANewerRevisionTheWatcherApplied`

#### Scenario: Engine-owned revision still notifies

- **WHEN** the watcher delivers an event at or below the revision already applied for its key
- **THEN** memory is not re-applied and matching subscribers are notified
- **AND** the tests that verify this are `TestHandleUpdate_EngineOwnedRevisionStillNotifies` and
  `TestHandleUpdate_ExternalRevisionAppliesAndNotifies`

#### Scenario: A local write to another key

- **WHEN** an external writer puts `services.external` and, before its event is processed, `PutComponentToKV` writes
  another key at a later revision
- **THEN** the external event is applied in memory
- **AND** the test that verifies this is `TestOtherKeyWriteDoesNotSuppressAnExternalUpdate`

### Requirement: A registered key family is delivered to its owner

`NewKeyFamily` SHALL require a literal NATS KV key of 1 to 63 tokens and at most 511 bytes as the prefix. The handler
SHALL receive matching names unchecked, even for writes outside the family API. `NewConfigManager` SHALL accept
`WithKeyFamily(family)` and SHALL refuse a nil family or a prefix whose first token the Manager owns. Start SHALL read
the family's last stream sequence, then open its `<prefix>.*` watch before publishing handles, and SHALL fail if either
step fails.

#### Scenario: Nil family or a prefix the Manager owns

- **WHEN** `NewConfigManager` is given `WithKeyFamily` with a nil family, or with a prefix whose first token the
  Manager owns, such as `services` or `services.x`
- **THEN** it refuses; `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys` verifies the prefix the Manager owns

#### Scenario: The longest prefix

- **WHEN** a prefix has 511 bytes, and another 512, or one has 63 tokens, and another 64
- **THEN** the first of each pair is accepted, and a member with a 512-byte name is stored, delivered and listed; the
  second is refused, classified invalid
- **AND** the tests that verify this are `TestNewKeyFamilyPrefix` and `TestKeyFamilyLongestMember`

#### Scenario: Two families under one parent

- **WHEN** families `rules.a` and `rules.b` are registered and a member of each is put
- **THEN** each handler receives only its own member, and the write to one leaves the other's last sequence unchanged
- **AND** the test that verifies this is `TestNestedKeyFamiliesAreSeparate`

### Requirement: A key family handler receives its snapshot and then its changes

The handler SHALL receive the watch’s named puts and deletes in delivery order, with entries before its initial marker
marked initial. A successful `WaitInitial(ctx)` SHALL establish that applying the initial entries yields the complete
family state at the verified sequence. The same watch SHALL continue delivering live changes until it ends or the
Manager stops.

#### Scenario: Snapshot then changes

- **WHEN** a bucket holds `rules.a`, the Manager starts with a `rules` family, then `rules.b` is put and `rules.a`
  deleted
- **THEN** the handler receives `a` marked initial, then `b` as a put and `a` as a delete, and nothing outside
  `rules.*`
- **AND** the tests that verify this are `TestKeyFamilyDeliversSnapshotThenChanges`,
  `TestBoundKeyFamilyRefusesBeforeAnyStoreAccess` and `TestNewConfigManagerRefusesAFamilyOnTheManagersOwnKeys`

### Requirement: A key family's access is scoped to its prefix

The family's `Get`, `Put`, `Create`, `Delete` and `Names` SHALL be scoped to `<prefix>.<name>`. They SHALL refuse a nil
context or a name that is not one KV literal token before any bucket access, and SHALL return the not-acquired error
until Start succeeds. The one read outside the prefix is `ParentNames`. `Names` SHALL omit a key with more than one
token after the prefix, and log it.

#### Scenario: A nested key

- **WHEN** the bucket holds a key with more than one token after a family's prefix and the family calls `Names`
- **THEN** `Names` omits that key and logs it

### Requirement: A key family's values are left to its handler

A family's stored values SHALL be left to its handler: Start SHALL NOT decode them as Manager configuration.

#### Scenario: A family value that is not JSON

- **WHEN** a `rules` family puts `rules.a` as the bytes `{`, and the deployment restarts with the same family
- **THEN** Start succeeds
- **AND** the test that verifies this is `TestOpaqueKeyFamilyValueSurvivesRestart`

### Requirement: A watch that ends outside Stop is reported

When a configuration watch's updates end while the manager's run context is live, the manager SHALL log an error
naming the watch and SHALL report itself unhealthy from `Health()`, with a message naming each lost watch and saying
to restart the process, until the process restarts. A watch ended by `Stop` SHALL be neither logged nor reported.

#### Scenario: The config watch's updates close

- **WHEN** a started manager's config watch's updates channel closes and `Stop` has not been called
- **THEN** an error is logged naming the watch, and `Health()` is unhealthy with a message containing
  `restart the process`
- **AND** the tests that verify this are `TestWatchWhoseUpdatesEndIsReportedLost` and
  `TestHealthNamesEveryLostWatchOnce`

#### Scenario: Stop ends the watches

- **WHEN** a started manager is stopped
- **THEN** no watch-lost error is logged, and `Health()` is healthy
- **AND** the tests that verify this are `TestStoppedManagerReportsNoLostWatch`, `TestWatchEndedByStopIsNotReportedLost`
  and `TestHealthIsHealthyAfterStop`

### Requirement: The platform identity record is a read contract

The `platform_identity` key of the configuration bucket (`semengine_config_<org>_<stem>`) SHALL hold a JSON object
with exactly the fields `org`, `stem` and `id`: the declared `platform.org`, the declared `platform.id`, and the
effective platform ID. A process that does not run `config.Manager` reads this record to learn the platform ID its
entity IDs must carry.

#### Scenario: The record a first boot writes

- **WHEN** a Manager starts on an empty bucket
- **THEN** the `platform_identity` value decodes to an object whose keys are exactly `org`, `stem` and `id`, with `id`
  the adopted effective `platform.id`
- **AND** the test that verifies this is `TestConfigManagerFirstBootMintsPlatformIdentity`

### Requirement: A key family's owner can wait for a complete initial set

`KeyFamily.WaitInitial(ctx)` SHALL return nil only once the handler has received every entry up to the watch's
end-of-snapshot marker and the family's last stream sequence, read again then, equals the one read before the watch
opened. It SHALL return an error naming both sequences when they differ, and an error when the watch ends or the Manager
stops before the marker. The caller's context SHALL bound the wait. An empty family SHALL complete.

#### Scenario: The backlogged witness

- **WHEN** a family holds 768 members of 64 KiB, an invalid member `x` and `tail`, and `other` and six overwrites of `x`
  are written after the watch opens and before its entries are read
- **THEN** `WaitInitial` fails and reports the two different family sequences, whether or not the handler received `x`.
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialBacklogWitness`

#### Scenario: A stable populated family

- **WHEN** a family holding members and deleted members starts with no concurrent write
- **THEN** `WaitInitial` returns nil, and the handler's desired map equals an independent record of acknowledged writes,
  deletes included
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialStableFamily`

#### Scenario: An empty family

- **WHEN** the Manager starts with a family that has no message
- **THEN** `WaitInitial` returns nil
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialEmpty`

#### Scenario: A watch lost before completion

- **WHEN** the family's watch ends before its marker while a caller waits
- **THEN** `WaitInitial` returns an error and the caller is released
- **AND** the test that verifies this is `TestKeyFamilyWaitInitialWatchLost`

### Requirement: A watched nats value is checked before it is applied

When a watched `nats` value sets a key `config-loading` refuses in a document's `nats` section, the Manager SHALL log an
error naming the key and SHALL leave the configuration `GetConfig` returns unchanged.

#### Scenario: An undeclared key written while running

- **WHEN** a `nats` value with new `urls` and the key `"extra"` is applied from the watch
- **THEN** the update is refused with an error naming `nats.extra` and `NATS.URLs` keeps its previous value
- **AND** the test that verifies this is `TestUpdateConfigRefusesUndeclaredNATSKey`

### Requirement: A nested key family can list the keys beside it

For a family whose prefix has more than one token, `KeyFamily.ParentNames(ctx)` SHALL return the names of the current keys
exactly one token below the prefix's parent, sorted, and SHALL NOT return their values. It SHALL refuse a nil context or
a prefix of one token before any bucket access, and SHALL return the not-acquired error until Start succeeds.

#### Scenario: Keys with no family of their own

- **WHEN** the bucket holds `rules.x`, `rules.a.y`, a deleted `rules.z` and `services.s`, and the family `rules.a` calls
  `ParentNames`
- **THEN** it returns `x` alone
- **AND** the test that verifies this is `TestKeyFamilyParentNames`

### Requirement: Stored service, component and model registry keys are checked

Start SHALL fail in the way the requirement "Start fails closed on the bucket it cannot use" states when it reads a
stored `services.<name>`, `components.<name>` or `model_registry` value that sets a key `config-loading` refuses in that
section of a document: an undeclared key, or a key in another letter case. When such a value arrives from the watch, the
Manager SHALL log an error naming the key and SHALL leave the configuration `GetConfig` returns unchanged.

#### Scenario: A stored component with a misspelt key

- **WHEN** the selected bucket holds `components.udp` with the key `"confg"`
- **THEN** Start returns an error naming `components.udp.confg`
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

#### Scenario: A model registry written while running

- **WHEN** a `model_registry` value with the key `"endpoint"` is applied from the watch
- **THEN** the update is refused with an error naming `model_registry.endpoint` and the registry keeps its previous value
- **AND** the test that verifies this is `TestUpdateConfigRefusesUndeclaredKey`

#### Scenario: A stored service with a key in another letter case

- **WHEN** the selected bucket holds `services.metrics` with the key `"Enabled"`
- **THEN** Start returns an error saying that `services.metrics.Enabled` must be written `services.metrics.enabled`
- **AND** the test that verifies this is `TestStoredUndeclaredKeyFailsStart`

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

### Requirement: NATS authentication settings never reach the bucket

No value a Manager stores and nothing `GetConfig` returns SHALL hold `nats.credentials_file`, `nats.nkey_seed_file`,
`nats.token_file` or `nats.tls`, whichever load read the file. `Start` SHALL fail on a stored `nats` value that sets one,
naming the key, and the Manager SHALL NOT apply a watched value that does.

#### Scenario: A first boot

- **WHEN** a file that names a token file is loaded with its options and pushed at a first boot
- **THEN** no value in the bucket holds the key or the path

#### Scenario: A stored credentials file

- **WHEN** the selected bucket's `nats` value sets `credentials_file`
- **THEN** `Start` returns an error naming `nats.credentials_file`

#### Scenario: A watched TLS block

- **WHEN** a `nats` value that sets `tls` is written while the Manager runs
- **THEN** the configuration stays as it was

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
