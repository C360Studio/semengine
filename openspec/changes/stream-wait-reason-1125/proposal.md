# Proposal: stream-wait-reason-1125

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:b811e96f01ff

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

- When the lookups run out, both errors name the stream and carry the last lookup's error, in the text and for
  `errors.Is`. They still match `errs.ErrStorageUnavailable` and are still classed transient.
- When the context given to `Start` ends the wait, the error matches the context's error, as today, and also carries the
  last lookup that failed for a reason of its own, if there was one. A lookup the context interrupted does not replace
  that reason.
- Both components use one internal wait, built on `pkg/retry.Do`, and their two copies of the loop go.
- The rule processor's troubleshooting table and objectstore's README say how to read the reason and that log line.

## What stays the same at start

- 30 lookups, 100 ms apart at first, the pause doubling up to 2 s, with no random part: 51.1 s of pauses in all.
- Each lookup gets `Start`'s own context. When that context has a deadline, a lookup nobody answers lasts until then, so
  if no earlier lookup failed, the error is the context's alone. SemEngine's own services set no deadline.
- When that context has already ended, `retry.Do` sends no lookup, where today's loop sends one. The error is the same.
- Nothing new is logged, and `internal/resource`'s watcher, which the bucket waits use, is unchanged.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The two components share one wait** (recommended). The other option repairs each loop in place, which writes the
  same rule for choosing the reason twice.
- **graph-ingest keeps its own wait** (recommended). It already reports the reason when its lookups run out, pauses
  differently and returns the stream's creation time. It still leaves the reason out when `Start`'s context ends the wait.

## Impact

A new file in `internal/resource`, `processor/rule/input.go`, `storage/objectstore/component.go`, their tests, two
documents, and the `pkg/resource`, `processor/rule` and `storage/objectstore` ledger rows. No package a consumer can
import gains a name. #1229 (natsclient) has no files yet; it could share only the ledger, in another row. The two
dependency updates, #1226 and #1227, change only `go.mod` and `go.sum`. The merge order is free.
