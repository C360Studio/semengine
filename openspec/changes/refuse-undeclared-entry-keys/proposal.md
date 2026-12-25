# Proposal: refuse-undeclared-entry-keys

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:c24ab481c91a

Track: `design` (adds Requirements). Closes #1108. Milestone `v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

PR #1106 (#1086) refuses an unknown key at the top level and inside `platform` and `nats`. Inside the other sections
one is still dropped in silence. The worst case is `security`: with `"enable": true` or `"serve"` in place of `"server"`,
the file loads, validates and runs with TLS off.

## What changes

- `LoadFile` and `LoadFromBytes` also refuse an undeclared key inside a `streams`, `archival_streams` or `components`
  entry, and anywhere in `security` or `model_registry`. The error is #1086's: every such key, and the names declared
  beside it.
- A `components.<name>` or `model_registry` value stored in the configuration bucket gets the same check, as `nats` does.
- Not checked: a component's own `config` and an endpoint's `options`, whose keys belong to the component and the provider,
  and `product`. A `services` entry already refuses an unknown key.

## Who breaks

| Consumer | Undeclared keys | What it must change |
| --- | --- | --- |
| semteams | seven `_comment` notes in `model_registry`: `configs/flow-bootstrap.json` lines 47, 61, 76, 93, 111; `configs/e2e-flow-bootstrap.json` lines 47, 59 | move the notes under `product`, for example `"product": {"model_notes": {"claude-haiku": "…"}}`, or delete them; and change `test/contract/endpoint_pricing_test.go` (lines 119, 155, 180), which requires a dated `_comment` in every endpoint, to read them there. Its engine today ignores `product`, so it can do this before it upgrades |
| bbops | none in its own file | nothing in the repository. It loads a file its operator names and hands `security` to its components, so a misspelt TLS key there now stops the station at start: its release notes should say so |
| semboids | none | nothing |
| semconnect | none in these sections | nothing; it still runs SemStreams |
| semsource, semmachina | none | nothing. Each decodes `model_registry` from its own file format, so a misspelt key there is still ignored until its own loader checks it |

Read on 2026-12-24 at the commits in `design.md`. No consumer file has a `security` or `archival_streams` section; an
operator who wrote one elsewhere must correct the key the error names, and the setting then takes effect.

Already decided with #1086 and not asked again: comment keys are refused here too.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **`archival_streams` is covered too** (recommended). The issue does not name it, but its entries have the same fault,
  and refusing them after beta is ruled out. The other option leaves it as the one section that ignores a misspelt key.
- **An unknown key in a stored component or model registry stops the next boot, named** (recommended). The engine never
  writes one; a person or another tool would have to. A stored service and a stored `nats` already do this. The other
  option is to warn and ignore the key.
- **The same stored value written while the process runs is logged as an error and not applied** (recommended). Today
  its known parts are applied and the rest dropped. The other option leaves that and refuses only at the next boot.
- **The message at a failed boot says how to repair any stored value, not only `nats`** (recommended). It says to
  correct the value or, if the file has that entry too, to raise the file's version. Raising the version does not repair
  an entry the file lacks, because the engine leaves such entries in the bucket. The other option gives no repair.

## Impact

Code: `config/config.go`, `config/manager.go` and tests. Docs: `config/README.md`, `config/doc.go`, the `config` row of
`docs/admission-ledger.yaml`. No new exported name. Merges after #1106.
