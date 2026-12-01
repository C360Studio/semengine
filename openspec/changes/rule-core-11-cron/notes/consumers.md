# Consumer notes: rule-core-11-cron

What a consumer changes when it moves to this change's cron. The sister repositories are read-only here: these notes
are recorded for the consumer's own cutover, and nothing is filed in their repositories.

## semteams (`c8571b34`)

- `cmd/semteams/research_loop_budget_integration_test.go` builds or overrides cron rules with `@every 1s` at lines
  203, 270 and 382, to exercise overlap, cooldown and the kill switch. `Load` refuses `@every` (design D7). The
  equivalent is the six-field `* * * * * *`, which fires each second.
- The same test builds `NewCronScheduler` and reads `RULE_SCHEDULES` (lines 180-302). Neither exists after this change.
  The rule's firing record is in `RULE_STATE` at `<pack>.<rule>.schedule` (design D2).
- The shipped rule `configs/rules/research/10-scheduled-program-pulse.json` (`0 9 * * *`) still loads. It names no
  zone, so it fires at 09:00 UTC. If 09:00 in the host's zone was meant, it names the zone, for example
  `CRON_TZ=America/New_York 0 9 * * *`.
- A catch-up after a NATS server outage runs when it lands inside a later instant's grace window, and is counted
  missed otherwise (design D5, D6). Nothing promises that every catch-up is suppressed.

## semboids (`37dbdb08`), semsource (`58839c5`), semconnect (`dff12657`)

No checked-in cron rule and no cron fixture, by the round-3 judge's search of these snapshots (PR #826 comment
7309965550): nothing to change.
