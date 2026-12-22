# Tasks: docs-stale-sentences-872

One PR. Gate: `task verify` on a clean tree.

## 0. Approval

- [ ] 0.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The changes

- [ ] 1.1 #872 and #742: version sentences, the ADR-112 note, ADR-078, `config/stream_drift.go`, the ledger row. Check:
  `git grep` finds no sentence that calls v1.55.0, v2.15.1 or v2.12.4 this repository's pin; `task ledger:check`.
- [ ] 1.2 #619: the preflight skill's `cover:check` row carries no count. Check: read against `scripts/cover-check.sh`.
- [ ] 1.3 #820: `service/README.md` and `service/doc.go`. Check: read against `NewComponentManager`,
  `preflightRulePackMutations` and `Processor.start`.
- [ ] 1.4 #969: the four statements, each read against the code it describes. Check: `task docs:check`.
- [ ] 1.5 #1047: `AGENTS.md`. Check: `task ateam:doctor` (size and row parity); `wc -c AGENTS.md` is below 23,991.
- [ ] 1.6 #1050: both upgrade sections. Check: read against `checkNewConsumerConfig` at nats-server v2.15.3.
- [ ] 1.7 `task verify` passes on a clean tree with 1.1 to 1.6 in.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive docs-stale-sentences-872` in one documents-only commit. Check: `task spec:check`.
