# Design: complete-key-listing

Premises are at base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). `inventory.md` holds every
caller, the cause and the measurements. A first version is built at `d988c108`. Review round 1 refused its check, so D1,
D2 and D5 are new here, D7 is added, and D3, D4 and D6 stand.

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
   start from the reply, and delete it. The server finds that start under the store's lock and reads no message
   (`server/consumer.go:6573-6588`, `filestore.go:3692-3747`). At or below the last sequence delivered, the listing is
   complete.
2. *Which names?* Otherwise ask for the names that match the filter (D3). A key that exists throughout is among them.
3. *Read on.* The watch is still open. Read it until each of those names has arrived, as a value or as a deletion. A
   key the watch left out was written after the last entry delivered, and the watch delivers in stream order, so its
   entry, or a newer one, is still to come.

When the watch delivered nothing, step 1 is skipped and the names decide. When the server refuses the consumer because
the stream or the account allows no more, the names are asked for as well: step 1 only saves work. The watch has to
report deletions, and it stays headers-only, so no value is sent.

This needs only what opening and watching a bucket already use: `STREAM.INFO` for the names and `CONSUMER.CREATE` with
the same filter. A user who may not delete consumers is served as today; the server drops the extra one after 1 to 2 s.

- *Recommended.* 0 short in every run, and never more than 4 entries read on with five writers on five keys.
- *Read the last matching entry and each missing key directly*, as first built. About 10 ms cheaper on a quiet broad
  listing. But it needs `DIRECT.GET`, which a limited user may lack, it is sent the whole value, and the server gives
  "no message" for a store it cannot read as well.
- *A new watch from the next sequence that says nothing is there.* The server lowers that count at once and raises it
  later, as in #821 itself, so it can say so wrongly (`consumer.go:7211-7217`, `:7277-7290`, read; not seen in 16,000).
- *Compare with the bucket's last sequence.* One write outside the filter makes every later listing ask for the names.
- *Watch again from the next sequence until nothing comes.* 20 of 10,000 still short after three rounds.
- *List again, or fail, when something changed.* Under steady writes it never ends or always fails.
- *Names only, no watch.* The names include deleted keys, and nothing in the reply tells them apart.
- *Read on until nothing is left.* It has to outrun the writers: under five it hit the 5 s limit. A fixed set of names
  ends it.

**D2. The buckets natsclient hands out carry the check, and `keysByFilter` uses it when its reader has it.**
`CreateKeyValueBucket` and `GetKeyValueBucket` return nats.go's bucket with one method added, which answers steps 1 and
2; the reading on is `keysByFilter`'s, which has the watch. `OpenCatalogReader`'s reader passes the method on without
exposing a write. `KVStore`, `FilteredKeys` and the direct read's fallback then all have it. Opening a bucket sends
nothing more. The consumer is created in `natsclient/stream.go`, where the repository's guard allows it.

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

**D5. A check that fails is a listing that fails**, under the listing's own time limit. Returning the unchecked keys
would bring back the silent answer. The caller's context is read again after the check, so a listing cancelled during it
returns no keys and the context's error. A name that never arrives, such as one whose entry was purged from the stream
without a deletion marker, holds the listing until its time limit and fails it. The check runs before the watch is
stopped, because stopping can use up the time of a user who may not delete consumers.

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

## Risks / Trade-offs

- **Cost** (`inventory.md` § 4): a listing of 66,000 keys takes 77 ms when quiet, 13 ms of it the check, and 145 ms
  while keys are overwritten, 78 ms of it the check. #1017 removes it from every page but the first.
- **The time limit.** For each reply of 100,000 names the server lists them all again, so the cost grows faster than the
  store. With keys being written: 0.4 s at 150,000 keys, 3.3 to 3.4 s at 600,000, of the 5 s a `KVStore` listing has. A
  store that grew from 150,000 keys by 14,500 a second took up to 3.7 s. A larger store or a slower machine can get an
  error; a quiet store does not ask for names.
- **Reading on has no proven end.** A key overwritten again and again could stay ahead of the watch. It never did so in
  the runs, and the time limit ends it with an error.
- **The watch waits while the names are fetched.** The server holds back at 32 MB unread (`consumer.go:608`), below
  nats.go's limit of 64 MB for a subscription, and headers are small.
- **One more consumer for a moment.** It counts against a limit on consumers, which D1 allows for. A user who may not
  delete consumers causes two refusals a listing in the client's log and counter instead of one.
- **The names of 66,000 keys are one 7.9 MB message**, about as large as the watch they check.
- **Replicated buckets are a limit.** A copy that is behind may hold the watch, the consumer or the names, and a key it
  does not have yet is left out, as today. So the promise is for buckets with one copy, as the whole catalog has
  (`graph/kvcatalog/kvcatalog.go:70`, `:159`). Not tested.
- **Merge order.** This one, then PR #1222 (#1017). Of what #1222 builds on, D4 does not move.

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old listing.

## Open Questions

None beyond the decisions in `proposal.md`.
