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

## The gap, run at #1129's head `8397ef14`

A temporary test in package `config` ran `Validate`, `planStreams` and `buildStreamConfig` on one stream with a byte
limit and a discard policy:

| `max_age` | Archival: `Validate` | Archival: `buildStreamConfig` | Ordinary: `Validate` |
| --- | --- | --- | --- |
| `soon`, `106752d`, one space | accepted | refused, "is not a duration" | refused, "missing max_age" |
| `0s`, `-5h` | accepted | accepted | refused, "missing max_age" |
| left out | accepted | accepted | refused, "missing max_age" |
| `7d` | accepted | accepted | accepted |
