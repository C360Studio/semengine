# Design: refuse-unknown-stream-values

Issue #1088. Base `c9e50318`; every `file:line` is at that commit.

## Context

- **The port.** `normalizeJetStreamPort` accepts `file`, `memory` and `limits`, `interest`, `work_queue`
  (`component/port_codec.go:361-366`) and refuses the rest, without naming what it accepts (`:410`). The value reaches
  only `streamConfigFromFacts`, which checks it again and rewrites `work_queue` to `workqueue`
  (`config/stream_bounds.go:308-329`).
- **The `streams` section.** `declaredStorage` and `declaredRetention` (`config/stream_drift.go:91-114`) return the
  default and `false` for an empty value and an unknown one alike. `buildStreamConfig` drops the `false`
  (`config/streams.go:387-388`); `nonEditableDrift` reads it as "not declared", so an unknown value on an existing stream
  is not reported either.
- **Where a refusal belongs.** `planStreams` (`config/stream_bounds.go:364`) already refuses missing bounds for every
  resolved stream. `Config.ValidateDocument` reaches it through `ValidateStreamDeclarations` (`config/config.go:260`), and
  `EnsureStreams` runs it before any server call (`config/streams.go:329`). `buildStreamConfig` checks the bounds a second
  time, because it writes the configuration to NATS.
- **`natsclient`.** `ensureStreamForConsumer` (`natsclient/stream.go:935`) returns early when the stream exists and
  otherwise switches on the two strings with a `default` arm (`:973-988`). Both callers (`:512`, `:792`) run it after
  `buildConsumerConfig` and before creating the consumer. No production code in this repository sets `AutoCreate`.
- **NATS's names.** Read, not promised: nats.go v1.56.0 `jetstream/stream_config.go:647-649` and `:778-779`
  (`limits`, `interest`, `workqueue`, `memory`, `file`); nats-server v2.15.3 `server/store.go:551` (`workqueue`).
- **Printed today.** Both diagnostics already print `workqueue` (`config/stream_drift.go:265`,
  `natsclient/stream_divergence.go:189`).

### Consumers read

Default branches on 2026-12-23, searched for every `retention` and `storage` string value, both spellings,
`StreamConfig` literals and `AutoCreate`.

| Consumer | Commit | Stream values |
| --- | --- | --- |
| semsource | `a10ac269` | `Retention: "workqueue"` (`cmd/semsource/run.go:1028`), storage `file` or `memory` (`:1003-1005`) |
| semconnect | `d0d06e00` | still on SemStreams; one port with `file` and `limits` (`gateway/cs-api/component.go:269`) |
| semteams | `6d329c7f` | storage `file` or absent; no `retention`; `AutoCreate: false` in every consumer |
| semboids | `b152b66d` | storage `file`; no `retention` |
| semmachina | `4812ac1d` | `file`, `limits` (`internal/boot/streams.go`) |
| boxbotix/bbops | `e9dd4c78` | storage `file`; no `retention` (`configs/bbops.json`) |

Open pull requests: #1100 (`pkg/fusion`, `processor/graph-index`) shares no file with this change; either may merge first.

## Goals / Non-Goals

Goals: one spelling, and no `retention` or `storage` value replaced by a default. Non-goals: unknown keys (#1086), the
`duplicates` fallback, changing a live stream's retention, and new exported surface.

## Decisions

- **D1. `workqueue` in all three places.** The port list, `streamConfigFromFacts` (the rewrite goes) and the `natsclient`
  switch take it; `work_queue` becomes an unknown value like any other, with no special case.
- **D2. The two existing helpers are the check.** One unexported function in `config` returns a description of each
  field whose helper answers `false` for a nonempty value. `planStreams` collects these across all streams, in name
  order, and returns one error before the bounds check. `buildStreamConfig` refuses on the same function, as it does for
  bounds. Archival streams are checked too: their exemption covers bounds only. No new exported error: no caller
  needs to tell this refusal from another configuration error.
- **D3. Surrounding spaces stay accepted in `streams`.** The helpers trim today; refusing `" memory"` would break a value
  that works and gains nothing. A value of only spaces counts as empty, as today.
- **D4. `ensureStreamForConsumer` converts before the lookup.** Unknown names return `errs.WrapInvalid`, naming the
  field, value and accepted names, in the form `buildConsumerConfig` uses for the consumer policies. With `AutoCreate`
  unset the configuration is still not read.
- **D5. The port's message lists the accepted names.** `validateOptionalEnum` serves `storage`, `retention`,
  `deliver_policy` and `ack_policy`; all four gain the list, so the error for `work_queue` shows `workqueue`.

## How it is proved

| Behaviour | Test |
| --- | --- |
| `Validate` refuses each unknown value and `work_queue`, naming stream, field and value; accepted names and empty pass | `TestConfigValidate_RefusesUnknownStreamValues` (`config`) |
| several offenders are all listed, in the same order each time; an archival stream is not exempt | the same test |
| `EnsureStreams` refuses before any JetStream call | `TestEnsureStreams_UnknownStreamValueFailsBeforeAnyJetStreamCall` (`config`) |
| `createStream` refuses without the plan having run | `TestCreateStream_RefusesUnknownStreamValues` (`config`) |
| the offline check reports it as `config_invalid` | `TestUnknownStreamValueRefused` (`composition`) |
| a port refuses `work_queue`, listing `workqueue`; a port's `workqueue` gives a work-queue stream | a row in `TestResolvePortRejectsInvalidDeclarations`; `TestPortDerivedStreamPreservesCanonicalOutputPolicy` |
| both consumer setup paths refuse unknown values, with the stream absent and present; nothing is created | `TestIntegration_AutoCreateRefusesUnknownStreamValues` (`natsclient`) |
| every accepted name creates a stream with that retention and storage, read back from the server | the same test |

Each refusal is shown able to fail with `task mutate:check`, by a mutant that restores the default. Named examples
suffice: each field is one closed list, and every member, the old spelling and a name outside it are tested.

## Risks

A deployment whose configuration carries a misspelled value stops booting after the upgrade, with an error that names it.
Correcting the word is not enough when the stream already exists: the proposal gives both ways out, and
`config/README.md` will. Configurations outside the repositories read may be affected.
