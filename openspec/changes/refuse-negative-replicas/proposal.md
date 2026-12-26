# Proposal: refuse-negative-replicas

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:d1cab60e6910

Track: `quick`. It adds no spec Requirement; the two Requirements of `config-loading` that cover unknown stream values
also cover `replicas`. Closes #1143. Milestone `v0.1.0-alpha.23`. No gate file changes.

## Why

`replicas` in a `streams` entry says how many NATS servers keep a copy of the stream. A negative number passes
`Validate`, and the stream is created with one copy. Nothing is logged, so an operator who mistypes the number gets
fewer copies than intended and is not told.

When a port of the same stream sets `replicas: 3`, the port is refused with `config.streams["WORK"] has no replicas`,
although the entry has one. A port's own negative `replicas` is already refused.

The owner decided on #1143 on 2026-12-26 to refuse a negative `replicas` in this milestone.

## What changes

- The error that lists unknown `storage`, `retention` and `max_age` values also lists every negative `replicas`,
  archival stream or not, in `Config.Validate`, the offline check and `EnsureStreams`, before any NATS call:

  ```text
  invalid stream values:
    - stream "WORK" (declared by config.streams["WORK"]): replicas -2, must not be negative
  ```

- The first line of that error becomes `invalid stream values:`. Today it is `unknown stream storage, retention or
  max_age:`.
- An omitted `replicas` and `0` still mean one copy.

## Who breaks

A configuration with a negative `replicas` no longer loads. Remove the field, or write `1`, to keep the one copy the
stream has today.

None is known. The Go, JSON, YAML and Markdown files of the default branches of semsource, semconnect, semteams,
semboids, semmachina and bbops were searched on 2026-12-26 (`notes/consumers.md`). No `replicas` value is negative.

## Not included

- A declared `replicas` that differs from a stream that already exists is still not reported. The owner's decision does
  not cover this second point of #1143; it is now #1161.
- An upper limit on `replicas`, #1141 and #1144.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`replicas: 0` stays accepted and means one copy** (recommended). A port's `replicas: 0` means "not set" as well, and
  the decoded configuration cannot tell a written `0` from an omitted field. The other option is to refuse a written `0`
  too, which needs a check on the raw document.

## Impact

Code: `config/stream_drift.go`, `config/stream_bounds.go`. Tests: `config`, `composition`. Docs: `config/README.md`,
`config/doc.go`, the `config` row of `docs/admission-ledger.yaml`. No exported name changes.

Merge order: #1160 (#1141) first; it edits `config/stream_bounds.go`, the same docs and another spec. #1144 follows.
