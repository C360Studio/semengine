# Proposal: fix-961-nats-version-check

Approved-by:
Judged-by: codex (gpt-6.3-astra, high) sha256:96019e18ad7e

Track: `quick`. It changes one Requirement ("One image pin") in one capability (`harness-boundaries`) and adds no
Requirement. Closes #961.

## Why

The repository names nats-server twice: `go.mod` requires `github.com/nats-io/nats-server/v2`, the in-process test
broker, and `internal/harness/natsfixture/nats-image` names the Docker image every integration test runs. Nothing
keeps the two the same. From #696 to #951 `go.mod` said v2.15.3 while the image stayed at 2.15.0, and the hang
in #951 was a bug fixed between the two. A Dependabot bump raises `go.mod` only, so the gap opens again on the next one.

## What changes

- A tool test in `internal/harness/toolcheck` reads the pin's tag (`nats:2.15.3-alpine` gives `2.15.3`) and the
  version `go.mod` requires for `github.com/nats-io/nats-server/v2` (`v2.15.3` gives `2.15.3`), and fails when they
  differ. Every failure names both files, with each side's version or the reason it could not be read.
- A tag is `<version>` or `<version>-<variant>`: the version is `major.minor.patch`, with nats-server's pre-release
  form `-RC.<n>` when present, and the variant starts with a lowercase letter (`alpine`, `alpine3.22`). Any other
  tag cannot be read.
- A sensitivity test runs the same check on fixture trees: equal versions pass; a raised image, a raised `go.mod`, a
  pre-release on one side only, a tag with no version and a `go.mod` without the module each fail naming both
  sides.
- The `harness-boundaries` Requirement "One image pin" gains the rule and a scenario.
- The `AGENTS.md` row "One NATS image pin" and its `.agents/rules-index.md` row name the rule and the test.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Where the check runs.** Recommended: `internal/harness/toolcheck`. The test reads only `go.mod` and the pin file,
  and both are already trigger paths of `task test:tools:changed` (`scripts/tools-changed.sh`), so a pull request
  that changes either one runs it and fails `Checks`; the `merge-gate` rule puts such a test in `toolcheck`. Other
  option: `internal/harness/contract`, which runs on every verify and would need an exception written into
  `merge-gate`.
- **The tag stands for the image.** Recommended: compare the version in the pin's tag, which a person reads when
  choosing the digest; the check needs no Docker. A digest that does not match its tag is not caught. Other option:
  start the image and read `nats-server --version`, which needs Docker in the `Checks` job.
- **Exact versions.** Recommended: major, minor and patch must all be equal, as the issue asks. Other option: compare
  major and minor only, which would have let 2.15.0 and 2.15.3 stand together.

## Impact

Test code in `internal/harness/toolcheck` (its `doc.go` lists the two reads), `go.mod` (`golang.org/x/mod`, already
required indirectly, becomes a direct requirement for parsing `go.mod`), the `harness-boundaries` delta, and one rule
row in `AGENTS.md` and `.agents/rules-index.md`. No production code or exported symbol. A `replace` of nats-server in
`go.mod` is not read: the check compares the `require` line.
