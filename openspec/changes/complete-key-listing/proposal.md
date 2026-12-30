# Proposal: complete-key-listing

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:36c8822f4295

Track: `design`: adds requirements to `transport-client` and `graph-transport-boundary`. Packages: `natsclient`,
`graph/kvcatalog`, comments elsewhere. Closes #821. `design.md`; callers and measurements: `inventory.md`. No gate file.

## Why

A key listing can leave out a key that is there the whole time, without an error, if that key is overwritten while the
listing runs. `graph.query.prefix` then misses an entity, and SemSource's staleness pass leaves a wrong marker on it.

Reproduced on current `main` with nats-server 2.15.4 and nats.go v1.56.0:

| Listing, while other writers overwrite its keys | Listings that left a key out |
| --- | --- |
| 5 keys, one writer / five writers | 9 to 10% / 22 to 23% |
| `graph.query.prefix` and `prefixIDs`, 5 entities, five writers | 23% |
| 66,000 keys, five writers, 3,900 writes a second | 20 of 20 |
| 5 keys in a bucket that keeps 5 versions, as the configuration bucket does, one writer | 7 to 19% |

nats.go ends the listing when the server says nothing is left to send, which can be a moment before the new version of a
key counts. The issue's explanation holds: all 3,622 missed keys lay past the last entry delivered.

## What changes

- At the end of a listing, natsclient asks the server whether a key that matches its filter was written since the last
  entry it received. If so, it asks for the names of the matching keys and reads on until each has arrived and that last
  write is passed. The newest entry it received of a key decides.
- The promise becomes: a listing names every key that exists from its start to its end, or it returns an error. It
  covers buckets with one replica that mirror no other, as all of SemEngine's catalog is. On a bucket that keeps old
  versions, a list can be wrong without an error if the watch resumes after a dropped connection or other interruption.
- The check needs no permission that opening and listing a bucket do not already use. No value is requested or sent.
- Past 100,000 names the server answers in parts. A listing fails if a key could have slipped between two.
- For pages: an entity that exists from the first page's request to the last page's reply is on exactly one page.

The check left nothing out in 80,000 listings of 5 keys, in large stores, or with deletes. It replaces the first
version, which needed a new permission and was sent a whole value (review round 1).

## Who notices

- No build, stored record or wire format breaks, and no signature changes. SemSource gets the fix without changing code,
  and so does semteams in every listing it makes through natsclient but one, whose records are written only once.
- **Four setups can make a listing fail that works today.** No known consumer runs one: a limit on consumers with no
  place to spare, a leaf node between the client and a large store, a `max_pending` far below the default, and a
  replicated bucket whose leader changes. The leaf node case also takes the link down for everyone behind it.
- **A resumed watch can still give a wrong list** on a bucket that keeps old versions. Reading on corrected the list
  in tests with no writes and a sequence to reach. This risk affects the configuration bucket, listed at boot and by
  `KeyFamily.Names`, the storage report, and semteams' personas. The README and the release notes state all five limits
  (design, Known limits).
- A listing whose own keys are quiet costs 1 to 2 ms more for 100 keys and about 13 ms more for 66,000 or 150,000,
  whatever is written elsewhere. One whose keys are being written costs more, see the decision on pages below.
- At boot, the configuration manager's and the rules' listings are checked too. A failed check fails that start.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A listing is checked against the server's own list of names** (recommended). Listing again from where it stopped is
  cheaper, but under five writers it still left keys out, 20 times in 10,000.
- **Only the setups known consumers run are covered** (the owner's ruling, 2026-12-29: "known setups only but only if we
  are not creating debt for clusters"). A three-node cluster was tried: nothing was left out. Supporting replicated
  buckets later adds two steps to the check and replaces nothing; elections are still open (design D9).
- **A dropped connection is a known limit for buckets that keep old versions** (the owner's ruling, 2026-12-29: "#821:
  narrow the promise"). The option chosen: "keep all the code, including the reconnect fix; state a known limit: if the
  connection drops while listing a bucket that keeps old versions, the list may be wrong". The owner confirmed it for
  every bucket named under "Who notices" and the message logger's debug view. Follow-up: #1225, in `later`.
- **The check covers buckets opened through natsclient** (recommended), which is every bucket SemEngine lists. One
  opened with nats.go itself keeps today's behaviour; semteams lists one such bucket through natsclient, whose records
  it never overwrites. The other option is a new function that every consumer would have to move to.
- **A page of a large store that is being written costs about twice as much until #1017** (recommended): 145 ms instead
  of 67 ms for 66,000 keys, the largest store we know. At 600,000 keys it took up to 3.7 s of the 5 s limit, so a larger
  store or a slower machine can get an error where today it gets a list that may have keys missing.
- **#1017 stays its own pull request, after this one** (recommended). It keeps one listing across pages, which needs
  rules for memory and for lost listings, in graph-ingest only. The page promise above is written so that it can.
