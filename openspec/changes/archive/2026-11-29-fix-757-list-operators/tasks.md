# Tasks: fix-757-list-operators

Gates per code task: `task verify` on a clean tree.

## 1. Approve

- [x] 1.1 The owner fills `Approved-by:`. Under hold-my-beer the judge ruled instead: `Judged-by:` in `proposal.md`.

## 2. Change

- [x] 2.1 Tests first, seen to fail on today's code except the guards that hold before and after (`between` with
  three values is an error; `array_contains` misses an absent item). In `processor/rule/expression`: `in` and
  `not_in` with a `[]string` and a `[]float64` value match and miss as with the same `[]interface{}`; `between` with
  a `[]int` and a `[]float64` pair matches as with the same `[]interface{}`, and a three-item `[]int` is still an
  error; `array_contains` on a `[]string` field from state and from the message finds an item and misses an absent
  one; a `transition` whose `from` is a `[]string` fires from a listed previous value; `length_eq` counts a `[]int`
  and a `[]byte` field. The existing JSON-decoded cases still pass.
- [x] 2.2 One helper reads any slice as a list, and `in`, `between`, `array_contains` and `transition`'s `from` use
  it; the `length_*` operators count any slice without copying it. `processor/rule/docs/conditions.md` states that
  any Go slice is a list.

## 3. Land

- [x] 3.1 Archive the change as the PR's last content commit. Check: `task spec:check`.
