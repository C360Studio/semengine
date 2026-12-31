# Proposal: stream-wait-reason-1125

Approved-by:
Judged-by:

Track: `quick`. It adds or changes no spec Requirement: no spec states what these two waits report. Closes #1125.
Milestone `v0.1.0-beta.3`. No build, configuration or stored data breaks. No gate file changes.

## Why

The rule processor and objectstore wait at start for the stream each `jetstream` input reads. When the wait fails, the
error says `stream X not available after 30 lookups` (objectstore: `30 retries`) and nothing else. An operator who
restarts during a NATS outage reads the same text as one who forgot to create the stream.

The lookups do say more. Measured on nats.go v1.56.0 against an embedded nats-server v2.15.4:

| What is wrong | One lookup takes | Its error |
| --- | --- | --- |
| the stream does not exist | 1 ms | `stream not found` |
| the server is gone, the client is reconnecting | 5 s | `context deadline exceeded` |
| the client's connection is closed | 0 s | `nats: connection closed` |
| JetStream is off on the server | 0 s | `nats: no responders available for request` |
| the user may not look up streams | 5 s | `context deadline exceeded` |

A denied lookup gets no answer, so it reads as unanswered; the client already logs the refusal, as `NATS error`.

## What changes

- Both errors carry the last lookup's error, in the text and for `errors.Is`. They still match
  `errs.ErrStorageUnavailable` and are still classed transient.
- When the context given to `Start` ends the wait, the error matches the context's error, as today, and also carries
  what the last completed lookup said.
- Both components use one wait, built on `internal/resource`, which `WaitForBucket` and the entity-store wait already
  use and which already keeps the reason (#1092). Their two copies of the loop go.
- The rule processor's troubleshooting table and objectstore's README say how to read the reason and that log line.

## What else changes at start

The wait still makes 30 lookups with the same growing pauses, about 51 s when each is answered. Two things differ:

- When `Start`'s context has a deadline, a lookup nobody answers now ends after 5 s and is tried again. Today it uses up
  the rest of the wait. Without a deadline each lookup already ends after 5 s. SemEngine's own services set none.
- The wait logs one line at Info level when it ends, found or not, as the bucket waits do.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The two components share one wait** (recommended). The other option repairs each loop in place, which writes the
  same rule for choosing the reason twice more.
- **graph-ingest keeps its own wait** (recommended). It already reports the reason when its lookups run out. Moving it
  would change its pauses and the error text `docs/boot.md` quotes. It still leaves the reason out when `Start`'s
  context ends the wait.

## Impact

`internal/resource`, `processor/rule/input.go`, `storage/objectstore/component.go`, their tests, two documents and the
`pkg/resource`, `processor/rule` and `storage/objectstore` ledger rows. No package a consumer can import gains a name.
Open pull requests: #1229 (natsclient) has no files yet and is not expected to share one except possibly the ledger, in
another row; #1226 and #1227 change only `go.mod` and `go.sum`. The merge order is free.
