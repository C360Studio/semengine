# Evidence

An integration probe in package `config` on nats-server 2.15.3 (the test fixture's pinned image), compiled in with
`go test -tags integration -overlay`, run on 2026-12-26 at `main` `321d46e7` and again with the proposed change overlaid.
The probe file is local to the machine that ran it. Entries carry only `max_age`, `max_bytes` and `discard` unless
subjects are shown.

| Case | `main` | With the change |
| --- | --- | --- |
| Second boot, `NAMED` without subjects | logs `subjects: observed=NAMED declared=` and updates | no difference |
| `NAMED` live on `work.>`, entry without subjects | set to `NAMED` | set to `NAMED` |
| `AGG` with `Sources: [SRC]` or a mirror of `SRC`, entry without subjects | subjects stay empty | subjects stay empty |
| `LOGS` live on `logs.>`, entry without subjects | set to `LOGS` | stays `logs.>` |
| `LOGS` without subjects, `APPLOGS` on `logs.>` | boots; `LOGS` stores `LOGS` | `Validate` passes, `EnsureStreams` fails |
| The same with `"subjects": ["LOGS"]` | boots | boots |

The failure in the fifth row, after `APPLOGS` was created:

```text
create stream LOGS: create stream: nats: API error: code=400 err_code=10065 description=subjects overlap with an existing stream
```

The existing unit tests of `config` and `composition` pass with the change overlaid.

## Consumers

Searched on 2026-12-26 at the head of each default branch: every `streams` object in the JSON files, and the five stream
names as a quoted word or a YAML key in every file. The hits are recorded server state, logs and one unrelated test
string; none is a `streams` entry.

| Repository | Commit |
| --- | --- |
| semsource | `a6a68bbbd37ac8cf9292dfb13eaa3b3e1a8a3169` |
| semconnect | `d0d06e00bf05a545f30ceea798db1c2b1ee47d4f` |
| semteams | `6d329c7f9410deb2d4cc1576657a7839c1b16a2a` |
| semboids | `b152b66d159660f6c8e7eee6d0cf5f467dc7ed52` |
| semmachina | `4812ac1d88c025a280e4a361b385e2f1ed632341` |
| bbops | `c24bc2e34a7293faeb98e732468540733e53a250` |
