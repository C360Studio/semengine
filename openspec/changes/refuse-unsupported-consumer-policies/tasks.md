# Tasks: refuse-unsupported-consumer-policies

One pull request, #1077. Premises are at base `de04db2b`. No task changes a gate file.

## 0. Approval

- [ ] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.
  Hold: OPEN-Q proposal awaits owner approval

## 1. The change

- [ ] 1.1 `component/port_codec.go`: drop `by_start_time` from the `deliver_policy` list (D1). Check, seen to fail
  first: a `by_start_time` row in `TestResolvePortRejectsInvalidDeclarations`.
- [ ] 1.2 `composition`: `TestStartTimePolicyRefused`, a `port_declaration_error` from the offline check naming the
  port and the value, for graph-ingest, objectstore and the rule processor. Check: seen to fail before 1.1.
- [ ] 1.3 `natsclient/stream.go`: `validateConsumerPolicies` at both setup functions, before the stream is
  auto-created; the conversion loses its `by_start_time` arm; the `StreamConsumerConfig` doc comment lists the accepted
  names (D2, or D3 if #1042 is split off). Check, seen to fail first:
  `TestIntegration_ConsumerSetupRefusesPolicyNames`, at all three entry points, with no stream or consumer left.
- [ ] 1.4 Each refusal in 1.3 shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [ ] 1.5 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [ ] 2.1 Another agent's review approves the head. Check: the record's URL.
- [ ] 2.2 Archive: `openspec archive refuse-unsupported-consumer-policies` in one documents-only commit, syncing both
  spec deltas. Check: `task spec:check`.
