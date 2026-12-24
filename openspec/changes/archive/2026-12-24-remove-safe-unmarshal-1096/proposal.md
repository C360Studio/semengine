# Proposal: remove-safe-unmarshal-1096

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:9fc68d5e1bf1

Track: `quick` (no Requirement is added and one capability, `component-registration`, changes). Closes #1096.
Milestone `v0.1.0-alpha.21`. **Breaking.** No gate file changes.

## Why

`component` exports two configuration decoders that differ in strictness. `DecodeConfig` refuses a key written in
another letter case, naming both spellings. `SafeUnmarshal` accepts it, so `{"workers":1,"Workers":2}` decodes to 2 with
no error. alpha.19 told consumers to spell every key as the schema does, and a component built on `SafeUnmarshal`
misses that rule.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Remove the older decoder, `SafeUnmarshal`, and keep `DecodeConfig` as the only one** (recommended). This replaces
  the ruling on #189 to keep and fix it, made before `DecodeConfig` existed. The other option adds the letter-case check
  to it and keeps two decoders. The two would then differ in two ways:
  - It checks the configuration's size and content again, which the registry has already done before any factory or port
    declarer runs.
  - It validates before the caller can fill in defaults. Every component here that has a `Validate` method needs the
    opposite order, because it refuses a configuration whose default ports are missing.
- **Remove the `Validatable` interface with it** (recommended). Only `SafeUnmarshal` reads it. Left in place, it suggests
  that the framework calls a component's `Validate` method, and nothing would. The other option keeps it, unused.

## What changes

- `component.SafeUnmarshal` and `component.Validatable` are deleted, with their tests.
- The rule processor, the one caller here (`processor/rule/config.go:104`), decodes with `DecodeConfig`. Its own
  top-level spelling check goes, since `DecodeConfig` makes it. The same configurations are refused as before when the
  processor is built or its ports are declared through the registry. The error for `PACK_ID` now names both spellings.
- Nine `Validate` doc comments stop naming the deleted interface. `component/README.md`, the ledger and the spec
  describe one decoder.

## Who breaks

No consumer read calls either symbol. Searched on 2026-12-23, the whole tree at each default branch's head:

| Repository | Commit | Engine version it pins |
| --- | --- | --- |
| semsource | `a10ac269` | semengine alpha.18 |
| semconnect | `d0d06e00` | semstreams beta.160 |
| semteams, semboids, semmachina | `6d329c7f`, `b152b66d`, `4812ac1d` | semengine alpha.16 |
| semvocab, semsparql | `3faba58b`, `e7f827c4` | semengine alpha.2 |
| boxbotix/bbops | `e9dd4c78` | semengine alpha.17.1 |

Unmerged branches and code outside these repositories were not read. A caller there fails to compile, which is easier to
find than a boot that starts refusing a key. It moves by calling `DecodeConfig`, filling in defaults, then calling its
own `Validate`. A key in the wrong case is then refused. Code that decodes outside the registry also calls
`component.ValidateFactoryConfig` first. Eight SemStreams components this repository does not carry call `SafeUnmarshal`
(archived change `simplify-04a-09-component`, inventory F-2); a product that ports one makes the same move.
