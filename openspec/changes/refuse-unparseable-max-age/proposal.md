# Proposal: refuse-unparseable-max-age

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:85b3d0e64d01

Track: `quick`. It adds no spec Requirement; two Requirements of `config-loading` that cover unknown `storage` and
`retention` values also cover `max_age`. Closes #1135. Milestone `v0.1.0-alpha.22`. No gate file changes.

Written against pull request #1129 (#1118) at `8397ef14`, which changes the same code. No product code is written
until that has merged and `main` is merged here.

## Why

A stream listed in `archival_streams` keeps everything, so its `streams` entry needs no `max_age`. When the entry has one
that is not a duration, such as `soon`, `Validate` and the offline check accept the configuration and boot then fails.
Streams are created one at a time in name order, so the streams before it already exist by then. That breaks the promise
in `config/README.md` that everything is checked before anything is created.

Pull request #1129 adds a case: it refuses a day count above `106751d`, which wrapped to another duration before. An
archival stream with `106752d` boots today; after #1129 it would pass the offline check and fail at boot.

## What changes

- `Config.Validate`, the offline check and `EnsureStreams` refuse a `streams` entry whose nonempty `max_age` is not a
  duration, archival or not. The error that already lists unknown `storage` and `retention` values lists it too, with
  the stream, the value and what is accepted. Nothing is created.
- An archival stream may still leave `max_age` out or set a duration, zero and negative ones included. Those boot today
  and no age is applied.
- `config/README.md` and `config/doc.go` say so.

## Who breaks

Nobody whose configuration boots after #1129: every value refused here already fails, at boot or in `Validate`.
A program that validates such a configuration and never creates its streams would see the new refusal.

The JSON and Go files of semsource, semconnect, semteams, semboids, semmachina and bbops were searched on 2026-12-25
(commits in `notes/consumers.md`). None sets `max_age` on an archival stream, and every `max_age` found in a `streams`
section of a JSON file is `1h` or `24h`. Configurations kept elsewhere could not be read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **The value is refused on every stream, not only archival ones** (recommended, and what #1135 asks). An ordinary stream
  with `max_age: "soon"` is refused today as `missing max_age`, although the field is there; it would now be told that
  `soon` is not a duration. The cost: that one case no longer matches `ErrStreamBoundsUndeclared`, an exported error. A
  field that is left out, zero or negative still does. Of the six consumers only semmachina names that error, in two
  tests of missing bounds, which do not change. The other option checks archival streams only and keeps the
  misleading message.

## Impact

Code: `unknownStreamValues` in `config/stream_drift.go`, the error's first line in `planStreams`, tests in `config` and
`composition`. Docs: `config/README.md`, `config/doc.go`, the `config` row of `docs/admission-ledger.yaml`. No new
exported name.
