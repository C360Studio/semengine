# Proposal: fix-757-list-operators

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:02587ebd3225

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: `rule-conditions`
does not say which Go types count as a list, and the list rules are documented in `processor/rule/docs/conditions.md`.
Closes #757.

## Why

In `processor/rule/expression`, only a `[]interface{}` counts as a list, which is what a JSON decode makes. A list
built in Go as any other slice type, such as `[]string` or `[]float64`, is misread:

- `in`, `not_in` and `between` with a `[]string` or `[]float64` condition value are an evaluation error.
- `array_contains` on a `[]string` field from state or the message treats the whole slice as one value, so
  `tags array_contains "urgent"` is false when `tags` is `[]string{"urgent", "late"}`.
- A `transition` whose `from` is a `[]string` treats it as one value and never fires.
- The `length_*` operators count a `[]string` but refuse a `[]int` or any other slice type.

Rules decoded from JSON are not affected.

## What changes

- A Go slice of any element type counts as a list wherever a list is read: the value of `in`, `not_in` and
  `between`, the field of `array_contains` and the `length_*` operators, and a `transition`'s `from`.
- Each item is compared as it is today; only how the list is found changes.
- Values that are not slices keep today's behaviour: a single value is still an error for `in` and `between`, a list
  of one for `array_contains` and `from`, and counted as today by the `length_*` operators.
- `processor/rule/docs/conditions.md` says that any Go slice is a list.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A `[]byte` is a list of numbers like any other slice** (recommended), rather than being read as text. One rule
  for every slice type is simpler to state, and today a `[]byte` field already compares as its printed numbers
  (`[104 105]`), never as text. JSON never produces a `[]byte`.

## Impact

`processor/rule/expression/evaluator.go` (how the list operators find a list), its tests, and
`processor/rule/docs/conditions.md`. No exported surface changes.
