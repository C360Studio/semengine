# Proposal: fix-951-nats-image

Approved-by:
Judged-by: codex (gpt-6-astra, high) sha256:7a6b63957cc6

Track: `quick`. It changes one scenario's example tag in one capability (`harness-boundaries`, "One image pin") and
adds no Requirement. Closes #951. The owner chose this fix (option A) on 2026-12-11, recorded on #951.

## Why

`processor/rule`'s `TestRuleProcessorLifecycleSuiteWithEntityInput/StartedOwnerFollowsAndStopsItsEntityInput` hung
for 7m52s at `entity_input_integration_test.go:172` waiting for `KV_ENTITY_STATES` to report zero consumers (run
48692626209). Reproduced locally under CPU contention, the consumer that stays is a rule follower's watch that the
server reports `push_bound: true` 22 minutes later, while the process holds no subscription for it. A follower opens
its watch with `WatchAll(ctx)` (`graph/follower/follower.go:294`); a stop that ends `ctx` while the consumer-create
request is in flight makes nats.go give up and unsubscribe, and the server then creates the consumer anyway. On a
correct server that orphan is deleted after its 5 s inactivity threshold (269 of 400 contended runs waited 5-6 s for
it). nats-server 2.15.0, the test image, reads a deliver subject's interest in `Sublist.registerNotification` before
taking the lock that registers the change notice, so an unsubscribe landing between the two is never reported and the
consumer is never deleted. nats-server 2.15.3 matches under the lock. Evidence: PR #952 comment 7619914965.

## What changes

- `internal/harness/natsfixture/nats-image` pins `nats:2.15.3-alpine@sha256:558394a23dd3c36f2d3a64b51865fd09908010e80a542cea5e75c2af543ed62a`
  (the multi-arch index), still the one image spelling.
- ADR-112's quick probes are re-run at nats-server 2.15.3, as `docs/adr/112-natsclient-contract.md:294-296` requires
  before an upgrade merges; the results are posted on the PR and the ADR records the re-run.
- `processor/rule`'s `awaitStreamConsumers` writes the stream's consumers to stderr whenever their set changes while
  the count is not the one awaited, so a hang killed by `go test -timeout` names what stayed.
- Pin statements and source-line citations naming 2.15.0 move to 2.15.3, each re-read in the 2.15.3 source.
- The `harness-boundaries` scenario "Digest pin ignores tag movement" names the new tag.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **Probe trees.** Recommended: re-run each probe on the tree it first ran on (`786c1f6`, and PR #177's merged code
  for the "fix" tree), changing only the embedded nats-server to v2.15.3, as the 2.15.0 re-run did; the server is the
  one variable. Other option: port the probes to today's tree, which also measures nats.go v1.56.0 and today's
  natsclient and mixes three changes.
- **Measurements made at 2.15.0 stay as measured.** Recommended: ADR-077's listing costs, `docs/boot.md`'s replay peak
  and the admission ledger's version notes record what was measured at 2.15.0, and stay true. Other option: re-measure
  each at 2.15.3.
- **The wait reports on stderr.** Recommended: `t.Log` output is lost when `go test -timeout` panics, and `go test`
  shows a package's stderr only when the package fails. Other option: `t.Log`, which says nothing on a hang.
- **No failing-first test of the server race.** Recommended: it is nats-server's code and SemEngine does not test its
  libraries; the proof is the contended loop before and after, and a throwaway probe posted on the PR that widens the
  2.15.0 window. Other option: a committed stress test, which would be a flake by design.

## Impact

One harness pin file, one test helper, ADR-112 and the docs and comments that cite 2.15.0 source lines, and the
`harness-boundaries` delta. No production code, exported symbol or `go.mod` change. The follower's own trigger (a stop
cancelling a create) stays, tracked by #806; on 2.15.3 it costs the 5 s orphan, not a hang.
