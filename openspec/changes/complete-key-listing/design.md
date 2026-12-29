# Design: complete-key-listing

Premises are at base `f82f950e`, nats.go v1.56.0, nats-server v2.15.4 (`go.mod:17-18`). `inventory.md` holds every
caller, the cause and the measurements.

## Context

- Every listing goes through `keysByFilter` (`natsclient/kv.go:655`): it opens a headers-only watch and returns what
  came before nats.go's end-of-snapshot marker. The marker can come early (`inventory.md` § 2).
- A key missed this way always lies past the last sequence delivered. The watch delivers in stream order, so when no
  matching entry lies past that sequence, nothing was missed.
- The configuration manager's boot check compares the last sequence before and after and refuses a start when they
  differ (`config/key_family.go:158-173`, PR #827). A listing cannot refuse: under steady writes, "nothing changed" held
  in 3 of 40,000 listings.
- natsclient already sends one JetStream request nats.go has no call for (`natsclient/kv_direct.go:86-100`).

## Goals / Non-Goals

**Goals:** a listing names every key that exists from its start to its end, or fails; a page promise #1017 can keep.
**Non-Goals:** a snapshot at one instant; the cost of a continued page (#1017); watches that go on reading after the
marker (`inventory.md` § 1); reporting the early marker to nats.go, which waits for the owner's word.

## Decisions

**D1. After the marker, check the listing against the server's names.** Read the last sequence under the listing's
filter (nats.go's `GetLastMsgForSubject`, which the configuration manager uses the same way, `config/manager.go:569`).
At or below the last one delivered, the listing is complete. Otherwise ask for the names that match the filter, and read
each name the watch did not deliver: a key that is there is added, a deleted one is not. Each reply with names is one
read of the store, so a key that exists throughout is among them; D3 covers names that need several replies. The watch
also has to report deleted keys: they count as delivered and are not read again.

The server also answers "no message" when it cannot read its store (`server/filestore.go:9931-9941`). So that answer
completes a listing only when the watch delivered nothing; after a delivery, the names are asked for.

- *Recommended: the names check.* 0 short in every run. Cost: `inventory.md` § 3.
- *Watch again from the next sequence until nothing comes.* No new request, but it proves nothing while writes go on:
  20 of 10,000 still short after three rounds.
- *List again, or fail, when something changed.* Under steady writes it never ends or always fails.
- *Names only, no watch.* The names include deleted keys, and nothing in the reply tells them apart.
- *The batched direct read of `KeysByPrefixDirect`.* One atomic answer, but the server refuses it past 1,024 entries.
- *Compare with the bucket's last sequence.* One write outside the filter makes every later listing ask for the names.
- *Read on by message from the last one delivered until none is left.* It has to outrun the writers: under five it hit
  the 5 s limit in every store.

**D2. The buckets natsclient hands out carry the check, and `keysByFilter` uses it when its reader has it.**
`CreateKeyValueBucket` and `GetKeyValueBucket` return nats.go's bucket with the check added; `OpenCatalogReader`'s
reader passes it on without exposing a write. `KVStore`, `FilteredKeys` and the direct read's fallback then all have it.
Opening a bucket asks for its stream once more, on the subject that opening already uses.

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
order and sends one run of that order (`server/jetstream_api.go:2212-2245`). A key that exists throughout and sorts after
one reply's end is therefore in the next reply, or after its end, when that reply starts at or before the earlier end.
The last reply ends the list.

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
would bring back the silent answer. Keys that the names added are read several at a time, and one that cannot be read
fails the listing; one that is gone is left out.

**D6. #1017 is its own pull request, next.**

- *Recommended.* This change is in natsclient and keeps no state. #1017 keeps listings in graph-ingest's memory and
  needs rules for their number, size, age and loss. Reviewing them together hides both.
- *One pull request.* Saves the interim cost of D1 on pages, and holds a wrong-answer fix for a cost fix.

## Risks / Trade-offs

- **Cost while writing** (`inventory.md` § 3): a page over 66,000 keys goes from 108 to 196 ms with overwrites, about
  21 s for SemSource's pass of 236 pages. #1017 removes it from every page but the first.
- **The time limit.** For each reply of 100,000 names the server lists them all again, so the cost grows faster than the
  store. With keys being written: up to 0.8 s at 150,000 to 225,000 keys, up to 2.7 s at 300,000, and 3.2 to 5.2 s at
  600,000, of the 5 s a `KVStore` listing has. Today's listing of 600,000 takes 0.6 to 1.1 s. So near that size a store
  being written can answer with an error; a quiet one does not ask for names. A slower machine reaches this earlier.
- **Large replies.** The check's direct read returns the newest matching value with it, 0.6 ms for 900 KB here; a slow
  link pays more. The names of 66,000 keys are one 7.9 MB message, about as large as the watch they check.
- **Replicated buckets are a limit.** The last sequence under a filter is a direct read, which any copy of the bucket
  can answer (`server/stream.go:5384-5398`). A copy that is behind can say that nothing is newer, and the key is left
  out, as today. So the promise is for buckets with one copy, as the whole catalog has (`graph/kvcatalog/kvcatalog.go:70`,
  `:159`). `STREAM.MSG.GET` asks the leader, but a limited NATS user may not have that subject. Not tested.
- **Merge order.** PR #1218 (#1098) also changes `natsclient/client.go` (another function), `natsclient/README.md` and
  the ledger row, and merges first. This branch then takes `main` in before task 2.1.

## Migration Plan

None: no stored state, configuration or API changes. Reverting the commit restores the old listing.

## Open Questions

None beyond the decisions in `proposal.md`.
