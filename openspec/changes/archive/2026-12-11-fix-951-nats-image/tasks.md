# Tasks: fix-951-nats-image

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:7a6b63957cc6`:
  <https://github.com/C360Studio/semengine/pull/952#issuecomment-7620076667>

## 1. The fix

- [x] 1.1 `internal/harness/natsfixture/nats-image` pins
  `nats:2.15.3-alpine@sha256:558394a23dd3c36f2d3a64b51865fd09908010e80a542cea5e75c2af543ed62a`, its comment names
  the tag. Check: `docker buildx imagetools inspect nats:2.15.3-alpine` prints that index digest; `task doctor`.
- [x] 1.2 `awaitStreamConsumers` (`processor/rule/entity_input_integration_test.go`) writes each consumer's name,
  creation time, deliver subject and `push_bound` to stderr whenever the set changes while the count is not the one
  awaited. Check: a deliberately unmeetable wait killed by `go test -timeout` prints the consumers in the failure
  output (quoted in `notes/1.2.md`).
- [x] 1.3 Pin statements and source-line citations naming nats-server 2.15.0 (`internal/harness/natsfixture/shared.go`,
  `processor/rule/delivery_integration_test.go`, `docs/adr/112-natsclient-contract.md`) name 2.15.3, each line re-read
  in the 2.15.3 source; measurements made at 2.15.0 stay as measured. Check: `git grep -n 2.15.0` lists only
  measurements and archives, each named in `notes/1.3.md`.
- [x] 1.4 Re-run PR #177's quick probes (P10, P12, P13, P15, p15b, P17 with P18, P20 and P25, P23, P24) on their trees
  with the embedded nats-server at v2.15.3, compared with the 2.15.0 run (PR #177 comment 6111119623); post the
  sources' digests, outputs and comparison on the PR; ADR-112's re-check bullet records the re-run and any line that
  changes. Check: the PR comment's URL. P10, P12, P13, P15 and p15b re-ran from their sources (comment 7621043090).
  P17 to P25 were never posted, so labelled reconstructions stand in, each mapped to the case and ADR line it covers:
  P24r for P20, P22 and P24 (comment 7621057351), and R952 for the fix-tree cases of P17, P18, P23 and P25, with a
  real dial (comment 7627903646). The base-tree cases measured code that is gone. One held-`Publish` result
  contradicts ADR-112 §1 at both versions, filed as #970 (`notes/1.4.md`).
- [x] 1.5 Evidence: a throwaway probe against the embedded nats-server v2.15.0 with a build overlay that widens
  `registerNotification`'s window leaves a bound consumer with no subscriber, and v2.15.3 does not; the contended loop
  (16 CPU-burning processes, `go test -race -tags=integration -count=100 -run
  '^TestRuleProcessorLifecycleSuiteWithEntityInput$' ./processor/rule`) passes on the new image. Check: both posted
  on the PR; `task verify`. Go refuses an overlay inside the module cache, so the probe uses a copy of the server
  module through a `replace` directive (`notes/1.5.md`).

- Evidence: `notes/1.2.md` (the timed-out wait's report), `notes/1.3.md` (each 2.15.0 mention, changed or kept),
  `notes/1.4.md` with PR #952 comments 7621043090, 7621057351 and 7627903646 (the probe re-run and
  reconstructions), `notes/1.5.md` (the widened window and the contended loop before and after). `task verify` on a
  clean tree at the PR head: recorded on the PR.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `46d73e81` by codex (gpt-6-astra, high), round 2 after a REQUEST CHANGES at `b8108636`:
  <https://github.com/C360Studio/semengine/pull/952#issuecomment-7629362349>
- [x] 2.2 Archive: `openspec archive fix-951-nats-image` in one documents-only commit, syncing the
  `harness-boundaries` delta. Check: `task spec:check`.
