# Tasks: fix-831-save-rule-set-check

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Test first, seen to fail on today's code. In `processor/rule`, `TestSaveRuleRefusesARuleNoInputFeeds` on a
  pack whose only input is `jetstream`: after `Start`, `SaveRule` of an enabled rule with an `entity.pattern` fails
  naming the rule, and the bucket holds no key for it.
- [ ] 2.2 `SaveRule` checks the rule with the processor's set check; its doc comment, the `checkSet` doc comment (a
  cross-rule condition must also be added to `SaveRule`), `docs/examples.md` and `docs/configuration.md` say so.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
