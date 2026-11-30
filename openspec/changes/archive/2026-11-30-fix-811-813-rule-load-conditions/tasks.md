# Tasks: fix-811-813-rule-load-conditions

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:` (done: codex
  gpt-6.2-astra, high, at `sha256:f6bbacc81f46`).

## 2. Change

- [x] 2.1 Tests first, each seen to fail on today's code. `TestLoadRefuses`: a condition on `$state.iteration` fails
  naming `conditions[0]`, enabled and disabled. With lifecycle actions off, a condition on `$entity.lifecycle.phase`
  of an entity rule fails naming `conditions[0]`, and a `when` on `$entity.lifecycle.terminal` fails naming
  `on_enter[0].when[0]`. With lifecycle actions on, both load, and a condition on `$entity.lifecycle.phse` fails.
- [x] 2.2 `Load` makes those refusals; the docs and the `rule-definitions` scenario say so.

## 3. Land

- [x] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
