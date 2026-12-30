# Design: complete-key-listing

Premises are at base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). `inventory.md` holds every
caller, the cause and the measurements. A first version is built at `d988c108`. Review round 1 refused its check, so D1,
D2 and D5 are new here, D7 is added, and D3, D4 and D6 stand. The second ruling kept that approach and refused the fixed
inactivity threshold: D1 and D8 answer it. The owner then ruled on scope: D9. Review round 2 found that a dropped
connection can bring back old versions of a key, and the third ruling that the fix for it does not cover every case.

The owner ruled on that on 2026-12-29, relayed by the coordinator: "#821: narrow the promise". The option chosen read:
"keep all the code, including the reconnect fix; state a known limit: if the connection drops while listing a bucket
that keeps old versions, the list may be wrong; one more judge only confirms the wording". D1 and the fifth known limit
say what the code does there and what it does not. The limit had first named the configuration bucket alone. The owner
then saw the full list of affected buckets and confirmed the ruling, relayed on 2026-12-30.

## Context

- Every listing goes through `keysByFilter` (`natsclient/kv.go:655`): it opens a headers-only watch and returns what
  came before nats.go's end-of-snapshot marker. The marker can come early (`inventory.md` § 2).
- A key missed this way always lies past the last sequence delivered. The watch delivers in stream order, so when no
  matching entry lies past that sequence, nothing was missed.
- After an interruption, such as a dropped connection, nats.go resumes the watch by sequence (`js.go:2310-2386`). From
  there on the server sends every version the bucket keeps, old ones first. They count towards the snapshot, so the
  marker can come while a key's newest version is still to be sent. Only a bucket that keeps several versions is
  affected; the fifth known limit names them.
- The configuration manager's boot check compares the last sequence before and after and refuses a start when they
  differ (`config/key_family.go:158-173`, PR #827). A listing cannot refuse: under steady writes, "nothing changed" held
  in 3 of 40,000 listings.
- natsclient already sends one JetStream request nats.go has no call for (`natsclient/kv_direct.go:86-100`).
- Two promises bind the check. No configuration may break in the beta series, a user's list of allowed subjects
  included. And an ID listing reads no stored value (`graph-transport-boundary`, "A prefix ID listing reads no stored
  value").

## Goals / Non-Goals

**Goals:** a listing names every key that exists from its start to its end, or fails; a page promise #1017 can keep.
**Non-Goals:** that promise for a listing whose watch is interrupted and resumed on a bucket that keeps several versions
(the owner's ruling above); a snapshot at one instant; the cost of a continued page (#1017); watches that go on reading
after the marker (`inventory.md` § 1); reporting the early marker to nats.go, which waits for the owner's word.

## Decisions

**D1. After the marker, ask where the last matching entry is, then the names, and read on in the same watch.**

1. *Is anything newer?* Create a consumer with the listing's filter that starts at the last matching entry, take its
   start from the reply, and request its deletion at once. The server finds that start under the store's lock and
   delivers nothing (`server/consumer.go:6573-6588`, `filestore.go:3692-3747`). At or below the last sequence delivered,
   the listing is complete.
2. *Which names?* Otherwise ask for the names that match the filter (D3). A key that exists throughout is among them.
3. *Read on.* The watch is still open. Read it until each of those names has arrived, as a value or as a deletion, and
   the watch has passed the sequence from step 1. The newest entry received of a key decides. A key the watch left out
   was written after the last entry delivered, and the watch delivers in stream order, so its entry, or a newer one, is
   still to come.

Step 1 saves the names on a quiet listing, and gives the sequence that a resumed watch reads to. The names decide
without it when the watch delivered nothing, and when the server refuses the consumer because the consumer count is
exhausted. The watch has to report deletions. It and the consumer are headers-only: no value is requested or sent to the
listing.

**A resumed watch on a bucket that keeps several versions gets no promise.** Reading to step 1's sequence corrects the
old versions it brought back as long as nobody writes meanwhile, which is what round 2 found and the tests hold. The
sequence is no proof for every key: a burst of overwrites can remove the version that the watch still had to read. The
third ruling gives this history. It is derived from the source and was not reproduced
([ruling](https://github.com/C360Studio/semengine/pull/1219#issuecomment-8206898678)). Five versions are kept:

1. Written before the listing: 1 put K, 2 put A, 3 delete K, 4 put B, 5 put K, 6 put B.
2. The connection drops after entry 2, and the watch resumes at 3. Entries 3 and 4 fill the snapshot's count. Step 1
   gives 6, and all three names have arrived.
3. Before the server loads entry 5, another writer puts K five times, 7 to 11, which removes entry 5.
4. Entry 6 comes next. The listing ends there with K deleted, and returns A and B without an error. Entry 7 would have
   corrected it.

Without the sequence (no place for the consumer, or nothing delivered before the check) an old version can decide without
such a burst: an existing key is left out, or a deleted one named.

Leave the temporary consumer's inactivity threshold unset so it inherits the stream limit or server default. Request
deletion immediately. If deletion is denied, server inactivity cleanup applies: 5 to 6 s by default (5.5 s measured), or
the stream's limit and up to 1 s.

This needs only what opening and watching a bucket already use: `STREAM.INFO` for the names and `CONSUMER.CREATE` with
the same filter. A user who may not delete consumers is served as today.

- *Recommended.* 0 short in every run. With five writers the sequence to pass lay at most 36 past the last one
  delivered for five keys, and 482 for 66,000. After 60 dropped connections on a bucket nobody wrote to, 0 lists were
  wrong; without the sequence and the newest entry all 60 were (`inventory.md` § 7).
- *Fail a listing whose watch was resumed.* nats.go does not say that it resumed one. The connection's reconnect count
  shows only one of the causes, and would fail listings of one-version buckets, which a drop does not harm.
- *Find out whether a key is there, or fail, when a version of it may have been skipped*, as the third ruling asked. It
  would close the history above. The owner chose the known limit.
- *Read the last matching entry and each missing key directly*, as first built. About 10 ms cheaper on a quiet broad
  listing. But it needs `DIRECT.GET`, which a limited user may lack, it is sent the whole value, and the server gives
  "no message" for a store it cannot read as well.
- *A new watch from the next sequence that says nothing is there.* The server lowers that count at once and raises it
  later, as in #821 itself (`consumer.go:7211-7217`, `:7277-7290`). It said so wrongly once in 32,000.
- *Compare with the bucket's last sequence.* One write outside the filter makes every later listing ask for the names.
- *Watch again from the next sequence until nothing comes.* 20 of 10,000 still short after three rounds.
- *List again, or fail, when something changed.* Under steady writes it never ends or always fails.
- *Names only, no watch.* The names include deleted keys, and nothing in the reply tells them apart.
- *Read on until nothing is left.* It has to outrun the writers: under five it hit the 5 s limit. A fixed set of names
  and a fixed sequence end it.

**D2. The buckets natsclient hands out carry the check, and `keysByFilter` uses it when its reader has it.**
`CreateKeyValueBucket` and `GetKeyValueBucket` return nats.go's bucket with one method added, which answers steps 1
and 2; the reading on is `keysByFilter`'s, which has the watch. `OpenCatalogReader`'s reader passes the method on
without exposing a write. `KVStore`, `FilteredKeys` and the direct read's fallback then all have it. Opening a bucket
sends nothing more. The consumer is created in `natsclient/stream.go`, where the repository's guard allows it.

- *Recommended.* No signature changes. A consumer's `FilteredKeys(ctx, reader, filter)` compiles and gets the fix. The
  exported types stay the same; the values behind them gain one method, named so that no consumer's own reader has it
  by chance. That method is not part of the API, and its comment says so: its shape can change with the check.
- *A new `Client` function.* Clearer to read, but every consumer keeps the fault until it moves.
- *Only `KVStore`.* Leaves `lifecycle.List`, the triples endpoint, semsource and semteams wrong.

**Adopter seam.** A developer who opens buckets through natsclient or the catalog does nothing. One who opens a bucket
with nats.go and passes it to `FilteredKeys` or `NewKVStore` gets today's behaviour; both comments say so.

**D3. natsclient pages the names itself, and each further reply must cover the boundary of the one before.** A request
moves on by the number of names in the last reply less 1,000, so it asks for the last 1,000 names again. If the reply is
empty or starts after the end of the one before, the listing returns no keys and an error.

This proves the names complete. For each request the server reads the store once, sorts every matching name in byte
order and sends one run of that order (`server/jetstream_api.go:2212-2245`). A key that exists throughout and sorts
after one reply's end is therefore in the next reply, or after its end, when that reply starts at or before the earlier
end. The last reply ends the list. The first version does this already.

- *Recommended: 1,000 names of overlap.* A listing survives 999 names removed between two replies. No retry, nothing
  kept, and no new permission for a limited NATS user: opening a bucket already uses this subject.
- *One name of overlap.* As safe, but one removed name can fail the listing: 11 of 20 were refused at 150,000 keys with
  900 names a second removed and replaced. 1,000 refused none, at the same cost.
- *No overlap.* Left out a key that stayed, without an error, in 7 of the same 20.
- *nats.go's `Info` with a subject filter.* Never ends past 100,000 keys while keys are created: a new 5 s failure.

**D4. The page promise.** An entity that exists from the first page's request to the last page's reply is on exactly
one page. One created or deleted in between may or may not be. `total` is the count of the listing that page used.

- It holds with a fresh listing for each page, as now, because each listing names the entity and the cursor is its key.
  A dropped connection does not change that: the entity bucket keeps one version (`graph/kvcatalog/kvcatalog.go:85`).
- It holds with one listing kept across pages, because the first listing names it. If that listing is lost to a restart
  or to a memory limit, listing again from the same cursor keeps it. So #1017 changes only cost, and its cursor can stay
  a key.
- What #1017 would change is allowed by it. A kept listing leaves out an entity created after the first page, which a
  fresh listing shows when it sorts after the cursor. And `prefixIDs`, which reads no entity, can then return the ID of
  an entity deleted after the first page. #1017 has to say so in its own proposal and in the query's documentation.
- *Rejected: "the pages are a snapshot".* Entities are read page by page, so their contents are not from one instant.

**D5. A check that fails is a listing that fails.** Returning the unchecked keys would bring back the silent answer. The
caller's context is read again after the check, so a listing cancelled during it returns no keys and the context's
error. The check runs before the watch is stopped, because stopping can use up the time of a user who may not delete
consumers.

A name can fail to arrive, when its entry was purged from the stream without a deletion marker. The listing then waits
until its context ends, and fails. A `KVStore` listing has 5 s by default. `FilteredKeys` has only its caller's context,
and a store's timeout can be turned off: **with no deadline the listing can wait without end**, until it is cancelled.
Imposing a limit here would change every caller's contract, so the comments say it instead.

**D6. #1017 is its own pull request, next.**

- *Recommended.* This change is in natsclient and keeps no state. #1017 keeps listings in graph-ingest's memory and
  needs rules for their number, size, age and loss. Reviewing them together hides both.
- *One pull request.* Saves the interim cost of D1 on pages, and holds a wrong-answer fix for a cost fix.

**D7. The promise leaves out a bucket that mirrors another.** Every listing here answers a mirror in the same account
with no keys and no error, before and after this change: nats.go watches it under its own name, and its entries keep the
origin's.

- *Recommended: say so* in the spec, the ledger, the comments and the README. No bucket here is a mirror, a
  code search of the organization found none, and the fault is not #821's.
- *Return an error for a mirror.* More honest to its caller, but a call that succeeds today would fail in a beta
  release.
- *List it under the origin's subjects.* A new feature that nobody asked for.

**D8. The check's consumer asks for nothing that a limit can refuse where it accepts the watch, except a place.** It
sets six options. Everything else is left unset, so the server fills in what the stream and the server allow.

| The consumer sets | The watch | Can it be refused where the watch is not? |
| --- | --- | --- |
| Filter: the listing's | the same | No |
| No acknowledgements, headers only | the same | No |
| Memory storage, one replica | the same | No, on interest retention and with an account's `max_mem: 0` too |
| Starts at the last entry | last entry of each key | Only on a work queue, which refuses the watch first |
| Pull: no delivery subject | push | Only on a work queue, as above |

The name is generated, in the same place of the same subject. These are the limits a server checks at creation
(`consumer.go:631-1044`, `:1069-1235`), each run against 2.15.4 unless it says otherwise:

| Limit | The watch alone | The check |
| --- | --- | --- |
| Stream: inactivity threshold (500 ms) | accepted | accepted, inherits it; a fixed second is refused (10153) |
| Stream, account or server default: consumer count | accepted | refused (10026), the names are asked for |
| Stream: unacknowledged messages | **refused**, as today | not reached |
| Account, server: unacknowledged messages | accepted | accepted |
| Server: batch size of a pull request | does not apply | accepted, inherits it; nothing is pulled |
| Server: strict requests | accepted | accepted |
| Cluster: no leader (D9), no resources (read, not run) | fails the listing when it happens | the same |

Any other refusal fails the listing (D5), because the server gives one also when its store cannot be read.

**D9. Scope: the setups that known consumers run, and no debt for clusters.** Two rules were designed for setups that no
known consumer runs. One made no check consumer on a stream that limits its consumers. The other asked for no names over
a leaf node link. The owner ruled on 2026-12-29, relayed by the coordinator: "known setups only but only if we are not
creating debt for clusters". Both rules are cut, and their cases are known limits, below.

*Is there debt?* No. The check without the two rules ran on a three-node cluster, with the client on a node that does
not lead the stream (`inventory.md` § 6). A cluster can be supported later by adding to it:

| Setup | Today's listing | The check | To support it later |
| --- | --- | --- | --- |
| Cluster, bucket with one replica | 797 of 5,095 short | 0 short, no error | Nothing: the promise holds as on one server |
| Cluster, bucket with three replicas | 437 of 5,155 short | 0 short, no error | Names first, then step 1 on their server, below |
| Cluster, 66,000 keys listed from another node | complete | complete | Nothing: `max_payload` is not applied between nodes (`server/route.go:1980`) |

- *One replica.* The server puts the check's consumer where the stream is (`server/jetstream_cluster.go:12912-12955`),
  so step 1 is as exact as on one server: 0 of 21,466 starts lay below an entry already acknowledged.
- *Three replicas.* The consumer may sit on a server that is behind: 12 of 18,485 starts lay below an acknowledged
  entry, by up to 16 entries. A key could be left out that way, though none was, so the promise stays with one
  replica. The names come from the stream's leader (`server/jetstream_api.go`, stream info). A replicated bucket
  therefore needs **two additions to the check: always ask for the names, and first; then take step 1's sequence from
  the server that answered for them.** Skipping step 1 is not enough, because a resumed watch then has no sequence to
  read to: 20 of 20 dropped connections gave a wrong list, and 20 of 20 a right one when the sequence was used
  (`inventory.md` § 7). **What that probe shows** is that the sequence helps on that history, with nobody writing. Both
  sides took it from the names' server and one threw it away, so it does not show that the server matters, nor that
  elections are safe. Both replies already name their server (`cluster.leader`;
  `server/jetstream_cluster.go:14593-14606`). But the server places the consumer at random (`:12936`), so it has to be
  asked for again until it is there: 3 times on average, 28 at most in 9,671. **This adds to the check and replaces
  nothing:** steps 2 and 3, the method and its answer stay, and no permission is added. The fifth known limit stays, too.
  **Open before any promise for replicated buckets:** what happens in an election, such as whether a new leader can name
  keys before it has applied every acknowledged write, and a bound on asking again. In 1 of 4,043 listings of a bucket
  whose leader kept changing, nobody answered and the listing failed after 5 s. Today's never failed there, and left a
  key out in 81.
- *The cluster's own leader changes.* 1,924 listings failed with the check, and 1,929 without it: opening the watch
  needs that leader already.
- *The two rules that were cut* can be added later: the first is a condition before step 1, the second a second answer
  from the method in D2. Neither changes the promise, a signature or a stored state. The first would leave a resumed
  watch without a sequence to read to, as an exhausted consumer count does (D1).

Not run: several clusters joined by gateways, and a real network between the nodes.

## Risks / Trade-offs

- **Cost** (`inventory.md` § 4): a listing of 66,000 keys takes 77 ms when quiet, 13 ms of it the check, and 145 ms
  while keys are overwritten, 78 ms of it the check. #1017 removes it from every page but the first.
- **The time limit.** For each reply of 100,000 names the server lists them all again, so the cost grows faster than the
  store. With keys being written: 0.4 s at 150,000 keys, 3.3 to 3.7 s at 600,000, of the 5 s a `KVStore` listing has. A
  store that grew from 150,000 keys by 14,500 a second took up to 3.7 s. A larger store or a slower machine can get an
  error; a quiet store asks for no names.
- **Reading on has no proven end.** A key overwritten again and again could stay ahead of the watch. It never did so in
  the runs, and the listing's context ends it with an error (D5: a caller with no deadline has no such end).
- **A last entry that is purged.** When the last matching entry is purged without a deletion marker between step 1 and
  its delivery, and no matching key is written after it, the listing waits until its context ends and fails, as for a
  name in D5.
- **The watch waits while the names are fetched.** The server holds back at 32 MB unread (`consumer.go:608`), below
  nats.go's limit of 64 MB for a subscription, and headers are small.
- **One more consumer for a moment.** It lasts 1 to 13 ms, or 5 to 6 s for a user who may not delete consumers. Such a
  user also causes two refusals a listing in the client's log and counter instead of one.

**Known limits.** The README and the release notes state all five. In the first four a listing that works today can fail,
and no known consumer runs such a setup. In the fifth a list can be wrong without an error, and known setups can meet it:

- **A limit on consumers with no place to spare**, set for the stream, the account or as the server's default. The
  check's consumer can take the place that another listing's watch needs. Two listings at a time with room for two: 106
  of 2,000 refused on one server, 1,198 of 8,478 in a cluster, none with room for three. Leave one place more for each
  listing that runs at the same time, or for each made in 6 s by a user who may not delete consumers.
- **A leaf node between the client and the stream.** The names are one message, 7.9 MB for 66,000 keys, and a leaf node
  closes its link when a message is over its `max_payload`, 1 MB by default (`server/leafnode.go:3429`, `:3503`). A
  listing of 20,000 keys that were being written took the link down **for every client behind it**, and failed after
  5 s. Listings of 5,000 keys, and quiet ones, passed. With `max_payload: 8MB` on the leaf node the same listings were
  complete and the link stayed up.
- **A `max_pending` below the names reply.** The server drops the client, seen with 1 MB and 20,000 keys. The default is
  64 MB, `docs/boot.md` asks for 512 MB, and 100,000 entity IDs are under 30 MB.
- **A bucket with more than one replica** gets no promise, as today, and its listing can fail when the leader changes
  (D9). All of SemEngine's catalog has one (`graph/kvcatalog/kvcatalog.go:70`, `:159`). The example of a bucket with
  three in `natsclient/README.md:546` is not listed there.
- **A connection that drops while a bucket that keeps old versions is listed**, or another interruption after which
  nats.go resumes the watch. The list can leave out an existing key or name a deleted one, without an error (D1).
  The interruption has to occur during the listing (median 1 to 17 ms for 20 to 10,000 configuration keys). The risk
  remains with concurrent overwrites or when the check gets no sequence (no consumer slot or no entry before the
  check). Issue #1225 in `later` tracks the correction. Who lists such a bucket:
  - the configuration bucket, five versions: the configuration manager at boot (`config/manager.go:1328`, `:1629`), the
    rules' start through `KeyFamily.ParentNames`, and `KeyFamily.Names`. At boot, `syncFromKV` can miss a setting.
    If it tries to read a deleted key, the start fails. It skips keys with three or more parts.
  - the storage report, ten versions (`natsclient/storagereport/storage_report.go:708`): a row to delete waits for
    the next collection;
  - the message logger's debug view, for whichever bucket it is asked for;
  - semteams' `PERSONAS`, five versions: a persona is missing from the list (`inventory.md` § 1).

- **Merge order.** This one, then PR #1222 (#1017). Of what #1222 builds on, D4 does not move.

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old listing.

## Open Questions

None beyond the decisions in `proposal.md`.
