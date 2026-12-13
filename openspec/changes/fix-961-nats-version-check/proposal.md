# Proposal: fix-961-nats-version-check

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:e2f39debb8d3

Track: `quick`. It changes one Requirement ("One image pin") in one capability (`harness-boundaries`) and adds no
Requirement. Closes #961.

## Why

The repository names nats-server twice: `go.mod` requires `github.com/nats-io/nats-server/v2`, the in-process test
broker, and `internal/harness/natsfixture/nats-image` names the Docker image every integration test runs. Nothing
keeps the two the same. From #696 to #951 `go.mod` said v2.15.3 while the image stayed at 2.15.0, and the hang
in #951 was a bug fixed between the two. A Dependabot bump raises `go.mod` only, so the gap opens again on the next one.

## What changes

- A contract test in `internal/harness/contract` reads the pin's tag (`nats:2.15.3-alpine` gives `2.15.3`) and the
  version `go.mod` requires for `github.com/nats-io/nats-server/v2` (`v2.15.3` gives `2.15.3`), and fails when they
  differ, naming both values and both files. It also fails when either version cannot be read.
- A sensitivity test runs the same check on fixture trees: equal versions pass; a raised image, a raised `go.mod`, a
  tag with no version and a `go.mod` without the module each fail with the expected message.
- The `harness-boundaries` Requirement "One image pin" gains the rule and a scenario.
- The `AGENTS.md` row "One NATS image pin" and its `.agents/rules-index.md` row name the rule and the test.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Where the check runs.** Recommended: `internal/harness/contract`, which `task verify` runs once on every run, so
  a pull request that changes only `go.mod` fails `Checks`. Other option: `internal/harness/toolcheck`, which runs
  only when a trigger path changes and would need `go.mod` and the pin file added as triggers.
- **The tag stands for the image.** Recommended: compare the version in the pin's tag, which a person reads when
  choosing the digest; the check needs no Docker. A digest that does not match its tag is not caught. Other option:
  start the image and read `nats-server --version`, which needs Docker in the `Checks` job.
- **Exact versions.** Recommended: major, minor and patch must all be equal, as the issue asks. Other option: compare
  major and minor only, which would have let 2.15.0 and 2.15.3 stand together.

## Impact

Test code in `internal/harness/contract`, `go.mod` (`golang.org/x/mod`, already required indirectly, becomes a direct
requirement for parsing `go.mod`), the `harness-boundaries` delta, and one rule row in `AGENTS.md` and
`.agents/rules-index.md`. No production code or exported symbol. A `replace` of nats-server in `go.mod` is not read:
the check compares the `require` line.
