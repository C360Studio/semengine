# Tasks: check-remaining-stored-keys

One pull request, #1130. Premises are at `main` `be825038`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 `applyConfigKey` (`config/manager.go:845`) applies `nats` and `model_registry` only from the exact key, and
  `syncFromKV` (`config/manager.go:1597`) logs a warning naming each `nats.<x>` or `model_registry.<x>` key it ignores.
  Check, seen to fail first: `TestStartIgnoresKeysBesideASingleKeySection`, with a value that sets settings, one that
  does not decode, and an empty one.
- [x] 1.2 A stored `services.<name>` goes through `checkedValue` (`config/manager.go:1657`), and the checked value is the
  one applied. Check, seen to fail first: service rows in `TestStoredUndeclaredKeyFailsStart` and
  `TestUpdateConfigRefusesUndeclaredKey`. Service rows in `TestStartAppliesTheCheckedValue` and
  `TestUpdateConfigAppliesTheCheckedValue` show that a service's own `config` keys and numbers arrive as written, and that
  an entry the engine wrote with no `config` still starts.
- [x] 1.3 Each refusal, the ignored keys and the warning shown able to fail with `task mutate:check`. Check: the verdicts
  in `notes/1.md`.
- [x] 1.4 `config/README.md`, `config/doc.go` and the `config` row of `docs/admission-ledger.yaml` say that a stored
  service is checked and that only the exact keys are applied. Check: `task docs:check`.
- [x] 1.5 The pull request body carries the release note. Check: the body.
- [x] 1.6 Check: `task verify` passes on a clean tree.

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1130#issuecomment-8069485924>.
- [x] 2.2 Archive: `openspec archive check-remaining-stored-keys` in one documents-only commit. Check: `task spec:check`.
