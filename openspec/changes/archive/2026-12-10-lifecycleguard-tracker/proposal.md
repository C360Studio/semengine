# Proposal: lifecycleguard-tracker

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:6e5993e06f0d

Track: `quick`. No spec Requirement is added or changed and no Go code changes: the change records the check #196
asks for against the tree at `4b4b499d` and closes the tracker. Closes #196.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Close #196: no site is left to finish.** Each lifecycle owner the issue lists now keeps its Start/Stop state in
  `component.Lifecycle` (a component) or `internal/lifecycleguard` (a service), and passes the shared lifecycle
  suite. The one exception, the rule package's cron scheduler, no longer exists: cron rules run on the rule
  processor's own lifecycle, so there is nothing left to adopt ([inventory.md](inventory.md)). Every production
  `Start`/`Stop` in the tree hands admission (one Start, Stop the only stop) to the guard or the shell; the state
  flags a sweep finds beside them are resource or reported state, classified in the inventory. Recommended: close
  the tracker with this pull request. Other option: keep it open, which tracks nothing that exists in the tree.
- **The two owners the issue excludes stay excluded.** `metric.Server` and `natsclient.Client` track different
  state (admitted HTTP requests; a connection with its own close path) and each passes the lifecycle suite
  (`TestServerLifecycleSuite`, `TestClientLifecycleSuite`). Recommended: no change. Other option: move them onto
  the guard, which is new work no ruling asks for.
- **The message logger's second mutex is not a second state machine.** `service.MessageLogger` admits Start and
  Stop through its guard; its `lifecycleMu` guards the resources a Stop releases (subscriptions, the subscribe
  retry, KV watch streams), and its `watchesClosed` flag refuses a watch stream an HTTP request opens once a Stop
  has begun, even a Stop before any Start, for which the guard runs no cleanup. Recommended: no change. Other
  option: file an issue to fold the flag into the guard, which would need a new guard surface.
- **The in-flight `internal/maxdelivery` port (#940) is not this tracker's.** The issue's adopter list does not
  include `internal/maxdelivery`. The pin's observer returns a stop closure with its own stopping/stopped state.
  PR #940 owns the port's lifecycle design, and the `AGENTS.md` lifecycle rule binds that design in its own review.
  Recommended: close #196 without waiting for #940. Other option: hold #196 open until #940 merges.

## Why

The owner's decision on #196 (2026-12-10) makes this unit check the remaining sites against the finished tree and
either finish them or close the tracker. None is left, so an open tracker would only mislead the next reader of the
milestone.

## What changes

- `openspec/changes/lifecycleguard-tracker/inventory.md`: each listed owner, where the tree has it, its lifecycle
  field and the suite test that proves it, and every other production lifecycle owner the sweep found.

## Impact

Documents only. ADR-108 and ADR-113 name #196 only as the history of the guard tidy and are left as written. Open
pull requests #939 (composition/cli: design only, no `Start`/`Stop`), #940 (#36), #941 (#68), #942 (#141) and #943
(#195) do not change the result: none adds a lifecycle owner today.
