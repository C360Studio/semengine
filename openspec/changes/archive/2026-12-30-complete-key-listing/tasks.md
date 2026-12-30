# Tasks: complete-key-listing

One pull request, #1219 (`Closes #821`). Premises are at base `f82f950e`. No task changes a gate file.

## 1. Approval

- [x] 1.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
- [x] 1.2 The owner approves the revised check (D1, D2, D5, D7 to D9) after review round 1, or a judge writes a new
  `Judged-by:`.
- [x] 1.3 The owner approves the changes after review round 2 and the owner's ruling to narrow the promise (D1, D9, the
  fifth known limit and the spec), or a judge writes a new `Judged-by:`.

## 2. The first version

Built at `d988c108`. Section 3 replaces its direct reads: where the two differ, section 3 holds.

- [x] 2.1 Buckets from `Client.CreateKeyValueBucket` and `GetKeyValueBucket` (`natsclient/client.go:1587`, `:1638`) and
  `KeysByPrefixDirect`'s fallback (`kv_direct.go:71`) carry the check, and `keysByFilter` (`kv.go:655`) runs it (D1 to
  D3, D5). Tests, seen to fail first against a real server: `TestIntegration_ListingNamesKeyOverwrittenMeanwhile` (held
  so that the overwrite always lands before the marker is read, for history 1 and 5, through `KeysByFilter`, `Keys` and
  `FilteredKeys`), and `TestIntegration_ListingMatchesModel` (generated writes, deletes and re-creations, seed
  recorded). Check: `-race`, and `task mutate:check` with the check skipped.
- [x] 2.2 Past the server's 100,000 names a reply (D3). `TestIntegration_ListingPagesNamesWhileKeysAreCreated`, at the
  scenario's 150,000 keys; check: it fails with nats.go's own paging in place.
  `TestIntegration_ListingNamesHaveNoGapBetweenReplies`: 100,001 names, the last of them, K, dropped from the reader's
  watch; the second names request is held on the test's connection (`Client.netDial`, which natsclient's tests already
  replace) while names before K are removed and as many created after it. One name: K is returned. 1,000 names: no keys
  and an error. Check: with the offset moved on by the whole reply and no overlap, K is left out without an error; and
  `task mutate:check` with the comparison of the two replies removed.
- [x] 2.3 A check that fails, or runs out of time, returns no keys and an error. "No message" after a delivery asks for
  the names (D1). A listing whose own keys are quiet makes one extra request and asks for no names. Check:
  `TestListingCheckFailureReturnsNoKeys`, and `TestQuietListingAsksForNoNames` with a filter that does **not** match the
  bucket's last written key; `task mutate:check` with the bucket's last sequence compared instead.
- [x] 2.4 Readers from `kvcatalog.OpenCatalogReader` (`graph/kvcatalog/kvcatalog.go:292`) carry the check to
  `FilteredKeys` and still expose no write (D2). Check: `TestIntegration_CatalogReaderListingIsChecked`, and
  `pkg/lifecycle`'s `List` over an overwritten entity.
- [x] 2.5 The page promise (D4): `TestIntegration_PrefixPagesHoldEveryEntityThroughout` walks `prefix` and `prefixIDs`
  to the end while their entities are overwritten. Check: it fails on `main`.
- [x] 2.6 Cost, measured on the built code with the load average: 66,000 and 150,000 keys, quiet, written outside the
  filter, overwritten and created, for a narrow and a broad filter. Check: the table in `notes/2.6.md`, no listing over
  half the 5 s limit. Also 600,000 keys being written, reported against the 5 s limit without a pass mark: the overlap
  makes that seven replies, and the design's figures were timed with six.
- [x] 2.7 The sentences this makes false: `graph/query_prefix_types.go:67-69`, `graph/query_summary_types.go:82-83`,
  `processor/graph-ingest/poison_inventory.go:246-250`, the doc comments in `natsclient/kv.go`, `natsclient/README.md`,
  and `natsclient`'s admission-ledger row. Check: `task docs:check`, `task ledger:diff`.
- [x] 2.8 A comment on #1017 with the page promise and D4, so that it can start from them, and that with a kept listing
  `prefixIDs` can return the ID of an entity deleted after the first page. Check: the comment's link.

## 3. The revised check, after 1.2

- [x] 3.1 `KeysMissedByWatch` becomes a method that answers D1's steps 1 and 2: the names to wait for, or none. It
  creates the consumer in `natsclient/stream.go`, with the options of D8 and no others, and deletes it without waiting.
  `keysByFilter` reads on in its own watch, then reads the caller's context (D5). The bucket's extra stream request and
  every direct read go. `catalogReader` passes the method on. Its comment says that it is not part of the API.
- [x] 3.2 Tests seen to fail at `d988c108`: `TestListingNeedsNoPermissionToReadEntries` (each entry point, and
  `KeysByPrefixDirect` past its limit), `TestListingReceivesNoStoredValue`,
  `TestListingCancelledDuringItsCheckReturnsNoKeys` (`checkOrderBucket` cancels inside the check and returns no error).
  Seen to fail against a wrong change: `TestListingUnderAShortInactiveThresholdIsChecked` (500 ms; with the fixed
  second), `TestListingWithOneConsumerAllowedIsChecked` (stream and account, quiet and overwritten; with the refusal not
  handled), `TestListingFailsOnANameThatNeverArrives`, beside a name that arrives as a deletion, and
  `TestListingCancelledWhileItWaitsForAName` (no deadline; with the wait not watching the context).
- [x] 3.3 The tests of 2.1 to 2.5 pass on the new check, with the key held back behind the marker where a test drops it
  today. `TestIntegration_ListingNamesHaveNoGapBetweenReplies` also reads the names themselves, because reading on can
  find a key that the names lack. `task mutate:check`: the check skipped, the reading on skipped, the two replies not
  compared, the bucket's last sequence compared, a refused check ignored, the context not read again.
- [x] 3.4 `TestListingOfAMirrorIsUnchanged`: a mirror in the same account that has caught up lists as empty without an
  error, through each entry point (D7).
- [x] 3.5 The cost again on the built code, in `notes/3.5.md`, as 2.6 has it, and with a store that grows. Check: no
  listing of 66,000 or 150,000 keys over half the 5 s limit. SemSource's pass is 573 pages.
- [x] 3.6 The sentences. The README's permission entry goes. The README states mirrors, the wait without a deadline
  (D5) and the four known limits of the design, the leaf node one with its harm to everyone behind the link; the
  ledger row and the comments on `NewKVStore` and `FilteredKeys` say which buckets the promise covers. The PR body
  gives the release notes the same four limits and no longer asks for a permission. #1017 gets the new cost figures.
  Check: `task docs:check`, `task ledger:diff`.
- [x] 3.7 A watch that is resumed while it is listed (D1 step 3): `KeysMissedByWatch` also returns step 1's sequence,
  and `keysByFilter` lets the newest entry of a key decide and reads until that sequence is passed. Tests, seen to fail
  before it: `TestIntegration_ListingSurvivesADroppedConnection` drops a real connection, checks a live and a deleted
  key, and has a run without a drop; `TestListingTakesTheNewestOfReplayedVersions` replays old versions before, across
  and after the marker. Check: both fail when the first entry decides, and when the sequence is not waited for; the
  cost of a listing without a drop does not change. In both tests nobody writes during the listing: the other cases are
  the fifth known limit.
- [x] 3.8 The narrower promise: the spec, `natsclient/README.md`, the ledger row, the comments on `NewKVStore`,
  `FilteredKeys`, `keysByFilter` and the check, and the PR body's release notes state the fifth known limit and who can
  meet it. No behavior changes. Check: `task docs:check`, `task ledger:check`, and the Go diff holds comments only.
- [x] 3.9 After review round 3, an uninterrupted listing answers as `main` does. A match of deleted keys alone gives nil,
  not an empty slice: `TestIntegration_FilteredKeyListingsNoMatch`, and 1,025 removed keys in
  `TestIntegration_KeysByPrefixDirectAtServerLimit`. A listing whose matching entries were all purged without a deletion
  marker after it received them does not wait for more: `TestListingDoesNotWaitWhenNothingMatchesAnyMore`. Check: each
  fails without its fix, and a comparison of every entry point with `main`, listed on the pull request.

## 4. Close

- [x] 4.1 `task verify` passes on a clean tree at the last code commit. Check: the commit and result in the handoff.
- [x] 4.2 Archive the change and sync the specs, after the approving review record. Check: `task spec:check`.
