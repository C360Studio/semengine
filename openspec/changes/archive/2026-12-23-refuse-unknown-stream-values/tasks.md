# Tasks: refuse-unknown-stream-values

One pull request, #1101. Premises are at base `c9e50318`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:cd842bbb07c9`:
  <https://github.com/C360Studio/semengine/pull/1101#issuecomment-8008534590>

## 1. The change

- [x] 1.1 `config`: the shared check in `planStreams` and `buildStreamConfig` (D2, D3); the comments that say an
  unrecognized spelling resolves to the default are corrected. Check, seen to fail first: the three `config` tests in
  `design.md`.
- [x] 1.2 `component` and `config`: the port takes `workqueue`, `streamConfigFromFacts` stops rewriting, and
  `validateOptionalEnum` lists the accepted names (D1, D5). Check, seen to fail first: the `work_queue` row in
  `TestResolvePortRejectsInvalidDeclarations`, and `TestPortDerivedStreamPreservesCanonicalOutputPolicy` declaring
  `workqueue`.
- [x] 1.3 `composition`: `TestUnknownStreamValueRefused`. Check: seen to fail before 1.1.
- [x] 1.4 `natsclient`: `ensureStreamForConsumer` converts both values before the lookup and refuses unknown names (D1,
  D4); the `StreamAutoCreateConfig` comments list the accepted names. Check, seen to fail first:
  `TestIntegration_AutoCreateRefusesUnknownStreamValues`.
- [x] 1.5 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.6 `config/README.md` § Streams: the accepted names, the refusal, and what to write when the stream already
  exists; the `config`, `component` and `natsclient` rows of `docs/admission-ledger.yaml` record the changed contract.
  Check: `task docs:check`.
- [x] 1.7 Check: `task verify` passes on a clean tree. Passed at `3a84474a`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `10e23460`:
  <https://github.com/C360Studio/semengine/pull/1101#issuecomment-8010032806>
- [x] 2.2 Archive: `openspec archive refuse-unknown-stream-values` in one documents-only commit, syncing the three spec
  deltas. Check: `task spec:check`.
