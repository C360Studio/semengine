# Proposal: complete-key-listing

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:ef1356f7556d

Track: `design`: requirements are added to `transport-client` and `graph-transport-boundary`. Packages: `natsclient`,
`graph/kvcatalog`, and comments in `graph` and `processor/graph-ingest`. Closes #821. Design: `design.md`; callers and
measurements: `inventory.md`. No gate file changes.

## Why

A key listing can leave out a key that is there the whole time, if that key is overwritten while the listing runs. It
returns no error. Every reader that lists a bucket can then give a wrong answer: `graph.query.prefix` misses an entity,
and SemSource's staleness pass leaves a wrong marker on it.

Reproduced on current `main` with nats-server 2.15.4 and nats.go v1.56.0:

| Listing, while other writers overwrite its keys | Listings that left a key out |
| --- | --- |
| 5 keys, one writer / five writers | 9 to 10% / 22 to 23% |
| `graph.query.prefix` and `prefixIDs`, 5 entities, five writers | 23% |
| 66,000 keys, five writers, 3,900 writes a second | 20 of 20 |
| 5 keys in a bucket that keeps 5 versions, as the configuration bucket does, one writer | 7 to 19% |

nats.go ends the listing when the server says nothing is left to send. The server can say so a moment before the new
version of a key counts. The issue's explanation holds: all 3,622 missed keys lay past the last entry delivered.

## What changes

- After a listing, natsclient asks the server whether a key that matches the listing's filter was written since the last
  entry it received. If so, natsclient asks for the names of the matching keys and reads the ones it did not get.
- The promise becomes: a listing names every key that exists from its start to its end, or it returns an error. It is
  made for buckets with one replica, as all of SemEngine's catalog has; on others a replica that is behind can hide a key.
- Past 100,000 names the server answers in parts. If a key could have slipped between two parts, the listing fails.
- For pages: an entity that exists from the first page's request to the last page's reply is on exactly one page.

The check left nothing out in 40,000 listings of 5 keys being overwritten, in large stores, or with deletes.

## Who notices

- No build, configuration, stored record or wire format breaks. No function changes its signature. SemSource gets the
  fix without changing code, and so does semteams in every listing but one, which reads records written only once.
- A listing whose own keys are quiet costs one more small request, whatever is written elsewhere in the bucket: 0.2 ms
  for one key, 1 ms for 66,000. A listing whose keys are being written costs more, see the third decision.
- At boot, the listings the configuration manager and the rules make get the same check, and opening a bucket sends one
  more small request. The order of the start is the same. If the check fails, that start fails, as when the listing does.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A listing is checked against the server's own list of names** (recommended). Reading again from where the listing
  stopped is cheaper, but under five writers it still left keys out, 20 times in 10,000.
- **The check covers buckets opened through natsclient** (recommended), which is every bucket SemEngine lists. A
  program that opens a bucket with nats.go itself and passes it in keeps today's behaviour. semteams does this once, for
  records it never overwrites. The other option is a new function that every consumer would have to move to.
- **A page of a large store that is being written costs about twice as much until #1017** (recommended): 196 ms instead
  of 108 ms for 66,000 keys, the largest store we know. Near 600,000 keys it can pass the 5 s limit and return an error
  where today it returns a list that may have keys missing. #1017 is next in this release.
- **#1017 stays its own pull request, after this one** (recommended). It keeps one listing across pages, which needs
  rules for memory and for lost listings, in graph-ingest only. The page promise above is written so that it can.
