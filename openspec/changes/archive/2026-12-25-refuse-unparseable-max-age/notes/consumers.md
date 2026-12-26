# Notes: what was read and run for the proposal

## Consumers, default branches on 2026-12-25

Every JSON file was searched for `max_age` in a `streams` object and for `archival_streams`; every Go file for
`ArchivalStreams{` and a literal `MaxAge: "..."`.

| Consumer | Commit | `max_age` values in JSON | Archival streams |
| --- | --- | --- | --- |
| semsource | `157945db` | none; Go literals are `1h` | none |
| semconnect | `d0d06e00` | none | none |
| semteams | `6d329c7f` | `1h`, `24h` | one, in a test, with no `streams` entry in that literal |
| semboids | `b152b66d` | `24h` | none |
| semmachina | `4812ac1d` | none | three in Go (`internal/boot/streams.go:40-55`, `:74-84`); none sets `MaxAge` |
| boxbotix/bbops | `20498f96` | `24h` | none |

## What is left, run at `e9f769f3` merged into this branch

A temporary test in package `config`, compiled in with `go test -overlay`, ran `Validate` and `EnsureStreams` on one
stream with a byte limit and a discard policy. No refused configuration reached NATS. "Port" is an output port of the
stream that sets `retention_days: 2`.

| `max_age` | Archival | Ordinary | Either, with the port |
| --- | --- | --- | --- |
| `soon`, `106752d` | refused, names the value | refused, "missing max_age" | refused, `retention_days 2, but … has max_age "soon"` |
| one space | refused, names the value | refused, "missing max_age" | refused, `retention_days 2, but … has no max_age` |
| `0s`, `-5h` | accepted | refused, "missing max_age" | refused, port mismatch |
| left out | accepted | refused, "missing max_age" | refused, port mismatch |
| `7d` | accepted | accepted | refused, port mismatch |

Each "missing max_age" matches `ErrStreamBoundsUndeclared`; the port mismatch does not. So a bad age on an ordinary
stream with such a port does not match it today either.

Before #1129's last commit an archival stream with a bad age passed `Validate` and failed when it was created. That is
the failure #1135 reports, and it is fixed at `e9f769f3`.
