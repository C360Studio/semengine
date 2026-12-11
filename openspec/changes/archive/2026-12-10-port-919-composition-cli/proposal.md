# Proposal: port-919-composition-cli

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:2336e6977f00

Track: `design` (adds a requirement to the `composition-validation` capability). Closes #919. Milestone
`v0.1.0-alpha.17`, first unit (#919 -> #36 -> #68 -> #141 -> #195 -> #196 -> #477).

## Why

`composition` can judge a configuration against a binary's registry, but nothing lets an operator ask for that
judgment from the command line. At the SemStreams pin, `composition/cli` (151 production lines, 179 test lines) is the
entry point a product binary calls from its own `main`, before its flag parsing, to serve three verbs: `catalog`,
`validate <config>` and `graph <config> [--mermaid]`. Without it a consumer cannot check a configuration offline
against its own registry without writing that code itself.

## What changes

- `composition/cli` lands at the pin's path: `IsVerb`, `Main`, the verb names and the exit codes 0 (done), 1
  (`validate` found an error) and 2 (usage, an unreadable configuration, or output that could not be written).
- The three verbs, their output and their exit codes are the pin's, path for path (design D3). Two pin-side
  differences come from packages already ported: the configuration loads with `SEMENGINE_` environment overrides, and
  `config`'s loader refuses what it refuses here.
- `Dispatch` is not ported: nothing at the pin calls it (D1).
- The tests judge the CLI against a small registry of test factories, not SemStreams' 33 (D2), and a new test covers
  every exit-2 path.
- `composition-validation` gains the pin's requirement for the verbs, without its `cmd/semstreams` clause.
- Ledger row, repository map, the three ledger notes and ADR-100's port note that call it absent are updated.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Leave out the one-call helper nothing uses** (recommended). The pin offers two ways to serve the verbs; its own
  binaries use only the two-step one (ask whether the word is a verb, then run it), so the one-call helper is dropped.
  A product still serves the verbs in three lines of `main` (D1).
- **Test against a handful of made-up components** (recommended), so the tests check the command line and do not
  break when a real component changes its ports (D2).
- **Keep the pin's lenient edges as they are** (recommended): `graph` prints the diagram and exits 0 even when the
  configuration has errors, and `catalog` ignores extra words after it. Each is written into the spec so a script can
  rely on it (D3).

## Impact

One new package (about 140 production and 250 test lines), one admission-ledger row, one added spec requirement,
three ledger notes, ADR-100's port note, one sentence of `docs/contract.md` and `docs/repository-map.md`. No other
package changes; no subject, stored format or `go.mod` change. Merge order: #940 (`internal/maxdelivery`, #36) also
edits `docs/repository-map.md:13`; whichever lands second merges `main` and keeps the other's line.
