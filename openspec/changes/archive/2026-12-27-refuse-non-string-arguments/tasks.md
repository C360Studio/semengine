# Tasks: refuse-non-string-arguments

One pull request. Premises are at `main` `3b5ec2cc`. No task changes a gate file.

## 0. Approval

- [x] 0.1 The owner approves the proposal (`Approved-by:`), or with `hold_my_beer` on a judge writes `Judged-by:`.

## 1. The change

- [x] 1.1 The four resolvers (`gateway/graph-gateway/resolve.go:109`, `:140`, `:141`, `:174`, `:175`, `:203`, `:204`)
  read each `String` argument through one helper that refuses a value that is not a string, as `intArg` does for an
  Int. Check, seen to fail first, through the mounted route: a number for each of the seven arguments answers 400
  naming it, with no `data` and no request to the graph; the same query with a string is answered.
- [x] 1.2 `null`: an optional argument stays "not given", and a required one is refused. Check: `cursor` and `value` sent
  as `null` are answered and reach the graph left out; `null` through a variable with a default is 400 for `prefix`.
- [x] 1.3 `predicatesArg` (`gateway/graph-gateway/resolve.go:314`) says that a number is not a String. Check, seen to
  fail first: the error for a number, alone and in a list, names `predicates` and does not say null.
- [x] 1.4 The new conditions shown able to fail with `task mutate:check`. Check: the verdicts in `notes/1.md`.
- [x] 1.5 `README.md` and `MIGRATION.md` of the package. Check: `task docs:check`.
- [x] 1.6 Check: `task verify` passes on a clean tree (at `6aa02e87`, as its two groups, `checks` and `integration`).
- [x] 1.7 After review round 1: a test that a number used only by a field the query leaves out is not refused, and the
  README says so and says that an error can name the variable. Check: `TestStringArgumentOfSkippedField`, shown able to
  fail in `notes/1.md`.
- [x] 1.8 Check: `task verify` passes on a clean tree with 1.7 and `main` at `38766cd3` (at `5619d7fd`, as its two
  groups).

## 2. Review and archive

- [x] 2.1 Another agent's review approves the head. Check: the record's URL,
  <https://github.com/C360Studio/semengine/pull/1200#issuecomment-8133017106>.
- [x] 2.2 Archive: `openspec archive refuse-non-string-arguments` in one documents-only commit, syncing the spec delta.
  Check: `task spec:check`.
