# Evidence

An integration probe in package `config` on nats-server 2.15.3 (the test fixture's pinned image), compiled in with
`go test -tags integration -overlay`, run on 2026-12-26 at `main` `321d46e7` and again with the condition of task 1.2
overlaid. Each case runs `Config.Validate` and then `EnsureStreams`. The probe file is local to the machine that ran it.
"Live 1h" is a stream created beforehand with a window of one hour and a `max_age` of 24h.

| Case | `main` | With the change |
| --- | --- | --- |
| New stream, `0s` | window 2m | window 2m |
| The same entry, second run | logs a difference and updates; 2m | no difference; 2m |
| New stream, `0s`, `max_age` 1m, second run | logs a difference and updates; 1m | no difference; 1m |
| Live 1h, `0s`, `0`, `0d` or `-0s` | logs a difference; cut to 2m | no difference; 1h |
| Live 1h, field left out | no difference; 1h | no difference; 1h |
| Live 1h, `0s`, `max_age` 24h to 48h | age applied; cut to 2m | age applied; 1h |
| Then `max_age` 30m | age applied; 2m | age applied; shortened to 30m with a warning |
| Live 1h, `2m` | set to 2m | set to 2m |
| Live 1h, `-5h` (#1137) | `EnsureStreams` fails, the server refuses it | the same |

`Validate` passes in every case. The line `main` logs for a live window of one hour under `0s`:

```text
level=INFO msg="Reconciling stream configuration drift to the declaration" stream=LONG0 source="config.streams[\"LONG0\"]" drift="[duplicates: observed=1h0m0s declared=0s]" narrowed=[]
```

With the change overlaid, the unit tests of `config` and `composition` pass, and so do the integration tests of `config`
whose names contain `Drift`, `Duplicates` or `EnsureStreams`.

## Consumers

Searched on 2026-12-26 at the head of each default branch, in every text file: a `duplicates` key in JSON or YAML, and a
`Duplicates` field set in Go. semmachina's `streams` entries set it to `2m` and to the window of its agent stream, which
equals that stream's `max_age`. The other hits are recorded logs, and Go code that calls NATS without a `streams` entry.
No entry has a zero window.

| Repository | Commit |
| --- | --- |
| semsource | `688d0bced3eb7ccb8dabda7938cc515ce826fe4c` |
| semconnect | `d0d06e00bf05a545f30ceea798db1c2b1ee47d4f` |
| semteams | `6d329c7f9410deb2d4cc1576657a7839c1b16a2a` |
| semboids | `b152b66d159660f6c8e7eee6d0cf5f467dc7ed52` |
| semmachina | `4812ac1d88c025a280e4a361b385e2f1ed632341` |
| bbops | `c24bc2e34a7293faeb98e732468540733e53a250` |
