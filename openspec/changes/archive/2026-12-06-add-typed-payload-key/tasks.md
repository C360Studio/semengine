# Tasks: add-typed-payload-key

One PR. Gates per code task: `task verify` on a clean tree.

## 0. Approval

- [x] 0.1 The proposal and design are approved: the owner gave the approval to a hold-my-beer judge (coordinator, 2026-12-06).

## 1. The interface and the key

- [x] 1.1 Tests first, each seen to fail: `TestMessageKey` gains a keyed typed message (cooldown holds the second),
  a typed and a generic message for one entity sharing one record, and a typed key that is empty and one with three
  parts (each classified invalid, no action); `TestUnkeyedStoresNothing` gains a typed payload with an `entity_id`
  field and an `EntityID()` method that stays unkeyed, and its Warn assertion names `message.RuleKeyed`. The new test
  payloads (one `RuleKeyed`, one with only `EntityID()`; `entityFieldPayload`'s `EntityID` field rules out the method)
  are registered beside `entityFieldPayload`. Premises: `processor/rule/message_path_integration_test.go:183-300`,
  `processor/rule/processor_test.go:62-88,127-140`. Check: each new case failed against the base, then passes.
- [x] 1.2 `message.RuleKeyed` with its doc comment beside `RuleReadable`, listed in `message/doc.go`'s rule interfaces
  and `message/README.md`'s table; `messageKey` keys a `RuleKeyed` payload after the generic case, through
  `types.ValidateEntityID`; the unkeyed Warn's remedy names both ways to key. Premises: `message/rule_readable.go:56`,
  `message/doc.go:22-45`, `message/README.md:70`, `processor/rule/message_path.go:59-83,258-276`. Check: 1.1 passes;
  `task verify`.

## 2. Docs, review, archive

- [x] 2.1 The rule README, `docs/configuration.md` (the message key), `docs/operations.md` (the `invalid` settlement
  row, messages counter, the unkeyed Warn, the cooldown-never-applies row), `MIGRATION.md` ("Keyed" and its "For now"
  paragraph), `docs/repository-map.md`, and the admission ledger's `message` contract (its behaviour list and a
  numbered adaptation) and `processor/rule` contract describe typed keying. Premises:
  `processor/rule/README.md:18`, `processor/rule/docs/configuration.md:105-115`,
  `processor/rule/docs/operations.md:68,122,255,278`, `processor/rule/MIGRATION.md:68-89`, `docs/repository-map.md:95`,
  `docs/admission-ledger.yaml:805-812,5549-5551`. Check: `task docs:check`; `task verify`.
- [x] 2.2 Review round 1 (`REQUEST CHANGES` at `8123f28b`, PR comment 7462893357): a refused `RuleEntityID()` on a
  payload without `RuleReadable` fails each rule as invalid instead of being acknowledged as unreadable, in the one
  evaluator both input kinds call; the `rule-matching` unreadable requirement and the `rule-processor` settlement
  requirement say so; the typed cooldown cases carry `while_true`; the `message/doc.go` sentence returns under
  `RuleReadable`. Premises: `processor/rule/message_path.go:113-128`, `processor/rule/delivery.go:272`,
  `processor/rule/input.go:368,426`, `processor/rule/settle.go:69-110`. Check: `TestMessageKey`'s unreadable cases
  failed against `f2523204`, then pass; `task verify`.
- [x] 2.3 Another agent's review approves the head; its record is on the PR. Check: the record's URL
  (<https://github.com/C360Studio/semengine/pull/878#issuecomment-7463958653>).
- [x] 2.4 Archive: `openspec archive add-typed-payload-key` and spec sync, in one documents-only commit. Check:
  `task spec:check`.
