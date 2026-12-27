# Evidence

Integration probes in package `config` on nats-server 2.15.3 (the test fixture's pinned image), compiled in with `go
test -tags integration -overlay`, run on 2026-12-26 at `main` `321d46e7`. The probe files are local to the machine
that ran them. The candidate check of `design.md` D2 was written in the probe; no product code was changed.

## The candidate check against the server

| Comparison | Size | Differences |
| --- | --- | --- |
| Well formed or not, against `server.IsValidSubject` | 584 subjects: one to three parts out of `a`, `b`, `*`, `>`, `a*`, `b>`, an empty part and a space | 0 |
| Overlap or not, against `server.SubjectsCollide` | 34,596 pairs: every pair of the 186 valid subjects | 0 |
| One subject in a new stream | the 584 subjects | 37: `>`, and 36 that start with `*.` |
| Two subjects in a new stream | 660 lists, none with `>` alone or a first part `*.` | 0 |
| The same two subjects in two new streams | the same 660 | 0 |

In all 37 the server refuses and the check of one list accepts: they overlap the server's reserved subjects. None is
the other way round. In a configuration they overlap one of the engine's streams, which the check across streams
refuses.

## Boot on `main`

`Validate` passes on every row. "Refuses" is the error from `EnsureStreams`. Entries have `max_age`, `max_bytes` and
`discard`.

| Configuration | `EnsureStreams` |
| --- | --- |
| `[w.a, w.a]` | refuses: `subject "w.a" overlaps with "w.a"` |
| `[w.a.>, w.>]` | refuses: `subject "w.a.>" overlaps with "w.>"` |
| `""`, `a..b`, `a.>.b`, `a b` | refuses: `invalid subject` |
| `a*` · `*` | boots |
| `[x.a*, x.>]` | refuses: `subject "x.a*" overlaps with "x.>"` |
| `>` | refuses: `capturing all subjects requires no-ack to be true` |
| `*.b` · `*.b.>` · `$JS.API.X` | refuses: `subjects that overlap with jetstream api require no-ack to be true` |
| `$SYS.X` | refuses: `subjects that overlap with system api require no-ack to be true` |
| `$SYS.ACCOUNT.>` · `$JS.EVENT.ADVISORY.STREAM.>` | boots |
| `$JS.EVENT.ADVISORY.>` | refuses: `subjects overlap with an existing stream` |
| `V` on `w.>` and `W` on `w.a` | refuses: the same |
| `APPLOGS` on `logs.>`, no `LOGS` entry | refuses: the same |
| `APPLOGS` on `logs.>`, `LOGS` on `LOGS` | boots |
| new `NAMED` without subjects, `W` on `NAMED` | refuses: the same |
| `NAMED` live on `work.>` and not in the configuration, `W` on `NAMED` | boots |
| `W` live with `no_ack` on `$JS.API.X`, entry the same | boots |
| `W` live with `no_ack` on `>`, entry the same | refuses: `subjects overlap with an existing stream` |
| `W` live on `w.a`, `w.b`, entry `[w.a, w.a]` | boots |
| `A` on `x.>` and `B` on `y.>` live, entries swapped | refuses: `subjects overlap with an existing stream` (#1183) |

## Consumers

Read on 2026-12-26 at the head of each default branch: every `streams` object in the JSON files, compared by script
under D1 with the engine's streams added, and the Go code that builds a configuration, read by hand.

| Repository | Commit | `streams` objects in JSON | Refused |
| --- | --- | --- | --- |
| semsource | `688d0bced3eb7ccb8dabda7938cc515ce826fe4c` | 0; one entry in Go, `GRAPH` with one subject | 0 |
| semconnect | `d0d06e00bf05a545f30ceea798db1c2b1ee47d4f` | 0 | 0 |
| semteams | `6d329c7f9410deb2d4cc1576657a7839c1b16a2a` | 23, with 69 entries | 0 |
| semboids | `b152b66d159660f6c8e7eee6d0cf5f467dc7ed52` | 1 | 0 |
| semmachina | `4812ac1d88c025a280e4a361b385e2f1ed632341` | 0; five entries in Go, no overlap | 0 |
| bbops | `c24bc2e34a7293faeb98e732468540733e53a250` | 1 | 0 |
