# Tasks: fix-834-unstarted-config-manager

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [ ] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 2. Change

- [ ] 2.1 Test first, seen to fail on today's code. In `service`, a configuration manager that was never started and a
  `deps.Platform` naming its declared pair: `NewComponentManager` fails, classified invalid, naming
  `config.Manager.Start`, and no component factory has run. The same composition with both fields empty is built.
- [ ] 2.2 `config.Manager.Started` reports a successful `Start`, proven in `config`: false before `Start` and after a
  refused one, true after one that succeeded and after its `Stop`. `NewComponentManager` refuses a set platform over
  an unstarted manager.
- [ ] 2.3 `docs/boot.md` gains the row for this mistake; the `NewComponentManager` and `service` package doc comments
  say so.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
