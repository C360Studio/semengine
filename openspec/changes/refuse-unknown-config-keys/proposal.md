# Proposal: refuse-unknown-config-keys

Approved-by:

Track: `design` (adds Requirements to `config-loading` and `config-manager`). Closes #1086. Milestone
`v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

The configuration loader ignores a key it does not know at the top level and inside `platform` and `nats`. A file with
`"stream"` in place of `"streams"` loads without its streams, and nothing says so. The owner decided on 2026-12-23 (last
comment on #1086) that the loader refuses such a key and names it, with a declared place for a product's own top-level
data. The shape of that place was left to this design.

## What changes

- `LoadFile` and `LoadFromBytes` refuse a key SemEngine does not declare at the top level or inside `platform`, `nats`
  or `nats.jetstream`. One error names every such key.
- A new optional top-level key, `product`, holds any JSON value the product wants there. SemEngine carries it to the
  program as `Config.Product` and never reads it.
- A `nats` value stored in the configuration bucket is checked by the same rule.

```json
{ "platform": { "org": "acme", "id": "p1" }, "product": { "tier": "edge" } }
```

## Who breaks

Default branches read on 2026-12-23 as GitHub snapshots; `design.md` gives commits and method.

| Consumer | Undeclared keys | What it must change |
| --- | --- | --- |
| semteams | `tier`, line 10 of `configs/flow-bootstrap.json` and of `configs/e2e-flow-bootstrap.json` | delete the line, or write `"product": {"tier": "agentic"}`, in both files; the files its UI tasks derive from them follow |
| semconnect | `tier`, line 11 of `deploy/semstreams.json` and of `conformance/compose.semstreams.config.json` | nothing now: it still runs SemStreams. When it moves, the same edit, and `platform.instance_id` (line 8, already refused) goes |
| semboids, bbops | none | nothing |
| semsource, semmachina | not applicable: each has its own file format and builds the engine's `Config` in Go | nothing |

No code found in semteams or semconnect reads `tier`. Files kept outside these repositories could not be read.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Where a product puts its own top-level data: under one key named `product`** (recommended). A product with an extra
  top-level key moves it under that key, and its program can read it from the loaded configuration. Other options: let
  each program tell the loader which extra keys to accept, so files stay as they are but the offline check can disagree
  with boot; or give no place at all, which is smaller, since nothing found reads semteams' key, but changes your ruling.
- **An unknown connection setting already stored in the bucket stops the next boot, named** (recommended). It triggers
  only when someone other than the engine wrote it, because the engine never writes a key it does not know. The operator
  corrects the stored value or raises the file's version. The other option ignores it, as today, with a warning.
- **The same stored setting written while the process runs is logged as an error and not applied** (recommended). Today
  its known parts are applied and the rest dropped. The other option leaves that and refuses only at the next boot.
- **Keys other tools add by habit, such as a schema link or a comment key, are refused too** (recommended). None was
  found in a consumer's file. The other option lets a few such names through by a list.

## Impact

Code: `config/config.go`, `config/manager.go` and tests. Docs: `config/README.md`, `config/doc.go`, the `config` row of
`docs/admission-ledger.yaml`. Not here: unknown keys inside `streams`, `security`, `components` and `model_registry`
entries, which are also ignored today and are outside the ruling (#1108).
