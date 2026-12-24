# Proposal: bucket-wait-reason

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:a2aaec0daf53

Track: `design` (adds Requirements to `transport-client`, changes one in `entity-state-follower`). Closes #1092.
**Breaking** in behaviour, not in any signature. No gate file changes.

## Why

A component often needs a NATS bucket that another component creates, so it waits for it at startup. When the wait
fails, the error says only that the bucket is "not available". A disconnected client, a server that never answers and a
cancelled start all read as a missing bucket. The reason of each failed lookup is thrown away.

`natsclient.WaitForBucket` also takes a `timeout` that is not one. It is turned into a number of lookups, and each may
take 5 s. Measured: a call given 1.5 s, on a server that denies the lookup, returned after 21 s.

## What changes

- **The error says why.** `WaitForBucket` and the wait inside `follower.Open`, which seven components use, report the
  last lookup's error. `WaitForBucket` also reports that the caller's context ended, as `follower.Open` already does.
  The log line carries the same reason.
- **`WaitForBucket`'s `timeout` becomes the time the wait may take.** A timeout of zero or less is refused.
- **Each lookup's context ends after 5 s,** in both waits, so an unanswered one is tried again and does not use up the
  wait. One exception stays, as for every client call: a lookup behind a write the server is not reading waits for that
  write, past the 5 s and the timeout (ADR-112).

## What a permission error looks like

The issue expects the wait to show NATS's "permissions violation". It cannot: the server does not answer a lookup it
denies, so the lookup's error is "context deadline exceeded". The refusal itself is already logged by the client, as
`NATS error`. After this change the wait's error says that lookups went unanswered, not that the bucket is missing,
and the README sends the reader to that log line.

## Who breaks

Only semboids calls `WaitForBucket`: twice in production, seven times in tests. All pass 10 s or more, compile unchanged,
and get a wait that ends on time. A caller that relied on running past its timeout, or that passes zero, breaks; none
was found in the consumers read. The error's text changes, and no consumer matches it.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A caller waiting for a bucket keeps giving a timeout, and the wait now ends when it runs out** (recommended). The
  signature stays and no consumer edits code. The other option drops the timeout and leaves the limit to the caller's
  context. In semboids that breaks both production calls (`internal/boidgraph/probe.go:80`,
  `internal/sim/lifecycle.go:137`), two interfaces, one test fake and seven test calls. Both production calls run under
  a context that lasts as long as the program, so each would have to add its own limit or wait forever.
- **A caller that gives a timeout of zero or less is refused at once** (recommended). Today it gets two lookups. The
  other option makes one lookup and gives up.
- **A component waiting for the entity store at start keeps its count of 30 lookups** (recommended). The wait is about
  15 s when the server answers, and up to about 165 s when it does not, longer behind a held write. The spec promises
  15 s, which is not true today; this change corrects the sentence. The other option ends that wait at 15 s, so a
  component on a slow server fails its start sooner than now.

## Impact

`internal/resource`, `natsclient/client.go`, `graph/follower/follower.go`, their tests, `natsclient/README.md`, and the
`pkg/resource`, `natsclient` and `graph/follower` ledger rows.
