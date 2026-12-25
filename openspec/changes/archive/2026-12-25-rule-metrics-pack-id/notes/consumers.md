# Who reads the three metrics

Read on 2026-12-25 from a GitHub archive of each repository's `main`. Every file was searched for
`action_capped_total`, `action_failures_total`, `rule_events_published` and `events_published_total`.

| Repository | Commit | What names one of the three |
| --- | --- | --- |
| semsource | `3bc333a8` | nothing |
| semconnect | `d0d06e00` | nothing |
| semteams | `6d329c7f` | `docs/migrations/semengine-port-ledger.md:243`, a document |
| semboids | `b152b66d` | `scripts/qualification/aggregate.py:134`, which builds the name from a suffix |
| semmachina | `4812ac1d` | nothing |
| bbops | `20498f96` | nothing |

The semboids line calls `delta` (`scripts/qualification/load.py:114`), which calls `total` (`:109`). `total` adds the
value of every series of a name and reads no label, so one more label does not change it.

semteams' dashboard `configs/grafana/dashboards/e2e-testing.json` reads two rule metrics, `semstreams_rule_evaluations_total`
and `semstreams_rule_triggers_total`, and none of the three.

Not searched: branches other than `main`, and dashboards or alerts kept outside these repositories.
