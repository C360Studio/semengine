# Tasks: refuse-heartbeat-ack-policies

One pull request, #1102. Premises are at base `c9e50318`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal and design (`Approved-by:`), or with `hold_my_beer` on a judge writes
  `Judged-by:`.

## 1. The change

- [x] 1.1 `natsclient/delivery_settlement.go:155`: refuse an ack policy that is neither empty nor `explicit` (D1).
  Check, seen to fail first: the new rows in `TestValidateHeartbeatDeliveryPolicy`.
- [x] 1.2 The comments on `ValidateHeartbeatDeliveryPolicy`, `SettleDelivery` and `SettleDeliveryWithRetry` state the
  accepted policies and the limit (D2); the `natsclient` row of `docs/admission-ledger.yaml` records the changed
  contract. Check: `task docs:check` and `task ledger:diff -- natsclient`.
- [x] 1.3 Each refusal shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.4 The pull request body carries the release note: what is refused, that the durable consumer must be replaced,
  and the settlement calls the refusal does not reach. Check: the body.
- [x] 1.5 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1102#issuecomment-8045559145>.
- [x] 2.2 Archive: `openspec archive refuse-heartbeat-ack-policies` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
