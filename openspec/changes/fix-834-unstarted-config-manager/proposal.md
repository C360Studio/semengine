# Proposal: fix-834-unstarted-config-manager

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:beb5dc0a95ea

Track: `quick`. No spec Requirement is added and one capability changes: one existing Requirement of
`service-lifecycle` is modified. Closes #834.

## Why

`NewComponentManager` checks `deps.Platform` against the configuration `deps.Manager` holds. Before the configuration
manager's `Start`, that configuration still carries the declared stem (`dep`), not the identity `Start` mints
(`dep-xxxxxx`). A program that composes before `Start`, never calls it, or calls it after `StartAll` passes the check,
and graph-ingest writes every entity under `org.dep.*`. The first correctly ordered boot mints `dep-xxxxxx`, and from
then on everything already written is foreign: writes to it are refused as `authority_foreign` and the data is
stranded. Nothing fails and nothing is logged. semteams and semboids are about to write their own `main`.

## What changes

- `config.Manager` gains one exported method, `Started() bool`: true once a `Start` has succeeded (the moment the
  configuration bucket is published), and still true after `Stop`.
- `NewComponentManager` refuses a `deps.Platform` with either field set when `deps.Manager` has not started, before
  any component factory runs, classified invalid and naming the missing step (`config.Manager.Start`).
- `docs/boot.md`'s table "What each skipped step looks like" gains the row; the `NewComponentManager` and `service`
  package doc comments say so.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Refuse only a set platform** (recommended) over refusing every unstarted manager, which the issue suggests. Only a
  set `deps.Platform` can strand data: graph-ingest, its one reader, already refuses an empty one at construction. The
  broad refusal would break about 100 `service` unit tests that compose over an unstarted manager with no platform and
  no broker; making them pass would need NATS in each, or a test-only way to mark a manager started, which the
  no-back-door rule forbids.
- **A `Started() bool` accessor** (recommended) on `config.Manager`, the smallest surface that answers the question,
  over an error-returning accessor or a `Platform()` reader that refuses before `Start`. This is new exported
  framework surface; its one caller is `NewComponentManager`.

## Impact

`config/manager.go`, `service/component_manager.go`, `service/doc.go`, `docs/boot.md` and their tests; the
`service-lifecycle` spec. One exported method added; no signature changes. Components are not touched.
