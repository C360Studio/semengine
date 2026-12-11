# Design: port-919-composition-cli

Issue #919. Base `4b4b499d`. Pin `8b99efe9c66a4faa4fa509f9f62cc6bad8392128`. Ledger row: `composition/cli`,
disposition `adapt`. Probes: `notes/probes.md`.

## Context

- **The package at the pin.** `composition/cli/main.go` (151 lines) exports `ExitOK`, `ExitFindings`, `ExitUsage`,
  `VerbCatalog`, `VerbValidate`, `VerbGraph`, `IsVerb`, `Dispatch` and `Main`; `main_test.go` (179 lines) has three
  tests. It imports `encoding/json`, `fmt`, `io`, `component`, `composition` and `config`. The pin's tests pass (P1).
- **What it calls here.** `composition.Catalog` (`composition/catalog.go:47`), `composition.Validate`
  (`composition/validate.go:21`, whose only error is a nil argument), `composition.Mermaid`
  (`composition/mermaid.go:13`), `composition.Result` (`composition/findings.go:95`) and `config.NewLoader().LoadFile`
  (`config/config.go:365,372`). All exist with the pin's signatures; `main.go` builds here with only its import
  paths changed (P4). None opens a connection: `Main` takes no NATS client and no URL.
- **Callers at the pin (P3).** `cmd/semstreams/main.go:60,69` and `cmd/e2e-semstreams/main.go:61,70` call `IsVerb`,
  build their registry, then call `Main`; `internal/boot/run.go:104-106` calls `Main` with `VerbValidate` and compares
  with `ExitOK`. These are the pin's binaries, outside both halves, so `IsVerb`, `Main`, the verb names and exit codes
  are framework API kept with their contract line. Nothing calls `Dispatch`.
- **Adopters.** The consumer binaries that build a `component.Registry` from SemEngine: `cmd/semsource`,
  semconnect's `cmd/cs-graph-backend`, `cmd/semteams` and `cmd/semboids`. None serves the verbs today.
- **Already here?** `git grep composition/cli` finds only notes calling it absent: `docs/repository-map.md:13`,
  `docs/admission-ledger.yaml:3529,3564,3586`, ADR-100's port note (`docs/adr/100-...md:11`), and the historical
  `docs/tier1-cross-check.md` (unchanged: it records a count taken on another date).
- **Open issues naming the package:** #919 only (closed here). #886, #892 and #911 change `composition`'s findings,
  not this package; they stay open.
- **Overlapping open pull requests:** #940 (`internal/maxdelivery`) will edit `docs/repository-map.md:13` and the
  ledger; whichever lands second merges `main` and keeps both. #926 (Dependabot) shares no file.
- **Governing decision record:** ADR-100 decision 4 ("every binary can expose the three verbs through one exported
  framework entry point"), already ported with `composition`. Its port note changes from "ports in a later change" to
  naming this package. No other pin ADR names `composition/cli`.
- **Guidance at the pin:** the `composition-validation` requirement "Every binary can expose the composition verbs
  through one exported entry point" (pin `openspec/specs/composition-validation/spec.md:182`), which SemEngine's spec
  left out with the package. No skill or README.

## Shape sweep

Each finding read on the pin copy, with its disposition.

| # | Finding | Disposition |
| --- | --- | --- |
| F1 | `Dispatch` has no caller at the pin (P3) | required: dead surface is dropped (D1) |
| F2 | The tests' registry imports `componentregistry`, `graphresearch` and `frameworkadapters/otel`, none admitted, and asserts 33 factories | required to build: test factories (D2) |
| F3 | `graph` exits 0 when the composition has error findings (P2) | retained, written into the spec (D3) |
| F4 | `catalog` ignores words after it (P2) | retained, written into the spec (D3) |
| F5 | A failed write to stdout exits 2, which `ExitUsage`'s comment does not list (P2) | required: the comment names it; behaviour unchanged |
| F6 | The package comment tells products to call `Dispatch` | required with D1: it shows `IsVerb` then `Main` |
| F7 | No test of any exit-2 path or of `IsVerb` | required: the issue asks for the pin's exit codes; one table test covers P2's paths |
| F8 | The usage text's `graph` line is wider than its column; the file is named `main.go` in a library package | optional, retained |

## Decisions

### D1. Drop `Dispatch`

- **Option A (recommended): drop it.** The repository's rule keeps every symbol a pin binary calls and drops dead
  surface. The pin's binaries call `IsVerb` first because building their registry is expensive; a product does the
  same in three lines (`if len(os.Args) > 1 && cli.IsVerb(os.Args[1]) { os.Exit(cli.Main(...)) }`), shown in the
  package comment. Forecloses nothing: adding it later is additive.
- **Option B: keep it.** Six lines with no caller and no contract line; the gate rule would need a product test only
  to keep it alive.
- **Adopter seam.** A product that wants the verbs writes the `IsVerb`/`Main` lines above `flag.Parse`. One that does
  nothing serves no verbs and its flags behave as today.

### D2. Test factories instead of the framework registry

- **Option A (recommended): a few test factories in the test file**, declaring NATS ports so `graph` derives edges,
  one refusing `{}` so `catalog` shows `ports_require_config`. The oracle is the test's own list: `catalog` prints
  exactly the factories the test registered; `graph --mermaid` prints the edges `composition.Validate` derived.
- **Option B: real SemEngine factories through their `Register` functions.** Ties these tests to every port change
  in those components and pulls the processor packages into a test whose subject is argument handling.

### D3. Keep the pin's behaviour path for path

- **Option A (recommended): as at the pin (P2)**, every row. Usage, load and nil-registry failures return 2 with a
  stderr diagnostic and no stdout. Output failures return 2 with a stderr diagnostic; stdout may contain a partial
  result. `validate` prints the `composition.Result` and exits 1 on an error finding, 0 otherwise; `graph` prints
  JSON or Mermaid and exits 0 whatever the findings; `catalog` ignores extra words. The configuration loads as boot
  loads it (the `SEMENGINE_` environment overrides and `config`'s refusals,
  `openspec/specs/config-loading/spec.md`), so the offline judgment matches boot's.
- **Option B: tighten** (`graph` exits 1 on error findings; `catalog x` exits 2). Returning 1 would not itself
  suppress a diagram already written, but a caller that discards output on a nonzero exit would lose it. Option A is
  kept because it is the specified behaviour and no requirement asks to change it.

## Tests

- Ported, against D2's factories: `TestCLIValidateExitsNonZeroOnErrorFindings`,
  `TestCLICatalogPrintsEveryRegisteredFactory`, `TestCLIGraphMermaidRendersEveryEdge`.
- New: `TestCLIExitCodes`, one row per P2 path, asserting the exit code and the stderr diagnostic. Tests require
  empty stdout for failures before output and check the exit code and diagnostic for output failures, including a
  writer that accepts a prefix before returning an error. `TestIsVerb` over P2's words.
- Examples suffice; no generated check: the input is a verb and at most two words, and each path is a row.
- One `task mutate:check` on `validate`'s error-count comparison, reported as detected or survived.

## Risks / Trade-offs

- `config` links `nats.go` packages into any binary importing this one (`go list -deps ./composition`); none runs.
  A product binary already links them.

## Migration Plan

None: new package. Consumers adopt at will (Adopters above).

## Open Questions

None beyond D1-D3, each with its recommended option.
