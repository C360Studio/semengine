# Proposal: refuse-unknown-stream-values

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:cd842bbb07c9

Track: `design` (adds Requirements to `config-loading`, `component-registration` and `transport-client`). Closes #1088.
Milestone `v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

A stream's `retention` and `storage` are strings read in three places: a component's JetStream port, the
configuration's `streams` section, and `natsclient.StreamAutoCreateConfig`. The last two turn a value they do not know
into `limits` retention or `file` storage and say nothing. They also disagree on one name: the port and `natsclient` call
work-queue retention `work_queue`, the `streams` section calls it `workqueue`. A port's spelling pasted into `streams`
therefore gives a `limits` stream, which keeps acknowledged messages. With `discard: "new"` it fills until publishers are
refused. #1088 reproduced both halves against an embedded server.

## What changes

- Work-queue retention is spelled `workqueue` in all three places. `work_queue` is refused in all three.
- `Config.Validate`, and so the offline check, and `EnsureStreams` refuse any other nonempty `retention` or `storage` in
  `streams`. One error lists every offending stream with its field, value and accepted names; nothing is created.
- A consumer set up with `AutoCreate` refuses the same values as invalid input before it looks the stream up.
- An empty value keeps its default (`limits`, `file`). The port's refusal message now lists the accepted names.

## Which spelling, and who breaks

`workqueue` is NATS's own name: nats.go and nats-server write it in a stream's JSON (`design.md`, Context), as they do
every other `retention`, `storage`, `deliver_policy` and `ack_policy` name the port accepts. The engine's own
diagnostics print it too.

Consumers read on 2026-12-23, at the commits listed in `design.md`: semsource, semconnect, semteams, semboids, semmachina
and bbops, which #1088 had not checked. **No configuration or Go call read there breaks.** semsource declares its `GRAPH`
stream with `workqueue` and would break under the other spelling. bbops declares one stream, `storage: "file"` and no
`retention`. `work_queue` appears only in a comment in semteams' UI (`ui/src/lib/types/port.ts:70`), which goes stale.
Configurations kept outside these repositories could not be read.

Ports and enabled auto-creation now reject `work_queue`. Unknown values that previously fell back to defaults in
`streams` or enabled auto-creation now fail validation.

- **Ports and AutoCreate** — Replace `work_queue` with `workqueue`. An explicit stream declaration takes precedence over
  a port. AutoCreate leaves existing streams alone. A Go caller already passing `workqueue` previously created a
  `limits` stream and will now create a work-queue stream. Set `limits` explicitly to keep the old creation behavior.
- **A misspelled value in `streams`** — Inspect the live stream first. The old fallback applied at creation only.
  Declare the observed value to keep it. A different declared value fails boot with `ErrStreamNonEditableDrift`.
  For a deliberate change between `limits` and `interest`, see the diagnostic's manual edit option and consider
  message eviction. Changing storage or switching to or from `workqueue` requires draining and recreating the stream.
  Recreation deletes any remaining messages.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Keep `workqueue`** (recommended). The other option, `work_queue`, breaks semsource and differs from NATS.
- **Refuse `work_queue` outright; do not accept both for a time** (recommended). alpha.21 is the last release meant to
  break consumers, and the error names the word to write. The other option accepts both spellings and logs a warning.
- **`AutoCreate` refuses a bad value even when the stream exists** (recommended). Otherwise the mistake shows only on
  the day the stream is missing. The other option checks only when a stream is about to be created.

## Impact

Code: `config/stream_bounds.go`, `config/stream_drift.go`, `config/streams.go`, `component/port_codec.go`,
`component/port_jetstream.go`, `natsclient/stream.go`, and tests. Docs: `config/README.md`, ledger rows.
Not here: unknown keys (#1086), and an unparseable `duplicates`, which stays a logged warning.
