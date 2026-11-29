# Proposal: fix-756-nan-compare

Approved-by:
Judged-by: codex (gpt-6.2-astra, high) sha256:673970ec4491

Track: `quick`. No spec Requirement is added and no capability under `openspec/specs/` changes: `rule-conditions`
states no comparison rule today, and the behaviour is documented in `processor/rule/docs/conditions.md`. Closes #756.

## Why

In `processor/rule/expression`, a Go `float32` or `float64` NaN counts as a number, and every numeric comparison
with it (`<`, `>`) is false, so the comparison falls through to "equal". `eq`, `lte` and `gte` are then true against
every number, `ne` is false, and `in`, `array_contains` and `transition` treat the NaN as matching any number. A
sensor that reports NaN for "no reading" would make `battery eq 20` and `battery lte 20` both match. Only a Go
producer can send a NaN (JSON cannot carry one), through a message field or a substituted value.

## What changes

- A float NaN on either side compares unordered: equal to nothing, itself and the text `"NaN"` included, and
  neither less nor greater than anything.
- So `eq`, `lt`, `lte`, `gt`, `gte`, `between`, `in` and `array_contains` are false with a NaN; `ne` and `not_in`
  are true. A `transition` whose current value is NaN does not fire; a NaN previous value matches no `from` entry,
  and, with no `from`, counts as a change.
- Text or a `json.Number` spelling `NaN` keeps comparing as text, as today. Go infinities keep comparing as numbers.
- `processor/rule/docs/conditions.md` § Comparing values says so.

## Decisions you are making by approving

Approving accepts the recommended option of each decision unless you name another.

- **A NaN is unequal even to the text `"NaN"` and to another NaN** (recommended), rather than falling back to text,
  where a NaN would equal the string `"NaN"`. A NaN means "no number", so it matches nothing.
- **`ne` and `not_in` are true with a NaN** (recommended), so each stays the exact negation of `eq` and `in`, as the
  docs already promise for `not_in`. The other choice, false for every operator, would break that negation.

## Impact

`processor/rule/expression/evaluator.go` (the comparison and its callers), its tests, and
`processor/rule/docs/conditions.md`. No exported surface changes.
