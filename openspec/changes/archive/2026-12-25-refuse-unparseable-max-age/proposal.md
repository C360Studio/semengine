# Proposal: refuse-unparseable-max-age

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:1146c02ef306

Track: `quick`. It adds no spec Requirement; two Requirements of `config-loading` that cover unknown `storage` and
`retention` values also cover `max_age`. Closes #1135. Milestone `v0.1.0-alpha.22`. No gate file changes.

Revised on `main` at `e9f769f3`. The first version was judged at `sha256:85b3d0e64d01`; pull request #1129 (#1118) then
fixed the failure at boot that it described, so this version proposes only what is left.

## Why

A `streams` entry whose `max_age` is not a duration, such as `soon` or `106752d`, is already refused before anything is
created, on every stream. On an archival stream the error says what is wrong. On an ordinary one it does not:

- It says `missing max_age`, although the field is there. The operator is not shown the value to correct.
- When a port of that stream sets `retention_days`, the error blames the port, on an archival stream too, and advises
  removing the port's field. After doing so the operator meets the next error, about the entry.

The archival check is also a separate step with its own error, beside the one that lists unknown `storage` and
`retention` values.

## What changes

- The error that lists unknown `storage` and `retention` values also lists every nonempty `max_age` that is not a
  duration, archival or not, with the stream, the value and what is accepted. It comes before the errors about a port that
  does not match the declaration and about missing bounds, in `Config.Validate`, the offline check and `EnsureStreams`.
  A port value that is itself invalid, such as `retention_days: 106752`, and an `archival_streams` entry without an owner
  or a reason are still refused earlier, with their own errors.
- The separate archival step and its error are removed. Its advice to leave the field out stays in `config/README.md`.
- What is accepted does not change. An archival stream may still leave `max_age` out or set any duration, zero and
  negative included.

## Who breaks

No configuration changes from accepted to refused, or back. The error text changes, and one error identity (below).

The JSON and Go files of semsource, semconnect, semteams, semboids, semmachina and bbops were searched on 2026-12-25
(commits in `notes/consumers.md`). Every `max_age` found in a `streams` section of a JSON file is `1h` or `24h`. Only
semmachina names the exported error, in two tests of missing bounds, which do not change.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **An ordinary stream's bad `max_age` is reported as an unknown value, not as a missing bound** (recommended, and what
  #1135 asks). One check and one error then cover all streams, and the port message no longer hides the value. The cost:
  this case no longer matches `ErrStreamBoundsUndeclared`, an exported error. A field that is left out, zero or negative
  still does, unless a port mismatch is reported first, as today. Two other options:
  - Keep the exported error and only name the value in its text. Nothing exported changes, but the archival step stays
    and the port message still comes first.
  - Change nothing more and close #1135 as fixed by #1129. The misleading message stays.

## Impact

Code: `unknownStreamValues` in `config/stream_drift.go` and `planStreams` in `config/stream_bounds.go`; tests in
`config` and `composition`. Docs: `config/README.md`, `config/doc.go`, the `config` row of `docs/admission-ledger.yaml`.
No new exported name. Merge order: #1132 (#859) first; it edits another part of the same ledger file.
