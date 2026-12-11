# Tasks: fix-953-stream-recreated

One PR. Gates per code task: `task verify` on a clean tree. The new assertion is seen to fail against a planted
leftover directory.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.
  Judged by codex (gpt-6-astra, high) at `sha256:616eed23cef9`:
  <https://github.com/C360Studio/semengine/pull/954#issuecomment-7623591629>

## 1. The fix

- [ ] 1.1 `TestIntegration_AppliedSequence_StreamRecreated` starts its own server with an `// Own server:` reason,
  creates `ENTITY` on it, opens its client with `natsfixture.Open`, and after recreating `ENTITY` asserts the new
  stream holds no message. Premises: `processor/graph-ingest/applied_sequence_integration_test.go:112-149`,
  `guard_generation_integration_test.go:90-94` (the own-server pattern). Check: the test passes under
  `-race -tags integration`, 30 runs in a row; a `go test -overlay` copy that plants a non-empty `.ENTITY` directory
  before the delete fails at the new assertion, quoted in `notes/probe.md`; `task verify`.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head; its record is on the PR. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive fix-953-stream-recreated` in one documents-only commit. Check: `task spec:check`.
