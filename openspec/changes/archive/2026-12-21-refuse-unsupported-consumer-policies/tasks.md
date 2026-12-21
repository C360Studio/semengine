# Tasks: refuse-unsupported-consumer-policies

One pull request, #1077. Premises are at base `de04db2b`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`. Judged by codex (gpt-6.3-astra, high) at `sha256:d2da6991bf21`:
  <https://github.com/C360Studio/semengine/pull/1077#issuecomment-7918000568>

## 1. The change

- [x] 1.1 `component/port_codec.go`: drop `by_start_time` from the `deliver_policy` list (D1). Check, seen to fail
  first: a `by_start_time` row in `TestResolvePortRejectsInvalidDeclarations`.
- [x] 1.2 `composition`: `TestStartTimePolicyRefused`, a `port_declaration_error` from the offline check naming the
  port and the value, for graph-ingest, objectstore and the rule processor. Check: seen to fail before 1.1.
- [x] 1.3 `natsclient/stream.go` (D2): both setup functions build the consumer config once, after the stream-name
  check and before stream auto-creation; `buildConsumerConfig`'s delivery and ack switches return an invalid-input
  error naming the field and value for unknown names, `by_start_time` included, with empty/`all` and
  empty/`explicit` as explicit cases and `last_per_subject` kept; the result is used for creation and its ack policy
  passed to `startPortConsumer`, removing the second build; the `StreamConsumerConfig` doc comment lists the accepted
  names. Check, seen to fail first: `TestIntegration_ConsumerSetupRefusesPolicyNames`, at all three entry points,
  with no stream or consumer left.
- [x] 1.4 Each refused case in 1.3 shown able to fail with `task mutate:check`: a mutant of `buildConsumerConfig` that
  allows that case with the former conversion makes the refusal test fail. Check: the verdicts in `notes/1.md`.
- [x] 1.5 Check: `task verify` passes on a clean tree. Passed at `b8616070`.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL. Approved at `a6d464e2`:
  <https://github.com/C360Studio/semengine/pull/1077#issuecomment-7919324952>. `origin/main` merged after it at
  `7a077bb3` (no file of this change); `task verify` passed there on a clean tree.
- [x] 2.2 Archive: `openspec archive refuse-unsupported-consumer-policies` in one documents-only commit, syncing both
  spec deltas. Check: `task spec:check`.
