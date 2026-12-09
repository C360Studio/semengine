# Proposal: fix-912-failed-cleanup-tests

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:2d56641a044a

Track: `quick`. Tests and one ledger row only: no spec Requirement is added and no capability under `openspec/specs/`
changes. lifecycle-suite's "Each ported component proves its failed-cleanup branch" already binds
graph-index-spatial. Closes #912. Milestone `v0.1.0-alpha.16`.

## Why

lifecycle-suite requires each ported component that may return from a failed `Start` still holding resources to prove
that branch with its own test, named under `proving_tests` in its admission-ledger row
(`openspec/specs/lifecycle-suite/spec.md:214-224`). graph-index-spatial can: its `start` runs the follower and then
subscribes its two query verbs (`processor/graph-index-spatial/component.go:166-208`), so a broker that refuses a subscription
after the follower runs fails `Start` holding a running follower. Its suite comment says the branch has no case
(`processor/graph-index-spatial/lifecycle_integration_test.go:62-67`), and its ledger row names none
(`docs/admission-ledger.yaml:6175`).

graph-index-temporal has the same start and cleanup with another responder and proves the branch with
`TestFailedStartWhoseCleanupFailsKeepsHandlesForLaterStop` (`processor/graph-index-temporal/lifecycle_integration_test.go:146-219`).
graph-lexical carries the same comment and gap (`processor/graph-lexical/lifecycle_integration_test.go:62-67`), but
it was written in this repository, not ported, and has no admission-ledger row, so the requirement does not bind it.

## What changes

- graph-index-spatial gets temporal's test: a damaged entity's error record is held by a gating logger (its existing
  `gate`), so the follower is inside a delivery that cannot return; a start function runs the component's real
  `start` and then fails. The failed `Start` must report both the start failure and the rollback's
  `context.DeadlineExceeded`, keep its three handles, refuse a second `Start`, and a later `Stop`, once the gate opens,
  must join the follower, leave nothing held, and leave no responder on `bounds` or `polygon` and no consumer on
  `ENTITY_STATES`. Its suite comment names the new test; its ledger row names it under `proving_tests`.
- graph-lexical gets the same test against its `search` verb. Its cleanup also waits on the body path, which the run
  context ends. It has no gating logger today, so the test file gets a copy of spatial's `gate`, and `newLexical`
  takes a logger as `newSpatial` does (nil logs nowhere). Its suite comment names the new test. No ledger row is
  added.
- Each test is shown able to fail: with a copy of the component's `cleanup` that no longer waits for the follower,
  built in with `go test -tags integration -overlay` (`task mutate:check` runs no integration-tagged test), the test
  fails at its check that `Start` reports the rollback's `context.DeadlineExceeded`. Tried before this proposal: both
  tests pass on the real code and fail so on the copy.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **graph-lexical gets the test but no ledger row.** Recommended: the comment documents the same gap and the test is
  the same cost; a ledger row is for packages carried from the SemStreams pin, which graph-lexical is not. Other
  option: leave graph-lexical out, since the requirement does not bind it.
- **Name spatial's existing `TestStopWithEndedContextEndsTheRunAndRetries` in the same ledger row.** Recommended: it is
  in the file and the row is being edited; temporal's row names its copy. Other option: only the new test.
- **Copy the test, not share it.** Recommended: each package's test reaches its own unexported `start` and `cleanup`
  and its own verbs; a shared helper would need a test-only export. Other option: none offered.

## Impact

Test files in `processor/graph-index-spatial` (`lifecycle_integration_test.go`) and `processor/graph-lexical`
(`lifecycle_integration_test.go`, `component_integration_test.go` and the other callers of `newLexical`), and
graph-index-spatial's row in `docs/admission-ledger.yaml`. No production code, exported symbol, spec or CI change.
PR #923 (#908) changes graph-index-spatial's polygon code; it touches none of these files today.
