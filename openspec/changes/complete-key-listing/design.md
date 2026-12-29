# Design: complete-key-listing

Premises are at base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). `inventory.md` holds every
caller, the cause and the measurements. A first version is built at `d988c108`. Review round 1 refused its check, so D1,
D2 and D5 are new here, D7 is added, and D3, D4 and D6 stand. The second ruling kept that approach and refused the fixed
inactivity threshold; D8 and D9 answer it and what a search for further cases found.

## Context

- Every listing goes through `keysByFilter` (`natsclient/kv.go:655`): it opens a headers-only watch and returns what
  came before nats.go's end-of-snapshot marker. The marker can come early (`inventory.md` § 2).
- A key missed this way always lies past the last sequence delivered. The watch delivers in stream order, so when no
  matching entry lies past that sequence, nothing was missed.
- The configuration manager's boot check compares the last sequence before and after and refuses a start when they
  differ (`config/key_family.go:158-173`, PR #827). A listing cannot refuse: under steady writes, "nothing changed" held
  in 3 of 40,000 listings.
- natsclient already sends one JetStream request nats.go has no call for (`natsclient/kv_direct.go:86-100`).
- Two promises bind the check. No configuration may break in the beta series, a user's list of allowed subjects
  included. And an ID listing reads no stored value (`graph-transport-boundary`, "A prefix ID listing reads no stored
  value").

## Goals / Non-Goals

**Goals:** a listing names every key that exists from its start to its end, or fails; a page promise #1017 can keep.
**Non-Goals:** a snapshot at one instant; the cost of a continued page (#1017); watches that go on reading after the
marker (`inventory.md` § 1); reporting the early marker to nats.go, which waits for the owner's word.

## Decisions

**D1. After the marker, ask where the last matching entry is, then the names, and read on in the same watch.**

1. *Is anything newer?* Create a consumer with the listing's filter that starts at the last matching entry, take its
   start from the reply, and request its deletion at once. The server finds that start under the store's lock and
   delivers nothing (`server/consumer.go:6573-6588`, `filestore.go:3692-3747`). At or below the last sequence delivered,
   the listing is complete.
2. *Which names?* Otherwise ask for the names that match the filter (D3). A key that exists throughout is among them.
3. *Read on.* The watch is still open. Read it until each of those names has arrived, as a value or as a deletion. A
   key the watch left out was written after the last entry delivered, and the watch delivers in stream order, so its
   entry, or a newer one, is still to come.

Step 1 only saves work. The names decide without it when the watch delivered nothing, when the server refuses the
consumer because the consumer count is exhausted, and on a stream that has its own limit on consumers (D8). The watch
has to report deletions. It and the consumer are headers-only: no value is requested or sent to the listing.

Leave the temporary consumer's inactivity threshold unset so it inherits the stream limit or server default. Request
deletion immediately. If deletion is denied, server inactivity cleanup applies: 5 to 6 s by default (5.5 s measured), or
the stream's limit and up to 1 s.

This needs only what opening and watching a bucket already use: `STREAM.INFO` for the names and `CONSUMER.CREATE` with
the same filter. A user who may not delete consumers is served as today.

- *Recommended.* 0 short in every run, and never more than 5 entries read on with five writers on five keys.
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
  ends it.

**D2. The buckets natsclient hands out carry the check, and `keysByFilter` uses it when its reader has it.**
`CreateKeyValueBucket` and `GetKeyValueBucket` return nats.go's bucket with one method added, which answers steps 1 and
2; the reading on is `keysByFilter`'s, which has the watch. `OpenCatalogReader`'s reader passes the method on without
exposing a write. `KVStore`, `FilteredKeys` and the direct read's fallback then all have it. Opening a bucket asks once
more for the stream's info, which D8 and D9 use. The consumer is created in `natsclient/stream.go`, where the
repository's guard allows it.

- *Recommended.* No signature changes. A consumer's `FilteredKeys(ctx, reader, filter)` compiles and gets the fix. The
  exported types stay the same; the values behind them gain one method, named so that no consumer's own reader has it
  by chance.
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

**D8. The check's consumer asks for nothing that a limit can refuse where it accepts the watch, except a place.** It sets
six options. Everything else is left unset, so the server fills in what the stream and the server allow.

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
| Stream: consumer count | accepted | none is created; the names are asked for |
| Account or server default: consumer count | accepted | refused (10026), the names are asked for |
| Stream: unacknowledged messages | **refused**, as today | not reached |
| Account, server: unacknowledged messages | accepted | accepted |
| Server: batch size of a pull request | does not apply | accepted, inherits it; nothing is pulled |
| Server: strict requests | accepted | accepted |
| Cluster: no resources, no leader (read, not run) | fails the listing when it happens | the same |

Any other refusal fails the listing (D5), because the server gives one also when its store cannot be read.

A consumer also takes a place that another listing's *watch* may need, and then that listing is refused. With room for
two and two listings at a time, that was 106 of 2,000, and none today. So a stream whose own configuration limits its
consumers gets no check consumer: 0 of 2,000, at the price of the names on every listing. Only where D9 rules the names
out is it created there too.

- *Recommended.* The stream's info shows its limit, and asking for it needs no new permission.
- *Leave it to the refusal.* Simpler, but the listing that is refused is not the one that can fall back.
- *Never create one.* Every quiet listing of 66,000 keys would cost 71 ms more instead of 13 ms.

**What is left:** an account's or the server's default limit does not show there, and reading it needs a permission. With
no place to spare it can still refuse a listing that works today. The risks below give the numbers.

**D9. The names are asked for only where the reply can arrive.** It is one message, 7.9 MB for 66,000 keys. A client of
the stream's own server or cluster gets it whatever its size, but a leaf node closes its link when a message is larger
than its `max_payload`, 1 MB by default (`server/leafnode.go:3429`, `:3503`). Measured with 20,000 keys: the link went
down for every client behind it, and the listing failed. Today's listing works there, because a watch sends small
messages.

When the stream's info names another server and cluster than the connection's, and twice the size of the names delivered
is over the connection's `max_payload`, the names are not asked for. The listing reads on to the start that step 1 gave
and does step 1 again, until nothing is newer or its context ends.

- *Recommended.* The link stays up. Quiet listings, and those of 20,000 keys with 100 writes a second, are complete; at
  about 700 writes a second they end in an error after 5 s, where today a key may be missing.
- *Return an error at once.* Less code, but one write during the listing fails it.
- *Ask anyway.* Takes the link down.
- *Read on like this everywhere.* On the stream's own server a busy large store would end in an error, not in 145 ms.

No known consumer lists across a leaf node link. This is here because the harm reaches clients that list nothing.

## Risks / Trade-offs

- **Cost** (`inventory.md` § 4): a listing of 66,000 keys takes 77 ms when quiet, 13 ms of it the check, and 145 ms
  while keys are overwritten, 78 ms of it the check. #1017 removes it from every page but the first.
- **The time limit.** For each reply of 100,000 names the server lists them all again, so the cost grows faster than the
  store. With keys being written: 0.4 s at 150,000 keys, 3.3 to 3.5 s at 600,000, of the 5 s a `KVStore` listing has. A
  store that grew from 150,000 keys by 14,500 a second took up to 3.7 s. A larger store or a slower machine can get an
  error; a quiet store asks for no names, unless its stream limits its consumers.
- **Reading on has no proven end.** A key overwritten again and again could stay ahead of the watch. It never did so in
  the runs, and the listing's context ends it with an error (D5: a caller with no deadline has no such end).
- **The watch waits while the names are fetched.** The server holds back at 32 MB unread (`consumer.go:608`), below
  nats.go's limit of 64 MB for a subscription, and headers are small.
- **One more consumer for a moment.** It lasts 1 to 13 ms, or 5 to 6 s for a user who may not delete consumers. Under an
  account's or the server's default limit it can take the last place: with room for exactly two, 176 of 2,000 listings
  made two at a time were refused, and with room for three, none. Such a deployment needs one more place for each
  listing that runs at the same time, or for each made in 6 s where deletion is denied. A user without that permission
  also causes two refusals a listing in the client's log and counter instead of one.
- **A `max_pending` below the names reply** makes the server drop the client, seen with 1 MB and 20,000 keys. The
  default is 64 MB, and `docs/boot.md` asks for 512 MB; 100,000 entity IDs are under 30 MB. The client cannot read the
  setting.
- **Replicated buckets are a limit.** A copy that is behind may hold the watch, the consumer or the names, and a key it
  does not have yet is left out, as today. So the promise is for buckets with one copy, as the whole catalog has
  (`graph/kvcatalog/kvcatalog.go:70`, `:159`). Not tested.
- **Merge order.** This one, then PR #1222 (#1017). Of what #1222 builds on, D4 does not move.

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old listing.

## Open Questions

None beyond the decisions in `proposal.md`.
