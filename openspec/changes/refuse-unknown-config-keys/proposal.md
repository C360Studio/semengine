# Proposal: refuse-unknown-config-keys

Approved-by:

Track: `design` (adds Requirements). Closes #1086. Milestone `v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

The configuration loader ignores a key it does not know at the top level and inside `platform` and `nats`. A file with
`"stream"` in place of `"streams"` loads without its streams, and nothing says so. The owner decided on 2026-12-23
(#1086) that the loader refuses such a key and names it, with a declared place, shaped here, for a product's own data.

## What changes

- `LoadFile` and `LoadFromBytes` refuse a key SemEngine does not declare at the top level or inside `platform`, `nats`
  or `nats.jetstream`. One error names every such key and lists the names declared there, so a misspelling gets corrected.
- A new optional top-level key, `product`, holds any JSON value the product wants there. SemEngine carries it to the
  program as `Config.Product` and never reads it. `"product": null` means the same as leaving the key out.
- A `nats` value stored in the configuration bucket is checked by the same rule.

```json
{ "platform": { "org": "acme", "id": "p1" }, "product": { "tier": "edge" } }
```

## Who breaks

| Consumer | Undeclared keys | What it must change |
| --- | --- | --- |
| semteams | `tier`, line 10 of `configs/flow-bootstrap.json` and of `configs/e2e-flow-bootstrap.json` | delete the line, or write `"product": {"tier": "agentic"}`, in both files; the files its UI tasks derive from them follow |
| semconnect | `tier`, line 11 of `deploy/semstreams.json` and of `conformance/compose.semstreams.config.json` | nothing now: it still runs SemStreams. When it moves, the same edit, and `platform.instance_id` (line 8, already refused) goes |
| semboids | none | nothing |
| bbops | none in its own file | nothing in the repository; it also loads a file the operator names, and a stray key there stops the station at start, so its release notes should say so |
| semsource, semmachina | not applicable: each has its own file format and builds the engine's `Config` in Go | nothing |

Read on 2026-12-23 at the commits in `design.md`; files kept elsewhere could not be. No code found reads `tier`.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Where a product puts its own top-level data: under one key named `product`** (recommended). A product with an extra
  top-level key moves it under that key, and its program can read it from the loaded configuration. Other options: let
  each program tell the loader which extra keys to accept, so files stay as they are but the offline check can disagree
  with boot; or give no place at all, which is smaller, since nothing found reads semteams' key, but changes your ruling.
- **An unknown connection setting already stored in the bucket stops the next boot, named** (recommended). It triggers
  only when someone other than the engine wrote it. The error says how to repair it: correct the stored value, or raise
  the file's version. The value never changes the connection, already open when the bucket is read, only what the
  program's configuration reports. The other option ignores it, as today, with a warning.
- **The same stored setting written while the process runs is logged as an error and not applied** (recommended). Today
  its known parts are applied and the rest dropped. The other option leaves that and refuses only at the next boot.
- **Keys other tools add by habit, such as a schema link or a comment key, are refused too** (recommended). A consumer
  uses one: semteams keeps seven operator notes under `_comment` inside `model_registry` entries, in the two files above.
  This change does not reach them; #1108, next in this milestone, would refuse them, so this decision covers both.
  Accepting the name later breaks nobody; refusing it later would. The other option accepts `_comment` everywhere.

## Impact

Code: `config/config.go`, `config/manager.go` and tests. Docs: `config/README.md`, `config/doc.go`, the `config` row of
`docs/admission-ledger.yaml`. Not here: unknown keys inside `streams`, `archival_streams`, `security`, `components` and
`model_registry`. They are outside the ruling and stay ignored, as the documents will say, until #1108 merges.
