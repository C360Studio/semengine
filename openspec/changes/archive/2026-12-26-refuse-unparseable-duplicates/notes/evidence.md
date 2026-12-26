# Notes: what was read and run for the proposal

## Today, run at `c2e72891`

Temporary tests in package `config`, compiled in with `go test -overlay`. The entry has `max_age: 24h`; an archival
stream applies no age. The second and third columns came out the same for ordinary and archival streams except where
noted.

| `duplicates` in the entry | `Validate` | Window in the stream configuration built (0 leaves it to the server) |
| --- | --- | --- |
| omitted, `0s` | accepted | 0 |
| `soon`, `30`, `106752d`, one space | accepted | 0 |
| `30m` | accepted | 30 minutes |
| `7d`, `400h` | accepted | 24 hours; archival: as written |
| `-5h` | accepted | -5 hours |

On the test fixture's NATS server, through `createStream`:

| Stream before | `duplicates` | Result |
| --- | --- | --- |
| none | `soon` | created, window 2 minutes |
| window 30 minutes | `soon` | updated, window 2 minutes |
| window 30 minutes | one space | unchanged, window 30 minutes |
| none | `-5h` | refused by the server: `duplicates window can not be negative` (err_code 10052) |

The code comment on the fallback cites ADR-055 § 5 "T1". That section, read at the pin `8b99efe9`, decides that a stream
can declare the window; it says nothing about a value that cannot be read, so no ADR decision changes.

## Consumers, default branches on 2026-12-26

Every `.go`, `.json`, `.yaml`, `.yml` and `.md` file was searched for a `duplicates` key and for an assignment to a
`Duplicates` field.

| Consumer | Commit | `duplicates` of a `streams` entry |
| --- | --- | --- |
| semsource | `ade27262` | none |
| semconnect | `d0d06e00` | none |
| semteams | `6d329c7f` | none; three tests set the window as a Go duration on the NATS client |
| semboids | `b152b66d` | none |
| semmachina | `4812ac1d` | `2m` (`internal/boot/streams.go:54`) and 7 days printed by Go as `168h0m0s` (`:62`); its test harness passes an empty string or `2m0s` |
| boxbotix/bbops | `c24bc2e3` | none |
