# Evidence

An integration probe in package `config` on nats-server 2.15.3 (the test fixture's pinned image), compiled in with
`go test -tags integration -overlay`, run on 2026-12-26 at `main` `321d46e7` and again with the revised change overlaid.
The probe file is local to the machine that ran it. Entries carry only `max_age`, `max_bytes` and `discard` unless
subjects are shown.

| Case | `main` | With the change |
| --- | --- | --- |
| `NAMED` live on `work.>`, entry without subjects, `max_age` 24h to 48h | subjects set to `NAMED`; a publish on `work.x` fails | age applied, `work.>` kept; the publish is stored |
| The same entry at the next boot | logs `subjects: observed=NAMED declared=` and updates | no difference |
| Then an entry that lists `NAMED` | subjects `NAMED` | subjects set to `NAMED` |
| New `NAMED`, entry without subjects, second boot | logs that difference and updates | created with subject `NAMED`; no difference |
| Output port on `named.x` beside that entry | refused by `Validate` | accepted; the publish fails, no stream stores it |
| `LOGS` live on `LOGS`, entry without subjects | stays `LOGS`; a publish on `logs.INFO.x` fails | set to `logs.>`; the publish is stored |
| `LOGS` without subjects, `APPLOGS` on `logs.>` | boots; `LOGS` stores `LOGS` | `Validate` passes, `EnsureStreams` fails |
| The same with `"subjects": ["LOGS"]` | boots | boots |

The failure in the seventh row, after `APPLOGS` was created:

```text
create stream LOGS: create stream: nats: API error: code=400 err_code=10065 description=subjects overlap with an existing stream
```

The issue #1169 reproduction: `SRC` on `src.>`, `AGG` with `Sources: [SRC]` or as a mirror of `SRC`, both created before
boot, entries for both, `AGG`'s without subjects, and an input port on `AGG` for `src.>`. The outcome is the same for the
source and the mirror. On `main`, `Validate` and `EnsureStreams` refuse the port. With the change both pass, the new
bounds are applied, `AGG` keeps an empty subject list, a consumer on `src.>` receives the 3 messages published to `SRC`,
and the second boot reports no difference.

With the change overlaid, the unit tests of `composition` pass, and those of `config` pass except the row "no entry
subjects, another subject" of `TestConfigValidate_RefusesUncapturedOutputSubjects`, which states the old rule.

## Consumers

Searched on 2026-12-26 at the head of each default branch: every `streams` object in the JSON files and every
`StreamConfigs` literal in the Go files, all of which list subjects; no YAML file has a `streams` section. The five
stream names were searched as a quoted word or a YAML key in every file. The hits are recorded server state, logs and
one unrelated test string; none is a `streams` entry.

| Repository | Commit |
| --- | --- |
| semsource | `a6a68bbbd37ac8cf9292dfb13eaa3b3e1a8a3169` |
| semconnect | `d0d06e00bf05a545f30ceea798db1c2b1ee47d4f` |
| semteams | `6d329c7f9410deb2d4cc1576657a7839c1b16a2a` |
| semboids | `b152b66d159660f6c8e7eee6d0cf5f467dc7ed52` |
| semmachina | `4812ac1d88c025a280e4a361b385e2f1ed632341` |
| bbops | `c24bc2e34a7293faeb98e732468540733e53a250` |
