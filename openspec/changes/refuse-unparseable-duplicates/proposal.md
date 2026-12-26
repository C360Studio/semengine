# Proposal: refuse-unparseable-duplicates

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:cbe42e794eb3

Track: `quick`. It adds no spec Requirement; the two Requirements of `config-loading` that cover unknown stream values
also cover `duplicates`. Closes #1144. Milestone `v0.1.0-alpha.23`. No gate file changes.

## Why

`duplicates` in a `streams` entry is how long the NATS server remembers a message ID, so that a repeated publish is
dropped. A value that is not a duration, such as `soon` or `106752d`, passes `Validate`. At boot one warning is logged
and the server's 2 minutes are used. A repeat that arrives later is stored twice.
A stream that already exists is changed too: one with a window of 30 minutes is cut to 2 minutes by the mistyped value
(`notes/evidence.md`). The same mistake in `max_age`, in the same entry, is refused.

The owner decided on #1144 on 2026-12-26 to refuse such a value in this milestone.

## What changes

- The error that lists unknown stream values also lists every nonempty `duplicates` that is not a duration, archival
  stream or not, in `Config.Validate`, the offline check and `EnsureStreams`, before any NATS call:

  ```text
  invalid stream values:
    - stream "WORK" (declared by config.streams["WORK"]): duplicates "soon", want a duration such as "2m" or "1h", at most "106751d"
  ```

- The fallback to the server's window, and its warning, are removed.
- An omitted `duplicates` still means the server's window on a new stream and no change on an existing one. A window
  longer than `max_age` is still shortened to `max_age` with a warning.

## Who breaks

A configuration with such a value no longer loads. Write the window that was meant. Removing the field keeps what the
stream has today.

None is known. The Go, JSON, YAML and Markdown files of the default branches of semsource, semconnect, semteams,
semboids, semmachina and bbops were searched on 2026-12-26. Only semmachina sets `duplicates` in a `streams` entry, to
valid durations (`notes/evidence.md`).

## Not included

A negative window such as `-5h` (#1137). It is a duration, so this change leaves it as it is: `Validate` accepts it and
boot fails when the server refuses it, after earlier streams may have changed. #1137 is in `backlog` and the owner has
not decided it. No configuration that boots has one, so it can be refused later without breaking anyone.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A value of only spaces is refused too** (recommended), as it is for `max_age`. Today it gets the warning and the
  server's window on a new stream, and changes nothing on an existing one. The other option is to read it as omitted.

## Impact

Code: `config/stream_drift.go`, `config/streams.go`. Tests: `config`, `composition`. Docs: `config/README.md`,
`config/doc.go`, the `config` row of `docs/admission-ledger.yaml`. No exported name changes.

Merge order: #1160 (#1141), then #1162 (#1143), then this. The spec delta and the error's first line above are written
on #1162's proposed text, which is not on `main` yet; if that text changes, this proposal is revised.
