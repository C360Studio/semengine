# Tasks: fix-756-nan-compare

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`, or, with `hold_my_beer` on, a judge writes `Judged-by:` (done: codex
  gpt-6.2-astra, high, at `sha256:673970ec4491`).

## 2. Change

- [x] 2.1 Tests first, each seen to fail on today's code. In `processor/rule/expression`, a Go `float64` and a
  `float32` NaN field value, against a number, against the text `"NaN"` and against another NaN: `eq`, `lt`, `lte`,
  `gt`, `gte`, `between`, `in` and `array_contains` are false; `ne` and `not_in` are true. The same holds with the NaN
  as the compared value. A `transition` whose current value is NaN is false; one whose previous value is NaN matches
  no `from` entry and, with no `from`, is true. The existing text-`NaN` cases in `coerce_test.go` still pass.
- [x] 2.2 The comparison reports a float NaN on either side as unordered, and each operator reads that as the
  proposal states. `processor/rule/docs/conditions.md` § Comparing values states the NaN rule.

## 3. Land

- [ ] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
