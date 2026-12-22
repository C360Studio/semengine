# Tasks: docs-stale-sentences-872

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`. Judged by codex
  (gpt-6.3-astra, high) at `sha256:faba4df18d1c`:
  <https://github.com/C360Studio/semengine/pull/1081#issuecomment-7951749407>

## 1. The changes

- [x] 1.1 #872 and #742: version sentences, the ADR-112 note, ADR-078, `config/stream_drift.go`, the ledger row. Check:
  `git grep` finds no sentence that calls v1.55.0, v2.15.1 or v2.12.4 this repository's pin; `task ledger:check`.
- [x] 1.2 #619: the preflight skill's `cover:check` row carries no count. Check: read against `scripts/cover-check.sh`.
- [x] 1.3 #820: `service/README.md` and `service/doc.go`. Check: read against `NewComponentManager`,
  `preflightRulePackMutations` and `Processor.start`.
- [x] 1.4 #969: the four statements, each read against the code it describes. Check: `task docs:check`.
- [x] 1.5 #1047: `AGENTS.md`. Check: `task ateam:doctor` (size and row parity); `wc -c AGENTS.md` is below 23,991.
  Done: 23,917.
- [x] 1.6 #1050: both upgrade sections. Check: read against `checkNewConsumerConfig` at nats-server v2.15.3.
- [x] 1.7 `task verify` passes on a clean tree with 1.1 to 1.6 in. Done at `a57dcc6a`: `verify: ok`
  (developer's run).
- [x] 1.8 #820, added by the coordinator after the first `ready` handoff: the `pkg/rulepack` row of
  `docs/admission-ledger.yaml` says `NewComponentManager` refuses duplicate pack IDs, not the rule-pack binding. Check:
  `task ledger:check`; a search of documents and doc comments for the same claim; `task verify` on a clean tree.
  Done at `3d5c1bea`: both halves of `task verify` ended `verify: ok` (developer's run); no other document makes the claim.

## 2. Review round 1

- [x] 2.0 The findings of the round 1 record
  (<https://github.com/C360Studio/semengine/pull/1081#issuecomment-7954219974>): `deadlines.md` states the default cap as
  attempts the record has counted, and the deadline as a delay from the recorded entry; `pkg/projection/doc.go` and the
  graph-ingest README name the source, not the writer, as the boundary. Every other added sentence that promises a
  count, a time, an order or a boundary is read against the code; `deadlines.md` starts the check from `on_exit`, since
  a return that hides the exit starts no deadline (notes, third run). Check: `task verify` on a clean tree with
  `origin/main` merged. Done at `53ef5a5f`: both halves ended `verify: ok` (developer's run).

- [x] 2.1 The findings of the round 2 record
  (<https://github.com/C360Studio/semengine/pull/1081#issuecomment-7955699168>): the probe note states the cap as a saved
  count, and `deadlines.md` says four checks moved the entity back and the fifth completed it. The change folder and
  the pull request body are searched for other copies of the corrected claims. Check: `task docs:check`,
  `task spec:check`, `task fmt:check` and `git diff --check`.

## 3. Review and archive

- [x] 3.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL. APPROVE at
  `f0a8a7c2`: <https://github.com/C360Studio/semengine/pull/1081#issuecomment-7956870771>
- [x] 3.2 Archive: `openspec archive docs-stale-sentences-872` in one documents-only commit. Check: `task spec:check`.
