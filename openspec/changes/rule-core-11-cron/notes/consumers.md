# Consumer notes: rule-core-11-cron

What a consumer changes when it moves to this change's cron. The sister repositories are read-only here: these notes
are recorded for the consumer's own cutover, and nothing is filed in their repositories.

## semteams (`c8571b34`)

- `cmd/semteams/research_loop_budget_integration_test.go` builds `NewCronScheduler` and reads `RULE_SCHEDULES`
  (lines 180-302). Neither exists after this change. The cron timer is in the rule processor, and the rule's firing
  record is in `RULE_STATE` at `<pack>.<rule>.schedule` (design D2). The old bucket is left behind.
- The same file's `@every 1s` fixtures (lines 203, 270 and 382) need no change: `@every` stays supported (design D7).
- The shipped rule `configs/rules/research/10-scheduled-program-pulse.json` (`0 9 * * *`) needs no change. It names
  no zone, so it runs in the processor's local zone, as before. Enabling it live waits for PR 12.

## semboids (`37dbdb08`), semsource (`58839c5`), semconnect (`dff12657`)

No checked-in cron rule and no cron fixture, by the round-3 judge's search of these snapshots (PR #826 comment
7309965550): nothing to change.
